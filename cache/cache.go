package cache

import (
	"container/heap"
	"context"
	"sync"
	"time"
)

type Item struct {
	Value   string
	Expiry  time.Time
	Version int64
	Deleted bool
}

type ExpiryItem struct {
	key    string
	expiry time.Time
	index  int
}

// TombstoneTTL controls how long tombstones are retained before cleanup.
const TombstoneTTL = 24 * time.Hour

type Cache struct {
	data       map[string]Item
	mu         sync.RWMutex
	expiryHeap *ExpiryHeap
	expiryMap  map[string]*ExpiryItem
}

type ExpiryHeap []*ExpiryItem

func (h ExpiryHeap) Len() int {
	return len(h)
}

func (h ExpiryHeap) Less(i, j int) bool {

	return h[i].expiry.Before(h[j].expiry)

}

func (h ExpiryHeap) Swap(i, j int) {

	h[i], h[j] = h[j], h[i]
	h[i].index = i
	h[j].index = j

}

func (h *ExpiryHeap) Push(x any) {

	item := x.(*ExpiryItem)

	item.index = len(*h)

	*h = append(*h, item)
}

func (h *ExpiryHeap) Pop() any {

	old := *h

	n := len(old)

	item := old[n-1]

	*h = old[:n-1]

	return item
}

func NewCache() *Cache {

	h := make(ExpiryHeap, 0)
	heap.Init(&h)

	return &Cache{
		data:       make(map[string]Item),
		expiryHeap: &h,
		expiryMap:  make(map[string]*ExpiryItem),
	}
}

// Set stores a key with a relative TTL. A non-positive TTL means the entry
// does not expire.
func (c *Cache) Set(key, value string, ttl time.Duration, version int64) {
	var expiry time.Time
	if ttl > 0 {
		expiry = time.Now().Add(ttl)
	}
	c.SetWithExpiry(key, value, expiry, version)
}

// SetWithExpiry stores a key with an absolute expiration time. A zero expiry
// means the entry never expires. Replicating absolute expiry avoids TTL drift
// across nodes and survives read repair.
func (c *Cache) SetWithExpiry(key, value string, expiry time.Time, version int64) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if existing, ok := c.data[key]; ok && existing.Version > version {
		return
	}

	c.data[key] = Item{Value: value, Expiry: expiry, Version: version}

	if expiry.IsZero() {
		if existing, ok := c.expiryMap[key]; ok {
			heap.Remove(c.expiryHeap, existing.index)
			delete(c.expiryMap, key)
		}
		return
	}

	if existing, ok := c.expiryMap[key]; ok {
		existing.expiry = expiry
		heap.Fix(c.expiryHeap, existing.index)
	} else {
		expiryItem := &ExpiryItem{key: key, expiry: expiry}
		heap.Push(c.expiryHeap, expiryItem)
		c.expiryMap[key] = expiryItem
	}
}

func (c *Cache) Get(key string) (Item, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	item, ok := c.data[key]
	if !ok {
		return Item{}, false
	}

	if !item.Expiry.IsZero() && item.Expiry.Before(time.Now()) {
		return Item{}, false
	}

	return item, true
}

func (c *Cache) Delete(
	key string,
	version int64,
) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if existing, ok := c.data[key]; ok &&
		existing.Version > version {
		return
	}

	c.removeExpiryLocked(key)

	expiry := time.Now().Add(TombstoneTTL)
	c.data[key] = Item{
		Version: version,
		Expiry:  expiry,
		Deleted: true,
	}

	expiryItem := &ExpiryItem{key: key, expiry: expiry}
	heap.Push(c.expiryHeap, expiryItem)
	c.expiryMap[key] = expiryItem
}

func (c *Cache) removeExpiryLocked(key string) {
	if expiryItem, ok := c.expiryMap[key]; ok {
		heap.Remove(c.expiryHeap, expiryItem.index)
		delete(c.expiryMap, key)
	}
}

func (c *Cache) Cleanup() {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for c.expiryHeap.Len() > 0 {
		item := (*c.expiryHeap)[0]
		if item.expiry.After(now) {
			break
		}
		heap.Pop(c.expiryHeap)
		if mapped, ok := c.expiryMap[item.key]; ok && mapped == item {
			delete(c.expiryMap, item.key)
		}
		current, exists := c.data[item.key]
		if exists && current.Expiry.Equal(item.expiry) {
			delete(c.data, item.key)
		}
	}
}

func (c *Cache) StartCleanup(
	ctx context.Context,
	interval time.Duration,
) {

	go func() {

		ticker := time.NewTicker(interval)

		defer ticker.Stop()

		for {

			select {

			case <-ticker.C:
				c.Cleanup()

			case <-ctx.Done():
				return
			}
		}

	}()
}
