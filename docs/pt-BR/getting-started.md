<a id="overview"></a>
# Seu primeiro cenário HTTP

Use Git e o patch mais recente do Go 1.26 (no mínimo 1.26.12). Na cópia
local do StepPort Go, execute o [exemplo HTTP](../../examples/http) sem serviços
externos.

```sh
unset EXAMPLE_URL STEPPORT_HTTPCLIENT__BASEURL
go test -count=1 -v ./examples/http
```

A [feature](../../examples/http/features/health.feature) usa apenas os steps
fornecidos pelo cliente HTTP.

```gherkin
Feature: Service health

  Scenario: The service is up
    When I send an HTTP request to "health"
    Then the HTTP response status should be 200
    And the HTTP response body should match "health.json"
```

A [configuração](../../examples/http/stepport.yaml) associa `health` a
`GET /health`. A [fixture](../../examples/http/fixtures/health.json) exige
`{"status":"UP"}`. Por padrão, os dois testes iniciam um servidor HTTP temporário.

<a id="consumer"></a>
## Instale uma revisão específica

Comece em uma cópia local do commit Git disponível no repositório remoto
que você quer testar. Os comandos abaixo copiam apenas o exemplo para um
novo diretório e instalam esse commit como dependência do módulo. O Go
pode registrar uma pseudoversão no `go.mod`.

```sh
revision=$(git rev-parse HEAD)
consumer=$(mktemp -d)
git archive "${revision}:examples/http" | tar -xf - -C "$consumer"
cd "$consumer"
export GOWORK=off
unset EXAMPLE_URL STEPPORT_HTTPCLIENT__BASEURL
go mod init example.test/health
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go list -m github.com/stepport/stepport-go
go test -count=1 -v ./...
```

Os testes `TestStandalone` e `TestExistingGodog` devem passar. Escolha uma
das abordagens no seu projeto. Em [health_test.go](../../examples/http/health_test.go),
o teste autônomo chama `suite.Run(t)`. O outro registra o StepPort no
inicializador de cenários do Godog. Você pode manter seus
[steps existentes](core.md#existing) ali. Ambas as opções dispensam a
importação da suíte de aceitação.

<a id="service"></a>
## Aponte o teste para seu serviço

No novo módulo, defina a URL base de um serviço em execução com o mesmo
contrato de saúde. Use um endpoint dedicado a testes. Este exemplo usa
a [porta padrão do Playground](payments.md#run).

```sh
EXAMPLE_URL=http://127.0.0.1:9090 go test -count=1 -v -run '^TestStandalone$' ./...
```

Uma URL configurada desativa o servidor temporário. O teste falha se a
conexão falhar, o status for inesperado ou o corpo divergir. Use `-count=1`
para evitar resultados em cache. Para um pagamento com dependências
externas, consulte os [mocks HTTP](http-mock.md).

<a id="candidate"></a>
## Versão candidata do MVP HTTP

A primeira candidata usa Go 1.26 e Godog v0.16.0. Ela reúne o
[catálogo de steps](../../spec/steps.json), configuração YAML,
[fixtures e templates](resources.md), [asserções](assertions.md) compartilhadas,
o [cliente HTTP](http-client.md) e o WireMock. Execute os cenários em sequência.
Os seletores implementam os [subconjuntos documentados](assertions.md#selectors). Use
registros dedicados do WireMock para [verificações com prazo](http-mock.md#waiting).

Antes da v1.0.0, confira a [compatibilidade](index.md#compatibility) a cada
atualização. A suíte de pagamentos testa o [Playground f273877](https://github.com/stepport/stepport-playground/tree/f2738779986140762c87f18410f1fc26f1a4fb38)
com WireMock 3.13.2-3. O Playground tem versionamento independente.
Consulte as [verificações da imagem](https://github.com/stepport/stepport-playground/blob/6600a8873a7394ee7d8f5fbfbc1bdc3a1ffea23d/docs/pt-BR/release.md#build)
e o [procedimento de reversão](https://github.com/stepport/stepport-playground/blob/6600a8873a7394ee7d8f5fbfbc1bdc3a1ffea23d/docs/pt-BR/release.md#rollback).
