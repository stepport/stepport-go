<a id="overview"></a>
# Envie requisições HTTP

Registre `httpclient.New()` na [suíte](design.md#standalone). Comece com
um endpoint nomeado no `stepport.yaml`. Mantenha as credenciais no ambiente
e use o header apropriado para a autenticação.

```yaml
httpclient:
  baseURL: "${env.APP_URL}"
  timeout: 5s
  followRedirects: false
  headers:
    Authorization: "Bearer ${env.PLAYGROUND_TOKEN}"
    X-Correlation-ID: "${uuid()}"
  endpoints:
    list-payments: {method: GET, path: /payments}
    get-payment: {method: GET, path: "/payments/${paymentId}", timeout: 2s}
```

Use o mesmo step de envio com método e destino direto, como
`"GET /health"` ou `"GET https://example.org/health"`. Caminhos relativos
preservam o prefixo de `baseURL`. URLs absolutas funcionam sem configuração.
Credenciais e fragmentos na URL são rejeitados. Os valores dinâmicos do caminho
são codificados como dados de um segmento. Use uma tabela para parâmetros
de consulta dinâmicos.

<a id="options"></a>
## Prepare uma requisição

Depois de [criar um pagamento](payments.md#run), use os valores do cenário.

```gherkin
Given I set the HTTP request query parameters
  | name       | value         |
  | customerId | ${customerId} |
  | status     | DECLINED      |
  | status     | AUTHORIZED    |
And I name the next HTTP request "search"
When I send an HTTP request to "list-payments"
Then the HTTP response status should be 200
When I send an HTTP request to "get-payment"
Then the HTTP response field "$.id" should equal "${paymentId}"
When I select the HTTP response for "search"
Then the HTTP response field "$[0].id" should equal "${paymentId}"
And the HTTP response time should be within "5s"
```

Headers, parâmetros de consulta, cookies e nome da requisição só valem para
o próximo envio. As linhas da tabela substituem os valores da mesma chave na
URL e preservam a ordem dentro da chave. Nomes de headers devem ser únicos,
sem distinção entre maiúsculas e minúsculas. Use
`I remove the HTTP request header "Authorization"` para omitir um padrão.
Nomes de cookies devem ser únicos e diferenciam maiúsculas de minúsculas.
A tabela de cookies substitui o header Cookie padrão. O cliente não armazena
cookies automaticamente. Veja o [exemplo de cookies](../../acceptance/features/transport.feature)
e os [formatos de corpo](resources.md#formats) para arquivos e Doc Strings.

Os headers configurados só valem para o esquema e o host exatos de `baseURL`,
incluindo a porta. Headers explícitos da requisição vão ao destino selecionado.
Redirecionamentos vêm desativados. Ative `followRedirects` globalmente ou por
endpoint. O cliente só segue redirecionamentos de mesma origem sem credenciais
na URL. Os demais ficam disponíveis como respostas. O cliente interrompe um
ciclo de redirecionamentos após dez requisições. Um timeout positivo no endpoint
substitui o da suíte, que por padrão é de cinco segundos.

Confira [cabeçalhos, cookies e respostas OpenAPI](http-semantics.md),
[percorra páginas](http-pages.md), [acompanhe um relatório](http-reports.md)
ou [envie requisições concorrentes](http-concurrency.md).

<a id="response"></a>
## Inspecione uma resposta

Use um [stream](http-streams.md) para registros ao vivo ou um [download](http-downloads.md)
para verificar um arquivo aos poucos. Ambos usam um único GET sem redirecionamentos
ou novas tentativas automáticas. O [envio de formulários](http-forms.md) usa
as verificações de resposta e histórico abaixo.

Cada envio seleciona sua resposta. Os nomes são únicos dentro do cenário.
Selecionar uma resposta nomeada a torna ativa novamente sem reenviar a
requisição. O tempo de resposta inclui os redirecionamentos e a leitura
do corpo. O limite é inclusivo. `httpclient.History(ctx)` retorna uma cópia
das trocas concluídas em ordem, com nome, método, nome do endpoint, status e
tempo decorrido. Omite URLs diretas, headers e corpos. Apenas respostas
nomeadas são mantidas após novos envios.
Use as [medições HTTP](http-measurements.md#client) para verificar o tamanho
do corpo selecionado, os tempos de entrega e a duração da leitura.

As comparações de headers e cookies exigem exatamente um valor para o nome
informado. Corpo vazio significa zero bytes. Respostas em memória têm limite de 1 MiB.
Escolha a [expectativa](assertions.md) pela extensão da fixture.

- Fixtures JSON e YAML comparam valores decodificados. O formato de resposta
  padrão é JSON. Tipos de mídia YAML e `+yaml` ativam a leitura de YAML e JSONPath.
- Fixtures XML comparam nomes expandidos, atributos e filhos em ordem.
  Prefixos, ordem dos atributos, comentários e formatação entre elementos
  filhos não importam. A comparação de texto nas folhas e no conteúdo misto
  é exata. `xml:space="preserve"` mantém a indentação.
- Fixtures de texto comparam o conteúdo UTF-8 exato, incluindo quebras de linha.

Use [tentativas explícitas](http-resilience.md#attempts) para verificar timeout,
cancelamento, desconexão ou leitura incompleta e continuar o cenário.

Use valores sintéticos. Evite segredos literais em features e nomes, pois
os executores podem exibir o texto original do step.
