<a id="overview"></a>
# Da verificação de saúde à recuperação de uma consulta ao cliente

Comece com três steps. Reutilize-os para testar um pagamento e acompanhar a chamada
ao banco. Consulte o restante do catálogo no [índice por tarefa](steps.md).

<a id="health"></a>
## 1. Verifique um serviço sem Docker

Execute o [exemplo de saúde](getting-started.md#overview) na raiz do StepPort Go com
Go 1.26.12 ou um patch 1.26 mais recente. Deixe `EXAMPLE_URL` e as variáveis
`STEPPORT_` sem definição.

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

A [configuração](../../examples/http/stepport.yaml) associa `health` a `GET /health`.
Um status 200 por si só poderia esconder um serviço degradado. A [fixture](../../examples/http/fixtures/health.json)
também exige que o campo `status` seja `UP`.

| Escolha uma forma de começar | O que acontece |
|---|---|
| Go com StepPort | `TestStandalone` executa a feature com `suite.Run(t)`. |
| Suíte Godog existente | `TestExistingGodog` registra o StepPort junto com seus próprios steps. |
| [CLI](getting-started.md#offline) | `check` valida a seleção offline. `run` envia requisições a um serviço em execução. |

Os dois [testes Go](../../examples/http/health_test.go) devem passar. Cada um inicia seu
próprio servidor temporário. Depois, [instale a CLI e a biblioteca](getting-started.md#consumer)
em um módulo novo. Mantenha o terminal aberto para o [exercício de pagamento](#payment).

<a id="payment"></a>
## 2. Execute três exercícios de pagamento

Use o checkout atual do StepPort Go com Git, Python 3.12, Docker Compose com
`--wait` e a CLI do [guia inicial](getting-started.md#consumer).
Escolha o bloco do seu terminal. O [executor](../../scripts/run_payment.py)
inicia um serviço limpo a cada execução.

```sh
cd "$repo"
python3 -B scripts/run_payment.py --lesson "$stepport"
```

```powershell
Set-Location -LiteralPath $repo
python -B scripts/run_payment.py --lesson $stepport
```

O executor compila o [serviço fixado](payments.md#run) em portas temporárias, mostra
os comandos da CLI executados em `acceptance/`, verifica as três seleções e depois
executa cada uma uma vez. Remove o projeto mesmo em caso de falha. Para usar um clone
local do Playground, acrescente `../stepport-playground` ao comando Python. O commit
do serviço continua o mesmo.

| Exercício | Saída esperada da CLI | Pergunta |
|---|---|---|
| [P01](#create) | `Passed 1 scenario, 8 steps.` | O banco recebeu uma autorização? |
| [P16](#read) | `Passed 1 scenario, 10 steps.` | Consigo consultar o mesmo pagamento? |
| [Retry](#retry) | `Passed 1 scenario, 13 steps.` | A segunda consulta resolveu a falha sem outro pedido de cobrança? |

O [roteiro independente do Playground](https://github.com/stepport/stepport-playground/blob/c9db55bf1cb86bc722da860e19836210e283af96/docs/pt-BR/first-payment.md#overview) usa IDs de cliente fixos e respostas incluídas no WireMock. Aqui a suíte gera IDs de cliente e ativa seus próprios mapeamentos em instâncias isoladas. Mantenha os dois projetos separados.

<a id="create"></a>
## 3. Crie um pagamento e confira a chamada ao banco

No [P01](../../acceptance/features/authorization.feature), o Background gera primeiro o
`customerId`. A [fixture do pagamento](../../acceptance/fixtures/requests/payment.json) envia
1.250 centavos. Os dois mocks fornecem as respostas do cliente e do banco.

```gherkin
Given the HTTP mock "get-customer" is enabled
And the HTTP mock "authorize-payment" is enabled
When I send an HTTP request to "create-payment" using "requests/payment.json"
Then the HTTP response status should be 201
And the HTTP response body should match "responses/payment-created.json"
And I save the HTTP response field "$.id" as "paymentId"
And the HTTP mock "authorize-payment" should have been called once
```

A [fixture da resposta](../../acceptance/fixtures/responses/payment-created.json) verifica
a decisão e o valor. Mesmo uma resposta 201 correta não revela quantas vezes o banco foi
acionado. A última linha verifica esse efeito separadamente.

<a id="read"></a>
## 4. Use o ID capturado

O [P16](../../acceptance/features/lifecycle.feature) cria outro pagamento no próprio
Background e salva o ID. O [endpoint](../../acceptance/stepport.yaml) usa
`/payments/${paymentId}`. Cada cenário tem seus próprios valores.

```gherkin
When I send an HTTP request to "get-payment"
Then the HTTP response status should be 200
And the HTTP response field "$.id" should equal "${paymentId}"
And the HTTP response body should match "responses/payment-created.json"
```

A comparação do ID detecta outro pagamento que também satisfaria a mesma fixture.
Até aqui foram nove operações distintas, incluindo as três da verificação de saúde.

<a id="retry"></a>
## 5. Verifique a recuperação após um 503

Acrescente três operações para chegar a doze. [Defina um header](steps.md#options),
[conte chamadas](steps.md#count) e [confira cada requisição](steps.md#every). Para comprovar
também a ordem das respostas, a [receita curta](../../examples/payments/retry.feature) usa
mais uma operação duas vezes, o [status registrado por tentativa](steps.md#attempts).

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

A [fixture de consulta](../../acceptance/fixtures/requests/customer-lookup.yaml) exige GET,
o caminho com o cliente correto, um único valor de correlação igual ao enviado, ausência de
`Authorization` e `Idempotency-Key` e corpo vazio. Outros campos são permitidos.
`every` exige pelo menos uma chamada. A contagem exige duas. Os status mostram 503 e 200
nessa ordem. O pagamento termina autorizado e o mock do banco atende uma vez.

Uma contagem zero nesse mock ainda permitiria uma chamada à rota errada. Para provar que o
banco não recebeu tráfego, [observe o provider](steps.md#provider) antes do envio e confira
o silêncio depois, como no P11.

O [P10 completo](../../acceptance/features/resilience.feature) também mede o tempo de serviço
e o intervalo entre inícios e confere o header e o corpo da segunda resposta. Use a
[suíte de aceitação](payments.md#run) para executar essas 22 etapas. Para estudar se uma
formulação mais curta ajuda a detectar defeitos, veja a [comparação com a v0.5.0](author-baseline.md).
