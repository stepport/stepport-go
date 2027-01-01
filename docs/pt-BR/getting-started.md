<a id="overview"></a>
# Seu primeiro cenário HTTP

Use Git e o patch mais recente do Go 1.26 (no mínimo 1.26.12). Se precisar
de uma cópia local, execute `git clone https://github.com/stepport/stepport-go.git`
e `cd stepport-go`. O [exemplo HTTP](../../examples/http) dispensa Docker
e serviços externos. O Go pode baixar dependências na primeira execução.
Comece em um novo terminal sem variáveis `STEPPORT_` definidas. Siga os
blocos do seu shell e pare se algum comando falhar.

**Shell POSIX**

```sh
unset EXAMPLE_URL STEPPORT_HTTPCLIENT__BASEURL
go test -count=1 -v ./examples/http
```

**PowerShell 7 no Windows**

```powershell
$env:EXAMPLE_URL = $null
$env:STEPPORT_HTTPCLIENT__BASEURL = $null
go test -count=1 -v ./examples/http
```

Os testes `TestStandalone` e `TestExistingGodog` devem passar. Cada um
executa o mesmo cenário com seu próprio servidor HTTP temporário.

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
`{"status":"UP"}`. Para usar o exemplo em um projeto novo, instale a CLI e a
biblioteca a seguir. A CLI só precisa de um serviço ativo para a [execução](#service).

<a id="consumer"></a>
## Instale a CLI e a biblioteca

Use o [commit integrado do S3](https://github.com/stepport/stepport-go/commit/46e9572e95995bff199ea9927f08d24c8ee2035e)
para o exemplo, a CLI, a biblioteca e as extensões opcionais durante a análise
da v0.9.0. Se o clone ainda não tiver esse commit, execute `git fetch origin main`.
Para a versão estável, use o [guia da v0.8.0](https://github.com/stepport/stepport-go/blob/8250509cde2ac3fd6174063f63dd406016671eb8/docs/pt-BR/getting-started.md#consumer)
com `revision=v0.8.0`. Essa versão é anterior ao S3.

Comece na raiz de um clone completo. Use o mesmo terminal até o fim para
manter o caminho do repositório (`repo`), a versão (`revision`), o diretório
temporário do módulo (`consumer`) e o caminho da CLI (`stepport`). O exemplo
desativa os workspaces do Go neste terminal e usa um módulo novo sem
`replace` local.

**Shell POSIX com tar**

```sh
repo=$PWD
revision=46e9572e95995bff199ea9927f08d24c8ee2035e
consumer=$(mktemp -d)
stepport="$consumer/bin/stepport"
git archive "${revision}:examples/http" | tar -xf - -C "$consumer"
cd "$consumer"
export GOWORK=off
unset EXAMPLE_URL STEPPORT_HTTPCLIENT__BASEURL
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$stepport"
go mod init example.test/health
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
go list -m github.com/stepport/stepport-go github.com/cucumber/godog
go test -count=1 -v ./...
```

**PowerShell 7 no Windows**

```powershell
$repo = $PWD.Path
$revision = '46e9572e95995bff199ea9927f08d24c8ee2035e'
$consumer = Join-Path ([IO.Path]::GetTempPath()) "stepport-$([guid]::NewGuid())"
$stepport = Join-Path $consumer 'bin/stepport.exe'
git archive --format=zip --output "$consumer.zip" "${revision}:examples/http"
Expand-Archive -LiteralPath "$consumer.zip" -DestinationPath $consumer
Set-Location -LiteralPath $consumer
$env:GOWORK = 'off'
$env:EXAMPLE_URL = $null
$env:STEPPORT_HTTPCLIENT__BASEURL = $null
$previousBin = $env:GOBIN
try {
    $env:GOBIN = Join-Path $consumer 'bin'
    go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
} finally {
    $env:GOBIN = $previousBin
}
go version -m $stepport
go mod init example.test/health
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
go list -m github.com/stepport/stepport-go github.com/cucumber/godog
go test -count=1 -v ./...
```

Compare a versão do StepPort na linha `mod` do binário com a de `go list -m`.
Ambas devem indicar a mesma pseudoversão do Go com o sufixo `-46e9572e9599`.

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

**Shell POSIX**

```sh
EXAMPLE_URL=http://127.0.0.1:9090 "$stepport" check
mkdir .vscode && "$stepport" snippets > .vscode/stepport.code-snippets
```

**PowerShell 7 no Windows**

```powershell
try {
    $env:EXAMPLE_URL = 'http://127.0.0.1:9090'
    & $stepport check
} finally {
    $env:EXAMPLE_URL = $null
}
if (New-Item -ItemType Directory -Path .vscode -ErrorAction Stop) {
    & $stepport snippets | Set-Content -Encoding utf8NoBOM .vscode/stepport.code-snippets
}
```

Espere `Checked 1 scenario, 3 steps.` e um [arquivo JSON para o VS Code](snippets.md)
no diretório `.vscode/` do novo módulo. Em um workspace existente, revise
qualquer arquivo com o mesmo nome antes de substituí-lo.
Os dois comandos dispensam requisições. A [verificação HTTP padrão](check.md#limits)
ignora o conteúdo das fixtures. Use `check --strict` para inspecionar as fixtures
HTTP. Os steps selecionados de [persistência](check.md#storage) e
[RabbitMQ](check.md#messaging) verificam suas fixtures nos dois modos.
As [comparações de S3](check.md#objects) também validam o descritor e os
arquivos locais nos dois modos. Só a suíte Go com a extensão registrada
lê o objeto de fato.

<a id="service"></a>
## Execute contra um serviço de teste

Use um serviço de teste em execução com o mesmo contrato de saúde.
Para experimentar o [Playground](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/pt-BR/index.md#run), inicie o Compose dele em outro
terminal e mantenha os serviços ativos. O executor de pagamentos usa
portas temporárias e encerra os serviços após os testes. No módulo
consumidor, use a URL base sem `/health`. A CLI e o teste Go enviam uma
requisição cada.

**Shell POSIX**

```sh
export EXAMPLE_URL=http://127.0.0.1:9090
"$stepport" run
go test -count=1 -v -run '^TestStandalone$' ./...
unset EXAMPLE_URL
```

**PowerShell 7 no Windows**

```powershell
try {
    $env:EXAMPLE_URL = 'http://127.0.0.1:9090'
    & $stepport run
    go test -count=1 -v -run '^TestStandalone$' ./...
} finally {
    $env:EXAMPLE_URL = $null
}
```

Se você iniciou o Playground, encerre a sua infraestrutura com
`docker compose down` no diretório dele após o teste.

Espere `Passed 1 scenario, 3 steps.` e um teste Go bem-sucedido. A CLI
retorna 0 em caso de sucesso ou ajuda, 1 para seleção vazia ou falha de
validação, execução, limpeza ou escrita e 2 para uso inválido.
Para gerar [XML JUnit](run.md#junit),
use `run --format junit` no lugar de `run` e preserve o código de saída.
Evite segredos em caminhos e chaves de configuração visíveis nos diagnósticos.
A seguir, [crie e consulte um pagamento](learn-http.md#payment) usando
[mocks HTTP](http-mock.md) para as dependências externas.

<a id="candidate"></a>
## Compatibilidade e reversão

A candidata à v0.9.0 mantém os 99 steps integrados, as 12 formas de persistência
e as cinco do RabbitMQ. A CLI e o exemplo HTTP não incorporam o SDK da AWS.
Use `--catalogue` com `steps`, `snippets` e `check` para escrever cenários offline.
O comando `run` executa apenas os steps integrados.

Liste os cinco steps do S3 e exporte [snippets guiados](snippets.md#objects) das
quatro extensões. Esses comandos dispensam serviços e credenciais.

**Shell POSIX**

```sh
"$stepport" steps --catalogue s3 --family objects
"$stepport" snippets --guided --catalogue s3,rabbitmq,redis,postgresql > "$consumer/all.code-snippets"
```

**PowerShell 7 no Windows**

```powershell
& $stepport steps --catalogue s3 --family objects
& $stepport snippets --guided --catalogue 's3,rabbitmq,redis,postgresql' |
    Set-Content -LiteralPath (Join-Path $consumer 'all.code-snippets') -Encoding utf8NoBOM
```

Espere cinco entradas em `objects` e 123 snippets em `all.code-snippets`,
incluindo os steps integrados e dois modelos de feature. Em seguida,
[verifique os 30 cenários opcionais offline](release-notes.md#preview).

Para executar steps opcionais, instale a extensão de [S3](s3.md#bindings),
[RabbitMQ](rabbitmq.md#registration), [PostgreSQL](postgresql.md#read) ou
[Redis](redis.md#register) na mesma revisão da biblioteca e registre a extensão
em uma [suíte Go](core.md#existing). Confira o [guia de atualização](release-notes.md#compatibility)
e guarde os [comandos de reversão para a v0.8.0](release-notes.md#rollback)
junto à configuração de CI.

Esta revisão testa o [Playground b55818b](https://github.com/stepport/stepport-playground/tree/b55818ba2bd4fd8704023e6671e9e5bac90f88ea)
com WireMock 3.13.2-3. O Playground tem versionamento independente.
Consulte as [verificações da imagem](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/pt-BR/release.md#build)
e o [procedimento de reversão](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/pt-BR/release.md#rollback).
