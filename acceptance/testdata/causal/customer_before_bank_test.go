// The payment runner overlays this file into the pinned Playground module.
package payments_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stepport/stepport-playground/internal/payments"
)

func TestCustomerBeforeBank(t *testing.T) {
	t.Run("payment", func(t *testing.T) { checkCustomerBeforeBank(t, false) })
	t.Run("detectEarlyCall", func(t *testing.T) { checkCustomerBeforeBank(t, true) })
}

func checkCustomerBeforeBank(t *testing.T, injectEarly bool) {
	const id = "8202d6c3-c5c0-4c35-9b88-56d6e214140c"
	const input = `{"customerId":"` + id + `","amount":1250,"currency":"BRL"}`
	waiting, release, approved := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var lookups, early, charges atomic.Int32
	customer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if lookups.Add(1) != 1 || r.Method != "GET" || r.URL.Path != "/customers/"+id {
			t.Error("unexpected customer lookup")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		close(waiting)
		select {
		case <-release:
			close(approved)
			fmt.Fprintf(w, `{"id":%q}`, id)
		case <-r.Context().Done():
			t.Error("lookup cancelled before release")
		}
	}))
	defer customer.Close()

	observeBank := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Classify at entry, including calls between the check and release.
		select {
		case <-approved:
			charges.Add(1)
		default:
			early.Add(1)
		}
		if r.Method != "POST" || r.URL.Path != "/authorizations" || r.Header.Get("X-Correlation-ID") != "trace" {
			t.Error("unexpected bank request")
		}
		fmt.Fprint(w, `{"decision":"AUTHORIZED"}`)
	})
	bank := httptest.NewServer(observeBank)
	defer bank.Close()
	api, err := payments.New(payments.Config{CustomerURL: customer.URL, BankURL: bank.URL, Token: "synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	defer api.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	req := httptest.NewRequestWithContext(ctx, "POST", "/payments", strings.NewReader(input))
	req.Header.Set("Authorization", "Bearer synthetic")
	req.Header.Set("X-Correlation-ID", "trace")
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		api.ServeHTTP(resp, req)
	}()
	select {
	case <-waiting:
	case <-done:
		t.Fatal("payment completed without waiting for the customer")
	case <-ctx.Done():
		t.Fatal("customer lookup did not start")
	}
	var wantEarly int32
	if injectEarly {
		// Negative control. Inject a request directly into the bank observer
		// while the customer is blocked, without changing the Playground.
		probe := httptest.NewRequest("POST", "/authorizations", strings.NewReader(input))
		probe.Header.Set("X-Correlation-ID", "trace")
		observeBank.ServeHTTP(httptest.NewRecorder(), probe)
		wantEarly = 1
	}
	if early.Load() != wantEarly || charges.Load() != 0 {
		t.Error("unexpected bank traffic while the customer was blocked")
	}
	close(release)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("payment did not complete after release")
	}
	var result struct{ Status, CustomerID string }
	if resp.Code != http.StatusCreated || json.NewDecoder(resp.Body).Decode(&result) != nil ||
		result.Status != "AUTHORIZED" || result.CustomerID != id {
		t.Error("expected an authorized payment for the approved customer")
	}
	if early.Load() != wantEarly || charges.Load() != 1 || lookups.Load() != 1 {
		t.Error("expected one lookup followed by one bank authorization")
	}
}
