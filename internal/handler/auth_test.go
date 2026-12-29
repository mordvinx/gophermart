package handler

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mordvinx/gophermart/internal/repository"
)

type fakeHandlerStore struct {
	login        string
	passwordHash []byte
	tokenHash    []byte
	orders       []repository.Order
	balance      repository.Balance
	withdrawals  []repository.Withdrawal
	balanceErr   error
	withdrawErr  error
	withdrawKey  string
	authErr      error
	sessionErr   error
	orderErr     error
}

func (s *fakeHandlerStore) Register(_ context.Context, login string, passwordHash, tokenHash []byte, _ time.Time) error {
	if s.authErr != nil {
		return s.authErr
	}
	if s.login == login {
		return repository.ErrLoginTaken
	}
	s.login, s.passwordHash, s.tokenHash = login, passwordHash, tokenHash
	return nil
}

func (s *fakeHandlerStore) Credentials(_ context.Context, login string) (int64, []byte, error) {
	if s.authErr != nil {
		return 0, nil, s.authErr
	}
	if login != s.login {
		return 0, nil, sql.ErrNoRows
	}
	return 1, s.passwordHash, nil
}

func (s *fakeHandlerStore) CreateSession(_ context.Context, _ int64, tokenHash []byte, _ time.Time) error {
	if s.sessionErr != nil {
		return s.sessionErr
	}
	s.tokenHash = tokenHash
	return nil
}

func (s *fakeHandlerStore) SessionUser(_ context.Context, hash []byte) (int64, error) {
	if s.sessionErr != nil {
		return 0, s.sessionErr
	}
	if string(hash) != string(s.tokenHash) {
		return 0, sql.ErrNoRows
	}
	return 1, nil
}

func (s *fakeHandlerStore) RegisterOrder(_ context.Context, _ int64, number string) (bool, error) {
	if s.orderErr != nil {
		return false, s.orderErr
	}
	for _, order := range s.orders {
		if order.Number == number {
			return false, nil
		}
	}
	s.orders = append(s.orders, repository.Order{Number: number, Status: "NEW", UploadedAt: time.Now()})
	return true, nil
}

func (s *fakeHandlerStore) ListOrders(_ context.Context, _ int64) ([]repository.Order, error) {
	return s.orders, s.orderErr
}

func (s *fakeHandlerStore) Balance(_ context.Context, _ int64) (repository.Balance, error) {
	return s.balance, s.balanceErr
}

func (s *fakeHandlerStore) Withdraw(_ context.Context, _ int64, order string, cents int64, key string) error {
	s.withdrawKey = key
	if s.withdrawErr != nil {
		return s.withdrawErr
	}
	if s.balance.CurrentCents.Cmp(big.NewInt(cents)) < 0 {
		return repository.ErrInsufficientFunds
	}
	s.balance.CurrentCents.Sub(s.balance.CurrentCents, big.NewInt(cents))
	s.balance.WithdrawnCents.Add(s.balance.WithdrawnCents, big.NewInt(cents))
	s.withdrawals = append(s.withdrawals, repository.Withdrawal{Order: order, SumCents: cents, ProcessedAt: time.Now()})
	return nil
}

func (s *fakeHandlerStore) ListWithdrawals(_ context.Context, _ int64) ([]repository.Withdrawal, error) {
	return s.withdrawals, s.balanceErr
}

func TestRegistrationAndLogin(t *testing.T) {
	store := &fakeHandlerStore{}
	router := New(store).Router()
	request := func(path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s returned %d, want %d", path, w.Code, status)
		}
		return w
	}
	assertSession := func(w *httptest.ResponseRecorder) string {
		t.Helper()
		cookies := w.Result().Cookies()
		if len(cookies) != 1 || cookies[0].Name != sessionCookie || !cookies[0].HttpOnly {
			t.Fatalf("unexpected cookies: %v", cookies)
		}
		hash := sha256.Sum256([]byte(cookies[0].Value))
		if string(hash[:]) != string(store.tokenHash) {
			t.Fatal("cookie does not identify the stored session")
		}
		return cookies[0].Value
	}
	const input = `{"login":"sasha","password":"password"}`
	request("/api/user/register", `{"login":""}`, http.StatusBadRequest)
	first := assertSession(request("/api/user/register", input, http.StatusOK))
	if string(store.passwordHash) == "password" {
		t.Fatal("password was stored as plaintext")
	}
	request("/api/user/register", input, http.StatusConflict)
	request("/api/user/login", `{"login":"other","password":"password"}`, http.StatusUnauthorized)
	request("/api/user/login", `{"login":"sasha","password":"wrong"}`, http.StatusUnauthorized)
	second := assertSession(request("/api/user/login", input, http.StatusOK))
	if first == second {
		t.Fatal("login should create a new session")
	}
	store.sessionErr = errors.New("database unavailable")
	request("/api/user/login", input, http.StatusInternalServerError)
	store.authErr = store.sessionErr
	request("/api/user/login", input, http.StatusInternalServerError)
	request("/api/user/register", input, http.StatusInternalServerError)
	request("/api/user/login", "{", http.StatusBadRequest)
}
