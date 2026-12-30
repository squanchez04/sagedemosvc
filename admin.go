package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

type Admin struct {
	pool        *Pool
	normalSize  int
	brokenSize  int
	repairAfter time.Duration
	onChange    func(change string) // told about every new pool size, can be nil

	mu      sync.Mutex // protects broken and changes
	broken  bool
	changes int // goes up with every new size, so an old repair can tell it's too late
}

type Status struct {
	InUse  int  `json:"in_use"`
	Size   int  `json:"size"`
	Broken bool `json:"broken"`
}

// Break shrinks the pool, plans the repair, and replies with the status.
// If the pool is already broken, it changes nothing.
func (a *Admin) Break(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	if !a.broken {
		a.resize(a.brokenSize)
		a.broken = true
	}
	a.mu.Unlock()

	a.Status(w, r)
}

// SetConfig applies a fix that a person approved: PUT /config {"DB_POOL_SIZE": 50}
func (a *Admin) SetConfig(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PoolSize int `json:"DB_POOL_SIZE"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		http.Error(w, "the body must be JSON, such as {\"DB_POOL_SIZE\": 50}", http.StatusBadRequest)
		return
	}
	if body.PoolSize < 1 || body.PoolSize > maxPoolSize {
		http.Error(w, fmt.Sprintf("DB_POOL_SIZE must be from 1 to %d", maxPoolSize), http.StatusUnprocessableEntity)
		return
	}

	a.mu.Lock()
	a.resize(body.PoolSize)
	a.broken = false
	a.mu.Unlock()

	a.Status(w, r)
}

// repair puts the pool back to its normal size.
func (a *Admin) repair() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.resize(a.normalSize)
	a.broken = false
}

// resize changes the pool size, reports it, and plans the way back to normal.
// The caller must hold the lock.
func (a *Admin) resize(size int) {
	old := a.pool.Size()
	if size == old {
		return // a new channel would lose track of the connections in use
	}
	a.pool.Resize(size)
	a.changes++
	if a.onChange != nil {
		a.onChange(fmt.Sprintf("DB_POOL_SIZE changed from %d to %d", old, size))
	}

	if size != a.normalSize {
		change := a.changes
		time.AfterFunc(a.repairAfter, func() { a.repairIfCurrent(change) })
	}
}

// repairIfCurrent repairs only if the size hasn't changed since the repair was
// planned. Otherwise the timer of an old break would undo a newer one too early.
func (a *Admin) repairIfCurrent(change int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if change == a.changes {
		a.resize(a.normalSize)
		a.broken = false
	}
}

// Status replies with the pool's state as JSON.
func (a *Admin) Status(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(Status{
		InUse:  a.pool.InUse(),
		Size:   a.pool.Size(),
		Broken: a.broken,
	})
}

// requireKey lets a request through only if it has "Authorization: Bearer <key>".
func requireKey(key string, next http.HandlerFunc) http.HandlerFunc {
	want := []byte("Bearer " + key)
	return func(w http.ResponseWriter, r *http.Request) {
		got := []byte(r.Header.Get("Authorization"))
		// takes the same time wherever the first difference is, so it can't be guessed step by step
		if subtle.ConstantTimeCompare(got, want) != 1 {
			http.Error(w, "invalid API key", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}
