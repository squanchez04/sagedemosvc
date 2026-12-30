package main

import (
	"context"
	"errors"
	"sync"
)

var ErrExhausted = errors.New("connection pool exhausted")

// Each value in slots is one connection in use.
type Pool struct {
	mu    sync.Mutex // gives synchronized access to slots
	slots chan struct{}
}

func NewPool(size int) *Pool {
	return &Pool{
		slots: make(chan struct{}, size),
	}
}

// Resize the pool slot size to break the application by reducing the slots
func (p *Pool) Resize(newSize int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.slots = make(chan struct{}, newSize)
}

// Acquire waits for a free slot until ctx ends, then returns ErrExhausted.
// The caller must call release when it's done.
func (p *Pool) Acquire(ctx context.Context) (release func(), err error) {
	// create a copy of pool channel, so that when the resize operation happens
	// the in progress requests or waiting requests can go to the older slots
	p.mu.Lock()
	slots := p.slots
	p.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, ErrExhausted
	// trying to acquire a slot
	case slots <- struct{}{}:
		var once sync.Once
		return func() {
			once.Do(func() {
				<-slots
			})
		}, nil
	}
}

func (p *Pool) InUse() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.slots)
}

func (p *Pool) Size() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return cap(p.slots)
}
