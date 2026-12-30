package main

import (
	"log"
	"net/http"
	"time"
)

func main() {
	orders := &Orders{pool: NewPool(5), wait: time.Second, work: 400 * time.Millisecond}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", orders.Create)

	log.Println("listening on 127.0.0.1:8081")
	log.Fatal(http.ListenAndServe("127.0.0.1:8081", mux))
}
