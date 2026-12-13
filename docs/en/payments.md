<a id="overview"></a>
# Proposed payment scenarios

Start with [P01](../../acceptance/features/authorization.feature). Follow
`create-payment` in the [draft configuration](../../acceptance/stepport.yaml)
to `POST /payments`. The [request](../../acceptance/fixtures/requests/payment.json)
uses an amount in minor units (1250 means BRL 12.50).
The [response](../../acceptance/fixtures/responses/payment-created.json)
checks the customer, amount and decision while allowing a generated UUID.
The last assertion counts bank calls independently of the response.

<a id="contract"></a>
## What the Playground needs to provide

These are proposed outcomes for [contract review](https://github.com/stepport/stepport-playground/issues/2).
Each `@Pnn` identifies a scenario. Its inherited `@needs-…` tag selects a group
below. Read the Background and Given steps for setup and the Then steps
for observable results. Run each example with fresh storage and mock history.
Enable notification delivery only for P14–P15. Use a pinned Playground revision
when running acceptance tests becomes possible.

| Feature | Scenarios and expected outcomes | Playground dependency |
|---|---|---|
| [Authorization](../../acceptance/features/authorization.feature) | P01 authorize, P02 record a decline, P03 reject an unknown customer before charging, P04 forward correlation and identity | [Customer and bank calls](https://github.com/stepport/stepport-playground/issues/4) |
| [Validation](../../acceptance/features/validation.feature) | P05 reject zero, P06 require correlation, P07 challenge missing credentials before calling dependencies | [Input validation](https://github.com/stepport/stepport-playground/issues/4) |
| [Idempotency](../../acceptance/features/idempotency.feature) | P08 replay the original result, P09 reject a changed amount under the same key | [Scoped key storage](https://github.com/stepport/stepport-playground/issues/6) |
| [Resilience](../../acceptance/features/resilience.feature) | P10 recover on retry, P11 stop after two lookups, P12 time out at the bank, P13 reject malformed JSON | [Failure handling](https://github.com/stepport/stepport-playground/issues/7) |
| [Notifications](../../acceptance/features/notifications.feature) | P14 notify after authorization, P15 observe silence after decline | [Async dispatch](https://github.com/stepport/stepport-playground/issues/7) |
| [Lifecycle](../../acceptance/features/lifecycle.feature) | P16 look up by ID, P17 filter by repeated status, P18 persist an edit, P19 prevent a second refund, P20 delete and confirm absence | [Resource operations](https://github.com/stepport/stepport-playground/issues/6) |
| [Transport](../../acceptance/features/transport.feature) | P21 round trip a cookie, P22 inspect a redirect, P23 follow it to health, P24 preserve XML text | [Test-only routes](https://github.com/stepport/stepport-playground/issues/6) |
| [Diagnostics](../../acceptance/features/diagnostics.feature) | P25 fail before sending, P26 locate a mismatch, P27 hide a token | P25 needs no service. P26–P27 use [creation and authentication](https://github.com/stepport/stepport-playground/issues/4). |

A decline creates a payment record, so P02 expects 201 with `DECLINED`.
P03 creates nothing. Retry a customer GET once on 503. Do not replay a
bank POST automatically. For P12 set the bank deadline to 500 ms, below
the mock delay of 2 s and the client deadline of 5 s. Check for late
bank calls independently when the service drains its workers.

<a id="diagnostics"></a>
## Expected failures

Separate `@expected-failure` from the passing suite. A future harness must
check the exact failing step and [expected diagnostic fields](../../spec/diagnostics.json)
independently. An earlier failure or an unexpected pass fails the test.
For P25, deliberately keep `requests/absent.json` absent. For P27, inject
the synthetic invalid token from the vector and check all output, including
logs and reports, for accidental disclosure. Keep real credentials out of fixtures.
