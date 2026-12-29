package handler

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mordvinx/gophermart/internal/repository"
)

func TestValidOrderNumber(t *testing.T) {
	for _, tc := range []struct {
		number string
		valid  bool
	}{
		{"79927398713", true},
		{"12345678903", true},
		{"079927398713", true},
		{"79927398714", false},
		{"abc", false},
		{"", false},
		{strings.Repeat("0", 1024), true},
		{strings.Repeat("0", 1025), false},
	} {
		if validOrderNumber(tc.number) != tc.valid {
			t.Errorf("validOrderNumber(%q) = %t, want %t", tc.number, !tc.valid, tc.valid)
		}
	}
}

func TestOrders(t *testing.T) {
	hash := sha256.Sum256([]byte("session-token"))
	store := &fakeHandlerStore{tokenHash: hash[:]}
	router := New(store).Router()
	request := func(method, body, token string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/user/orders", strings.NewReader(body))
		if token != "" {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s returned %d, want %d", method, w.Code, status)
		}
		return w
	}
	request(http.MethodPost, "79927398713", "", http.StatusUnauthorized)
	request(http.MethodGet, "", "wrong", http.StatusUnauthorized)
	request(http.MethodGet, "", "session-token", http.StatusNoContent)
	request(http.MethodPost, "", "session-token", http.StatusBadRequest)
	request(http.MethodPost, "79927398714", "session-token", http.StatusUnprocessableEntity)
	request(http.MethodPost, "79927398713", "session-token", http.StatusAccepted)
	request(http.MethodPost, "79927398713", "session-token", http.StatusOK)
	w := request(http.MethodGet, "", "session-token", http.StatusOK)
	var orders []repository.Order
	if err := json.Unmarshal(w.Body.Bytes(), &orders); err != nil {
		t.Fatal(err)
	}
	if len(orders) != 1 || orders[0].Number != "79927398713" || orders[0].Status != "NEW" {
		t.Fatalf("unexpected orders: %+v", orders)
	}
	store.orderErr = repository.ErrOrderOwned
	request(http.MethodPost, "79927398713", "session-token", http.StatusConflict)
	store.orderErr = errors.New("database unavailable")
	request(http.MethodPost, "79927398713", "session-token", http.StatusInternalServerError)
	request(http.MethodGet, "", "session-token", http.StatusInternalServerError)
	store.sessionErr = store.orderErr
	request(http.MethodGet, "", "session-token", http.StatusInternalServerError)
}
