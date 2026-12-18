package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestShutdownCancelsActiveRequestsAndWaitsForCleanup(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	active := make(chan struct{})
	cancelled := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	cleaned := make(chan struct{})
	hs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(active)
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
		close(cancelled)
		// Model the sidecar's Wait/deferred cleanup; the launcher must stay alive
		// until it completes, even though it's already closed its listener.
		select {
		case <-cleaned:
		case <-release:
		}
	})}
	t.Cleanup(func() { _ = hs.Close() })
	served := make(chan error, 1)
	go func() { served <- serveUntilShutdown(ctx, hs, ln, 3*time.Second) }()
	client := &http.Client{
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
		Timeout:   5 * time.Second,
	}
	open, err := client.Get("http://" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer open.Body.Close()
	<-active
	stop()
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not cancel the active request")
	}
	select {
	case err := <-served:
		t.Fatalf("server exited before sidecar cleanup: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(cleaned)
	if _, err := io.Copy(io.Discard, open.Body); err != nil {
		t.Fatalf("active response did not close cleanly: %v", err)
	}
	select {
	case err := <-served:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not exit after cleanup")
	}
}

func TestShutdownHasABoundForStalledHandlers(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	release := make(chan struct{})
	defer close(release)
	hs := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_ = http.NewResponseController(w).Flush()
		<-release
	})}
	t.Cleanup(func() { _ = hs.Close() })
	served := make(chan error, 1)
	go func() { served <- serveUntilShutdown(ctx, hs, ln, 35*time.Millisecond) }()
	client := &http.Client{
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
		Timeout:   2 * time.Second,
	}
	response, err := client.Get("http://" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	stop()
	select {
	case err := <-served:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("shutdown hung because the handler did not return")
	}
}
