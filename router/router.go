package router

import (
	"dist-cache/cluster"
	"sync/atomic"
	"time"
)

type Router struct {
	Cluster     *cluster.Cluster
	lastVersion atomic.Int64
}

func NewRouter(
	cluster *cluster.Cluster,
) *Router {
	return &Router{
		Cluster: cluster,
	}
}

// nextVersion returns a router-local monotonically increasing version.
func (rt *Router) nextVersion() int64 {
	for {
		last := rt.lastVersion.Load()
		next := time.Now().UnixNano()
		if next <= last {
			next = last + 1
		}
		if rt.lastVersion.CompareAndSwap(last, next) {
			return next
		}
	}
}
