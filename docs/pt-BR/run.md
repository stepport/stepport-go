<a id="overview"></a>
# Execute cenários HTTP pela linha de comando

Use `stepport run` para executar os cenários HTTP com steps nativos do StepPort
sem escrever um teste em Go. Execute apenas features confiáveis em serviços
dedicados a testes. Um cenário pode enviar credenciais, alterar dados da aplicação
e configurar o WireMock. [Confira a seleção sem acessar a rede](check.md) primeiro.

<a id="health"></a>
## Teste um serviço em execução

Em uma cópia do repositório que contenha [a CLI](../../cmd/stepport), compile
com o patch mais recente do Go 1.26. A tag v0.1.0 é anterior a esse comando.
O binário dispensa Docker e Go durante a execução.

Use um serviço de teste no endereço abaixo ou ajuste `EXAMPLE_URL` para a
URL base dele. O [exemplo de saúde](../../examples/http/features/health.feature)
espera que `GET /health` retorne HTTP 200 e `{"status":"UP"}`.
A CLI se conecta a um serviço já em execução. Ela não inicia o serviço.

```sh
bin=$(mktemp -d)
go build -o "$bin/stepport" ./cmd/stepport
(
  cd examples/http
  unset STEPPORT_HTTPCLIENT__BASEURL
  export EXAMPLE_URL=http://127.0.0.1:9090
  "$bin/stepport" check
  "$bin/stepport" run
)
```

Espere `Checked 1 scenario, 3 steps.` seguido de `Passed 1 scenario, 3 steps.`
Uma falha na asserção de status indica a feature, a linha e `httpclient.status`.
A CLI omite o texto do step, o nome do cenário, os corpos de mensagens e o
relatório bruto do Godog. Evite dados sensíveis nos nomes de arquivos e nas
chaves de configuração.

<a id="payment"></a>
## Autorize um pagamento

