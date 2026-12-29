// Package handler implements the HTTP API of the loyalty service.
package handler

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/mordvinx/gophermart/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

const sessionCookie = "session"
const sessionLifetime = 30 * 24 * time.Hour

// Store is the storage contract for the loyalty service HTTP API.
type Store interface {
	Register(context.Context, string, []byte, []byte, time.Time) error
	Credentials(context.Context, string) (int64, []byte, error)
	CreateSession(context.Context, int64, []byte, time.Time) error
	SessionUser(context.Context, []byte) (int64, error)
	RegisterOrder(context.Context, int64, string) (bool, error)
	ListOrders(context.Context, int64) ([]repository.Order, error)
	Balance(context.Context, int64) (repository.Balance, error)
	Withdraw(context.Context, int64, string, int64, string) error
	ListWithdrawals(context.Context, int64) ([]repository.Withdrawal, error)
}

// Handler serves requests using the supplied persistent storage.
type Handler struct {
	store Store
}

// New creates a handler with the given storage.
func New(store Store) *Handler {
	return &Handler{store: store}
}

// Router builds the loyalty service HTTP routes.
func (h *Handler) Router() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/user/register", h.register)
	mux.HandleFunc("POST /api/user/login", h.login)
	mux.HandleFunc("POST /api/user/orders", h.requireUser(h.registerOrder))
	mux.HandleFunc("GET /api/user/orders", h.requireUser(h.listOrders))
	mux.HandleFunc("GET /api/user/balance", h.requireUser(h.balance))
	mux.HandleFunc("POST /api/user/balance/withdraw", h.requireUser(h.withdraw))
	mux.HandleFunc("GET /api/user/withdrawals", h.requireUser(h.withdrawals))
	return mux
}

type credentials struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

func readCredentials(w http.ResponseWriter, r *http.Request) (credentials, bool) {
	var input credentials
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
	if err := decoder.Decode(&input); err != nil ||
		strings.TrimSpace(input.Login) == "" || input.Password == "" || len(input.Password) > 72 ||
		decoder.Decode(new(any)) != io.EOF {
		http.Error(w, "Invalid credentials format", http.StatusBadRequest)
		return credentials{}, false
	}
	return input, true
}

func newSession() (string, []byte, time.Time) {
	token := rand.Text()
	hash := sha256.Sum256([]byte(token))
	return token, hash[:], time.Now().Add(sessionLifetime)
}

func setSession(w http.ResponseWriter, r *http.Request, token string, expiresAt time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", HttpOnly: true,
		Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode, Expires: expiresAt,
	})
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) requireUser(next func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || cookie.Value == "" {
			http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
			return
		}
		hash := sha256.Sum256([]byte(cookie.Value))
		id, err := h.store.SessionUser(r.Context(), hash[:])
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
			return
		}
		if err != nil {
			http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			return
		}
		next(w, r, id)
	}
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	input, ok := readCredentials(w, r)
	if !ok {
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), bcrypt.DefaultCost)
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	token, tokenHash, expiresAt := newSession()
	err = h.store.Register(r.Context(), input.Login, hash, tokenHash, expiresAt)
	if errors.Is(err, repository.ErrLoginTaken) {
		http.Error(w, http.StatusText(http.StatusConflict), http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	setSession(w, r, token, expiresAt)
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	input, ok := readCredentials(w, r)
	if !ok {
		return
	}
	id, hash, err := h.store.Credentials(r.Context(), input.Login)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(input.Password)) != nil {
		http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
		return
	}
	token, tokenHash, expiresAt := newSession()
	if err := h.store.CreateSession(r.Context(), id, tokenHash, expiresAt); err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	setSession(w, r, token, expiresAt)
}
