package main

import (
	"context"
	"fmt"
	"time"
)

// orderCounts is what happened to orders since the last summary.
type orderCounts struct {
	ok      int
	failed  int
	lastErr error
}

func (o *Orders) count(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if err != nil {
		o.counts.failed++
		o.counts.lastErr = err
		return
	}
	o.counts.ok++
}

// takeCounts returns the counts and starts again from zero.
func (o *Orders) takeCounts() orderCounts {
	o.mu.Lock()
	defer o.mu.Unlock()
	counts := o.counts
	o.counts = orderCounts{}
	return counts
}

// Summarize logs one line per period, because a line for each order would flood
// Sage. It logs nothing when there were no orders. When ctx ends, it logs the
// last, shorter period and returns.
func (o *Orders) Summarize(ctx context.Context, every time.Duration, logLine func(level, message string)) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()

	start := time.Now()
	for {
		stopping := false
		select {
		case <-ticker.C:
		case <-ctx.Done():
			stopping = true
		}

		counts, period := o.takeCounts(), time.Since(start).Round(100*time.Millisecond)
		start = time.Now()
		switch {
		case counts.failed > 0:
			logLine("ERROR", fmt.Sprintf("%v, %d orders failed and %d succeeded in %s",
				counts.lastErr, counts.failed, counts.ok, period))
		case counts.ok > 0:
			logLine("INFO", fmt.Sprintf("%d orders succeeded in %s (%d/%d connections in use)",
				counts.ok, period, o.pool.InUse(), o.pool.Size()))
		}
		if stopping {
			return
		}
	}
}
