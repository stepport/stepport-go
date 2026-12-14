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

Inicie um [ambiente novo do Playground](https://github.com/stepport/stepport-playground/blob/3ee229c63bd27c3c7e0066c0e28000aac178fbc0/docs/pt-BR/index.md#run)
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
| 1 | Houve falha de validação, execução ou limpeza, ou a execução foi cancelada. |
| 2 | Comando, opções, expressão de tags ou seleção por linha inválidos. |
