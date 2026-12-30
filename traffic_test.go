package main

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// These tests use synctest, where time is fake: a 3 minute sleep takes milliseconds.

// newTraffic sends 20 orders a second for 2 minutes, and counts them in sent.
// Each order takes orderTime.
func newTraffic(sent *atomic.Int64, orderTime time.Duration) *Traffic {
	return &Traffic{
		order: func(ctx context.Context) error {
			sent.Add(1)
			time.Sleep(orderTime)
			return nil
		},
		every:  50 * time.Millisecond,
		runFor: 2 * time.Minute,
	}
}

// checkSent allows a small difference, because the last tick can fall on either side.
func checkSent(t *testing.T, sent *atomic.Int64, want int64) {
	t.Helper()
	if got := sent.Load(); got < want-5 || got > want+5 {
		t.Fatalf("sent %d orders, want about %d", got, want)
	}
}

func TestTrafficStopsByItself(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent atomic.Int64
		tr := newTraffic(&sent, 0)

		tr.Touch()
		time.Sleep(3 * time.Minute)
		checkSent(t, &sent, 2400) // 20 a second for 120 seconds
	})
}

// Orders that take 1 second still give about 2400.
func TestSlowOrdersDontSlowTraffic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent atomic.Int64
		tr := newTraffic(&sent, time.Second)

		tr.Touch()
		time.Sleep(3 * time.Minute)
		checkSent(t, &sent, 2400)
	})
}

// Two Touch calls in a row still give about 2400, not 4800.
func TestTouchTwiceKeepsOneRate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent atomic.Int64
		tr := newTraffic(&sent, 0)

		tr.Touch()
		tr.Touch()
		time.Sleep(3 * time.Minute)
		checkSent(t, &sent, 2400)
	})
}

// After the shoppers stop, another Touch starts them again.
func TestTrafficRestarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var sent atomic.Int64
		tr := newTraffic(&sent, 0)

		tr.Touch()
		time.Sleep(3 * time.Minute)
		tr.Touch()
		time.Sleep(3 * time.Minute)
		checkSent(t, &sent, 4800)
	})
}
