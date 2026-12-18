package handler

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/mordvinx/gophermart/internal/repository"
)

func TestPostgresAuth(t *testing.T) {
	dsn := os.Getenv("GOPHERMART_TEST_DATABASE_URI")
	if dsn == "" {
		t.Skip("set GOPHERMART_TEST_DATABASE_URI to an empty test database")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store, err := repository.NewPostgres(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	router := New(store).Router()
	const input = `{"login":"integration-user","password":"password"}`
	request := func(path string, status int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(input)))
		if w.Code != status {
			t.Fatalf("%s returned %d, want %d", path, w.Code, status)
		}
		return w
	}
	sessionUser := func(w *httptest.ResponseRecorder) int64 {
		t.Helper()
		cookies := w.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatal("expected session cookie")
		}
		hash := sha256.Sum256([]byte(cookies[0].Value))
		id, err := store.SessionUser(context.Background(), hash[:])
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	id := sessionUser(request("/api/user/register", http.StatusOK))
	request("/api/user/register", http.StatusConflict)
	router = New(store).Router()
	if loginID := sessionUser(request("/api/user/login", http.StatusOK)); loginID != id {
		t.Fatalf("login returned user %d, want %d", loginID, id)
	}
}
