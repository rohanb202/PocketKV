package node

import (
	"context"
	"dist-cache/cache"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"
)

type Node struct {
	ID      string
	Address string
	Cache   *cache.Cache
	healthy atomic.Bool
}

type SetRequest struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	TTL     int    `json:"ttl"`
	Version int64  `json:"version"`
}

func NewNode(
	ctx context.Context,
	id string,
	address string,
) *Node {

	c := cache.NewCache()

	c.StartCleanup(
		ctx,
		1*time.Minute,
	)

	n := &Node{
		ID:      id,
		Address: address,
		Cache:   c,
	}
	n.healthy.Store(true)
	return n
}

// NewRemoteNode creates a lightweight node descriptor for the router. It does
// not allocate a local cache or start cleanup goroutines.
func NewRemoteNode(id, address string) *Node {
	n := &Node{
		ID:      id,
		Address: address,
	}
	n.healthy.Store(true)
	return n
}

func (n *Node) handleCache(
	w http.ResponseWriter,
	r *http.Request,
) {

	switch r.Method {

	case http.MethodGet:

		n.get(
			w,
			r,
		)

	case http.MethodPost:

		n.write(
			w,
			r,
		)

	case http.MethodDelete:
		n.write(w, r)

	default:

		http.Error(
			w,
			"method not allowed",
			http.StatusMethodNotAllowed,
		)
	}

}

func (n *Node) get(
	w http.ResponseWriter,
	r *http.Request,
) {

	key := r.URL.Query().Get("key")

	value, ok := n.Cache.Get(key)

	if !ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(
			map[string]interface{}{
				"found": false,
			},
		)
		return
	}

	var expireAt int64
	if !value.Expiry.IsZero() {
		expireAt = value.Expiry.UnixMilli()
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(
		map[string]interface{}{
			"found":     true,
			"value":     value.Value,
			"version":   value.Version,
			"deleted":   value.Deleted,
			"expire_at": expireAt,
		},
	)
}

type WriteRequest struct {
	Key      string `json:"key"`
	Value    string `json:"value,omitempty"`
	TTL      int    `json:"ttl,omitempty"`
	Version  int64  `json:"version"`
	Deleted  bool   `json:"deleted"`
	ExpireAt int64  `json:"expire_at,omitempty"`
}

func (n *Node) write(
	w http.ResponseWriter,
	r *http.Request,
) {

	var req WriteRequest

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(
			w,
			err.Error(),
			http.StatusBadRequest,
		)
		return
	}

	if req.Deleted {

		n.Cache.Delete(
			req.Key,
			req.Version,
		)

	} else if req.ExpireAt > 0 {

		n.Cache.SetWithExpiry(
			req.Key,
			req.Value,
			time.UnixMilli(req.ExpireAt),
			req.Version,
		)

	} else {

		n.Cache.Set(
			req.Key,
			req.Value,
			time.Duration(req.TTL)*time.Second,
			req.Version,
		)
	}

	json.NewEncoder(w).Encode(
		map[string]string{
			"status": "stored",
		},
	)
}

// func (n *Node) delete(
// 	w http.ResponseWriter,
// 	r *http.Request,
// ){

// 	key := r.URL.Query().Get("key")

// 	n.Cache.Delete(key)

// 	w.WriteHeader(
// 		http.StatusNoContent,
// 	)
// }

func (n *Node) health(
	w http.ResponseWriter,
	r *http.Request,
) {
	w.WriteHeader(http.StatusOK)

	json.NewEncoder(w).Encode(
		map[string]string{
			"status": "ok",
			"node":   n.ID,
		},
	)
}

func (n *Node) Start(ctx context.Context) error {

	mux := http.NewServeMux()

	mux.HandleFunc("/cache", n.handleCache)
	mux.HandleFunc("/health", n.health)

	srv := &http.Server{
		Addr:              n.Address,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	slog.Info(
		"node started",
		slog.String("id", n.ID),
		slog.String("address", n.Address),
	)

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return nil
	}
}

func (n *Node) SetHealthy(v bool) {
	n.healthy.Store(v)
}
func (n *Node) IsHealthy() bool {
	return n.healthy.Load()
}
