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

A versão publicada v0.1.0 oferece apenas a biblioteca. Use
`go get github.com/stepport/stepport-go@v0.1.0` para manter essa versão.
A [candidata v0.2.0](release-notes.md) ainda não tem tag.

Em um clone completo, use o mesmo terminal até o fim. Os comandos instalam
a CLI e a biblioteca no mesmo commit testado em um diretório novo, sem
`replace` local. Para testar outra revisão, baixe o commit do GitHub e
atribua o SHA completo a `revision`. Consulte os [resultados da validação](https://github.com/stepport/stepport-go/issues/44).

```sh
revision=cf60cba5bcbb4ca9b3ec7a3a4deb0022c46c0a98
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
Ambas devem ser iguais, geralmente uma pseudoversão que termina com o SHA
abreviado do commit.

Os testes `TestStandalone` e `TestExistingGodog` devem passar. Escolha uma
das abordagens no seu projeto. Em [health_test.go](../../examples/http/health_test.go),
o teste autônomo chama `suite.Run(t)`. O outro registra o StepPort no
inicializador de cenários do Godog. Você pode manter seus
[steps existentes](core.md#existing) ali. Ambas as opções dispensam a
importação da suíte de aceitação.

Em um módulo existente, copie a feature, a fixture, a configuração e o teste
escolhido para um mesmo pacote de testes. Preserve a estrutura dos diretórios.
Use o mesmo comando `go get` com o SHA completo do commit. Depois, execute
`go mod tidy` e confira as versões selecionadas do StepPort e do Godog.
Pule a etapa `go mod init`.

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
Para experimentar o [Playground](https://github.com/stepport/stepport-playground/blob/3ee229c63bd27c3c7e0066c0e28000aac178fbc0/docs/pt-BR/index.md#run), inicie o Compose dele em outro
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

A candidata mantém a API Go da v0.1.0, o Godog v0.16.0, o
[catálogo de steps](../../spec/steps.json), a configuração YAML,
as [fixtures e templates](resources.md) e as regras de correspondência.
Execute os cenários do [cliente HTTP](http-client.md) em sequência.
Use a suíte Go para steps personalizados.
Os seletores implementam os [subconjuntos documentados](assertions.md#selectors). Use
registros dedicados do WireMock para [verificações com prazo](http-mock.md#waiting).

Confira a [compatibilidade](index.md#compatibility) a cada atualização.
Para reverter, restaure as versões anteriores de `go.mod`, `go.sum` e da
configuração de CI, remova o binário da candidata e os snippets gerados e
execute `go test ./...`. As alterações feitas nos serviços de teste permanecem.

A suíte de pagamentos testa o [Playground 3ee229c](https://github.com/stepport/stepport-playground/tree/3ee229c63bd27c3c7e0066c0e28000aac178fbc0)
com WireMock 3.13.2-3. O Playground tem versionamento independente.
Consulte as [verificações da imagem](https://github.com/stepport/stepport-playground/blob/3ee229c63bd27c3c7e0066c0e28000aac178fbc0/docs/pt-BR/release.md#build)
e o [procedimento de reversão](https://github.com/stepport/stepport-playground/blob/3ee229c63bd27c3c7e0066c0e28000aac178fbc0/docs/pt-BR/release.md#rollback).
