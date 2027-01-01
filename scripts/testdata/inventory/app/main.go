// The inventory service runs in its own process. Only the loopback writer
// destination and a disposable writer token cross the process boundary.
package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

func publish(destination, token string) bool {
	const csv = "sku,units\nA17,4\nB29,7\n"
	req, err := http.NewRequest(http.MethodPut, destination, strings.NewReader(csv))
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "text/csv")
	req.Header.Set("X-Amz-Meta-Batch", "lot-42")
	req.Header.Set("If-None-Match", "*")
	client := http.Client{
		Timeout:       4 * time.Second,
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func main() {
	port, err := strconv.ParseUint(os.Getenv("STORE_PORT"), 10, 16)
	run, token := os.Getenv("RUN_ID"), os.Getenv("WRITER_TOKEN")
	if err != nil || port == 0 || run == "" || token == "" {
		os.Exit(1)
	}
	destination := fmt.Sprintf("http://127.0.0.1:%d/inventory-exports/runs/%s/snapshots/north.csv", port, run)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	var workers sync.WaitGroup
	mux := http.NewServeMux()
	mux.HandleFunc("POST /exports", func(w http.ResponseWriter, r *http.Request) {
		workers.Go(func() {
			if !publish(destination, token) {
				os.Exit(1)
			}
		})
		w.WriteHeader(http.StatusAccepted)
	})
	mux.HandleFunc("GET /batches/lot-42", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"items":2}`)
	})
	server := http.Server{ReadHeaderTimeout: 2 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Println(r.Method)
		mux.ServeHTTP(w, r)
	})}
	fmt.Println(listener.Addr())
	go func() {
		if err := server.Serve(listener); err != http.ErrServerClosed {
			os.Exit(1)
		}
	}()
	// The harness closes stdin to stop admission and drain the writer.
	io.Copy(io.Discard, os.Stdin)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if server.Shutdown(ctx) != nil {
		os.Exit(1)
	}
	workers.Wait()
}
