<a id="overview"></a>
# Teste requisições HTTP simultâneas

Mantenha os cenários do Godog em sequência. Dentro de um step, envie um grupo
limitado de requisições e aguarde a conclusão de todas as tarefas. Use o
[cliente HTTP](http-client.md) e o [ambiente de pagamentos](payments.md#run)
habituais. Em [P74](../../acceptance/features/concurrency.feature), o Background
gera o ID do cliente e ativa os mocks do cliente e do banco.

```gherkin
Given I generate a UUID as "key"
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
Then the concurrent HTTP responses should have statuses "201,201"
When I select the HTTP response for "first"
And I save the HTTP response field "$.id" as "paymentId"
Then the HTTP response field "$.status" should equal "AUTHORIZED"
When I select the HTTP response for "second"
Then the HTTP response field "$.id" should equal "${paymentId}"
And the HTTP response field "$.status" should equal "AUTHORIZED"
And the HTTP mock "get-customer" should have been called once
And the HTTP mock "authorize-payment" should have been called once
```

Gere uma chave compartilhada antes do grupo. Usar `${uuid()}` em cada
cabeçalho geraria dois valores distintos e permitiria duas cobranças.

<a id="members"></a>
## Prepare cada requisição

Use uma Doc String JSON ou YAML com duas a oito entradas. O cliente resolve
cada entrada na ordem de declaração durante a execução sequencial do cenário.
Uma entrada inválida impede o envio do grupo inteiro. Se houver opções
pendentes para uma requisição individual, conclua esse envio antes do grupo.

| Chave | Significado |
| --- | --- |
| `name` | Token HTTP literal obrigatório com até 64 caracteres, único entre as requisições nomeadas do cenário |
| `target` | Nome de endpoint ou método e URL, obrigatório, com as regras habituais de origem e caminho |
| `headers` | Objeto opcional com valores de texto. Cada requisição substitui individualmente os padrões da mesma origem |
| `file` | Caminho relativo literal de uma [fixture de corpo](resources.md#formats) |
| `json` | Valor JSON inline, inclusive valores estruturados fornecidos por variáveis |
| `timeout` | Duração positiva opcional de até 30s. Cada requisição usa o menor prazo entre esse limite, 30s, o tempo limite HTTP configurado e o prazo do chamador |

Omita ambos os campos de corpo para uma requisição vazia. Use no máximo um
deles. Cada corpo de requisição codificado e cada resposta em memória têm
limite de 1 MiB. Cada requisição usa uma nova conexão HTTP/1.x sem
redirecionamentos ou novas tentativas automáticas. Todas as requisições
do cliente chegam a uma barreira antes de iniciar o tráfego de rede.
O servidor ainda controla a ordem de execução. Um [teste local](../../httpclient/concurrency_test.go)
exige que ambos os atendimentos comecem antes do envio de qualquer resposta.

Cada tarefa tem suas próprias entradas e resultados. Erro de transporte,
esgotamento do prazo ou cancelamento pelo chamador interrompem o grupo.
O step aguarda o fim de todas as tarefas e descarta respostas parciais.
Requisições que chegaram ao serviço ainda podem ter efeito. Use chaves
de idempotência em operações que permitam repetição segura.

<a id="winner"></a>
## Confira o resultado independentemente da ordem de conclusão

Erros HTTP como 409 e 412 são respostas concluídas. Ao concluir um grupo,
o cliente adiciona os resultados ao histórico na ordem de declaração e
seleciona a última requisição da lista. Selecione qualquer resposta pelo
nome. A lista de status verifica o último grupo em qualquer ordem e conta
repetições. A seleção por status exige exatamente uma ocorrência nesse grupo.

P75 verifica o conflito de valores sob a mesma chave. P76 exige um estorno
bem-sucedido e uma rejeição. P77 cria um pagamento, salva o ID, lê o
validador atual e disputa duas atualizações distintas.

```gherkin
When I send an HTTP request to "get-payment"
And I save the HTTP response header "ETag" as "validator"
When I send concurrent HTTP requests
  """yaml
  - name: north
    target: update-payment
    headers: {If-Match: "${validator}"}
    json: {description: North}
  - name: south
    target: update-payment
    headers: {If-Match: "${validator}"}
    json: {description: South}
  """
Then the concurrent HTTP responses should have statuses "200,412"
When I select the concurrent HTTP response with status 412
Then the HTTP response field "$.code" should equal "PRECONDITION_FAILED"
When I select the concurrent HTTP response with status 200
And I save the HTTP response field "$.description" as "winningDescription"
And I send an HTTP request to "get-payment"
Then the HTTP response field "$.description" should equal "${winningDescription}"
```

[Verificações independentes](../../acceptance/concurrency_test.go) leem os pagamentos
gravados e contam as chamadas às dependências. O [executor de pagamentos](../../scripts/run_payment.py)
também [bloqueia uma chamada ao banco](../../acceptance/testdata/causal/concurrent_test.go),
cancela uma duplicata em espera e verifica se uma chave independente
é processada antes da liberação. O resultado original permanece disponível
para repetição. Consulte os [casos portáveis](../../spec/http-concurrency.json)
para conferir limites do grupo, resultados ambíguos e falhas antes do envio.