Inicie um [ambiente novo do Playground](https://github.com/stepport/stepport-playground/blob/32356f1fb97abb5fa043a48d43616f5cdcfe7830/docs/pt-BR/index.md#run)
em outro terminal com as portas padrão, o token sintético e as notificações
desativadas. Mantenha o ambiente ativo. Na raiz do StepPort Go, use o mesmo
binário e um terminal sem sobrescritas `STEPPORT_` herdadas. Essas variáveis
têm [precedência](core.md#config) sobre as URLs do exemplo.

```sh
(
  cd acceptance
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  "$bin/stepport" run --config stepport.yaml --tags '@P01' features
)
```

Espere `Passed 1 scenario, 8 steps.` O [cenário](../../acceptance/features/authorization.feature)
cria um pagamento e verifica a chamada ao banco. O StepPort remove os próprios
[mapeamentos e eventos do WireMock](http-mock.md#isolation) após sucesso,
falha ou cancelamento. Uma falha na limpeza faz o comando falhar. Confira
a instância antes de reutilizá-la. Requisições já enviadas e alterações na
aplicação não são revertidas. Execute `docker compose down` no diretório do
Playground para encerrar o ambiente e descartar os pagamentos em memória.

<a id="junit"></a>
## Colete relatórios JUnit XML na CI

Use `run --format junit` para gerar um relatório XML na saída padrão.
Os diagnósticos continuam na saída de erro. O padrão é `--format text`.
Experimente com o binário e o serviço do [exemplo de saúde](#health).

```sh
reports=$(mktemp -d)
(
  cd examples/http
  unset STEPPORT_HTTPCLIENT__BASEURL
  export EXAMPLE_URL=http://127.0.0.1:9090
  "$bin/stepport" run --format junit > "$reports/health.xml"
)
```

Espere um caso aprovado com o nome `features/health.feature:3`. No
[exemplo de pagamento](#payment), adicione `--format junit` antes de `--tags`
e redirecione a saída padrão para um novo arquivo na mesma execução.
Executar o comando duas vezes pode criar dois pagamentos.

Configure a CI para coletar o relatório mesmo com o código de saída 1 e
preservar o código retornado pelo comando. A CLI escreve após a limpeza.
Uma falha de escrita pode deixar o XML incompleto. Descarte a saída parcial
e confira o estado do serviço antes de tentar novamente. Opções ou seleções
por linha inválidas retornam 2 sem relatório.

O [relatório de exemplo](../../spec/junit.xml) ilustra uma falha hipotética
em P02 após o sucesso de P01. Cada cenário selecionado aparece uma vez na
suíte `StepPort`, identificado pelo caminho da feature e pela linha.
Em Scenario Outlines, vale a linha da tabela de Examples. Os tempos estão
em segundos. Mantenha os caminhos livres de segredos. O relatório omite
tags, nomes de cenários, textos de steps, corpos de mensagens e erros brutos.

| Resultado | XML |
|---|---|
| Sucesso | Um `testcase` sem elementos filhos |
| Falha de step | `failure` com a localização e o ID do step |
| Cancelamento ou falha na limpeza | `error` incluindo eventual falha simultânea de step |
| Selecionado e não iniciado | `skipped` com duração zero |

Uma configuração inválida, uma feature inválida ou uma seleção vazia gera
um único erro `validation` antes de qualquer requisição. Uma falha fora dos
hooks de cenário pode acrescentar um erro `execution`. Cenários excluídos
pelo filtro ficam fora do relatório.

<a id="details"></a>
## Diagnostique uma falha

Use a CLI [compilada nesta revisão](steps.md#cli). A v0.5.0 publicada
é anterior a `--details`. Use a opção já na **primeira** execução para
preservar as evidências sem repetir um pagamento. No [exemplo de saúde](#health),
o comando funciona com os dois formatos de saída.

```sh
stepport run --details --format junit
```

Em caso de saída 1, leia o objeto JSON enviado a stderr. Com JUnit, o
mesmo JSON aparece na mensagem e no texto do elemento de falha ou erro.
Quando o teste passa, a CLI mantém o resumo ou XML habitual. Sem a opção,
as saídas continuam iguais.

Suponha que um pagamento esperasse 201 e recebesse 503. Uma asserção de
status na linha 4 do Background pode falhar para a linha 9 de Examples.

```json
{"file":"payments.feature","line":4,"examples_row":9,"step":"httpclient.status","operation":"compare response status","category":"mismatch","expected":201,"actual":503,"unit":"status","relation":"exactly","hint":"Check the selected response and the service's expected status."}
```

| Categoria | Próxima ação |
|---|---|
| `configuration`, `validation` | Confira o YAML, as sobrescritas de ambiente, os caminhos, as tags e a sintaxe da feature. |
| `unknown_step`, `argument` | [Consulte o padrão e o exemplo](steps.md#cli), incluindo a tabela ou Doc String. |
| `unresolved_reference` | Execute [check --strict](check.md#strict) e confira aliases, fixtures e a ordem das capturas. |
| `transport` | Verifique a conexão e os limites de tempo. Um 503 recebido é uma resposta HTTP. |
| `selection` | Verifique se existe uma resposta com o nome ou uma tentativa com o número indicado. |
| `unavailable` | Confira se o provedor registrou os tempos ou bytes. Uma medição ausente não comprova um valor zero. |
| `mismatch` | Compare os números na unidade informada e confira a operação selecionada. |
| `step`, `execution`, `cleanup`, `output` | Siga a orientação. Verifique a limpeza e o destino do relatório antes de repetir. |

Status, contagens de bytes e de chamadas e limites de tempo podem incluir
`expected`, `actual`, `unit` e `relation`. Durações do cliente usam
nanossegundos (`ns`). Para `httpmock.spacingMaximum`, 36 esperados e 159
observados em `ms` indicam que o segundo início ultrapassou o intervalo
permitido no relógio do provedor. [Confira as duas tentativas](steps.md#spacing)
antes de mudar o limite.

A CLI omite campos sem evidências. As [falhas intencionais](../../spec/diagnostics.json)
ilustram esse limite. P25 identifica uma referência a uma fixture, P26
oculta os dois valores monetários e P27 informa 201 e 401 sem o token.
Mantenha credenciais fora dos caminhos das features. A CLI omite valores
de argumentos, nomes de cenários, headers, corpos e mensagens de erros
internos. Se também ocorrer cancelamento, falha de limpeza ou erro de
gravação, a saída de erro inclui `cancelled`, `cleanup_failed` ou
`output_failed`. Verifique se o XML ficou incompleto em caso de falha de gravação.

<a id="contract"></a>
## Selecione cenários e trate falhas

`run` usa a mesma [configuração, caminhos e expressões de tags](check.md#selection)
de `check`. Informe as opções antes dos caminhos. Os padrões são `stepport.yaml`,
`features/` e `~@expected-failure`. A opção `--tags` substitui o filtro.
Evite caminhos sobrepostos. Se caminhos diferentes selecionarem o mesmo
arquivo de feature, o comando falhará antes de enviar qualquer requisição.
Use tags para selecionar um cenário. O comando rejeita `arquivo:linha` para
evitar a execução de cenários adicionais quando o Godog lê da memória as
features validadas.

O comando verifica toda a seleção antes de enviar requisições e executa
o conteúdo validado das features em sequência, no modo estrito. Resolve
fixtures e placeholders durante a execução. Para na primeira falha.
Uma interrupção ou SIGTERM cancela a operação ativa e permite a limpeza.
Use uma [suíte Go](core.md#existing) para steps personalizados e o
[executor de pagamentos](payments.md#run) para verificar falhas intencionais
e todos os ambientes de teste. Na CLI, mesmo uma falha esperada retorna erro.

| Código | Significado |
|---|---|
| 0 | Todos os cenários selecionados passaram ou foi solicitada ajuda. |
| 1 | Houve falha de validação, execução, limpeza ou escrita, ou a execução foi cancelada. |
| 2 | Comando, opções, expressão de tags ou seleção por linha inválidos. |
