package main

import (
	"fmt"
	"log"
	"net/http"
	"time"
)

// example of Server Sent Events (SSE) in Go

func sseHandler(w http.ResponseWriter, r *http.Request) {
	// Headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	// for nginx to disable buffering
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unsupported!", http.StatusInternalServerError)
		return
	}

	ctx := r.Context()
	fmt.Fprintf(w, "retry: 5000\n") // 5 seconds

	// Write data

	id := 0
	for {
		select {
		case <-ctx.Done():
			log.Println("Client disconnected")
			return
		default:
			id++
			time.Sleep(1 * time.Second)
			fmt.Fprintf(w, "id: %d\n", id)
			fmt.Fprintf(w, "data: %s\n\n", time.Now().Format("2006-01-02 15:04:05"))
			flusher.Flush()
		}
	}
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

func main() {
	http.HandleFunc("/health", healthHandler)
	http.HandleFunc("/sse", sseHandler)
	http.Handle("/", http.FileServer(http.Dir("./")))
	log.Println("Server started on port 8080")
	if err := http.ListenAndServe(":8080", nil); err != nil {
		log.Fatal(err)
	}
}
