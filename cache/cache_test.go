package cache

import (
	"testing"
	"time"
)

func TestSetGet(t *testing.T) {

	c := NewCache()

	c.Set(
		"name",
		"rohan",
		5*time.Second,
		1,
	)

	item, ok := c.Get("name")

	if !ok {
		t.Fatal("expected value")
	}

	if item.Value != "rohan" {
		t.Fatalf(
			"expected rohan got %s",
			item.Value,
		)
	}
}

func TestTTLExpiration(t *testing.T) {

	c := NewCache()

	c.Set(
		"temp",
		"value",
		100*time.Millisecond,
		1,
	)

	time.Sleep(
		200 * time.Millisecond,
	)

	_, ok := c.Get("temp")

	if ok {
		t.Fatal("expected expired key")
	}
}

func TestCleanupRemovesExpiryMetadataAndAllowsReset(t *testing.T) {
	c := NewCache()
	c.Set("temp", "value", 10*time.Millisecond, 1)
	time.Sleep(20 * time.Millisecond)

	c.Cleanup()

	if len(c.expiryMap) != 0 {
		t.Fatalf("expected expiryMap to be empty, got %d entries", len(c.expiryMap))
	}

	// Re-setting an expired key must not use a stale heap index.
	c.Set("temp", "new", time.Second, 2)
	item, ok := c.Get("temp")
	if !ok || item.Value != "new" {
		t.Fatalf("expected new value after cleanup, got %+v, ok=%v", item, ok)
	}
}

func TestStaleWriteIgnored(t *testing.T) {
	c := NewCache()
	c.Set("key", "new", time.Second, 10)
	c.Set("key", "old", time.Second, 5)
	c.Delete("key", 4)

	item, ok := c.Get("key")
	if !ok {
		t.Fatal("expected value")
	}
	if item.Value != "new" || item.Version != 10 {
		t.Fatalf("expected version 10 value new, got %+v", item)
	}
}

func TestTombstoneExpires(t *testing.T) {
	c := NewCache()
	c.Delete("key", 1)

	item, ok := c.Get("key")
	if !ok || !item.Deleted {
		t.Fatalf("expected tombstone, got %+v, ok=%v", item, ok)
	}

	// Fast-forward the tombstone expiry and clean it up.
	c.mu.Lock()
	c.data["key"] = Item{Version: 1, Deleted: true, Expiry: time.Now().Add(-time.Second)}
	c.expiryMap["key"].expiry = time.Now().Add(-time.Second)
	c.mu.Unlock()

	c.Cleanup()

	if _, ok := c.Get("key"); ok {
		t.Fatal("expected expired tombstone to be removed")
	}
}
