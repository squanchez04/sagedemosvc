package main

import (
	"log"
	"net/http"
	"time"
)

func main() {
	pool := NewPool(50)
	orders := &Orders{pool: pool, wait: time.Second, work: 400 * time.Millisecond}
	admin := &Admin{pool: pool, normalSize: 50, brokenSize: 5, repairAfter: 15 * time.Minute}
	traffic := &Traffic{order: orders.Process, every: 50 * time.Millisecond, runFor: 2 * time.Minute}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", orders.Create)
	mux.HandleFunc("POST /break", func(w http.ResponseWriter, r *http.Request) {
		traffic.Touch()
		admin.Break(w, r)
	})
	mux.HandleFunc("GET /status", admin.Status)

	log.Println("listening on 127.0.0.1:8081")
	log.Fatal(http.ListenAndServe("127.0.0.1:8081", mux))
}
