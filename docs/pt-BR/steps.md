<a id="overview"></a>
# Escolha um step por tarefa

Comece pela pergunta que seu teste precisa responder. Para [rodar o primeiro cenário](getting-started.md)
basta enviar a requisição e conferir o status e o corpo. Em um pagamento, talvez você queira saber
se [o banco recebeu tráfego inesperado](#provider), se [uma notificação foi duplicada](#window)
ou se [a aplicação repetiu uma consulta cedo demais](#spacing).

Cada linha mostra o ID do step e um exemplo em inglês. Após a palavra-chave do Gherkin,
use o texto do exemplo. Expanda o step abaixo da tabela para copiar a Data Table
ou a Doc String completa. Para ver a preparação do cenário, abra o link e procure
a tag **P** indicada na feature. No [VS Code](snippets.md), use
`sp-` e troque o ponto do ID por um hífen. Consulte os [padrões](../../spec/steps.json)
e as [regras de escrita](design.md#grammar) ao trocar os argumentos.

A CLI começa com 99 steps integrados. Adicione os de [persistência](#storage),
[mensageria](#messaging) e [S3](#objects) para uso offline. Registre as extensões e os
[steps personalizados](core.md#existing) na suíte Go.

- [Requisições essenciais](#essential)
- [Testes de componentes](#component)
- [Confiabilidade](#reliability)
- [HTTP especializado](#specialized)
- [Redis e PostgreSQL](#storage)
- [RabbitMQ](#messaging)
- [AWS S3](#objects)

<a id="cli"></a>
## Pesquise pelo terminal

Use uma CLI compilada a partir desta revisão. A v0.5.0 publicada é anterior
ao comando `steps`. Por exemplo, execute `go install ./cmd/stepport` na raiz
do repositório com Go 1.26.12 ou um patch 1.26 mais recente e inclua o
diretório de binários do Go no PATH. A instalação pode baixar dependências.
Depois de instalar, use os comandos offline em qualquer diretório, mesmo
sem uma cópia do repositório ou um arquivo de configuração.

```sh
stepport steps --help
stepport steps
stepport steps retry
stepport steps response time
stepport steps duplicate notifications
stepport steps --family window
stepport steps --id httpmock.windowExact
stepport steps httpclient.headers
```

Use palavras em inglês em qualquer ordem. Cada palavra deve corresponder
a parte de um ID, família, palavra-chave, padrão, objetivo ou [prefixo de
snippet](snippets.md#format). A busca ignora maiúsculas e minúsculas e mostra
**todos** os resultados na ordem do guia. Por exemplo, compare o status da
tentativa com o [intervalo entre tentativas](#spacing) ou o [tempo total da
resposta](#total) com o [tempo até o primeiro byte do corpo](#phase-time).

Para consultar diretamente uma família ou um step, use o nome da família
ou o ID exato, respeitando maiúsculas e minúsculas. O ID funciona com ou
sem `--id`. Copie o exemplo após uma palavra-chave do Gherkin, incluindo
a tabela ou Doc String, se houver. Confira as instruções da família antes.
Um step pode depender de um mock configurado, de uma resposta selecionada
ou de uma captura anterior.

Para detectar uma notificação duplicada, ative o mock antes da ação.
As três verificações contam chamadas desde a ativação.

| Pergunta | Step | Quando pode passar |
|---|---|---|
| Chegou uma única vez até agora? | [httpmock.once](#count) | Na leitura imediata |
| Chegou dentro do prazo? | [httpmock.eventually](#arrival) | Na primeira chamada observada |
| Chegou exatamente uma vez durante toda a janela? | [httpmock.windowExact](#window) | Na leitura final, ao término da janela |

O comando retorna 0 para resultados ou ajuda, 1 para busca sem resultados,
ID ou família desconhecidos ou erro de saída e 2 para argumentos inválidos.
Os diagnósticos vão para a saída de erro sem repetir a consulta.

<a id="storage"></a>
## Escolha uma verificação de persistência

Use a [CLI desta revisão](#cli). A opção `--catalogue` surgiu após a v0.6.0.
Informe um nome ou os dois, sem repetir. Use `--id` para copiar um exemplo
completo e identificar o registro necessário em Go.

```sh
stepport steps --catalogue redis --family cache
stepport steps --catalogue postgresql --family query
stepport steps --catalogue redis,postgresql --id redis.waitMatch
stepport steps --catalogue redis --catalogue postgresql --id postgresql.rows
```

| Tarefa | Família | IDs dos steps |
|---|---|---|
| Conferir a repetição do pagamento e a expiração original | [cache](redis.md#read) | `redis.record` |
| Conferir ausência, presença ou conteúdo agora | [cache](redis.md#records) | `redis.absent`, `redis.present`, `redis.match` |
| Aguardar ausência, presença ou conteúdo | [cache](redis.md#wait) | `redis.waitAbsent`, `redis.waitPresent`, `redis.waitMatch` |
| Conferir uma linha ou o resultado completo | [query](postgresql.md#rows) | `postgresql.row`, `postgresql.rows` |
| Aguardar o resultado completo | [query](postgresql.md#rows) | `postgresql.wait` |
| Salvar um campo do último valor verificado sem repetir a leitura | cache ou query | `redis.capture`, `postgresql.capture` |

Use a mesma seleção para [snippets](snippets.md#storage) e
[verificações offline](check.md#storage). Execute a feature na
[suíte Go com os leitores registrados](persistence-adoption.md#prepare).

<a id="messaging"></a>
## Observe eventos ou envie um comando ao RabbitMQ

Use a [CLI desta revisão](#cli) para as cinco formas da família
`messaging`. A CLI v0.7.0 é anterior a este catálogo. Selecione cada nome
uma vez, usando vírgulas ou repetindo a opção. A ordem dos nomes não
altera o guia.

```sh
stepport steps --catalogue rabbitmq --family messaging
stepport steps --catalogue rabbitmq command
stepport steps --catalogue rabbitmq --id rabbitmq.capture
stepport steps --catalogue rabbitmq --catalogue redis,postgresql --id rabbitmq.send
```

| ID do step | Quando usar |
|---|---|
| `rabbitmq.observe` | Inicie um observador somente de leitura antes de disparar a ação. |
| `rabbitmq.match` | Aguarde uma entrega que corresponda à rota e à fixture do evento. Outras entregas também podem corresponder. |
| `rabbitmq.count` | Verifique a ausência ou detecte duplicatas durante toda a janela desde que o observador ficou pronto. |
| `rabbitmq.capture` | Salve um campo não nulo da única entrega verificada sem outra leitura. |
| `rabbitmq.send` | Publique um comando em um destino nomeado. Verifique o efeito no consumidor separadamente. |

Use os mesmos nomes nos [snippets](snippets.md#messaging) e nas
[verificações offline](check.md#messaging). Na [suíte Go](rabbitmq-adoption.md#overview),
registre `rabbitmq.New` para observações ou `rabbitmq.NewPublisher` para
comandos. Adicione `WithObserver` ao publicador para usar ambos.

<a id="objects"></a>
## Verifique um objeto do S3 pelo nome

Use a CLI desta revisão para consultar a família `objects` offline.

```sh
stepport steps --catalogue s3 --family objects
stepport steps --catalogue s3 aws digest
stepport steps --catalogue s3 --id s3.present
stepport steps --catalogue s3 --id s3.absent
stepport steps --catalogue s3 --id s3.match
stepport steps --catalogue s3 --id s3.waitMatch
stepport steps --catalogue s3 --id s3.capture
```

| ID do step | Exemplo | Cenário |
|---|---|---|
| `s3.present` | `the S3 object "report" should be present` | [P99](../../acceptance/s3/features/reports.feature) |
| `s3.absent` | `the S3 object "report" should be absent` | [P100, P101, P105](../../acceptance/s3/features/reports.feature) |
| `s3.absent` | `the S3 object "expiring" should be absent` | [P105](../../acceptance/s3/features/reports.feature) |
| `s3.match` | `the S3 object "report" should match "report.json"` | [P100, P104](../../acceptance/s3/features/reports.feature) |
| `s3.match` | `the S3 object "report" should match "populated.json"` | [P102](../../acceptance/s3/features/reports.feature) |
| `s3.match` | `the S3 object "next" should match "three.json"` | [P105](../../acceptance/s3/features/reports.feature) |
| `s3.waitMatch` | `the S3 object "report" should match "report.json" within "3s"` | [P103](../../acceptance/s3/features/reports.feature) |
| `s3.waitMatch` | `the S3 object "report" should match "populated.json" within "3s"` | [P105](../../acceptance/s3/features/reports.feature) |
| `s3.capture` | `I save the S3 object "report" field "$.body.id" as "objectReportId"` | [P104, P105](../../acceptance/s3/features/reports.feature) |
| `s3.capture` | `I save the S3 object "report" field "$.metadata['report-id']" as "metadataReportId"` | [P104](../../acceptance/s3/features/reports.feature) |

[Registre cada vínculo](s3.md#bindings) em Go. `s3.present`, `s3.absent`
e `s3.match` leem a chave exata uma vez. A ausência vale apenas para o instante da leitura.
Só [`s3.waitMatch`](s3.md#wait) repete a leitura após confirmar a ausência.
As duas [comparações](s3.md#match) conferem todos os campos da primeira
resposta completa. Após qualquer uma delas, a [captura](s3.md#capture)
salva um campo sem outra leitura. Use
`--catalogue s3` nos [snippets](snippets.md#objects) e nas
[verificações offline](check.md#objects).

<a id="essential"></a>
## Requisições essenciais

- [Enviar uma requisição](#send)
- [Preparar a próxima requisição](#options)
- [Verificar a resposta selecionada](#result)
- [Reutilizar um ID ou header](#values)

<a id="send"></a>
### Enviar uma requisição

Use um endpoint configurado ou um método e caminho. Use um arquivo para reaproveitar o corpo ou uma Doc String para mantê-lo na feature. O exemplo inline envia um valor zero de propósito para testar a rejeição. [Guia](http-client.md#overview)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Envie uma requisição sem corpo usando um endpoint ou informando o método e a URL.<br>`httpclient.send` | `I send an HTTP request to "GET /health"`<br>[P55](../../acceptance/features/downloads.feature) |
| Envie uma fixture usando um endpoint ou informando o método e a URL.<br>`httpclient.sendFile` | `I send an HTTP request to "create-payment" using "requests/payment.json"`<br>[P01](../../acceptance/features/authorization.feature) |
| Envie uma Doc String com tipo de mídia usando um endpoint ou informando o método e a URL.<br>`httpclient.sendInline` | `I send an HTTP request to "create-payment" with body`<br>[P05 · Doc String (json)](../../acceptance/features/validation.feature) |

<details>
<summary>httpclient.sendInline · Doc String (json)</summary>

```gherkin
When I send an HTTP request to "create-payment" with body
  """json
  {"customerId":"${customerId}","amount":0,"currency":"BRL"}
  """
```

</details>

Veja também · [Preparar a próxima requisição](#options) · [Verificar a resposta selecionada](#result)

<!-- /steps -->

<a id="options"></a>
### Preparar a próxima requisição

As opções valem para um envio. Um header removido fica ausente nesse envio mesmo quando há um valor padrão. Mantenha a ordem dos parâmetros de consulta repetidos. [Guia](http-client.md#options)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Defina os cabeçalhos da próxima requisição com uma tabela de nome e valor.<br>`httpclient.headers` | `I set the HTTP request headers`<br>[P29 · Tabela](../../acceptance/features/mocks.feature) |
| Omita um cabeçalho padrão no próximo envio.<br>`httpclient.removeHeader` | `I remove the HTTP request header "Authorization"`<br>[P67](../../acceptance/features/semantics.feature) |
| Informe um ou mais valores por parâmetro de consulta no próximo envio.<br>`httpclient.query` | `I set the HTTP request query parameters`<br>[P29 · Tabela](../../acceptance/features/mocks.feature) |
| Informe os cookies da próxima requisição em uma tabela de nome e valor.<br>`httpclient.cookies` | `I set the HTTP request cookies`<br>[P29 · Tabela](../../acceptance/features/mocks.feature) |

<details>
<summary>httpclient.headers · Tabela</summary>

```gherkin
And I set the HTTP request headers
  | name | value |
  | X-Channel | mobile |
```

</details>

<details>
<summary>httpclient.query · Tabela</summary>

```gherkin
And I set the HTTP request query parameters
  | name | value |
  | tag | payment |
  | tag | trial |
```

</details>

<details>
<summary>httpclient.cookies · Tabela</summary>

```gherkin
And I set the HTTP request cookies
  | name | value |
  | locale | pt-BR |
```

</details>

Veja também · [Enviar uma requisição](#send) · [Enviar um formulário e inspecionar as partes](#forms)

<!-- /steps -->

<a id="result"></a>
### Verificar a resposta selecionada

Confira primeiro o status. Compare um valor para verificar uma regra específica ou use uma fixture para o corpo inteiro. As verificações leem a resposta selecionada sem enviar outra requisição. [Guia](http-client.md#response)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Confira o status HTTP da resposta selecionada.<br>`httpclient.status` | `the HTTP response status should be 201`<br>[P01](../../acceptance/features/authorization.feature) |
| Compare o único valor de um cabeçalho da resposta.<br>`httpclient.header` | `the HTTP response header "Location" should equal "/health"`<br>[P22](../../acceptance/features/transport.feature) |
| Compare o único resultado de um JSONPath ou XPath com um literal ou placeholder.<br>`httpclient.field` | `the HTTP response field "$.status" should equal "DECLINED"`<br>[P02](../../acceptance/features/authorization.feature) |
| Compare o corpo estruturado ou textual da resposta selecionada com uma fixture.<br>`httpclient.body` | `the HTTP response body should match "responses/payment-created.json"`<br>[P01](../../acceptance/features/authorization.feature) |
| Exija que o corpo da resposta tenha zero bytes.<br>`httpclient.empty` | `the HTTP response body should be empty`<br>[P20](../../acceptance/features/lifecycle.feature) |

Veja também · [Voltar a uma resposta nomeada](#history) · [Medir o corpo da resposta](#response-size) · [Inspecionar headers repetidos e cookies](#metadata)

<!-- /steps -->

<a id="values"></a>
### Reutilizar um ID ou header

Gere um valor exclusivo para o cenário ou salve um campo ou header da resposta selecionada. Reutilize o valor com um placeholder como `${paymentId}`. [Guia](resources.md#expressions)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Salve um UUID de versão 4 no estado do cenário.<br>`context.uuid` | `I generate a UUID as "customerId"`<br>[P01](../../acceptance/features/authorization.feature) |
| Salve o único resultado de um JSONPath ou XPath no estado do cenário.<br>`httpclient.save` | `I save the HTTP response field "$.id" as "paymentId"`<br>[P01](../../acceptance/features/authorization.feature) |
| Salve o único valor de um cabeçalho da resposta selecionada sem alterar os padrões da requisição.<br>`httpclient.saveHeader` | `I save the HTTP response header "ETag" as "validator"`<br>[P77](../../acceptance/features/concurrency.feature) |

Veja também · [Verificar a resposta selecionada](#result) · [Capturar dados de uma requisição filtrada](#capture)

<!-- /steps -->

<a id="component"></a>
## Testes de componentes

- [Voltar a uma resposta nomeada](#history)
- [Preparar uma dependência](#mocks)
- [Contar chamadas agora](#count)
- [Inspecionar uma única requisição](#one)
- [Verificar todas as requisições enviadas](#every)
- [Capturar dados de uma requisição filtrada](#capture)
- [Detectar tráfego na rota errada](#provider)

<a id="history"></a>
### Voltar a uma resposta nomeada

Nomeie a requisição antes de enviá-la. Confira o status pelo nome para continuar usando a resposta ativa. Selecione a resposta salva para inspecionar suas outras propriedades. Nenhuma dessas operações envia outra requisição. [Guia](http-client.md#selection)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Dê um nome exclusivo à próxima requisição.<br>`httpclient.name` | `I name the next HTTP request "health"`<br>[P55](../../acceptance/features/downloads.feature) |
| Selecione a resposta de uma requisição concluída pelo nome atribuído no cenário.<br>`httpclient.select` | `I select the HTTP response for "health"`<br>[P55](../../acceptance/features/downloads.feature) |
| Confira o status de uma resposta nomeada sem trocar a seleção nem enviar outra requisição.<br>`httpclient.namedStatus` | `the HTTP response status for "submission" should be 202`<br>[P71](../../acceptance/features/reports.feature) |

Veja também · [Verificar a resposta selecionada](#result) · [Verificar todas as páginas de um resultado](#pages) · [Aguardar um relatório assíncrono](#reports) · [Comparar requisições concorrentes](#concurrent)

<!-- /steps -->

<a id="mocks"></a>
### Preparar uma dependência

Ative um mock configurado, forneça a resposta ou defina a interação inteira. A resposta inline abaixo contém JSON malformado de propósito. Confira separadamente a requisição enviada pela aplicação. [Guia](http-mock.md#routing)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Ative um mock configurado para este cenário.<br>`httpmock.enable` | `the HTTP mock "get-customer" is enabled`<br>[P01](../../acceptance/features/authorization.feature) |
| Defina a resposta de uma requisição configurada em uma Doc String.<br>`httpmock.enableInline` | `the HTTP mock "broken-bank" is enabled with response`<br>[P13 · Doc String (json)](../../acceptance/features/resilience.feature) |
| Ative um mock completo definido em uma Doc String JSON ou YAML.<br>`httpmock.define` | `the HTTP mock "probe" is enabled with definition`<br>[P29 · Doc String (yaml)](../../acceptance/features/mocks.feature) |

<details>
<summary>httpmock.enableInline · Doc String (json)</summary>

```gherkin
And the HTTP mock "broken-bank" is enabled with response
  """json
  {"status":200,"headers":{"Content-Type":"application/json"},"bodyText":"{"}
  """
```

</details>

<details>
<summary>httpmock.define · Doc String (yaml)</summary>

```gherkin
And the HTTP mock "probe" is enabled with definition
  """yaml
  provider: bank
  request:
    method: POST
    path: "/probe/${customerId}"
    headers: {X-Channel: mobile}
    cookies: {locale: pt-BR}
    query: {tag: trial}
    json: {amount: 1250, customerId: "${customerId}"}
  response:
    status: 201
    headers: {X-Receipt: "${customerId}"}
    cookies: {region: BR}
    json: {acceptedAmount: 1250}
  """
```

</details>

Veja também · [Contar chamadas agora](#count) · [Detectar tráfego na rota errada](#provider)

<!-- /steps -->

<a id="count"></a>
### Contar chamadas agora

Use `call count should equal` para qualquer inteiro não negativo, inclusive zero. A forma negativa, `once` e `times` (duas ou mais) também contam as chamadas desde a ativação em uma única leitura. Use uma janela para detectar uma duplicata posterior. [Guia](http-observations.md#counts)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Confira se o mock ativo não atendeu nenhuma requisição até agora.<br>`httpmock.none` | `the HTTP mock "authorize-payment" should not have been called`<br>[P03](../../acceptance/features/authorization.feature) |
| Confira se o mock ativo atendeu exatamente uma requisição.<br>`httpmock.once` | `the HTTP mock "authorize-payment" should have been called once`<br>[P01](../../acceptance/features/authorization.feature) |
| Confira o número exato de requisições atendidas pelo mock ativo.<br>`httpmock.count` | `the HTTP mock "customer-recovers" should have been called 2 times`<br>[P10](../../acceptance/features/resilience.feature) |
| Confira a contagem atual de chamadas em uma única leitura, inclusive para zero e um.<br>`httpmock.countExact` | `the HTTP mock "authorize-payment" call count should equal 1`<br>[P69](../../acceptance/features/pages.feature) |

Veja também · [Detectar uma duplicata tardia](#window) · [Aguardar uma chamada ou um período sem chamadas](#arrival) · [Detectar tráfego na rota errada](#provider)

<!-- /steps -->

<a id="one"></a>
### Inspecionar uma única requisição

Cada verificação exige exatamente uma chamada ao mock ativo. Duas chamadas correspondentes causam falha mesmo com conteúdo idêntico. [Guia](http-mock.md#inspection)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Compare o único valor de um cabeçalho da única requisição registrada.<br>`httpmock.header` | `the HTTP mock "authorize-payment" request header "X-Correlation-ID" should equal "${traceId}"`<br>[P04](../../acceptance/features/authorization.feature) |
| Compare o único resultado de um JSONPath ou XPath na única requisição registrada.<br>`httpmock.field` | `the HTTP mock "authorize-payment" request field "$.customerId" should equal "${customerId}"`<br>[P04](../../acceptance/features/authorization.feature) |
| Compare a única requisição registrada com uma fixture JSON ou YAML.<br>`httpmock.request` | `the HTTP mock "probe" request should match "requests/bank-probe.yaml"`<br>[P29](../../acceptance/features/mocks.feature) |
| Salve o único resultado de um JSONPath ou XPath na única requisição registrada.<br>`httpmock.save` | `I save the HTTP mock "probe" request field "$.amount" as "capturedAmount"`<br>[P29](../../acceptance/features/mocks.feature) |

Veja também · [Verificar todas as requisições enviadas](#every) · [Capturar dados de uma requisição filtrada](#capture) · [Contar chamadas agora](#count)

<!-- /steps -->

<a id="every"></a>
### Verificar todas as requisições enviadas

Exija pelo menos uma chamada e confira cada requisição atendida pelo mock. Uma fixture pode verificar vários headers de uma vez. Confira o total exato separadamente. [Guia](http-observations.md#attempts)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Exija que cada requisição ao mock tenha um único valor para o cabeçalho, idêntico ao esperado.<br>`httpmock.everyHeader` | `every request to HTTP mock "customer-recovers" should have header "X-Correlation-ID" equal to "${traceId}"`<br>[P10](../../acceptance/features/resilience.feature) |
| Confira se o cabeçalho está ausente em todas as requisições ao mock.<br>`httpmock.omitHeader` | `every request to HTTP mock "customer-recovers" should omit header "Authorization"`<br>[P10](../../acceptance/features/resilience.feature) |
| Compare cada requisição ao mock com uma fixture JSON ou YAML.<br>`httpmock.everyRequest` | `every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"`<br>[P10](../../acceptance/features/resilience.feature) |

Veja também · [Inspecionar uma única requisição](#one) · [Contar chamadas agora](#count) · [Inspecionar uma tentativa específica](#attempts)

<!-- /steps -->

<a id="capture"></a>
### Capturar dados de uma requisição filtrada

A fixture deve selecionar exatamente uma requisição. Cada captura faz sua própria seleção. A ausência de correspondência ou uma seleção ambígua causa falha. [Guia](http-observations.md#attempts)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Salve o único valor de um cabeçalho da única requisição que corresponde à fixture.<br>`httpmock.saveHeaderMatching` | `I save header "X-Channel" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "capturedChannel"`<br>[P29](../../acceptance/features/mocks.feature) |
| Salve o único resultado de um JSONPath ou XPath na única requisição que corresponde à fixture.<br>`httpmock.saveFieldMatching` | `I save field "$.amount" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selectedAmount"`<br>[P29](../../acceptance/features/mocks.feature) |

Veja também · [Inspecionar uma única requisição](#one) · [Reutilizar um ID ou header](#values)

<!-- /steps -->

<a id="provider"></a>
### Detectar tráfego na rota errada

Inicie a observação antes da ação. Qualquer nova requisição quebra o silêncio, mesmo na rota errada. Já a verificação de correspondência passa se todas as novas requisições encontrarem um mapeamento ou se nenhuma chegar. Para exigir que só o mock indicado tenha atendido, é preciso haver tráfego. [Guia](http-observations.md#scope)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Registre o conjunto inicial de todas as requisições de um provider dedicado.<br>`httpmock.observe` | `I start observing HTTP provider "bank"`<br>[P04](../../acceptance/features/authorization.feature) |
| Confira se não houve novas requisições desde o início da observação.<br>`httpmock.silent` | `the HTTP provider "bank" should have received no requests`<br>[P71](../../acceptance/features/reports.feature) |
| Exija que cada nova requisição corresponda a algum mapeamento.<br>`httpmock.matched` | `the HTTP provider "bank" should have no unmatched requests`<br>[P04](../../acceptance/features/authorization.feature) |
| Exija uma ou mais requisições novas, todas atendidas pelo mock indicado.<br>`httpmock.only` | `the HTTP provider "bank" should have served only HTTP mock "authorize-payment"`<br>[P04](../../acceptance/features/authorization.feature) |

Veja também · [Contar chamadas agora](#count) · [Verificar todas as requisições enviadas](#every)

<!-- /steps -->

<a id="reliability"></a>
## Confiabilidade

- [Aguardar uma chamada ou um período sem chamadas](#arrival)
- [Detectar uma duplicata tardia](#window)
- [Inspecionar uma tentativa específica](#attempts)
- [Medir o corpo da resposta](#response-size)
- [Medir uma requisição registrada](#request-size)
- [Limitar o tempo total da resposta](#total)
- [Localizar uma fase lenta da resposta](#phase-time)
- [Medir o tempo de serviço no provider](#service-time)
- [Medir o intervalo entre inícios de tentativas](#spacing)
- [Verificar uma falha de transporte no cliente](#transport)

<a id="arrival"></a>
### Aguardar uma chamada ou um período sem chamadas

As chamadas contam desde a ativação. Uma chamada visível pode encerrar a espera positiva imediatamente. A ausência de chamadas exige a duração inteira. Nenhuma verificação repete a ação. [Guia](http-mock.md#waiting)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Aguarde até observar pelo menos uma chamada desde a ativação do mock.<br>`httpmock.eventually` | `the HTTP mock "notify-customer" should receive a call within "2s"`<br>[P14](../../acceptance/features/notifications.feature) |
| Exija zero chamadas desde a ativação do mock até o fim da janela de observação.<br>`httpmock.never` | `the HTTP mock "notify-customer" should receive no calls for "2s"`<br>[P15](../../acceptance/features/notifications.feature) |

Veja também · [Detectar uma duplicata tardia](#window) · [Contar chamadas agora](#count)

<!-- /steps -->

<a id="window"></a>
### Detectar uma duplicata tardia

Para detectar uma segunda notificação, exija exatamente uma chamada ao longo de uma janela. Cada step inicia sua própria janela de duração positiva e conta desde a ativação. O total exato e o máximo exigem a janela inteira para passar. O mínimo pode passar antes. Os limites são inclusivos. [Guia](http-observations.md#windows)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Exija o número exato de chamadas desde a ativação do mock até a leitura final.<br>`httpmock.windowExact` | `the HTTP mock "notify-customer" call count over "2s" should equal 1`<br>[P14](../../acceptance/features/notifications.feature) |
| Encerre a espera ao observar o mínimo de chamadas desde a ativação do mock.<br>`httpmock.windowMinimum` | `the HTTP mock "notify-customer" call count over "2s" should be at least 1`<br>[P14](../../acceptance/features/notifications.feature) |
| Confira se o total de chamadas desde a ativação do mock até a leitura final não supera o limite.<br>`httpmock.windowMaximum` | `the HTTP mock "notify-customer" call count over "2s" should be at most 0`<br>[P15](../../acceptance/features/notifications.feature) |

Veja também · [Contar chamadas agora](#count) · [Aguardar uma chamada ou um período sem chamadas](#arrival)

<!-- /steps -->

<a id="attempts"></a>
### Inspecionar uma tentativa específica

Numere as tentativas a partir de um pela ordem observada. Confira a resposta registrada separadamente do resultado da aplicação. Para dois mocks do mesmo provider, todas as chamadas ao primeiro devem terminar antes de começar a primeira chamada ao segundo. [Guia](http-observations.md#order)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Compare a requisição de uma tentativa com uma fixture JSON ou YAML.<br>`httpmock.attemptRequest` | `the HTTP mock "customer-recovers" attempt 2 request should match "requests/customer-lookup.yaml"`<br>[P10](../../acceptance/features/resilience.feature) |
| Confira o status registrado para uma tentativa. A contagem começa em 1.<br>`httpmock.attemptStatus` | `the HTTP mock "customer-recovers" attempt 1 should have recorded status 503`<br>[P10](../../acceptance/features/resilience.feature) |
| Confira o único valor de um cabeçalho da resposta registrada para a tentativa.<br>`httpmock.attemptHeader` | `the HTTP mock "customer-recovers" attempt 2 should have recorded header "Content-Type" equal to "application/json"`<br>[P10](../../acceptance/features/resilience.feature) |
| Compare o corpo da resposta registrada para uma tentativa com uma fixture.<br>`httpmock.attemptBody` | `the HTTP mock "customer-recovers" attempt 2 recorded body should match "responses/customer.json"`<br>[P10](../../acceptance/features/resilience.feature) |
| Confira a falha de transporte registrada para uma tentativa.<br>`httpmock.attemptFault` | `the HTTP mock "broken-bank" attempt 1 should have recorded fault "emptyResponse"`<br>[P32](../../acceptance/features/resilience.feature) |
| Exija que todas as chamadas ao primeiro mock precedam todas as chamadas ao segundo no mesmo provider.<br>`httpmock.before` | `the HTTP mock "probe" should have been called before HTTP mock "receipt"`<br>[P29](../../acceptance/features/mocks.feature) |

Veja também · [Verificar todas as requisições enviadas](#every) · [Medir o tempo de serviço no provider](#service-time) · [Medir o intervalo entre inícios de tentativas](#spacing) · [Verificar uma falha de transporte no cliente](#transport)

<!-- /steps -->

<a id="response-size"></a>
### Medir o corpo da resposta

Use a quantidade exata de bytes ou um mínimo ou máximo inclusivo na resposta selecionada. Conte os bytes do corpo lidos pelo cliente. Com descompressão automática, o total pode diferir de Content-Length. [Guia](http-measurements.md#client)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Confira o número exato de bytes do corpo da resposta lidos pelo cliente.<br>`httpclient.size` | `the HTTP response body should be 5 bytes`<br>[P33](../../acceptance/features/transport.feature) |
| Confira se o corpo da resposta selecionada tem pelo menos o número de bytes indicado.<br>`httpclient.sizeMinimum` | `the HTTP response body should be at least 4 bytes`<br>[P33](../../acceptance/features/transport.feature) |
| Confira se o corpo da resposta selecionada tem no máximo o número de bytes indicado.<br>`httpclient.sizeMaximum` | `the HTTP response body should be at most 4 bytes`<br>[P33](../../acceptance/features/transport.feature) |

Veja também · [Medir uma requisição registrada](#request-size) · [Verificar um download binário](#downloads) · [Verificar a resposta selecionada](#result)

<!-- /steps -->

<a id="request-size"></a>
### Medir uma requisição registrada

Escolha a tentativa a partir de um. Compare os bytes do corpo capturado com um valor exato ou um mínimo ou máximo inclusivo. A falta de dados causa falha mesmo se o valor esperado for zero. [Guia](http-measurements.md#provider)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Confira o número exato de bytes do corpo da requisição capturados pelo provider.<br>`httpmock.attemptSize` | `the HTTP mock "probe" attempt 1 request body should be 67 bytes`<br>[P29](../../acceptance/features/mocks.feature) |
| Exija um número mínimo de bytes capturados do corpo da requisição.<br>`httpmock.attemptSizeMinimum` | `the HTTP mock "probe" attempt 1 request body should be at least 67 bytes`<br>[P29](../../acceptance/features/mocks.feature) |
| Confira se o número de bytes capturados do corpo da requisição não supera o limite.<br>`httpmock.attemptSizeMaximum` | `the HTTP mock "probe" attempt 1 request body should be at most 67 bytes`<br>[P29](../../acceptance/features/mocks.feature) |

Veja também · [Medir o corpo da resposta](#response-size) · [Inspecionar uma tentativa específica](#attempts)

<!-- /steps -->

<a id="total"></a>
### Limitar o tempo total da resposta

Use uma duração positiva como `2s` para o limite superior inclusivo até o fim da leitura do corpo da resposta selecionada. [Guia](http-measurements.md#client)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Confira o tempo total até o fim da leitura da resposta selecionada.<br>`httpclient.elapsed` | `the HTTP response time should be within "5s"`<br>[P28](../../acceptance/features/transport.feature) |

Veja também · [Localizar uma fase lenta da resposta](#phase-time) · [Verificar uma falha de transporte no cliente](#transport)

<!-- /steps -->

<a id="phase-time"></a>
### Localizar uma fase lenta da resposta

Compare a resposta selecionada com um mínimo ou máximo inclusivo usando uma duração não negativa como `250ms`. Escolha `first response byte`, `headers`, `first body byte`, `body read` ou `completion`. Só `body read` começa nos headers. A falta de amostra causa falha. [Guia](http-measurements.md#client)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Confira se o tempo até uma etapa da resposta ou a duração da leitura do corpo atinge o mínimo exigido.<br>`httpclient.timeMinimum` | `the HTTP response time for "first body byte" should be at least "300ms"`<br>[P34](../../acceptance/features/transport.feature) |
| Confira se o tempo até uma etapa da resposta ou a duração da leitura do corpo não supera o limite.<br>`httpclient.timeMaximum` | `the HTTP response time for "headers" should be at most "250ms"`<br>[P34](../../acceptance/features/transport.feature) |

Veja também · [Limitar o tempo total da resposta](#total) · [Medir o tempo de serviço no provider](#service-time)

<!-- /steps -->

<a id="service-time"></a>
### Medir o tempo de serviço no provider

Use a duração registrada de uma tentativa concluída, a partir da primeira. Os dois limites são inclusivos e aceitam milissegundos inteiros não negativos, como `50ms` ou `2s`. O atraso configurado por si só não comprova a duração observada. [Guia](http-measurements.md#provider)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Confira se o tempo de serviço registrado pelo provider atinge o mínimo exigido.<br>`httpmock.serviceMinimum` | `the HTTP mock "customer-recovers" attempt 1 service time should be at least "50ms"`<br>[P10](../../acceptance/features/resilience.feature) |
| Confira se o tempo de serviço registrado pelo provider não supera o limite.<br>`httpmock.serviceMaximum` | `the HTTP mock "customer-recovers" attempt 1 service time should be at most "2s"`<br>[P10](../../acceptance/features/resilience.feature) |

Veja também · [Medir o intervalo entre inícios de tentativas](#spacing) · [Localizar uma fase lenta da resposta](#phase-time) · [Inspecionar uma tentativa específica](#attempts)

<!-- /steps -->

<a id="spacing"></a>
### Medir o intervalo entre inícios de tentativas

A partir da segunda tentativa, compare os inícios consecutivos pelo relógio do mesmo provider. Meça desde o início anterior mesmo quando as requisições se sobrepõem e a ordem é conhecida. O mínimo e o máximo são inclusivos e exigem milissegundos inteiros não negativos. [Guia](http-measurements.md#provider)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Exija um intervalo mínimo entre os inícios de tentativas consecutivas no relógio do mesmo provider.<br>`httpmock.spacingMinimum` | `the HTTP mock "customer-recovers" attempt 2 should start at least "50ms" after the previous attempt started`<br>[P10](../../acceptance/features/resilience.feature) |
| Confira o intervalo máximo entre os inícios de tentativas consecutivas no relógio do mesmo provider.<br>`httpmock.spacingMaximum` | `the HTTP mock "customer-recovers" attempt 2 should start at most "2s" after the previous attempt started`<br>[P10](../../acceptance/features/resilience.feature) |

Veja também · [Medir o tempo de serviço no provider](#service-time) · [Inspecionar uma tentativa específica](#attempts)

<!-- /steps -->

<a id="transport"></a>
### Verificar uma falha de transporte no cliente

Faça uma tentativa explícita para investigar um timeout, um corpo interrompido ou um cancelamento. Verifique a última tentativa do cliente e a fase em que falhou independentemente de qualquer falha registrada por um mock. [Guia](http-resilience.md#attempts)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Tente enviar uma requisição sem corpo usando o menor prazo entre o informado e o configurado.<br>`httpclient.attempt` | `I attempt an HTTP request to "GET /test/receipt/stall-body" with timeout "500ms"`<br>[P46](../../acceptance/features/transport.feature) |
| Cancele a requisição sem corpo ao ler a quantidade indicada de bytes da resposta antes do fim do corpo.<br>`httpclient.cancel` | `I attempt an HTTP request to "GET /test/receipt/stall-prefix" and cancel after 2 body bytes`<br>[P47](../../acceptance/features/transport.feature) |
| Confira a falha de transporte e a fase em que ocorreu na última tentativa explícita.<br>`httpclient.failure` | `the HTTP attempt should fail with "incomplete body" during "body read"`<br>[P44](../../acceptance/features/transport.feature) |
| Confira se o tempo até a falha ou conclusão da última tentativa explícita não supera o limite.<br>`httpclient.attemptElapsed` | `the HTTP attempt should finish within "1500ms"`<br>[P44](../../acceptance/features/transport.feature) |

Veja também · [Inspecionar uma tentativa específica](#attempts) · [Limitar o tempo total da resposta](#total)

<!-- /steps -->

<a id="specialized"></a>
## HTTP especializado

- [Ler registros SSE e NDJSON ao vivo](#streams)
- [Verificar um download binário](#downloads)
- [Enviar um formulário e inspecionar as partes](#forms)
- [Inspecionar headers repetidos e cookies](#metadata)
- [Verificar uma resposta com OpenAPI](#contract)
- [Verificar todas as páginas de um resultado](#pages)
- [Aguardar um relatório assíncrono](#reports)
- [Comparar requisições concorrentes](#concurrent)

<a id="streams"></a>
### Ler registros SSE e NDJSON ao vivo

Abrir um stream nomeado limpa a resposta comum ativa. Leia o próximo evento SSE ou registro NDJSON e inspecione-o quantas vezes quiser. A verificação combinada de SSE `should deliver event` avança uma vez. Confirme o fim antes de conferir os trailers ou cancele a leitura antes do fim. [Guia](http-streams.md#current)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Abra um stream GET com o formato e os limites definidos em uma tabela de nome e valor.<br>`httpclient.openStream` | `I open HTTP stream "progress" to "GET /test/progress/${customerId}"`<br>[P49 · Tabela](../../acceptance/features/streams.feature) |
| Compare um cabeçalho da resposta antes de ler o stream.<br>`httpclient.streamHeader` | `HTTP stream "progress" header "Content-Type" should equal "text/event-stream"`<br>[P49](../../acceptance/features/streams.feature) |
| Leia um evento SSE completo e torne-o o evento atual deste stream.<br>`httpclient.nextEvent` | `I read the next SSE event from HTTP stream "progress"`<br>[P49](../../acceptance/features/streams.feature) |
| Confira o tipo do evento SSE atual sem ler outro evento.<br>`httpclient.eventType` | `HTTP stream "progress" event type should equal "payment"`<br>[P49](../../acceptance/features/streams.feature) |
| Confira o ID do evento SSE atual sem ler outro evento.<br>`httpclient.eventID` | `HTTP stream "progress" event ID should equal "${customerId}-1"`<br>[P49](../../acceptance/features/streams.feature) |
| Leia um evento SSE completo e compare o tipo e o ID.<br>`httpclient.streamEvent` | `HTTP stream "progress" should deliver event "payment" with ID "${customerId}-1"`<br>[P50](../../acceptance/features/streams.feature) |
| Leia um documento JSON completo de um stream com um registro por linha.<br>`httpclient.streamRecord` | `I read the next NDJSON record from HTTP stream "export"`<br>[P51](../../acceptance/features/streams.feature) |
| Confira o único resultado de um JSONPath no registro NDJSON atual ou nos dados do evento SSE atual.<br>`httpclient.streamField` | `HTTP stream "progress" field "$.status" should equal "PENDING"`<br>[P49](../../acceptance/features/streams.feature) |
| Confira a contagem exata de registros, exija o fim do stream e colete os trailers.<br>`httpclient.streamEnd` | `HTTP stream "progress" should end after 3 records`<br>[P49](../../acceptance/features/streams.feature) |
| Compare um trailer após o fim do stream.<br>`httpclient.streamTrailer` | `HTTP stream "export" trailer "X-Record-Count" should equal "3"`<br>[P51](../../acceptance/features/streams.feature) |
| Cancele a requisição e feche o corpo da resposta ativa.<br>`httpclient.cancelStream` | `I cancel HTTP stream "progress"`<br>[P50](../../acceptance/features/streams.feature) |

<details>
<summary>httpclient.openStream · Tabela</summary>

```gherkin
When I open HTTP stream "progress" to "GET /test/progress/${customerId}"
  | name | value |
  | format | sse |
  | total | 5s |
  | first | 2s |
  | idle | 3s |
  | bytes | 2048 |
  | recordBytes | 256 |
  | records | 3 |
```

</details>

Veja também · [Voltar a uma resposta nomeada](#history) · [Verificar um download binário](#downloads)

<!-- /steps -->

<a id="downloads"></a>
### Verificar um download binário

Um download limpa a resposta comum. Salve um cabeçalho do último download concluído e compare o resumo SHA-256 com o dos bytes correspondentes, codificados ou decodificados. Um tamanho codificado indisponível não equivale a zero. [Guia](http-captures.md#headers)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Leia a resposta de um GET de forma incremental e limite os bytes decodificados.<br>`httpclient.download` | `I download "GET /test/binary/receipt" within 2097152 decoded bytes`<br>[P58](../../acceptance/features/downloads.feature) |
| Leia a resposta de um GET com limites separados para os bytes codificados visíveis e os decodificados.<br>`httpclient.downloadBounded` | `I download "GET /test/binary/receipt" within 65536 encoded and 2097152 decoded bytes`<br>[P57](../../acceptance/features/downloads.feature) |
| Confira o status do último download concluído.<br>`httpclient.downloadStatus` | `the HTTP download status should be 200`<br>[P55](../../acceptance/features/downloads.feature) |
| Compare um único cabeçalho do último download concluído.<br>`httpclient.downloadHeader` | `the HTTP download header "Content-Type" should equal "application/octet-stream"`<br>[P55](../../acceptance/features/downloads.feature) |
| Salve no estado do cenário o único valor de um cabeçalho do último download concluído.<br>`httpclient.downloadSaveHeader` | `I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"`<br>[P55](../../acceptance/features/downloads.feature) |
| Compare o tamanho dos dados codificados ou decodificados do último download concluído.<br>`httpclient.downloadSize` | `the HTTP download "decoded" size should be 2097152 bytes`<br>[P55](../../acceptance/features/downloads.feature) |
| Compare o resumo SHA-256 dos dados codificados ou decodificados com uma string hexadecimal.<br>`httpclient.downloadDigest` | `the HTTP download "decoded" SHA-256 should equal "91d3beb88a9b2f778a6c44a1c53b63d3c79931845a9aef84b3fb414610bd1938"`<br>[P55](../../acceptance/features/downloads.feature) |
| Exija que o transporte tenha decodificado a resposta sem expor o tamanho nem o resumo dos dados codificados.<br>`httpclient.downloadUnavailable` | `the HTTP download encoded measurements should be unavailable`<br>[P58](../../acceptance/features/downloads.feature) |

Veja também · [Medir o corpo da resposta](#response-size) · [Voltar a uma resposta nomeada](#history)

<!-- /steps -->

<a id="forms"></a>
### Enviar um formulário e inspecionar as partes

Use uma tabela para preservar a ordem dos campos repetidos. Compare as partes registradas em uma tentativa específica do mock com uma fixture independente. [Guia](http-forms.md#overview)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Codifique uma tabela de nome e valor que aceita chaves repetidas.<br>`httpclient.form` | `I send a URL-encoded form to "POST ${env.BANK_URL}/form/${customerId}"`<br>[P62 · Tabela](../../acceptance/features/forms.feature) |
| Envie as partes em fluxo na ordem da tabela com as colunas name, type, value e file. Use caminhos literais de fixtures para arquivos.<br>`httpclient.multipart` | `I send a multipart form to "POST /payments/${paymentId}/attachments"`<br>[P60 · Tabela](../../acceptance/features/forms.feature) |
| Confira os metadados e os resumos das partes na ordem em que aparecem nos bytes capturados da requisição.<br>`httpmock.attemptParts` | `the HTTP mock "attachments" attempt 1 multipart parts should match "requests/parts.json"`<br>[P61](../../acceptance/features/forms.feature) |

<details>
<summary>httpclient.form · Tabela</summary>

```gherkin
When I send a URL-encoded form to "POST ${env.BANK_URL}/form/${customerId}"
  | name | value |
  | tag | café + 10% |
  | tag | a&b=c |
```

</details>

<details>
<summary>httpclient.multipart · Tabela</summary>

```gherkin
And I send a multipart form to "POST /payments/${paymentId}/attachments"
  | name | type | value | file |
  | note | text/plain | first |  |
  | note | text/plain | café |  |
  | file | application/octet-stream |  | uploads/sample.bin |
  | file | application/octet-stream |  | uploads/empty.bin |
```

</details>

Veja também · [Enviar uma requisição](#send) · [Inspecionar uma tentativa específica](#attempts)

<!-- /steps -->

<a id="metadata"></a>
### Inspecionar headers repetidos e cookies

Conte os valores antes de selecionar um valor de header por posição, a partir de um. As verificações de cookies inspecionam a resposta selecionada. Defina os cookies explicitamente para a próxima requisição. [Guia](http-semantics.md#headers)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Conte os valores recebidos de um cabeçalho, inclusive os vazios. Zero exige que o cabeçalho esteja ausente.<br>`httpclient.headerCount` | `the HTTP response header "ETag" value count should be 1`<br>[P63](../../acceptance/features/semantics.feature) |
| Confira um valor de um cabeçalho da resposta pelo índice, a partir de 1.<br>`httpclient.headerAt` | `the HTTP response header "Vary" value 1 should equal "Accept"`<br>[P63](../../acceptance/features/semantics.feature) |
| Exija um único valor para o cabeçalho e confira se ele difere de um valor anterior ou literal.<br>`httpclient.headerDifferent` | `the HTTP response header "ETag" should differ from "${validator}"`<br>[P63](../../acceptance/features/semantics.feature) |
| Compare o valor do único cookie da resposta com o nome indicado.<br>`httpclient.cookie` | `the HTTP response cookie "locale" should equal "pt-BR"`<br>[P21](../../acceptance/features/transport.feature) |
| Compare um atributo de Set-Cookie no único cookie com o nome indicado.<br>`httpclient.cookieAttribute` | `the HTTP response cookie "locale" attribute "Secure" should equal "true"`<br>[P21](../../acceptance/features/transport.feature) |

Veja também · [Verificar a resposta selecionada](#result) · [Reutilizar um ID ou header](#values)

<!-- /steps -->

<a id="contract"></a>
### Verificar uma resposta com OpenAPI

Compare a resposta JSON selecionada com uma operação local. Confira separadamente os valores de negócio que o esquema permite variar. [Guia](http-semantics.md#contract)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Valide a resposta JSON selecionada em memória com base em uma operação de um documento OpenAPI 3.1.0 local.<br>`httpclient.contract` | `the HTTP response should match operation "getPayment" in "contracts/payments.json"`<br>[P65](../../acceptance/features/semantics.feature) |

Veja também · [Verificar a resposta selecionada](#result) · [Inspecionar headers repetidos e cookies](#metadata)

<!-- /steps -->

<a id="pages"></a>
### Verificar todas as páginas de um resultado

Confira a coleção ordenada completa dentro do prazo. A leitura das páginas preserva a resposta selecionada anteriormente. Uma verificação posterior de status ainda se refere a essa resposta. [Guia](http-pages.md#overview)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Compare os IDs em ordem com uma fixture local de paginação, respeitando os limites das consultas GET.<br>`httpclient.pages` | `I check HTTP pages from "list-payments" against "pages/multiple.json" within "3s"`<br>[P70](../../acceptance/features/pages.feature) |

Veja também · [Voltar a uma resposta nomeada](#history) · [Aguardar um relatório assíncrono](#reports)

<!-- /steps -->

<a id="reports"></a>
### Aguardar um relatório assíncrono

Envie uma vez. Consulte o Location da resposta 202 selecionada. Ao concluir com sucesso, o último GET fica selecionado. Nomeie o envio original antes de fazê-lo se precisar dele depois. [Guia](http-reports.md#overview)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Consulte por GET o Location da resposta 202 na mesma origem até o campo JSON selecionado atingir o valor final esperado.<br>`httpclient.poll` | `I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"`<br>[P71](../../acceptance/features/reports.feature) |

Veja também · [Voltar a uma resposta nomeada](#history) · [Verificar todas as páginas de um resultado](#pages)

<!-- /steps -->

<a id="concurrent"></a>
### Comparar requisições concorrentes

Após o grupo, a última requisição declarada fica selecionada, qualquer que seja a ordem de conclusão. A lista de status conta duplicatas em qualquer ordem. A seleção pelo status exige exatamente uma resposta correspondente. [Guia](http-concurrency.md#overview)

<!-- steps -->

| Objetivo e ID | Exemplo e cenário |
|---|---|
| Envie em paralelo de 2 a 8 requisições nomeadas de uma lista JSON ou YAML e aguarde todas as tarefas.<br>`httpclient.concurrent` | `I send concurrent HTTP requests`<br>[P74 · Doc String (yaml)](../../acceptance/features/concurrency.feature) |
| Confira todos os status do último grupo em qualquer ordem, incluindo as repetições.<br>`httpclient.concurrentStatuses` | `the concurrent HTTP responses should have statuses "200,412"`<br>[P77](../../acceptance/features/concurrency.feature) |
| Selecione a única resposta do último grupo com o status indicado.<br>`httpclient.concurrentSelect` | `I select the concurrent HTTP response with status 200`<br>[P76](../../acceptance/features/concurrency.feature) |

<details>
<summary>httpclient.concurrent · Doc String (yaml)</summary>

```gherkin
When I send concurrent HTTP requests
  """yaml
  - name: first
    target: create-payment
    file: requests/payment.json
    headers: {Idempotency-Key: "${key}"}
    timeout: 4s
  - name: second
    target: create-payment
    file: requests/payment.json
    headers: {Idempotency-Key: "${key}"}
    timeout: 4s
  """
```

</details>

Veja também · [Voltar a uma resposta nomeada](#history) · [Verificar a resposta selecionada](#result)

<!-- /steps -->
