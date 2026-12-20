// The payment runner overlays this file into the pinned Playground module.
package payments_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stepport/stepport-playground/internal/payments"
)

// Signal when the duplicate selects on its cancellation channel. The charge
// stays blocked until both this waiter and an unrelated key have returned.
type waitingContext struct {
	context.Context
	once    sync.Once
	waiting chan struct{}
}

func (ctx *waitingContext) Done() <-chan struct{} {
	ctx.once.Do(func() { close(ctx.waiting) })
	return ctx.Context.Done()
}

func TestPendingReplay(t *testing.T) {
	const id = "ab47f536-2378-49a9-98a8-4d5dc28ff180"
	const body = `{"customerId":"` + id + `","amount":1250,"currency":"BRL"}`
	var lookups, charges atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	customer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lookups.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/customers/"+id {
			t.Error("unexpected customer request")
		}
		fmt.Fprintf(w, `{"id":%q}`, id)
	}))
	defer customer.Close()
	bank := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count := charges.Add(1)
		if count == 1 {
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				t.Error("charge cancelled before release")
				return
			}
		}
		fmt.Fprint(w, `{"decision":"AUTHORIZED"}`)
	}))
	defer bank.Close()
	api, err := payments.New(payments.Config{CustomerURL: customer.URL, BankURL: bank.URL, Token: "synthetic", BankTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer api.Close()
	ctx, stop := context.WithTimeout(t.Context(), 4*time.Second)
	var workers sync.WaitGroup
	defer func() { stop(); workers.Wait() }()

	send := func(ctx context.Context, key string) <-chan *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/payments", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer synthetic")
		r.Header.Set("X-Correlation-ID", "test")
		r.Header.Set("Idempotency-Key", key)
		result := make(chan *httptest.ResponseRecorder, 1)
		workers.Go(func() {
			w := httptest.NewRecorder()
			api.ServeHTTP(w, r)
			result <- w
		})
		return result
	}
	receive := func(result <-chan *httptest.ResponseRecorder) *httptest.ResponseRecorder {
		t.Helper()
		select {
		case w := <-result:
			return w
		case <-ctx.Done():
			t.Fatal("request failed to finish before deadline")
			return nil
		}
	}
	leader := send(ctx, "same-key")
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("expected a pending authorisation")
	}

	child, cancel := context.WithCancel(ctx)
	defer cancel()
	waiter := &waitingContext{Context: child, waiting: make(chan struct{})}
	duplicate := send(waiter, "same-key")
	select {
	case <-waiter.waiting:
	case <-duplicate:
		t.Fatal("duplicate finished before cancellation")
	case <-ctx.Done():
		t.Fatal("duplicate never entered its wait")
	}
	cancel()
	if w := receive(duplicate); w.Body.Len() != 0 || w.Header().Get("Location") != "" {
		t.Fatal("cancelled duplicate received a payment")
	}
	other := receive(send(ctx, "another-key"))
	if other.Code != http.StatusCreated || other.Header().Get("Location") == "" {
		t.Fatal("unrelated key failed")
	}
	select {
	case <-leader:
		t.Fatal("original request completed while the bank was blocked")
	default:
	}
	close(release)
	original := receive(leader)
	replay := receive(send(ctx, "same-key"))
	if original.Code != http.StatusCreated || original.Header().Get("Location") == "" ||
		original.Header().Get("Location") == other.Header().Get("Location") ||
		replay.Code != original.Code || replay.Body.String() != original.Body.String() ||
		replay.Header().Get("Location") != original.Header().Get("Location") ||
		lookups.Load() != 2 || charges.Load() != 2 {
		t.Error("expected two distinct payments and one unchanged replay, with one lookup and charge per key")
	}
}
