package handler

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mordvinx/gophermart/internal/repository"
)

type fakeAuthStore struct {
	login        string
	passwordHash []byte
	tokenHash    []byte
}

func (s *fakeAuthStore) Register(_ context.Context, login string, passwordHash, tokenHash []byte, _ time.Time) error {
	if s.login == login {
		return repository.ErrLoginTaken
	}
	s.login, s.passwordHash, s.tokenHash = login, passwordHash, tokenHash
	return nil
}

func (s *fakeAuthStore) Credentials(_ context.Context, login string) (int64, []byte, error) {
	if login != s.login {
		return 0, nil, sql.ErrNoRows
	}
	return 1, s.passwordHash, nil
}

func (s *fakeAuthStore) CreateSession(_ context.Context, _ int64, tokenHash []byte, _ time.Time) error {
	s.tokenHash = tokenHash
	return nil
}

func TestRegistrationAndLogin(t *testing.T) {
	store := &fakeAuthStore{}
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
}
