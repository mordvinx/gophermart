package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/mordvinx/gophermart/internal/money"
)

// ErrOrderOwned reports that an order belongs to a different user.
var ErrOrderOwned = errors.New("order belongs to another user")

// Order describes an uploaded order and its loyalty accrual.
type Order struct {
	Number     string       `json:"number"`
	Status     string       `json:"status"`
	Accrual    *json.Number `json:"accrual,omitempty"`
	UploadedAt time.Time    `json:"uploaded_at"`
}

// RegisterOrder saves a new order and returns whether it was newly created.
func (p *Postgres) RegisterOrder(ctx context.Context, userID int64, number string) (bool, error) {
	result, err := p.db.ExecContext(ctx, `
		INSERT INTO orders (number, user_id) VALUES ($1, $2)
		ON CONFLICT (number) DO NOTHING
	`, number, userID)
	if err != nil {
		return false, err
	}
	inserted, err := result.RowsAffected()
	if err != nil || inserted > 0 {
		return inserted > 0, err
	}
	var owner int64
	if err := p.db.QueryRowContext(ctx, "SELECT user_id FROM orders WHERE number = $1", number).Scan(&owner); err != nil {
		return false, err
	}
	if owner != userID {
		return false, ErrOrderOwned
	}
	return false, nil
}

// ListOrders returns the user's orders, newest first.
func (p *Postgres) ListOrders(ctx context.Context, userID int64) ([]Order, error) {
	rows, err := p.db.QueryContext(ctx, `
		SELECT number, status, accrual_cents, uploaded_at FROM orders
		WHERE user_id = $1 ORDER BY uploaded_at DESC, number DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var orders []Order
	for rows.Next() {
		var order Order
		var accrual sql.NullInt64
		if err := rows.Scan(&order.Number, &order.Status, &accrual, &order.UploadedAt); err != nil {
			return nil, err
		}
		if accrual.Valid {
			points := money.Points(accrual.Int64)
			order.Accrual = &points
		}
		orders = append(orders, order)
	}
	return orders, rows.Err()
}

// PendingOrders returns order numbers that have not reached a final status.
func (p *Postgres) PendingOrders(ctx context.Context) ([]string, error) {
	rows, err := p.db.QueryContext(ctx, `
		SELECT number FROM orders WHERE status IN ('NEW', 'PROCESSING')
		ORDER BY uploaded_at
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var numbers []string
	for rows.Next() {
		var number string
		if err := rows.Scan(&number); err != nil {
			return nil, err
		}
		numbers = append(numbers, number)
	}
	return numbers, rows.Err()
}

// UpdateAccrual updates an unfinished order without overwriting a final result.
func (p *Postgres) UpdateAccrual(ctx context.Context, number, status string, cents *int64) error {
	_, err := p.db.ExecContext(ctx, `
		UPDATE orders SET status = $2, accrual_cents = $3
		WHERE number = $1 AND status IN ('NEW', 'PROCESSING')
	`, number, status, cents)
	return err
}
