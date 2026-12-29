package handler

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mordvinx/gophermart/internal/repository"
)

func TestBalanceAndWithdrawals(t *testing.T) {
	hash := sha256.Sum256([]byte("session-token"))
	store := &fakeHandlerStore{tokenHash: hash[:], balance: repository.Balance{CurrentCents: big.NewInt(72998), WithdrawnCents: big.NewInt(0)}}
	router := New(store).Router()
	request := func(method, path, body string, authenticated bool, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if authenticated {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "session-token"})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got status %d, want %d", method, path, w.Code, status)
		}
		return w
	}
	balancePath := "/api/user/balance"
	withdrawPath := "/api/user/balance/withdraw"
	historyPath := "/api/user/withdrawals"
	request(http.MethodGet, balancePath, "", false, http.StatusUnauthorized)
	request(http.MethodPost, withdrawPath, "{}", false, http.StatusUnauthorized)
	request(http.MethodGet, historyPath, "", false, http.StatusUnauthorized)
	request(http.MethodGet, historyPath, "", true, http.StatusNoContent)
	w := request(http.MethodGet, balancePath, "", true, http.StatusOK)
	var balance balanceResponse
	if err := json.Unmarshal(w.Body.Bytes(), &balance); err != nil || balance.Current != "729.98" || balance.Withdrawn != "0.00" {
		t.Fatalf("initial balance %s: %v", w.Body, err)
	}
	request(http.MethodPost, withdrawPath, "{", true, http.StatusBadRequest)
	request(http.MethodPost, withdrawPath, `{"order":"bad","sum":1}`, true, http.StatusUnprocessableEntity)
	request(http.MethodPost, withdrawPath, `{"order":"79927398713","sum":0}`, true, http.StatusBadRequest)
	request(http.MethodPost, withdrawPath, `{"order":"79927398713","sum":-1}`, true, http.StatusBadRequest)
	request(http.MethodPost, withdrawPath, `{"order":"79927398713","sum":730}`, true, http.StatusPaymentRequired)
	request(http.MethodPost, withdrawPath, `{"order":"79927398713","sum":200.25}`, true, http.StatusOK)
	w = request(http.MethodGet, balancePath, "", true, http.StatusOK)
	if err := json.Unmarshal(w.Body.Bytes(), &balance); err != nil || balance.Current != "529.73" || balance.Withdrawn != "200.25" {
		t.Fatalf("remaining balance %s: %v", w.Body, err)
	}
	w = request(http.MethodGet, historyPath, "", true, http.StatusOK)
	var withdrawals []withdrawalResponse
	if err := json.Unmarshal(w.Body.Bytes(), &withdrawals); err != nil || len(withdrawals) != 1 || withdrawals[0].Order != "79927398713" || withdrawals[0].Sum != "200.25" || withdrawals[0].ProcessedAt.IsZero() {
		t.Fatalf("withdrawal history %s: %v", w.Body, err)
	}
	store.balanceErr = errors.New("database unavailable")
	store.withdrawErr = store.balanceErr
	request(http.MethodGet, balancePath, "", true, http.StatusInternalServerError)
	request(http.MethodGet, historyPath, "", true, http.StatusInternalServerError)
	request(http.MethodPost, withdrawPath, `{"order":"79927398713","sum":1}`, true, http.StatusInternalServerError)
}

func TestWithdrawalIdempotencyHeader(t *testing.T) {
	hash := sha256.Sum256([]byte("session-token"))
	store := &fakeHandlerStore{tokenHash: hash[:], balance: repository.Balance{CurrentCents: big.NewInt(1000), WithdrawnCents: big.NewInt(0)}}
	router := New(store).Router()
	request := func(keys ...string) int {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/user/balance/withdraw", strings.NewReader(`{"order":"79927398713","sum":1}`))
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "session-token"})
		for _, key := range keys {
			r.Header.Add("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w.Code
	}
	for _, keys := range [][]string{{""}, {strings.Repeat("a", 256)}, {"one", "two"}} {
		if status := request(keys...); status != http.StatusBadRequest {
			t.Errorf("invalid key returned %d", status)
		}
	}
	if len(store.withdrawals) != 0 {
		t.Fatal("invalid keys created withdrawals")
	}
	if status := request("payment-1"); status != http.StatusOK || store.withdrawKey != "payment-1" {
		t.Fatalf("valid key returned %d, received key %q", status, store.withdrawKey)
	}
	store.withdrawErr = repository.ErrIdempotencyConflict
	if status := request("payment-1"); status != http.StatusConflict {
		t.Fatalf("conflicting key returned %d", status)
	}
}
