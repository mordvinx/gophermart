package accrual

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type fakeStore struct {
	numbers []string
	status  string
	cents   *int64
	err     error
}

func (s *fakeStore) PendingOrders(context.Context) ([]string, error) {
	return s.numbers, s.err
}

func (s *fakeStore) UpdateAccrual(_ context.Context, _ string, status string, cents *int64) error {
	s.status, s.cents = status, cents
	return nil
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestPoll(t *testing.T) {
	for _, tc := range []struct {
		name       string
		code       int
		body       string
		retryAfter string
		status     string
		cents      *int64
		delay      time.Duration
	}{
		{name: "unregistered", code: 204, delay: time.Second},
		{name: "registered", code: 200, body: `{"order":"123","status":"REGISTERED"}`, status: "PROCESSING", delay: time.Second},
		{name: "processing", code: 200, body: `{"order":"123","status":"PROCESSING"}`, status: "PROCESSING", delay: time.Second},
		{name: "invalid", code: 200, body: `{"order":"123","status":"INVALID"}`, status: "INVALID", delay: time.Second},
		{name: "processed", code: 200, body: `{"order":"123","status":"PROCESSED","accrual":72.98}`, status: "PROCESSED", cents: new(int64(7298)), delay: time.Second},
		{name: "no points", code: 200, body: `{"order":"123","status":"PROCESSED"}`, status: "PROCESSED", delay: time.Second},
		{name: "rate limited", code: 429, retryAfter: "60", delay: 60 * time.Second},
		{name: "server error", code: 500, delay: time.Second},
		{name: "bad JSON", code: 200, body: "{", delay: time.Second},
		{name: "wrong order", code: 200, body: `{"order":"456","status":"PROCESSED"}`, delay: time.Second},
		{name: "unknown status", code: 200, body: `{"order":"123","status":"OTHER"}`, delay: time.Second},
		{name: "invalid amount", code: 200, body: `{"order":"123","status":"PROCESSED","accrual":-1}`, delay: time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{numbers: []string{"123"}}
			poller := New(store, "http://accrual/")
			poller.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodGet || r.URL.String() != "http://accrual/api/orders/123" {
					t.Fatalf("unexpected request %s %s", r.Method, r.URL)
				}
				return &http.Response{
					StatusCode: tc.code,
					Header:     http.Header{"Retry-After": []string{tc.retryAfter}},
					Body:       io.NopCloser(strings.NewReader(tc.body)),
				}, nil
			})
			if delay := poller.poll(context.Background()); delay != tc.delay {
				t.Fatalf("delay %v, want %v", delay, tc.delay)
			}
			if store.status != tc.status {
				t.Fatalf("status %q, want %q", store.status, tc.status)
			}
			if (store.cents == nil) != (tc.cents == nil) || (store.cents != nil && *store.cents != *tc.cents) {
				t.Fatalf("unexpected accrual %v, want %v", store.cents, tc.cents)
			}
		})
	}
}

func TestPollStopsOnRateLimit(t *testing.T) {
	store := &fakeStore{numbers: []string{"123", "456"}}
	poller := New(store, "http://accrual")
	var calls []string
	poller.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Path)
		if len(calls) == 1 {
			return &http.Response{StatusCode: http.StatusNoContent, Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &http.Response{
			StatusCode: http.StatusTooManyRequests,
			Header:     http.Header{"Retry-After": []string{"3"}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})
	if delay := poller.poll(context.Background()); delay != 3*time.Second || len(calls) != 2 {
		t.Fatalf("delay=%v, calls=%v", delay, calls)
	}
	if delay := poller.poll(context.Background()); delay != 3*time.Second || len(calls) != 3 || calls[2] != "/api/orders/456" {
		t.Fatalf("next poll delay=%v, calls=%v", delay, calls)
	}
	poller.client.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("unavailable")
	})
	if got := poller.poll(context.Background()); got != pollInterval {
		t.Fatalf("network error delay %v", got)
	}
	store.err = fmt.Errorf("database unavailable")
	if got := poller.poll(context.Background()); got != pollInterval {
		t.Fatalf("database error delay %v", got)
	}
}

func TestRunCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	poller := New(&fakeStore{numbers: []string{"123"}}, "http://accrual")
	poller.client.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		cancel()
		return nil, context.Canceled
	})
	done := make(chan struct{})
	go func() {
		poller.Run(ctx)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("poller did not stop")
	}
}
