package handler

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/mordvinx/gophermart/internal/repository"
)

func TestPostgresAuth(t *testing.T) {
	dsn := os.Getenv("GOPHERMART_TEST_DATABASE_URI")
	if dsn == "" {
		t.Skip("set GOPHERMART_TEST_DATABASE_URI to an empty test database")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}
	schema := "gophermart_test_" + hex.EncodeToString(suffix[:])
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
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

	owner := request("/api/user/login", http.StatusOK).Result().Cookies()[0]
	otherRegistration := httptest.NewRecorder()
	router.ServeHTTP(otherRegistration, httptest.NewRequest(http.MethodPost, "/api/user/register", strings.NewReader(`{"login":"other-user","password":"password"}`)))
	if otherRegistration.Code != http.StatusOK {
		t.Fatalf("register other user: %d", otherRegistration.Code)
	}
	other := otherRegistration.Result().Cookies()[0]
	orderRequest := func(method, body string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/user/orders", strings.NewReader(body))
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s orders: got %d, want %d", method, w.Code, status)
		}
		return w
	}
	orderRequest(http.MethodPost, "79927398713", owner, http.StatusAccepted)
	orderRequest(http.MethodPost, "79927398713", other, http.StatusConflict)
	orderRequest(http.MethodPost, "79927398713", owner, http.StatusOK)
	orderRequest(http.MethodPost, "12345678903", owner, http.StatusAccepted)
	w := orderRequest(http.MethodGet, "", owner, http.StatusOK)
	var orders []repository.Order
	if err := json.Unmarshal(w.Body.Bytes(), &orders); err != nil {
		t.Fatal(err)
	}
	if len(orders) != 2 || orders[0].Number != "12345678903" || orders[1].Number != "79927398713" {
		t.Fatalf("unexpected order history: %+v", orders)
	}
	orderRequest(http.MethodGet, "", other, http.StatusNoContent)

	pending, err := store.PendingOrders(context.Background())
	if err != nil || len(pending) != 2 {
		t.Fatalf("pending orders: %v, error: %v", pending, err)
	}
	cents := int64(72998)
	if err := store.UpdateAccrual(context.Background(), "12345678903", "PROCESSED", &cents); err != nil {
		t.Fatal(err)
	}
	// A repeated calculation result must not alter an already processed order.
	cents = 1
	if err := store.UpdateAccrual(context.Background(), "12345678903", "PROCESSED", &cents); err != nil {
		t.Fatal(err)
	}
	orders, err = store.ListOrders(context.Background(), id)
	if err != nil || len(orders) != 2 || orders[0].Status != "PROCESSED" || orders[0].Accrual == nil || *orders[0].Accrual != "729.98" {
		t.Fatalf("unexpected accrual after repeated update: %+v, error: %v", orders, err)
	}
	pending, err = store.PendingOrders(context.Background())
	if err != nil || len(pending) != 1 || pending[0] != "79927398713" {
		t.Fatalf("pending orders after processing: %v, error: %v", pending, err)
	}

	balance, err := store.Balance(context.Background(), id)
	if err != nil || balance.CurrentCents.Cmp(big.NewInt(72998)) != 0 || balance.WithdrawnCents.Sign() != 0 {
		t.Fatalf("balance after accrual: %+v, error: %v", balance, err)
	}
	// Each request can afford 400 points on its own, but both cannot succeed together.
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, number := range []string{"79927398713", "12345678903"} {
		go func(number string) {
			<-start
			results <- store.Withdraw(context.Background(), id, number, 40000, "")
		}(number)
	}
	close(start)
	succeeded, rejected := 0, 0
	for range 2 {
		switch err := <-results; {
		case err == nil:
			succeeded++
		case errors.Is(err, repository.ErrInsufficientFunds):
			rejected++
		default:
			t.Fatal(err)
		}
	}
	if succeeded != 1 || rejected != 1 {
		t.Fatalf("concurrent withdrawals: succeeded=%d rejected=%d", succeeded, rejected)
	}
	if err := store.Withdraw(context.Background(), id, "79927398713", 2998, ""); err != nil {
		t.Fatal(err)
	}
	balance, err = store.Balance(context.Background(), id)
	if err != nil || balance.CurrentCents.Cmp(big.NewInt(30000)) != 0 || balance.WithdrawnCents.Cmp(big.NewInt(42998)) != 0 {
		t.Fatalf("balance after withdrawals: %+v, error: %v", balance, err)
	}
	withdrawals, err := store.ListWithdrawals(context.Background(), id)
	if err != nil || len(withdrawals) != 2 || withdrawals[0].SumCents != 2998 || withdrawals[1].SumCents != 40000 {
		t.Fatalf("withdrawal history: %+v, error: %v", withdrawals, err)
	}
	otherHash := sha256.Sum256([]byte(other.Value))
	otherID, err := store.SessionUser(context.Background(), otherHash[:])
	if err != nil {
		t.Fatal(err)
	}
	otherBalance, err := store.Balance(context.Background(), otherID)
	if err != nil || otherBalance.CurrentCents.Sign() != 0 || otherBalance.WithdrawnCents.Sign() != 0 {
		t.Fatalf("other balance: %+v, error: %v", otherBalance, err)
	}
	otherWithdrawals, err := store.ListWithdrawals(context.Background(), otherID)
	if err != nil || len(otherWithdrawals) != 0 {
		t.Fatalf("other withdrawals: %+v, error: %v", otherWithdrawals, err)
	}
	// Multiple individually valid accruals can exceed the range of int64.
	for _, number := range []string{"1", "2"} {
		if _, err := store.RegisterOrder(context.Background(), id, number); err != nil {
			t.Fatal(err)
		}
		amount := int64(math.MaxInt64)
		if err := store.UpdateAccrual(context.Background(), number, "PROCESSED", &amount); err != nil {
			t.Fatal(err)
		}
	}
	largeOrders, err := store.ListOrders(context.Background(), id)
	if err != nil || len(largeOrders) != 4 || largeOrders[0].Accrual == nil || *largeOrders[0].Accrual != "92233720368547758.07" {
		t.Fatalf("large orders: %+v, error: %v", largeOrders, err)
	}
	if err := store.Withdraw(context.Background(), id, "12345678903", math.MaxInt64, ""); err != nil {
		t.Fatal(err)
	}
	largeBalance, err := store.Balance(context.Background(), id)
	if err != nil || largeBalance.CurrentCents.String() != "9223372036854805807" || largeBalance.WithdrawnCents.String() != "9223372036854818805" {
		t.Fatalf("large balance: %+v, error: %v", largeBalance, err)
	}

	// Concurrent retries with the same key must deduct points exactly once.
	withdrawRequest := func(cookie *http.Cookie, order, amount, key string) int {
		r := httptest.NewRequest(http.MethodPost, "/api/user/balance/withdraw", strings.NewReader(`{"order":"`+order+`","sum":`+amount+`}`))
		r.AddCookie(cookie)
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w.Code
	}
	statuses := make(chan int, 2)
	start = make(chan struct{})
	for range 2 {
		go func() {
			<-start
			statuses <- withdrawRequest(owner, "79927398713", "1.25", "payment-1")
		}()
	}
	close(start)
	for range 2 {
		if status := <-statuses; status != http.StatusOK {
			t.Fatalf("concurrent retry returned %d", status)
		}
	}
	if status := withdrawRequest(owner, "79927398713", "1.250", "payment-1"); status != http.StatusOK {
		t.Fatalf("repeat withdrawal returned %d", status)
	}
	if status := withdrawRequest(owner, "79927398713", "2.25", "payment-1"); status != http.StatusConflict {
		t.Fatalf("conflicting amount returned %d", status)
	}
	if status := withdrawRequest(owner, "12345678903", "1.25", "payment-1"); status != http.StatusConflict {
		t.Fatalf("conflicting order returned %d", status)
	}
	if status := withdrawRequest(owner, "79927398713", "1.25", "payment-2"); status != http.StatusOK {
		t.Fatalf("new key returned %d", status)
	}
	finalBalance, err := store.Balance(context.Background(), id)
	if err != nil || finalBalance.CurrentCents.Cmp(new(big.Int).Sub(largeBalance.CurrentCents, big.NewInt(250))) != 0 {
		t.Fatalf("balance after retried withdrawals: %+v, error: %v", finalBalance, err)
	}
	withdrawals, err = store.ListWithdrawals(context.Background(), id)
	if err != nil || len(withdrawals) != 5 {
		t.Fatalf("withdrawals after retry: %+v, error: %v", withdrawals, err)
	}

	// A key is scoped to the authenticated user and only successful operations consume it.
	if status := withdrawRequest(other, "79927398713", "1.25", "payment-1"); status != http.StatusPaymentRequired {
		t.Fatalf("insufficient funds returned %d", status)
	}
	if _, err := store.RegisterOrder(context.Background(), otherID, "3"); err != nil {
		t.Fatal(err)
	}
	otherAccrual := int64(125)
	if err := store.UpdateAccrual(context.Background(), "3", "PROCESSED", &otherAccrual); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if status := withdrawRequest(other, "79927398713", "1.25", "payment-1"); status != http.StatusOK {
			t.Fatalf("other user's withdrawal returned %d", status)
		}
	}
	otherWithdrawals, err = store.ListWithdrawals(context.Background(), otherID)
	if err != nil || len(otherWithdrawals) != 1 {
		t.Fatalf("other user's withdrawals: %+v, error: %v", otherWithdrawals, err)
	}

}
