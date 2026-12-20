<a id="overview"></a>
# From a health check to a customer lookup retry

Start with three steps. Reuse them to test a payment and follow the call to the bank.
The [task index](steps.md) covers the rest of the catalogue.

<a id="health"></a>
## 1. Check a service without Docker

Run the [health example](getting-started.md#overview) from the StepPort Go root using
Go 1.26.12 or a newer 1.26 patch. Leave `EXAMPLE_URL` and `STEPPORT_` overrides unset.

```sh
go test -count=1 -v ./examples/http
```

```gherkin
Feature: Service health

  Scenario: The service is up
    When I send an HTTP request to "health"
    Then the HTTP response status should be 200
    And the HTTP response body should match "health.json"
```

The [configuration](../../examples/http/stepport.yaml) maps `health` to `GET /health`.
A 200 alone could hide a degraded service. The [fixture](../../examples/http/fixtures/health.json)
also requires `status` to be `UP`.

| Choose one entry point | What runs |
|---|---|
| Go with StepPort | `TestStandalone` runs the feature with `suite.Run(t)`. |
| Existing Godog suite | `TestExistingGodog` registers StepPort alongside your own steps. |
| [CLI](getting-started.md#offline) | `check` validates the selection offline. `run` sends requests to a running service. |

Both [Go tests](../../examples/http/health_test.go) should pass. Each starts its own
temporary server. Next, [install the CLI and library](getting-started.md#consumer) in a clean
module. Keep the terminal open for the [payment lesson](#payment).

<a id="payment"></a>
## 2. Run three payment exercises

Use the current StepPort Go checkout with Git, Python 3.12, Docker Compose with
`--wait` and the CLI from the [quickstart](getting-started.md#consumer).
Use the block for your terminal. The [runner](../../scripts/run_payment.py)
starts a clean service on each invocation.

```sh
cd "$repo"
python3 -B scripts/run_payment.py --lesson "$stepport"
```

```powershell
Set-Location -LiteralPath $repo
python -B scripts/run_payment.py --lesson $stepport
```

The runner builds the [pinned service](payments.md#run) on temporary ports, prints the
CLI commands it runs in `acceptance/`, checks all three selections, then runs each once.
It tears down its project even on failure. To use a local Playground clone, append
`../stepport-playground` to the Python command. The same service commit is used.

| Exercise | Expected CLI output | Question |
|---|---|---|
| [P01](#create) | `Passed 1 scenario, 8 steps.` | Did the bank receive one authorization? |
| [P16](#read) | `Passed 1 scenario, 10 steps.` | Can I read back this payment? |
| [Retry](#retry) | `Passed 1 scenario, 13 steps.` | Did a second lookup recover without a second charge request? |

The [standalone Playground guide](https://github.com/stepport/stepport-playground/blob/c9db55bf1cb86bc722da860e19836210e283af96/docs/en/first-payment.md#overview) uses fixed customer IDs and bundled WireMock replies. Here the suite generates customer IDs and activates its own mappings on isolated instances. Keep the two projects separate.

<a id="create"></a>
## 3. Create a payment and check the bank

In [P01](../../acceptance/features/authorization.feature), the Background first generates
`customerId`. The [payment fixture](../../acceptance/fixtures/requests/payment.json) sends
1,250 centavos. The two mocks supply the customer and bank replies.

```gherkin
Given the HTTP mock "get-customer" is enabled
And the HTTP mock "authorize-payment" is enabled
When I send an HTTP request to "create-payment" using "requests/payment.json"
Then the HTTP response status should be 201
And the HTTP response body should match "responses/payment-created.json"
And I save the HTTP response field "$.id" as "paymentId"
And the HTTP mock "authorize-payment" should have been called once
```

The [response fixture](../../acceptance/fixtures/responses/payment-created.json) checks
the decision and amount. Even a correct 201 body cannot show how many times the bank
was contacted. The last line checks that side effect separately.

<a id="read"></a>
## 4. Use the captured ID

[P16](../../acceptance/features/lifecycle.feature) creates a fresh payment in its own
Background and saves its ID. The [endpoint](../../acceptance/stepport.yaml) uses
`/payments/${paymentId}`. No value crosses the scenario boundary.

```gherkin
When I send an HTTP request to "get-payment"
Then the HTTP response status should be 200
And the HTTP response field "$.id" should equal "${paymentId}"
And the HTTP response body should match "responses/payment-created.json"
```

The ID comparison catches a different payment that happens to match the same fixture.
You have now used nine distinct operations, including the three from the health check.

<a id="retry"></a>
## 5. Verify recovery after a 503

Add three operations to reach twelve. [Set a header](steps.md#options), [count calls](steps.md#count)
and [check every request](steps.md#every). To prove the order of replies as well, the
[short recipe](../../examples/payments/retry.feature) uses one more operation twice,
[recorded status by attempt](steps.md#attempts).

```gherkin
Feature: Recover from a failed customer lookup

  Scenario: Authorize once after the second lookup succeeds
    Given I generate a UUID as "customerId"
    And the HTTP mock "customer-recovers" is enabled
    And the HTTP mock "authorize-payment" is enabled
    And I generate a UUID as "traceId"
    And I set the HTTP request headers
      | name             | value      |
      | X-Correlation-ID | ${traceId} |
    When I send an HTTP request to "create-payment" using "requests/payment.json"
    Then the HTTP response status should be 201
    And the HTTP response field "$.status" should equal "AUTHORIZED"
    And the HTTP mock "customer-recovers" should have been called 2 times
    And every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"
    And the HTTP mock "customer-recovers" attempt 1 should have recorded status 503
    And the HTTP mock "customer-recovers" attempt 2 should have recorded status 200
    And the HTTP mock "authorize-payment" should have been called once
```

The [lookup fixture](../../acceptance/fixtures/requests/customer-lookup.yaml) checks GET,
the path for the right customer, one matching correlation value, absent `Authorization`
and `Idempotency-Key` headers and an empty body. Extra fields are allowed.
`every` requires at least one call. The count requires two. The recorded statuses show 503
then 200. The payment is authorized and the bank mock serves one request.

Zero calls to that mock could still hide a request to the wrong path. To prove the bank
received no traffic, [observe the provider](steps.md#provider) before sending and check
for silence afterwards, as in P11.

[Full P10](../../acceptance/features/resilience.feature) also measures service time and
start-to-start spacing and verifies a header and body of the second reply. Use the
[acceptance suite](payments.md#run) for those 22 steps. To study whether a shorter form
helps authors detect defects, see the [v0.5.0 comparison](author-baseline.md).
