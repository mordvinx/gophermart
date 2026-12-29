package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mordvinx/gophermart/internal/money"
	"github.com/mordvinx/gophermart/internal/repository"
)

type balanceResponse struct {
	Current   json.Number `json:"current"`
	Withdrawn json.Number `json:"withdrawn"`
}

func (h *Handler) balance(w http.ResponseWriter, r *http.Request, userID int64) {
	balance, err := h.store.Balance(r.Context(), userID)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(balanceResponse{
		Current:   money.TotalPoints(balance.CurrentCents),
		Withdrawn: money.TotalPoints(balance.WithdrawnCents),
	})
}

type withdrawRequest struct {
	Order string      `json:"order"`
	Sum   json.Number `json:"sum"`
}

func (h *Handler) withdraw(w http.ResponseWriter, r *http.Request, userID int64) {
	var input withdrawRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024))
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		http.Error(w, http.StatusText(http.StatusBadRequest), http.StatusBadRequest)
		return
	}
	if !validOrderNumber(input.Order) {
		http.Error(w, http.StatusText(http.StatusUnprocessableEntity), http.StatusUnprocessableEntity)
		return
	}
	cents, err := money.Cents(input.Sum)
	if err != nil || cents <= 0 {
		http.Error(w, "Invalid withdrawal amount", http.StatusBadRequest)
		return
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) > 1 || (len(keys) == 1 && (strings.TrimSpace(keys[0]) == "" || len(keys[0]) > 255)) {
		http.Error(w, "Invalid idempotency key", http.StatusBadRequest)
		return
	}
	err = h.store.Withdraw(r.Context(), userID, input.Order, cents, r.Header.Get("Idempotency-Key"))
	if errors.Is(err, repository.ErrIdempotencyConflict) {
		http.Error(w, http.StatusText(http.StatusConflict), http.StatusConflict)
		return
	}
	if errors.Is(err, repository.ErrInsufficientFunds) {
		http.Error(w, http.StatusText(http.StatusPaymentRequired), http.StatusPaymentRequired)
		return
	}
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusOK)
}

type withdrawalResponse struct {
	Order       string      `json:"order"`
	Sum         json.Number `json:"sum"`
	ProcessedAt time.Time   `json:"processed_at"`
}

func (h *Handler) withdrawals(w http.ResponseWriter, r *http.Request, userID int64) {
	withdrawals, err := h.store.ListWithdrawals(r.Context(), userID)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	if len(withdrawals) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	result := make([]withdrawalResponse, 0, len(withdrawals))
	for _, withdrawal := range withdrawals {
		result = append(result, withdrawalResponse{
			Order:       withdrawal.Order,
			Sum:         money.Points(withdrawal.SumCents),
			ProcessedAt: withdrawal.ProcessedAt,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}
