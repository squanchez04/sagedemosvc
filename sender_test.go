package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// fakeSage answers requests without a network, so the tests can use fake time.
type fakeSage struct {
	mu      sync.Mutex
	replies []int // status codes for the first requests, 0 is a network error; after that, 201
	tries   int
	batches []int    // number of logs in each accepted batch
	saved   []string // accepted messages and changes, in order
	auth    string
}

func (f *fakeSage) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = r.Header.Get("Authorization")

	status := http.StatusCreated
	if f.tries < len(f.replies) {
		status = f.replies[f.tries]
	}
	f.tries++
	if status == 0 {
		return nil, errors.New("connection refused")
	}

	if status == http.StatusCreated {
		var body struct {
			Logs   []LogEntry `json:"logs"`
			Change string     `json:"change"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
		if r.URL.Path == "/deploys" {
			f.saved = append(f.saved, body.Change)
		} else {
			f.batches = append(f.batches, len(body.Logs))
			for _, entry := range body.Logs {
				f.saved = append(f.saved, entry.Message)
			}
		}
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
}

// startSender runs a sender against sage. Call stop to shut it down and wait.
func startSender(sage *fakeSage) (s *Sender, stop func()) {
	s = NewSender("http://sage.test", "test-key")
	s.client.Transport = sage
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		s.Run(ctx)
		close(done)
	}()
	return s, func() {
		cancel()
		<-done
	}
}

func TestSenderSendsInBatches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sage := &fakeSage{}
		s, stop := startSender(sage)
		for range 250 {
			s.Log("INFO", "hello")
		}
		time.Sleep(5 * time.Second)
		stop()

		if want := []int{100, 100, 50}; !slices.Equal(sage.batches, want) {
			t.Fatalf("batches = %v, want %v", sage.batches, want)
		}
		if sage.auth != "Bearer test-key" {
			t.Fatalf("Authorization = %q", sage.auth)
		}
	})
}

func TestSenderRetriesWhatCanSucceed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sage := &fakeSage{replies: []int{0, 503, 429}}
		s, stop := startSender(sage)
		s.Log("ERROR", "pool exhausted")
		time.Sleep(time.Minute)
		stop()

		if sage.tries != 4 || !slices.Equal(sage.saved, []string{"pool exhausted"}) {
			t.Fatalf("tries = %d, saved = %v, want 4 tries and the log saved once", sage.tries, sage.saved)
		}
	})
}

// A 401 is never retried, and it doesn't stop later logs.
func TestSenderGivesUpOn401(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sage := &fakeSage{replies: []int{401}}
		s, stop := startSender(sage)
		s.Log("INFO", "first")
		time.Sleep(time.Minute)
		s.Log("INFO", "second")
		time.Sleep(time.Minute)
		stop()

		if sage.tries != 2 || !slices.Equal(sage.saved, []string{"second"}) {
			t.Fatalf("tries = %d, saved = %v, want 2 tries and only the second log", sage.tries, sage.saved)
		}
	})
}

// With nobody reading the buffer, Log still returns, and the loss is reported later.
func TestFullBufferDropsAndCounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewSender("http://sage.test", "test-key")
		for range bufferSize + 7 {
			s.Log("INFO", "hello")
		}
		sage := &fakeSage{}
		s.client.Transport = sage
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		s.Run(ctx) // ctx is already over, so this only sends what's left

		last := sage.saved[len(sage.saved)-1]
		if len(sage.saved) != bufferSize+1 || !strings.HasPrefix(last, "dropped 7 log lines") {
			t.Fatalf("saved %d lines, last = %q", len(sage.saved), last)
		}
	})
}

// Stopping in the middle of a retry still sends everything, deploys first.
func TestStopSendsWhatIsLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sage := &fakeSage{replies: []int{503, 503, 503}}
		s, stop := startSender(sage)
		s.Deploy("DB_POOL_SIZE changed from 50 to 5")
		time.Sleep(5 * time.Second) // now waiting before the 4th try
		s.Log("ERROR", "pool exhausted")
		stop()

		want := []string{"DB_POOL_SIZE changed from 50 to 5", "pool exhausted"}
		if !slices.Equal(sage.saved, want) {
			t.Fatalf("saved = %v, want %v", sage.saved, want)
		}
	})
}
