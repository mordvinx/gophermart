package repository

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"time"
)

// ErrInsufficientFunds reports that a withdrawal exceeds the current balance.
var ErrInsufficientFunds = errors.New("insufficient funds")

// Balance contains the available and withdrawn amounts in hundredths.
type Balance struct {
	CurrentCents   *big.Int
	WithdrawnCents *big.Int
}

// Withdrawal describes a completed deduction of loyalty points.
type Withdrawal struct {
	Order       string
	SumCents    int64
	ProcessedAt time.Time
}

const balanceQuery = `
	SELECT
		COALESCE((SELECT SUM(accrual_cents) FROM orders WHERE user_id = $1 AND status = 'PROCESSED'), 0),
		COALESCE((SELECT SUM(sum_cents) FROM withdrawals WHERE user_id = $1), 0)
`

func readBalance(row *sql.Row) (Balance, error) {
	var accrued, withdrawn string
	if err := row.Scan(&accrued, &withdrawn); err != nil {
		return Balance{}, err
	}
	total, ok := new(big.Int).SetString(accrued, 10)
	if !ok {
		return Balance{}, errors.New("invalid accrued amount")
	}
	spent, ok := new(big.Int).SetString(withdrawn, 10)
	if !ok {
		return Balance{}, errors.New("invalid withdrawn amount")
	}
	return Balance{CurrentCents: total.Sub(total, spent), WithdrawnCents: spent}, nil
}

// Balance returns the account balance and total completed withdrawals.
func (p *Postgres) Balance(ctx context.Context, userID int64) (Balance, error) {
	return readBalance(p.db.QueryRowContext(ctx, balanceQuery, userID))
}

// Withdraw deducts points atomically, serializing concurrent withdrawals for an account.
func (p *Postgres) Withdraw(ctx context.Context, userID int64, order string, cents int64) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var lockedID int64
	if err := tx.QueryRowContext(ctx, "SELECT id FROM users WHERE id = $1 FOR UPDATE", userID).Scan(&lockedID); err != nil {
		return err
	}
	balance, err := readBalance(tx.QueryRowContext(ctx, balanceQuery, userID))
	if err != nil {
		return err
	}
	if balance.CurrentCents.Cmp(big.NewInt(cents)) < 0 {
		return ErrInsufficientFunds
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO withdrawals (user_id, order_number, sum_cents) VALUES ($1, $2, $3)
	`, userID, order, cents); err != nil {
		return err
	}
	return tx.Commit()
}

// ListWithdrawals returns the user's withdrawal history, newest first.
func (p *Postgres) ListWithdrawals(ctx context.Context, userID int64) ([]Withdrawal, error) {
	rows, err := p.db.QueryContext(ctx, `
		SELECT order_number, sum_cents, processed_at FROM withdrawals
		WHERE user_id = $1 ORDER BY processed_at DESC, id DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var withdrawals []Withdrawal
	for rows.Next() {
		var withdrawal Withdrawal
		if err := rows.Scan(&withdrawal.Order, &withdrawal.SumCents, &withdrawal.ProcessedAt); err != nil {
			return nil, err
		}
		withdrawals = append(withdrawals, withdrawal)
	}
	return withdrawals, rows.Err()
}
