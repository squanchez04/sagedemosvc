package main

import (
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
	mu          sync.Mutex          // protects broken
	broken      bool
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
		time.AfterFunc(a.repairAfter, a.repair)
	}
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

// resize changes the pool size and reports it. The caller must hold the lock.
func (a *Admin) resize(size int) {
	old := a.pool.Size()
	if size == old {
		return // a new channel would lose track of the connections in use
	}
	a.pool.Resize(size)
	if a.onChange != nil {
		a.onChange(fmt.Sprintf("DB_POOL_SIZE changed from %d to %d", old, size))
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
