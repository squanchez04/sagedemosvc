package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync/atomic"
	"time"
)

const (
	maxBatch   = 100              // Sage accepts at most 100 logs in one request
	bufferSize = 1000             // logs that can wait while Sage is slow or asleep
	maxTries   = 6                // about 30 seconds of waiting between tries
	finalSend  = 10 * time.Second // time to send what's left at shutdown
)

type LogEntry struct {
	TS      time.Time `json:"ts"`
	Level   string    `json:"level"` // INFO, WARN or ERROR
	Message string    `json:"message"`
}

type Deploy struct {
	TS      time.Time `json:"ts"`
	Version string    `json:"version"`
	Change  string    `json:"change"`
}

// Sender sends logs and deploys to Sage in the background. Log and Deploy only
// put a value in a buffer, so a slow Sage never slows down an order.
type Sender struct {
	url       string // empty means "only print the logs"
	key       string
	client    *http.Client
	every     time.Duration // how often to send a batch that isn't full
	firstWait time.Duration // wait before the first retry, doubled each time

	logs    chan LogEntry
	deploys chan Deploy
	dropped atomic.Int64 // logs lost because the buffer was full
}

func NewSender(url, key string) *Sender {
	return &Sender{
		url:       url,
		key:       key,
		client:    &http.Client{Timeout: time.Minute}, // Sage may need to wake up first
		every:     2 * time.Second,
		firstWait: time.Second,
		logs:      make(chan LogEntry, bufferSize),
		deploys:   make(chan Deploy, bufferSize),
	}
}

// Log queues one log line. If the buffer is full, it drops the line and counts it.
func (s *Sender) Log(level, message string) {
	log.Println(level, message)
	if s.url == "" {
		return
	}
	select {
	case s.logs <- LogEntry{TS: time.Now().UTC(), Level: level, Message: message}:
	default:
		s.dropped.Add(1)
	}
}

// Deploy queues one change to the service, such as a new pool size.
func (s *Sender) Deploy(change string) {
	log.Println("DEPLOY", change)
	if s.url == "" {
		return
	}
	now := time.Now().UTC()
	select {
	// the time makes the version unique, even after a restart
	case s.deploys <- Deploy{TS: now, Version: now.Format("v20060102-150405"), Change: change}:
	default:
		log.Println("deploy buffer is full, dropped:", change)
	}
}

// Run sends batches until ctx ends, then sends what's left and returns.
func (s *Sender) Run(ctx context.Context) {
	ticker := time.NewTicker(s.every)
	defer ticker.Stop()

	var logs []LogEntry
	var deploys []Deploy
	for {
		select {
		case entry := <-s.logs:
			logs = append(logs, entry)
			if len(logs) < maxBatch {
				continue // wait for a full batch or the next tick
			}
		case deploy := <-s.deploys:
			deploys = append(deploys, deploy)
		case <-ticker.C:
		case <-ctx.Done():
			// ctx is over, so the last send needs its own time limit
			final, cancel := context.WithTimeout(context.Background(), finalSend)
			defer cancel()
			logs, deploys = s.drain(logs, deploys)
			logs, deploys = s.send(final, logs, deploys)
			if len(logs)+len(deploys) > 0 {
				log.Printf("stopped with %d logs and %d deploys not sent", len(logs), len(deploys))
			}
			return
		}
		logs, deploys = s.send(ctx, logs, deploys)
	}
}

// drain adds everything still in the buffers.
func (s *Sender) drain(logs []LogEntry, deploys []Deploy) ([]LogEntry, []Deploy) {
	for {
		select {
		case entry := <-s.logs:
			logs = append(logs, entry)
		case deploy := <-s.deploys:
			deploys = append(deploys, deploy)
		default:
			return logs, deploys
		}
	}
}

// send returns what it couldn't send because ctx ended.
func (s *Sender) send(ctx context.Context, logs []LogEntry, deploys []Deploy) ([]LogEntry, []Deploy) {
	for len(deploys) > 0 {
		if !s.post(ctx, "/deploys", deploys[0]) {
			return logs, deploys
		}
		deploys = deploys[1:]
	}

	if n := s.dropped.Swap(0); n > 0 {
		logs = append(logs, LogEntry{
			TS:      time.Now().UTC(),
			Level:   "WARN",
			Message: fmt.Sprintf("dropped %d log lines because the buffer was full", n),
		})
	}
	for len(logs) > 0 {
		n := min(len(logs), maxBatch)
		if !s.post(ctx, "/logs", map[string][]LogEntry{"logs": logs[:n]}) {
			return logs, deploys
		}
		logs = logs[n:]
	}
	return nil, nil
}

// post sends one request, and retries what can succeed later. It returns false
// only if ctx ended first. A batch that fails for good is printed and given up,
// so it can't block the ones behind it.
func (s *Sender) post(ctx context.Context, path string, body any) bool {
	data, err := json.Marshal(body)
	if err != nil {
		log.Printf("sending to Sage %s: %v", path, err)
		return true
	}

	wait := s.firstWait
	for try := 1; ; try++ {
		retry, err := s.postOnce(ctx, path, data)
		if err == nil {
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		if !retry || try == maxTries {
			log.Printf("sending to Sage %s failed after %d tries: %v", path, try, err)
			return true
		}
		select {
		case <-time.After(wait):
			wait *= 2
		case <-ctx.Done():
			return false
		}
	}
}

// postOnce reports whether a failed request is worth trying again: network
// errors, 429 and 5xx are. A 401 or 422 would fail every time.
func (s *Sender) postOnce(ctx context.Context, path string, data []byte) (retry bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url+path, bytes.NewReader(data))
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return true, err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body) // read it all, so the connection can be reused

	if resp.StatusCode < 300 {
		return false, nil
	}
	retry = resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
	return retry, fmt.Errorf("status %d", resp.StatusCode)
}
