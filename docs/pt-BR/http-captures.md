<a id="overview"></a>
# Salve um valor HTTP para outro step

Escolha a origem, selecione um valor e indique uma chave de primeiro nível
do cenário após `as`. Cada linha abaixo usa um [cenário de pagamento](payments.md#run).
Copie a preparação do cenário antes de experimentar o trecho.

| Origem | Seleção | Destino |
|---|---|---|
| [P16](../../acceptance/features/lifecycle.feature) · resposta selecionada | Campo `$.id` do corpo | `paymentId` |
| [P63](../../acceptance/features/semantics.feature) · resposta selecionada | Cabeçalho `ETag` | `validator` |
| [P29](../../acceptance/features/mocks.feature) · única requisição ao mock `probe` | Campo `$.amount` do corpo | `capturedAmount` |
| P29 · requisição que corresponde a `requests/bank-probe.yaml` | Cabeçalho `X-Channel` | `capturedChannel` |
| P29 · requisição que corresponde à mesma fixture | Campo `$.amount` do corpo | `selectedAmount` |
| [P55–P57](../../acceptance/features/downloads.feature) · último download concluído | Cabeçalho `X-Receipt-SHA256` | `receiptDigest` |

Uma captura bem-sucedida substitui o valor no destino. Se falhar, o valor
original permanece intacto. A captura preserva a resposta selecionada e o
download e nunca reenvia a requisição da aplicação. Capturas de mocks leem
o registro do provedor. Use `stepport steps --id httpclient.downloadSaveHeader`
para encontrar o [exemplo de download](http-downloads.md) na CLI compilada
a partir desta revisão.

<a id="fields"></a>
## Reutilize um campo da resposta

P16 salva o ID no Background após criar um pagamento. A
[configuração do endpoint](../../acceptance/stepport.yaml) usa esse ID no
caminho do próximo GET. A asserção lê a resposta do GET.

```gherkin
And I save the HTTP response field "$.id" as "paymentId"
When I send an HTTP request to "get-payment"
Then the HTTP response status should be 200
And the HTTP response field "$.id" should equal "${paymentId}"
```

Um placeholder que ocupa o valor inteiro preserva o tipo JSON. O número
`1250` e o texto `"1250"` são diferentes. Um `null` explícito no JSON salva
um valor nulo. A captura falha se o campo faltar, houver vários resultados
ou o seletor for inválido. Em arrays com [JSONPath](assertions.md#selectors),
`[0]` seleciona o primeiro item e `[-1]` o último. Em XPath, as posições
começam em um para cada elemento pai. As posições dos valores de cabeçalho e
a numeração das tentativas do mock também começam em um.

<a id="requests"></a>
## Identifique uma requisição de saída

P29 começa com uma chamada ao mock ativo. A forma singular exige
exatamente uma chamada registrada.

```gherkin
And I save the HTTP mock "probe" request field "$.amount" as "capturedAmount"
And the HTTP response field "$.acceptedAmount" should equal "${capturedAmount}"
```

Após a segunda chamada, as duas requisições têm `tag=trial`. Apenas uma
tem os valores `payment, trial` na ordem exigida pela
[fixture de requisição](../../acceptance/fixtures/requests/bank-probe.yaml).
Cada captura filtra todas as chamadas de novo. A captura falha se nenhuma
requisição corresponder ou se duas cópias corresponderem, mesmo quando
trazem valores idênticos. Aguarde o fim das chamadas se ambas as capturas
precisarem descrever a mesma requisição.

```gherkin
And I save header "X-Channel" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "capturedChannel"
And I save field "$.amount" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selectedAmount"
And the HTTP response field "$.acceptedAmount" should equal "${selectedAmount}"
```

<a id="headers"></a>
## Escolha a resposta ou o download

Nomes de cabeçalho aceitam maiúsculas e minúsculas. A captura exige um
único valor, que pode ser uma string vazia. Uma vírgula dentro do valor
permanece intacta. A captura falha se o cabeçalho faltar ou tiver valores
repetidos. P63 preserva as aspas do ETag e só o envia em uma
[leitura condicional](http-semantics.md#cache) quando definido explicitamente.

```gherkin
And I save the HTTP response header "ETag" as "validator"
Given I set the HTTP request headers
  | name          | value        |
  | If-None-Match | ${validator} |
When I send an HTTP request to "get-payment"
Then the HTTP response status should be 304
```

P55 seleciona uma resposta de saúde salva após baixar o recibo. O
cabeçalho do download continua disponível e a resposta de saúde permanece
selecionada.

```gherkin
When I select the HTTP response for "health"
And I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"
Then the HTTP download "decoded" SHA-256 should equal "${receiptDigest}"
And the HTTP response field "$.status" should equal "UP"
```

Em [P56 e P57](http-downloads.md#ranges), o cabeçalho do recibo identifica
o arquivo completo decodificado. Cada intervalo de bytes e a representação
gzip têm resumos próprios. Mantenha uma segunda verificação com um resumo
esperado calculado de forma independente.
