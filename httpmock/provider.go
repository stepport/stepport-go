package httpmock

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// A provider owns routing and returns a handle scoped to one activation.
// Assertions see the requests it served, never a provider's matching language.
type provider interface {
	enable(context.Context, route, []reply) (activation, error)
}

type activation interface {
	calls(context.Context) ([]recordedRequest, error)
	remove(context.Context) error
}

type route struct {
	Method, Path     string
	Headers, Cookies map[string]string
	Query            map[string]string
	JSON             any
	BodyText         *string
}

type reply struct {
	Status  int
	Headers http.Header
	Body    *string
	Delay   time.Duration
	Fault   string
}

type recordedRequest struct {
	Method, Path string
	Headers      http.Header
	Query        url.Values
	Body         []byte
}
