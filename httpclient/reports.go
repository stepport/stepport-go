package httpclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/stepport/stepport-go"
)

func (c client) registerReports(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpclient.poll", Pattern: "I poll the HTTP Location until {string} changes from {string} to {string} within {string}",
		Usage:   "Read a same-origin 202 status resource by GET until the selected JSON field reaches its expected terminal value.",
		Example: `I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"`,
	}, c.pollLocation)
}

// Parse an untrusted response header as a URL reference exactly once. Never
// interpolate it as a template or concatenate it with the configured base.
func statusAddress(last response) (string, error) {
	if last.status != http.StatusAccepted || len(last.header.Values("Location")) != 1 {
		return "", errors.New("expected HTTP 202 with one Location")
	}
	base, err := url.Parse(last.address)
	if err != nil || base.Hostname() == "" || base.User != nil || (base.Scheme != "http" && base.Scheme != "https") {
		return "", errors.New("missing HTTP submission origin")
	}
	raw := last.header.Get("Location")
	ref, err := url.Parse(raw)
	if err != nil || raw == "" || len(raw) > 8192 || strings.ContainsAny(raw, " \t\r\n#\\") || strings.HasPrefix(raw, "//") ||
		ref.Opaque != "" || ref.User != nil || ref.IsAbs() && ref.Host == "" {
		return "", errors.New("invalid HTTP status Location")
	}
	next := base.ResolveReference(ref)
	if !sameOrigin(base, next) || next.User != nil || strings.HasPrefix(next.Path, "//") {
		return "", errors.New("expected a same-origin HTTP status Location")
	}
	return next.String(), nil
}

func retryTime(h http.Header, now time.Time) (time.Time, error) {
	values := h.Values("Retry-After")
	if len(values) == 0 {
		return now, nil
	}
	if len(values) == 1 {
		raw := values[0]
		if seconds, err := strconv.ParseUint(raw, 10, 32); err == nil {
			return now.Add(time.Duration(seconds) * time.Second), nil
		}
		if date, err := http.ParseTime(raw); err == nil {
			return date, nil
		}
	}
	return time.Time{}, errors.New("expected one Retry-After in seconds or HTTP date format")
}

func waitForStatusRead(ctx context.Context, next time.Time) error {
	if delay := time.Until(next); delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	return ctx.Err()
}

func (c client) pollLocation(ctx context.Context, args stepport.Arguments) error {
	s := ctx.Value(stateKey{}).(*state)
	options, name := s.pending, s.requestName
	s.pending, s.requestName = requestOptions{}, ""
	if len(options.query) > 0 || args.Table != nil || args.DocString != nil {
		return errors.New("HTTP polling does not accept query overrides or extra arguments")
	}
	location, err := statusAddress(s.last)
	if err != nil {
		return err
	}
	next, err := retryTime(s.last.header, time.Now())
	if err != nil {
		return err
	}
	timeout, err := observationTimeout(args.Values[3])
	if err != nil {
		return err
	}
	selector, pending, terminal := args.Values[0], args.Values[1], args.Values[2]
	if _, err := stepport.JSONPath(nil, selector); err != nil || pending == terminal {
		return errors.New("expected a JSONPath and two distinct HTTP polling states")
	}
	sc, _ := stepport.FromContext(ctx)
	req, err := c.newRequest(ctx, sc, target{method: http.MethodGet, address: location}, options, nil, "")
	if err != nil {
		return err
	}
	client, err := readOnlyClient(c.cfg.Timeout, options)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()

	// Only GET is inside the wait. Publish the terminal exchange only
	// after the wait confirms that it finished inside the deadline.
	var final response
	reads := 0
	err = sc.Eventually(ctx, timeout, func(read context.Context) error {
		if reads >= 100 {
			return errors.New("HTTP polling exceeded 100 reads")
		}
		if err := waitForStatusRead(read, next); err != nil {
			return err
		}
		reads++
		current, err := exchange(client, req.Clone(read), "status resource", nil)
		if err != nil {
			return err
		}
		switch current.status {
		case http.StatusTooManyRequests, http.StatusServiceUnavailable:
			// Temporary server responses are the only retryable HTTP errors.
		case http.StatusOK:
			body, err := jsonDocument(current.header, current.body)
			if err != nil {
				return err
			}
			status, ok := selectedString(body, selector)
			if !ok {
				return errors.New("expected a single string HTTP status field")
			}
			if status == terminal {
				final = current
				return nil
			}
			if status != pending {
				return errors.New("unexpected terminal HTTP status field")
			}
		default:
			return fmt.Errorf("HTTP status read returned %d", current.status)
		}
		next, err = retryTime(current.header, time.Now())
		if err != nil {
			return err
		}
		return stepport.Pending(errors.New("HTTP status still pending"))
	})
	if err != nil {
		return err
	}
	s.record(name, http.MethodGet, "", final)
	s.attempt = nil
	return nil
}
