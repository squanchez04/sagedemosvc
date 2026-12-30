package main

import (
	"context"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// summarize runs orders for a while and returns the lines that were logged.
func summarize(o *Orders, during func()) []string {
	var lines []string
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		o.Summarize(ctx, 5*time.Second, func(level, message string) {
			lines = append(lines, level+" "+message)
		})
		close(done)
	}()
	during()
	cancel()
	<-done
	return lines
}

// Pool of 5: orders that start together at 0, 400 and 800ms succeed, the rest time out.
func TestSummaryCountsFailedOrders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := &Orders{pool: NewPool(5), wait: time.Second, work: 400 * time.Millisecond}
		got := summarize(o, func() {
			for range 20 {
				go o.Process(context.Background())
			}
			time.Sleep(12 * time.Second) // the quiet periods log nothing
		})
		want := []string{"ERROR connection pool exhausted (5/5 in use), 5 orders failed and 15 succeeded in 5s"}
		if !slices.Equal(got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

// Stopping between two summaries still logs the last orders.
func TestSummaryLogsLastPeriod(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := &Orders{pool: NewPool(50), wait: time.Second, work: 400 * time.Millisecond}
		got := summarize(o, func() {
			o.Process(context.Background())
			time.Sleep(1600 * time.Millisecond)
		})
		want := []string{"INFO 1 orders succeeded in 2s (0/50 connections in use)"}
		if !slices.Equal(got, want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

// A shopper who leaves while waiting isn't counted as a pool failure.
func TestSummaryIgnoresShoppersWhoLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		o := &Orders{pool: NewPool(1), wait: time.Second, work: 400 * time.Millisecond}
		if _, err := o.pool.Acquire(context.Background()); err != nil {
			t.Fatal(err)
		}
		got := summarize(o, func() {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			o.Process(ctx)
			time.Sleep(6 * time.Second)
		})
		if len(got) != 0 {
			t.Fatalf("got %q, want nothing", got)
		}
	})
}
