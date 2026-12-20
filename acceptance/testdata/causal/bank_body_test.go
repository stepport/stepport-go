// The payment runner overlays this file into the pinned Playground module.
package payments_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stepport/stepport-playground/internal/payments"
)

const bankDecisionPrefix = `{"decision":"AUTHORIZED"}`

// The prefix is valid JSON. A decoder that accepts it without reading to
// the end of the HTTP body could accidentally authorise a payment.
func writeIncompleteDecision(t *testing.T, w http.ResponseWriter, r *http.Request, stall bool) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(bankDecisionPrefix)+1))
	if _, err := io.WriteString(w, bankDecisionPrefix); err != nil {
		t.Error("bank failed to write the decision prefix")
		return
	}
	if err := http.NewResponseController(w).Flush(); err != nil {
		t.Error("bank failed to flush the decision prefix")
		return
	}
	if stall {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
			t.Error("bank did not observe cancellation of the pending body read")
		}
	}
}

// Probe an independent copy of the fixture. Only the Playground can call
// the actual bank below, so the control cannot mask an extra authorisation.
func checkDecisionPrefix(t *testing.T, stall bool) {
	t.Helper()
	probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeIncompleteDecision(t, w, r, stall)
	}))
	defer probe.Close()
	client := probe.Client()
	client.Timeout = 3 * time.Second
	resp, err := client.Post(probe.URL, "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	prefix := make([]byte, len(bankDecisionPrefix))
	if _, err := io.ReadFull(resp.Body, prefix); err != nil || string(prefix) != bankDecisionPrefix ||
		resp.StatusCode != http.StatusOK || resp.ContentLength != int64(len(prefix)+1) {
		t.Fatal("expected successful headers and a complete JSON decision before the missing byte")
	}
	if !stall {
		if _, err := io.ReadAll(io.LimitReader(resp.Body, 2)); err != io.ErrUnexpectedEOF {
			t.Fatalf("expected a truncated HTTP body, got %v", err)
		}
	}
	// Closing the stalled response here must interrupt the fixture.
}

func TestBankBodyFailures(t *testing.T) {
	const id = "a085895a-660f-44a7-8655-2a0730a9ac72"
	const input = `{"customerId":"` + id + `","amount":1250,"currency":"BRL"}`
	for _, tc := range []struct {
		name   string
		status int
		code   string
	}{
		{"truncated", http.StatusBadGateway, "INVALID_BANK_RESPONSE"},
		{"stalled", http.StatusGatewayTimeout, "BANK_TIMEOUT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stall := tc.name == "stalled"
			checkDecisionPrefix(t, stall)
			var lookups, charges, notifications atomic.Int32
			// Inspect counts after draining the handler and all three servers.
			defer func() {
				if lookups.Load() != 1 || charges.Load() != 1 || notifications.Load() != 0 {
					t.Errorf("got %d lookups, %d authorisations and %d notifications",
						lookups.Load(), charges.Load(), notifications.Load())
				}
			}()
			customer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				lookups.Add(1)
				if r.Method != "GET" || r.URL.Path != "/customers/"+id || r.Header.Get("X-Correlation-ID") != "first" {
					t.Error("unexpected customer lookup")
				}
				fmt.Fprintf(w, `{"id":%q}`, id)
			}))
			defer customer.Close()
			bank := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				charges.Add(1)
				body, err := io.ReadAll(io.LimitReader(r.Body, int64(len(input)+1)))
				if err != nil || string(body) != input || r.Method != "POST" || r.URL.Path != "/authorizations" ||
					r.Header.Get("X-Correlation-ID") != "first" || r.Header.Get("Idempotency-Key") != "" {
					t.Error("unexpected bank request")
				}
				writeIncompleteDecision(t, w, r, stall)
			}))
			defer bank.Close()
			notification := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
				notifications.Add(1)
			}))
			defer notification.Close()
			api, err := payments.New(payments.Config{
				CustomerURL: customer.URL, BankURL: bank.URL, NotificationURL: notification.URL,
				Token: "synthetic", BankTimeout: 500 * time.Millisecond,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer api.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			for _, trace := range []string{"first", "replay"} {
				req := httptest.NewRequestWithContext(ctx, "POST", "/payments", strings.NewReader(input))
				req.Header.Set("Authorization", "Bearer synthetic")
				req.Header.Set("X-Correlation-ID", trace)
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Idempotency-Key", "same-attempt")
				resp := httptest.NewRecorder()
				api.ServeHTTP(resp, req)
				var failure struct{ Code string }
				if resp.Code != tc.status || resp.Header().Get("X-Correlation-ID") != trace ||
					json.Unmarshal(resp.Body.Bytes(), &failure) != nil || failure.Code != tc.code {
					t.Fatalf("%s: expected %d %s", trace, tc.status, tc.code)
				}
				read := httptest.NewRequestWithContext(ctx, "GET", "/payments", nil)
				read.Header.Set("Authorization", "Bearer synthetic")
				read.Header.Set("X-Correlation-ID", "independent-read")
				list := httptest.NewRecorder()
				api.ServeHTTP(list, read)
				var records []json.RawMessage
				if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &records) != nil || records == nil || len(records) != 0 {
					t.Fatalf("%s: expected an empty payment list", trace)
				}
			}
		})
	}
}
