// Package accrual polls the external loyalty point calculation service.
package accrual

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mordvinx/gophermart/internal/money"
)

const pollInterval = time.Second

// Store provides access to unfinished orders and their calculation results.
type Store interface {
	PendingOrders(context.Context) ([]string, error)
	UpdateAccrual(context.Context, string, string, *int64) error
}

// Poller reads outstanding orders and queries the accrual service.
type Poller struct {
	store    Store
	address  string
	client   *http.Client
	resumeAt string
}

// New constructs a poller for the given accrual service.
func New(store Store, address string) *Poller {
	return &Poller{
		store:   store,
		address: strings.TrimRight(address, "/"),
		client:  &http.Client{Timeout: 3 * time.Second},
	}
}

// Run polls until the context is cancelled.
func (p *Poller) Run(ctx context.Context) {
	for ctx.Err() == nil {
		delay := p.poll(ctx)
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (p *Poller) poll(ctx context.Context) time.Duration {
	numbers, err := p.store.PendingOrders(ctx)
	if err != nil {
		log.Printf("load pending orders: %v", err)
		return pollInterval
	}
	if index := slices.Index(numbers, p.resumeAt); index > 0 {
		numbers = slices.Concat(numbers[index:], numbers[:index])
	}
	p.resumeAt = ""
	for _, number := range numbers {
		if ctx.Err() != nil {
			break
		}
		delay, err := p.check(ctx, number)
		if err != nil {
			log.Printf("check accrual for order %s: %v", number, err)
		}
		if delay > 0 {
			p.resumeAt = number
			return delay
		}
	}
	return pollInterval
}

type result struct {
	Order   string       `json:"order"`
	Status  string       `json:"status"`
	Accrual *json.Number `json:"accrual"`
}

func (p *Poller) check(ctx context.Context, number string) (time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.address+"/api/orders/"+number, nil)
	if err != nil {
		return 0, err
	}
	response, err := p.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusNoContent:
		return 0, nil
	case http.StatusTooManyRequests:
		return retryDelay(response.Header.Get("Retry-After")), nil
	case http.StatusOK:
	default:
		return 0, fmt.Errorf("accrual returned HTTP %d", response.StatusCode)
	}

	var data result
	if err := json.NewDecoder(response.Body).Decode(&data); err != nil {
		return 0, err
	}
	if data.Order != number {
		return 0, fmt.Errorf("unexpected order number %q", data.Order)
	}
	var cents *int64
	switch data.Status {
	case "REGISTERED":
		data.Status = "PROCESSING"
	case "PROCESSING", "INVALID":
	case "PROCESSED":
		if data.Accrual != nil {
			value, err := money.Cents(*data.Accrual)
			if err != nil {
				return 0, err
			}
			cents = &value
		}
	default:
		return 0, fmt.Errorf("unexpected accrual status %q", data.Status)
	}
	return 0, p.store.UpdateAccrual(ctx, number, data.Status, cents)
}

func retryDelay(value string) time.Duration {
	if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
		return max(pollInterval, time.Duration(seconds)*time.Second)
	}
	if deadline, err := http.ParseTime(value); err == nil {
		return max(pollInterval, time.Until(deadline))
	}
	return pollInterval
}
