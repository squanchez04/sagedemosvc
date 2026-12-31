package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	config, err := LoadConfig()
	if err != nil {
		log.Fatal(err)
	}
	// ctx ends on Ctrl+C, or when Render stops the service
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, config); err != nil {
		log.Fatal(err)
	}
}

// run serves until ctx ends, then shuts down without losing the last logs.
func run(ctx context.Context, config Config) error {
	sender := NewSender(config.SageURL, config.SageKey)
	pool := NewPool(config.PoolSize)
	orders := &Orders{pool: pool, wait: time.Second, work: 400 * time.Millisecond}
	traffic := &Traffic{
		order:      orders.Process,
		every:      40 * time.Millisecond, // 25 orders a second need 10 connections
		spikeEvery: 10 * time.Millisecond, // 100 a second need 40
		runFor:     2 * time.Minute,
	}
	admin := &Admin{
		pool:        pool,
		traffic:     traffic,
		orderTime:   orders.work,
		normalSize:  config.PoolSize,
		brokenSize:  5,
		repairAfter: 15 * time.Minute,
		settleAfter: 40 * time.Second, // Sage reads the logs of the first 35 seconds to check a fix
		onChange:    sender.Deploy,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", orders.Create)
	mux.HandleFunc("POST /traffic", func(w http.ResponseWriter, r *http.Request) {
		traffic.Touch()
		admin.Status(w, r)
	})
	mux.HandleFunc("POST /break", func(w http.ResponseWriter, r *http.Request) {
		traffic.Touch()
		admin.Break(w, r)
	})
	mux.HandleFunc("POST /spike", func(w http.ResponseWriter, r *http.Request) {
		traffic.Touch()
		admin.Spike(w, r)
	})
	mux.HandleFunc("GET /status", admin.Status)
	if config.AdminKey != "" { // without a key, nobody can change the config
		mux.HandleFunc("PUT /config", requireKey(config.AdminKey, func(w http.ResponseWriter, r *http.Request) {
			traffic.Touch() // orders have to flow to show whether the fix worked
			admin.SetConfig(w, r)
		}))
	}

	stopSender := start(sender.Run)
	stopSummary := start(func(ctx context.Context) {
		orders.Summarize(ctx, 5*time.Second, sender.Log)
	})

	server := &http.Server{
		Addr:              fmt.Sprintf(":%d", config.Port),
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Printf("listening on port %d", config.Port)
	if config.SageURL == "" {
		log.Println("SAGE_URL isn't set, so logs are only printed here")
	}

	var err error
	select {
	case err = <-failed: // for example, the port is already in use
	case <-ctx.Done():
		log.Println("shutting down")
		// let running requests finish
		timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err = server.Shutdown(timeout)
	}

	// The order matters: the sender goes last, so it can send what the others log.
	stopSummary()
	admin.repair() // a restart goes back to the normal size, so record that too
	stopSender()
	return err
}

// start runs f in the background. The returned stop ends its ctx and waits for it.
func start(f func(ctx context.Context)) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		f(ctx)
	}()
	return func() {
		cancel()
		<-done
	}
}
