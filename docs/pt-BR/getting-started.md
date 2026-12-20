<a id="overview"></a>
# Seu primeiro cenário HTTP

Use Git, tar e o patch mais recente do Go 1.26 (no mínimo 1.26.12). Se precisar
de uma cópia local, execute `git clone https://github.com/stepport/stepport-go.git`
e `cd stepport-go`. O [exemplo HTTP](../../examples/http) dispensa Docker
e serviços externos. Use um terminal sem variáveis `STEPPORT_` definidas.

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
## Instale a CLI e a biblioteca

A [candidata v0.5.0](release-notes.md) usa o [commit que concluiu o plano HTTP](https://github.com/stepport/stepport-go/commit/3e3318070b2ef6448b3e03dd85fe6321c6cb75df).
Para usar a [v0.4.0 publicada](https://github.com/stepport/stepport-go/releases/tag/v0.4.0),
defina `revision=v0.4.0` na primeira linha. Se necessário, obtenha a tag com
`git fetch origin tag v0.4.0`. As duas revisões suportam este exemplo HTTP
e as duas extensões opcionais de armazenamento.

Comece em um clone completo. Use o mesmo terminal até o fim para manter
`revision` e `consumer` disponíveis. O exemplo usa um módulo novo sem
`replace` local.

```sh
revision=3e3318070b2ef6448b3e03dd85fe6321c6cb75df
consumer=$(mktemp -d)
git archive "${revision}:examples/http" | tar -xf - -C "$consumer"
cd "$consumer"
export GOWORK=off
unset EXAMPLE_URL STEPPORT_HTTPCLIENT__BASEURL
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$consumer/bin/stepport"
go mod init example.test/health
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
go list -m github.com/stepport/stepport-go github.com/cucumber/godog
go test -count=1 -v ./...
```

Compare a versão do StepPort na linha `mod` do binário com a de `go list -m`.
Ambas devem indicar a mesma pseudoversão Go terminada em `-3e3318070b2e`
para a candidata ou `v0.4.0` para a versão publicada.

Os testes `TestStandalone` e `TestExistingGodog` devem passar. Escolha uma
das abordagens no seu projeto. Em [health_test.go](../../examples/http/health_test.go),
o teste autônomo chama `suite.Run(t)`. O outro registra o StepPort no
inicializador de cenários do Godog. Você pode manter seus
[steps existentes](core.md#existing) ali. Ambas as opções dispensam a
importação da suíte de aceitação.

Em um módulo existente, copie a feature, a fixture, a configuração e o teste
escolhido para um mesmo pacote de testes. Preserve a estrutura dos diretórios.
Execute `go get "github.com/stepport/stepport-go@$revision"` com a mesma
revisão. Em seguida, execute `go mod tidy` e confira as versões selecionadas
do StepPort e do Godog. Pule a etapa `go mod init`.

<a id="offline"></a>
## Verifique o exemplo offline

No diretório do módulo consumidor, `check` e `run` leem `stepport.yaml` e
`features/` por padrão. Use `--config FILE` para escolher outra configuração.
Defina `EXAMPLE_URL` para este exemplo. Uma [substituição com `STEPPORT_`](core.md#config)
tem precedência sobre os valores do YAML, inclusive `${env.EXAMPLE_URL}`.
Deixe `STEPPORT_HTTPCLIENT__BASEURL` sem definir, pois o exemplo Go a rejeita.

```sh
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check
"$consumer/bin/stepport" snippets > "$consumer/stepport.code-snippets"
```

Espere `Checked 1 scenario, 3 steps.` e um [arquivo JSON para o VS Code](snippets.md).
Os dois comandos dispensam requisições. A [verificação offline](check.md#limits)
valida os steps selecionados sem carregar as fixtures.

<a id="service"></a>
## Execute contra um serviço de teste

Use um serviço de teste em execução com o mesmo contrato de saúde.
Para experimentar o [Playground](https://github.com/stepport/stepport-playground/blob/32356f1fb97abb5fa043a48d43616f5cdcfe7830/docs/pt-BR/index.md#run), inicie o Compose dele em outro
terminal e mantenha os serviços ativos. O executor de pagamentos usa
portas temporárias e encerra os serviços após os testes. No módulo
consumidor, use a URL base sem `/health`. A CLI e o teste Go enviam uma
requisição cada.

```sh
export EXAMPLE_URL=http://127.0.0.1:9090
"$consumer/bin/stepport" run
go test -count=1 -v -run '^TestStandalone$' ./...
unset EXAMPLE_URL
```

Se você iniciou o Playground, encerre a sua infraestrutura com
`docker compose down` no diretório dele após o teste.

Espere `Passed 1 scenario, 3 steps.` e um teste Go bem-sucedido. A CLI
retorna 0 em caso de sucesso ou ajuda, 1 para seleção vazia ou falha de
validação, execução, limpeza ou escrita e 2 para uso inválido.
Para gerar [XML JUnit](run.md#junit),
use `run --format junit` no lugar de `run` e preserve o código de saída.
Evite segredos em caminhos e chaves de configuração visíveis nos diagnósticos.
Use [mocks HTTP](http-mock.md) para testar um pagamento com dependências externas.

<a id="candidate"></a>
## Compatibilidade e reversão

A candidata mantém os 30 steps nativos da v0.4.0 e adiciona 63 steps
HTTP. Use a mesma revisão na CLI e na biblioteca. Na raiz do repositório,
[verifique um cenário de cada etapa](release-notes.md#preview) sem
iniciar serviços. Confira se os padrões dos seus steps entram em conflito
em uma [suíte Go](core.md#existing). A CLI só reconhece os steps nativos.

O exemplo HTTP e a CLI dispensam os drivers de armazenamento. Se precisar
do [PostgreSQL](postgresql.md#read) ou do [Redis](redis.md#register),
instale a extensão na mesma revisão da biblioteca. Confira as
[mudanças no WireMock](release-notes.md#compatibility) e guarde os
[comandos de reversão para a v0.4.0](release-notes.md#rollback) junto
à configuração de CI.

Esta revisão testa o [Playground 32356f1](https://github.com/stepport/stepport-playground/tree/32356f1fb97abb5fa043a48d43616f5cdcfe7830)
com WireMock 3.13.2-3. O Playground tem versionamento independente.
Consulte as [verificações da imagem](https://github.com/stepport/stepport-playground/blob/32356f1fb97abb5fa043a48d43616f5cdcfe7830/docs/pt-BR/release.md#build)
e o [procedimento de reversão](https://github.com/stepport/stepport-playground/blob/32356f1fb97abb5fa043a48d43616f5cdcfe7830/docs/pt-BR/release.md#rollback).
