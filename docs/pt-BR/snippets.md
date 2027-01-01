<a id="overview"></a>
# Complete steps Gherkin no VS Code

Digite `sp-health` ou `sp-payment` em uma feature vazia para começar com um
cenário completo. Use [a CLI desta revisão](steps.md#cli) para a opção
`--guided`. A CLI v0.5.0 oferece a exportação original `stepport snippets`.

<a id="install"></a>
## Instale ou atualize os snippets do workspace

Abra a pasta do projeto no VS Code. Para os exercícios abaixo, use a raiz
do StepPort Go. Instale uma extensão de linguagem que reconheça arquivos
`.feature` como `cucumber` ou `gherkin`, como a [Cucumber](https://github.com/cucumber/vscode).

Execute um dos blocos nessa pasta. O comando gera uma prévia offline,
sem configuração, credenciais, Docker ou serviço ativo. No POSIX, confirme
antes de substituir um arquivo existente. O PowerShell pede confirmação
antes da cópia. Se já houver snippets personalizados nesse arquivo, recuse
a cópia, compare `$preview` com `.vscode/stepport.code-snippets` e incorpore
as entradas desejadas.

**POSIX**

```sh
preview=$(mktemp)
stepport snippets --guided > "$preview" &&
  mkdir -p .vscode &&
  cp -i "$preview" .vscode/stepport.code-snippets
```

**PowerShell 7 no Windows**

```powershell
$preview = New-TemporaryFile
stepport snippets --guided | Set-Content -LiteralPath $preview.FullName -Encoding utf8NoBOM
if ($LASTEXITCODE -ne 0) { throw 'Snippet export failed' }
New-Item -ItemType Directory -Path .vscode -Force | Out-Null
Copy-Item -LiteralPath $preview.FullName -Destination .vscode/stepport.code-snippets -Confirm
```

Repita o processo ao mudar a versão da CLI. Mantenha apenas uma exportação
do StepPort ativa para evitar sugestões duplicadas. Para desinstalar,
remova somente as entradas geradas.

<a id="storage"></a>
## Adicione sugestões de persistência

Com a [CLI desta revisão](steps.md#cli), substitua o comando antes do
redirecionamento ou do pipe nas [instruções de instalação](#install)
por uma das opções abaixo.

```sh
stepport snippets --catalogue redis
stepport snippets --guided --catalogue redis,postgresql
```

Uma exportação inclui os 99 steps integrados e os selecionados. Escolha
`redis` para acrescentar oito ou `postgresql` para acrescentar quatro.
Com ambos são 111 entradas, ou 113 com os dois modelos de feature do modo
guiado. Após uma palavra-chave do Gherkin, digite `sp-redis-waitMatch` ou
`sp-postgresql-rows`. O modo guiado também aceita `sp-cache-waitMatch` e
`sp-query-rows`. Preserve os escapes gerados para que o editor insira as
expressões JSONPath literalmente. Adapte os nomes e as fixtures à
[suíte Go com os leitores registrados](persistence-adoption.md).
[Verifique a feature offline](check.md#storage) com os mesmos catálogos.

<a id="messaging"></a>
## Adicione sugestões do RabbitMQ

Use um destes comandos nas [instruções de instalação](#install) com a
[CLI desta revisão](steps.md#cli).

```sh
stepport snippets --catalogue rabbitmq
stepport snippets --guided --catalogue rabbitmq,redis,postgresql
```

RabbitMQ acrescenta cinco entradas aos 99 steps integrados. Os três
catálogos juntos totalizam 116 entradas. O modo guiado acrescenta dois
modelos de feature, elevando os totais para 106 e 118 respectivamente.
Após uma palavra-chave do Gherkin, experimente `sp-rabbitmq-observe` para
um observador somente de leitura ou `sp-rabbitmq-send` para um comando.
O modo guiado também aceita `sp-messaging-observe` e `sp-messaging-send`.
Use os nomes e caminhos das fixtures da [suíte Go](rabbitmq-adoption.md#overview)
e [verifique a feature](check.md#messaging) antes de executá-la.

<a id="objects"></a>
## Adicione sugestões do S3

Com a [CLI desta revisão](steps.md#cli), use `sp-s3-present`,
`sp-s3-absent`, `sp-s3-match`, `sp-s3-waitMatch` ou `sp-s3-capture` após uma palavra-chave
do Gherkin. Informe um nome [registrado em Go](s3.md#bindings). As duas
comparações exigem um [descritor local](s3.md#match). Para a
[espera](s3.md#wait), preencha o último campo com uma duração como `3s`.
Após qualquer uma das comparações, use a [captura](s3.md#capture) para
salvar um campo como `$.body.id` em uma variável de cenário.
O modo guiado também aceita `sp-objects-present`, `sp-objects-absent`,
`sp-objects-match`, `sp-objects-waitMatch` e `sp-objects-capture`.

```sh
stepport snippets --catalogue s3
stepport snippets --guided --catalogue s3
stepport snippets --guided --catalogue postgresql,rabbitmq,redis,s3
```

Use uma única exportação JSON para a seleção desejada. O modo guiado
agrupa os dois prefixos na mesma entrada. Por exemplo, `sp-s3-capture`
e `sp-objects-capture` inserem o mesmo step. Para salvar um metadado,
troque `$.body.id` por `$.metadata['report-id']` como em [P104](steps.md#objects).

Selecionar o S3 acrescenta cinco steps e totaliza 104 entradas, ou 106 no
modo guiado. Os quatro catálogos juntos somam 121 entradas, ou 123 no
modo guiado.

<a id="example"></a>
## Comece com um cenário que passa

Crie os dois arquivos vazios abaixo na raiz do repositório. Na primeira
linha de cada arquivo, digite o prefixo indicado e acione **Trigger Suggest**.
Aceite a sugestão sem acrescentar uma palavra-chave. Salve o arquivo.

| Arquivo | Prefixo | O que o cenário exige |
|---|---|---|
| `health-demo.feature` | `sp-health` | A [configuração de saúde](../../examples/http/stepport.yaml) e a [fixture UP](../../examples/http/fixtures/health.json) |
| `payment-demo.feature` | `sp-payment` | A [configuração de pagamentos](../../acceptance/stepport.yaml), as fixtures, o Playground e duas instâncias dedicadas do WireMock |

A sugestão de pagamento inclui a preparação do [P01](learn-http.md#create).
Gera um ID de cliente, ativa dois mocks e verifica se o banco recebeu
exatamente uma chamada. Mantenha os dois arquivos fora dos diretórios de
features existentes para evitar execuções duplicadas nas suítes originais.

[Confira os dois arquivos offline](check.md) a partir da raiz do repositório
em um terminal novo, sem variáveis `STEPPORT_` definidas. As URLs de exemplo
atendem aos requisitos do YAML.

**POSIX**

```sh
(
  cd examples/http
  EXAMPLE_URL=http://127.0.0.1:9090 stepport check ../../health-demo.feature
)
(
  cd acceptance
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  stepport check ../payment-demo.feature
)
```

**PowerShell 7 no Windows**

```powershell
$env:EXAMPLE_URL = 'http://127.0.0.1:9090'
Push-Location examples/http
try { stepport check ../../health-demo.feature } finally { Pop-Location }
$env:APP_URL = 'http://127.0.0.1:9090'
$env:CUSTOMER_URL = 'http://127.0.0.1:9091'
$env:BANK_URL = 'http://127.0.0.1:9092'
$env:PLAYGROUND_TOKEN = 'local-example'
Push-Location acceptance
try { stepport check ../payment-demo.feature } finally { Pop-Location }
```

Espere `Checked 1 scenario, 3 steps.` e `Checked 1 scenario, 8 steps.`
Para executar um arquivo, inicie o [serviço de saúde](run.md#health) ou um
[ambiente isolado de pagamentos](run.md#payment) com a configuração indicada.
Troque `check` por `run` para esse arquivo. Espere `Passed` com as mesmas
contagens. Cada execução do pagamento cria um novo pagamento. Feche o
terminal de teste ao concluir.

<a id="format"></a>
## Encontre ações individuais

Após uma palavra-chave do Gherkin e um espaço, digite `sp-` e escolha uma
sugestão. Use Tab para editar valores sem remover as aspas. Cada descrição
informa a [família](steps.md), o uso, os pré-requisitos e os prefixos relacionados.

| Tarefa | Prefixo original | Prefixo adicional com --guided |
|---|---|---|
| Preparar cabeçalhos | `sp-httpclient-headers` | `sp-options-headers` |
| Enviar a requisição | `sp-httpclient-send` | `sp-send` |
| Conferir o resultado | `sp-httpclient-status` | `sp-result-status` |

As linhas das tabelas têm campos editáveis. Edite as Doc Strings JSON e YAML
diretamente. O editor preserva placeholders do StepPort como `${customerId}`.
Adapte os [valores de pagamento](payments.md) ao seu serviço. Dois exemplos
testam falhas intencionais. `sp-httpclient-sendInline` envia um valor zero e
`sp-httpmock-enableInline` devolve JSON malformado. Os snippets não criam
fixtures nem validam referências.

`stepport snippets` continua gerando JSON na saída padrão com um prefixo em
string para cada ID de step nativo. Veja os [exemplos portáveis](../../spec/snippets.json).
Com `--guided`, cada step recebe um array com esse prefixo e um atalho por
família. Os dois cenários completos têm entradas próprias com prefixos em
string. As duas exportações excluem steps personalizados em Go e aceitam
redirecionamento de saída.

| Código | Significado |
|---|---|
| 0 | Snippets gerados ou ajuda solicitada com `-h` ou `--help`. |
| 1 | Falha na geração ou na escrita. Descarte a saída incompleta. |
| 2 | Argumentos inválidos. |
