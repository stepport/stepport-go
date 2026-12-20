<a id="overview"></a>
# Consulte um recurso de status

Envie uma vez e consulte o Location da resposta 202 selecionada.
Os [cenários P71–P73](../../acceptance/features/reports.feature) cobrem
conclusão, falha esperada e um relatório que aguarda liberação por um PUT
separado. Um [controle negativo](../../acceptance/pages_test.go) mantém o
trabalho pendente durante toda a espera e confirma que o prazo expira
sem alterar o estado.

```gherkin
Given I name the next HTTP request "submission"
When I send an HTTP request to "POST /reports"
Then the HTTP response status should be 202
And I save the HTTP response field "$.id" as "reportId"
And I save the HTTP response header "Location" as "statusURL"
And the HTTP response header "Location" should equal "/reports/${reportId}"
When I poll the HTTP Location until "$.status" changes from "PENDING" to "COMPLETED" within "3s"
Then the HTTP response status for "submission" should be 202
And the HTTP response status should be 200
And the HTTP response field "$.id" should equal "${reportId}"
And the HTTP response field "$.status" should equal "COMPLETED"
When I select the HTTP response for "submission"
Then the HTTP response status should be 202
And the HTTP response field "$.status" should equal "PENDING"
And the HTTP response header "Location" should equal "${statusURL}"
```

O step resolve um único Location em relação à URL efetiva da requisição.
Aceita referências relativas e URLs HTTP(S) absolutas com o mesmo esquema
e host exato, incluindo a porta. Rejeita referências que começam com duas
barras, credenciais na URL, fragmentos, URLs inválidas e destinos em outra
origem. O cabeçalho nunca é interpretado como template. O GET usa os
cabeçalhos configurados para a origem e consome as opções definidas para
a consulta. Não herda cabeçalhos explícitos, cookies ou corpo do envio
original. Não se permite sobrescrever os parâmetros de consulta. Cada leitura
usa uma nova conexão HTTP/1.x com o transporte padrão, sem seguir
redirecionamentos nem fazer novas tentativas automáticas.

<a id="wait"></a>
## Decida quando encerrar

- O primeiro GET é imediato, salvo atraso indicado por Retry-After.
  Uma resposta JSON com status 200 deve conter uma única string no
  JSONPath indicado. Consulte novamente se o valor indicar pendência.
  Aceite o valor terminal esperado mesmo na primeira leitura. Qualquer
  outro valor causa falha imediata.
- Somente o valor pendente e os status HTTP 429 ou 503 geram outro GET.
  Outros status, erros de transporte e respostas inválidas causam falha.
  Após cada resultado que permite nova tentativa, aguarde pelo menos o
  [intervalo de observação](assertions.md#wait) configurado, normalmente
  50 ms. Um único Retry-After na resposta 202 ou em uma resposta que
  permite nova tentativa define o instante mínimo da próxima leitura.
  Use um número decimal inteiro de segundos entre 0 e 4.294.967.295 ou
  uma data HTTP. Valores inválidos ou repetidos causam falha.
- A espera total, incluindo atrasos, é positiva e de até um minuto.
  Encerre após no máximo 100 leituras. Cada GET respeita o cancelamento
  pelo chamador, o prazo do cliente e o limite usual de 1 MiB por corpo.
  O step registra no [histórico](http-client.md#response) apenas o GET
  terminal bem-sucedido. Um nome de requisição pendente se aplica a esse
  resultado. O envio original nomeado continua disponível após a consulta.

Veja os [exemplos portáveis](../../spec/http-pages.json) e os
[contadores locais](../../httpclient/pages_test.go) para falhas de leitura,
cancelamento e tentativas de redirecionar credenciais.
