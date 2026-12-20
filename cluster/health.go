package cluster

import (
	"context"
	"dist-cache/node"
	"fmt"
	"net/http"
	"time"
)

type HealthChecker struct {
	timeout time.Duration
	client  *http.Client
}

func NewHealthChecker(
	timeout time.Duration,
) *HealthChecker {
	return &HealthChecker{
		timeout: timeout,
		client:  &http.Client{},
	}
}

func (hc *HealthChecker) CheckHealth(
	ctx context.Context,
	nodes []*node.Node,
) {
	for _, n := range nodes {
		hc.checkNodeHealth(ctx, n)
	}
}

func (hc *HealthChecker) checkNodeHealth(parentCtx context.Context, n *node.Node) {
	ctx, cancel := context.WithTimeout(parentCtx, hc.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+n.Address+"/health", nil)
	if err != nil {
		n.SetHealthy(false)
		fmt.Printf("Error creating request for node %s: %v\n", n.Address, err)
		return
	}

	resp, err := hc.client.Do(req)
	if err != nil {
		n.SetHealthy(false)
		fmt.Printf("Node %s is unhealthy: %v\n", n.Address, err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		n.SetHealthy(true)
		fmt.Printf("Node %s is healthy\n", n.Address)
	} else {
		n.SetHealthy(false)
		fmt.Printf("Node %s is unhealthy: status code %d\n", n.Address, resp.StatusCode)
	}
}

func (hc *HealthChecker) Start(
	ctx context.Context,
	interval time.Duration,
	nodes []*node.Node,
) {

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {

		select {

		case <-ticker.C:

			hc.CheckHealth(ctx, nodes)

		case <-ctx.Done():

			return
		}
	}
}
