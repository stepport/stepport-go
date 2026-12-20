package httpclient

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
)

// Exchange describes a completed HTTP request, including error responses.
// Name is empty for unnamed requests. Endpoint is empty for direct targets.
type Exchange struct {
	Name, Method, Endpoint string
	Status                 int
	Elapsed                time.Duration
}

type history struct {
	requestName string
	exchanges   []Exchange
	named       map[string]response
}

// History returns a snapshot of this scenario's exchanges in send order.
// It omits URLs, headers and bodies. Outside a client scenario it returns nil.
func History(ctx context.Context) []Exchange {
	s, _ := ctx.Value(stateKey{}).(*state)
	if s == nil {
		return nil
	}
	return slices.Clone(s.exchanges)
}

func (s *state) record(name, method, endpoint string, result response) {
	s.last = result
	s.exchanges = append(s.exchanges, Exchange{
		Name: name, Method: method, Endpoint: endpoint,
		Status: result.status, Elapsed: result.elapsed,
	})
	// Only explicitly named responses need to survive another send.
	if name != "" {
		if s.named == nil {
			s.named = make(map[string]response)
		}
		s.named[name] = result
	}
}

func nameRequest(ctx context.Context, args stepport.Arguments) error {
	s := ctx.Value(stateKey{}).(*state)
	name := args.Values[0]
	if name == "" || strings.TrimSpace(name) != name {
		return errors.New("expected a nonempty HTTP request name without outer whitespace")
	}
	if s.requestName != "" {
		return errors.New("the next HTTP request already has a name")
	}
	if _, exists := s.named[name]; exists {
		return fmt.Errorf("duplicate HTTP request name %q", name)
	}
	s.requestName = name
	return nil
}

func selectResponse(ctx context.Context, args stepport.Arguments) error {
	s := ctx.Value(stateKey{}).(*state)
	result, ok := s.named[args.Values[0]]
	if !ok {
		return diagnostic.Mark(diagnostic.Selection, fmt.Errorf("unknown HTTP request name %q", args.Values[0]))
	}
	s.last = result
	s.attempt = nil
	return nil
}

func checkElapsed(ctx context.Context, args stepport.Arguments) error {
	limit, err := time.ParseDuration(args.Values[0])
	if err != nil || limit <= 0 {
		return errors.New("expected a positive duration for the HTTP response time")
	}
	result := ctx.Value(stateKey{}).(*state).last
	if result.status == 0 {
		return diagnostic.Mark(diagnostic.Selection, errors.New("no HTTP response in this scenario"))
	}
	if result.elapsed > limit {
		return diagnostic.Compare(fmt.Errorf("expected HTTP response within %s, took %s", limit, result.elapsed), "ns", "at most", int64(limit), int64(result.elapsed))
	}
	return nil
}
