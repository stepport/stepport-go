<a id="overview"></a>
# Leia streams HTTP um registro por vez

Use o [cliente HTTP](http-client.md) para ler um registro antes de concluir
um pagamento. Em [P49 e P51](../../acceptance/features/streams.feature), o
servidor retém o próximo registro até que outra requisição o libere. Um cliente
que espera pela resposta completa esgota o prazo antes de enviar essa requisição.
Execute os cenários com a [suíte de pagamentos](payments.md#run).

<a id="limits"></a>
## Abra, limite e feche um stream

A abertura consome os cabeçalhos, cookies e parâmetros de consulta pendentes.
Use um endpoint GET ou um destino GET direto. O StepPort usa uma nova conexão
HTTP/1.x com o transporte padrão de Go e desativa redirecionamentos e novas
tentativas automáticas. A resposta deve ter status 200 e o tipo de mídia do
formato escolhido. O stream tem um nome próprio no cenário. Use até 32 nomes
distintos e nunca os reutilize, mesmo após um cancelamento. Reserve os nomes
de requisição para envios com resposta em memória. A abertura limpa a resposta
e a tentativa selecionadas, preservando as respostas nomeadas e o histórico.

Especifique cada opção uma vez em uma tabela com `name` e `value`. Durações
e contagens devem ser positivas. Os limites de bytes e registros só podem
ser reduzidos.

| Opção | Padrão | Significado |
| --- | --- | --- |
| `format` | Obrigatório | `sse` para `text/event-stream` ou `ndjson` para `application/x-ndjson` |
| `total` | 1 minuto | Operação inteira, também limitada pelo prazo HTTP configurado e pelo contexto do chamador |
| `first` | 5 segundos | Da abertura até o primeiro registro completo ou o fim do stream |
| `idle` | 5 segundos | Da leitura de um registro até o próximo ou o fim do stream, incluindo passos intermediários |
| `bytes` | 8 MiB | Bytes do corpo expostos pelo transporte, incluindo delimitadores e sinais de atividade |
| `recordBytes` | 64 KiB | Uma linha NDJSON ou um bloco SSE, excluindo as quebras de linha |
| `records` | 1000 | Número máximo de registros lógicos |

A leitura ocorre sob demanda. O analisador mantém um buffer de leitura de
4 KiB, o registro atual e o ID de SSE. Pode inspecionar um byte extra para
detectar excesso. A verificação de um campo exige um único resultado JSONPath
e o compara com um literal ou uma variável. Várias verificações do mesmo
registro preservam a posição do stream. Divergências identificam o registro
e o seletor sem imprimir os dados. Evite segredos no texto dos cenários e
nos seletores.

Verifique a contagem com `should end after` para exigir o fim do stream,
fechar o corpo e disponibilizar os trailers. Use o cancelamento para parar
antes do fim. Cabeçalhos e trailers exigem um único valor correspondente.
O cancelamento não comprova a conclusão. O StepPort também fecha streams
abertos na limpeza do cenário após sucesso ou falha. O contexto do chamador
e os prazos interrompem leituras bloqueadas.

<a id="current"></a>
## Inspecione o evento atual

Cada stream nomeado começa sem um registro atual. O step `I read the next SSE event`
aguarda um evento completo e armazena juntos o tipo, o ID e os dados JSON.
Confira `event type`, `event ID` e os valores de cada `field` em qualquer ordem,
quantas vezes precisar. As verificações de tipo e ID comparam strings exatas
após a expansão de variáveis. Use o mesmo step `field` para NDJSON. Apenas SSE
tem metadados de evento.

Ler outro stream ou enviar uma requisição mantém o registro atual. As verificações
preservam a resposta HTTP selecionada e o prazo de inatividade, sem ler mais
bytes nem enviar requisições. Ler o próximo evento substitui o atual.
Encerrar ou cancelar o stream descarta o registro.

O step combinado de P50 continua lendo um evento e verificando os dois atributos.

```gherkin
Then HTTP stream "progress" should deliver event "payment" with ID "${customerId}-1"
```

Para migrar, substitua essa linha pelos três steps de P49 a seguir. Usar as
duas formas para o mesmo evento faria o StepPort tentar ler duas vezes.

```gherkin
When I read the next SSE event from HTTP stream "progress"
Then HTTP stream "progress" event type should equal "payment"
And HTTP stream "progress" event ID should equal "${customerId}-1"
```

<a id="sse"></a>
## Acompanhe e retome eventos de pagamento

P49 primeiro habilita os mocks de cliente e banco e prepara um pagamento
com um POST da fixture ao endpoint de progresso do escopo. Verifique o evento
pendente antes de liberar a autorização.

```gherkin
When I open HTTP stream "progress" to "GET /test/progress/${customerId}"
  | name        | value |
  | format      | sse   |
  | total       | 5s    |
  | first       | 2s    |
  | idle        | 3s    |
  | bytes       | 2048  |
  | recordBytes | 256   |
  | records     | 3     |
Then HTTP stream "progress" header "Content-Type" should equal "text/event-stream"
When I read the next SSE event from HTTP stream "progress"
Then HTTP stream "progress" event type should equal "payment"
And HTTP stream "progress" event ID should equal "${customerId}-1"
And HTTP stream "progress" field "$.status" should equal "PENDING"
And HTTP stream "progress" field "$.label" should equal "café"
And the HTTP mock "authorize-payment" should not have been called
When I send an HTTP request to "PUT /test/progress/${customerId}"
Then the HTTP response status should be 201
And I save the HTTP response field "$.id" as "paymentId"
And HTTP stream "progress" event ID should equal "${customerId}-1"
And HTTP stream "progress" field "$.status" should equal "PENDING"
When I read the next SSE event from HTTP stream "progress"
Then HTTP stream "progress" event type should equal "payment"
And HTTP stream "progress" event ID should equal "${customerId}-2"
And HTTP stream "progress" field "$.status" should equal "PROCESSING"
When I read the next SSE event from HTTP stream "progress"
Then HTTP stream "progress" event type should equal "payment"
And HTTP stream "progress" event ID should equal "${customerId}-3"
And HTTP stream "progress" field "$.status" should equal "AUTHORIZED"
And HTTP stream "progress" should end after 3 records
```

O analisador de SSE aceita UTF-8 dividido entre leituras, um BOM inicial, LF,
CRLF ou CR e vários eventos em uma única leitura. Uma linha em branco dispara
um evento com dados. O tipo padrão é `message`. O último ID permanece até
ser alterado. Confira o ID esperado em cada posição para detectar repetições,
lacunas ou eventos fora de ordem. O leitor aceita IDs repetidos. Campos de
dados consecutivos são unidos com LF e devem formar um valor JSON. Comentários
de atividade não geram registros nem prorrogam os prazos. O último bloco
incompleto é descartado. Tentar ler esse evento causa uma falha por fim
inesperado do stream. Interrupções do transporte ainda causam falha.

P50 desconecta após conferir o primeiro ID e faz uma nova assinatura com esse
ID em `Last-Event-ID`. O serviço retoma a partir do próximo ID. O campo
`retry` não dispara uma reconexão. Ambos os cenários verificam uma única
autorização no histórico do mock. O [teste de aceitação](../../acceptance/streams_test.go)
faz um GET separado com o ID do evento final e espera 204.

```gherkin
When I cancel HTTP stream "progress"
And I set the HTTP request headers
  | name          | value           |
  | Last-Event-ID | ${customerId}-1 |
And I open HTTP stream "resumed" to "GET /test/progress/${customerId}"
  | name    | value |
  | format  | sse   |
  | records | 2     |
Then the HTTP mock "authorize-payment" should not have been called
When I send an HTTP request to "PUT /test/progress/${customerId}"
Then the HTTP response status should be 201
And I save the HTTP response field "$.id" as "paymentId"
When I read the next SSE event from HTTP stream "resumed"
Then HTTP stream "resumed" event ID should equal "${customerId}-2"
And HTTP stream "resumed" event type should equal "payment"
And HTTP stream "resumed" field "$.status" should equal "PROCESSING"
When I read the next SSE event from HTTP stream "resumed"
Then HTTP stream "resumed" event ID should equal "${customerId}-3"
And HTTP stream "resumed" event type should equal "payment"
And HTTP stream "resumed" field "$.status" should equal "AUTHORIZED"
And HTTP stream "resumed" should end after 2 records
And the HTTP mock "authorize-payment" should have been called once
```

<a id="ndjson"></a>
## Verifique registros e trailers da exportação

P51 verifica a primeira linha enquanto o restante da exportação está bloqueado.

```gherkin
Given I generate a UUID as "scope"
When I open HTTP stream "export" to "GET /test/exports/${scope}?format=ndjson&gate=true"
  | name    | value  |
  | format  | ndjson |
  | first   | 2s     |
  | records | 3      |
Then HTTP stream "export" header "Content-Type" should equal "application/x-ndjson"
When I read the next NDJSON record from HTTP stream "export"
Then HTTP stream "export" field "$.id" should equal "pay-1"
And HTTP stream "export" field "$.label" should equal "café"
When I send an HTTP request to "PUT /test/exports/${scope}"
Then the HTTP response status should be 204
And HTTP stream "export" field "$.id" should equal "pay-1"
When I read the next NDJSON record from HTTP stream "export"
Then HTTP stream "export" field "$.id" should equal "pay-2"
And HTTP stream "export" field "$.status" should equal "DECLINED"
When I read the next NDJSON record from HTTP stream "export"
Then HTTP stream "export" field "$.id" should equal "pay-3"
And HTTP stream "export" field "$.status" should equal "AUTHORIZED"
And HTTP stream "export" should end after 3 records
And HTTP stream "export" trailer "X-Record-Count" should equal "3"
```

Linhas vazias são ignoradas. Cada outra linha deve conter um valor JSON
completo em UTF-8. São aceitos LF, CRLF e um último registro válido sem
quebra de linha. Um CR isolado, uma linha só com espaços, JSON inválido ou
um registro truncado causam falha. P52 mantém a primeira exportação aberta
enquanto lê outra com filtro. Confere se cada stream preserva seu próprio
registro e cancela apenas a exportação inacabada. P53 usa uma resposta em
memória e [uma fixture CSV exata](../../acceptance/fixtures/responses/export.txt)
com quebras LF.
P54 verifica zero registros e um trailer de valor zero. Consulte os
[casos portáveis de streams](../../spec/http-streams.json) e a
[verificação de exportação interrompida](../../acceptance/streams_test.go).
