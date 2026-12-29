package main

import (
	"context"
	"net/http"
	"testing"
)

func TestServeStopsWhenCancelled(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	stop()
	pollerDone := make(chan struct{})
	close(pollerDone)
	server := &http.Server{Addr: "127.0.0.1:0"}
	if err := serve(ctx, stop, server, pollerDone); err != nil {
		t.Fatal(err)
	}
}

func TestServeCancelsPollerOnStartupError(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	pollerDone := make(chan struct{})
	go func() {
		<-ctx.Done()
		close(pollerDone)
	}()
	server := &http.Server{Addr: "invalid-port"}
	if err := serve(ctx, stop, server, pollerDone); err == nil {
		t.Fatal("expected server startup error")
	}
	if ctx.Err() == nil {
		t.Fatal("poller context was not cancelled")
	}
}
