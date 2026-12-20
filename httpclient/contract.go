package httpclient

import (
	"context"
	"errors"

	"github.com/stepport/stepport-go"
	"github.com/stepport/stepport-go/internal/diagnostic"
	"github.com/stepport/stepport-go/internal/httpcontract"
)

func (c client) registerContract(r *stepport.Registry) {
	r.Step(stepport.Step{
		ID: "httpclient.contract", Pattern: "the HTTP response should match operation {string} in {string}",
		Usage:   "Check a selected buffered JSON response against an operation in a local OpenAPI 3.1.0 document.",
		Example: `the HTTP response should match operation "getPayment" in "contracts/payments.json"`,
	}, c.checkContract)
}

func (c client) checkContract(ctx context.Context, args stepport.Arguments) error {
	if args.DocString != nil || args.Table != nil {
		return errors.New("unexpected argument for HTTP response contract")
	}
	last := ctx.Value(stateKey{}).(*state).last
	if last.status == 0 {
		return diagnostic.Mark(diagnostic.Selection, errors.New("no HTTP response in this scenario"))
	}
	return httpcontract.Check(c.fixtures, args.Values[1], args.Values[0], httpcontract.Response{
		Method: last.method, Address: last.address, Status: last.status, Header: last.header, Body: last.body,
	})
}
