package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"dist-cache/cluster"
	"dist-cache/node"
	"dist-cache/router"
	"github.com/joho/godotenv"
)

func getEnv(key, defaultValue string) string {

	value := os.Getenv(key)

	if value == "" {
		return defaultValue
	}

	return value
}

func main() {

	if err := godotenv.Load(); err != nil {
		slog.Info("No .env file found")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	routerPort := getEnv(
		"ROUTER_PORT",
		"8080",
	)

	nodesEnv := getEnv(
		"NODES",
		"localhost:8081,localhost:8082,localhost:8083",
	)

	addresses := strings.Split(
		nodesEnv,
		",",
	)

	cl := cluster.NewCluster()

	for i, address := range addresses {

		id := fmt.Sprintf(
			"node%d",
			i+1,
		)

		n := node.NewRemoteNode(
			id,
			strings.TrimSpace(address),
		)

		cl.AddNode(n)
	}

	cl.Start(ctx)

	rt := router.NewRouter(cl)

	mux := http.NewServeMux()
	mux.HandleFunc(
		"/cache",
		rt.CacheHandler,
	)

	srv := &http.Server{
		Addr:              ":" + routerPort,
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
		"router started",
		slog.String("port", routerPort),
	)

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error(
				"router stopped",
				slog.Any("error", err),
			)
			os.Exit(1)
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			slog.Error(
				"router shutdown failed",
				slog.Any("error", err),
			)
			os.Exit(1)
		}
	}
}
