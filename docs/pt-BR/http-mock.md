<a id="overview"></a>
# Simule uma dependência HTTP

Registre `httpmock.New()` na [suíte](design.md#standalone). Aponte a aplicação
para a mesma instância do WireMock que os testes controlam. No
[ambiente de pagamentos](payments.md#run), a aplicação acessa o serviço de
clientes pela rede do Compose e o teste usa a porta publicada em loopback.

```yaml
fixtures: fixtures
httpmock:
  providers:
    customer: {type: wiremock, url: "${env.CUSTOMER_URL}"}
  mocks:
    get-customer: {file: mocks/get-customer.yaml}
    customer-recovers:
      provider: customer
      request: {method: GET, path: "/customers/${customerId}"}
      responses:
        - {status: 503}
        - {status: 200, json: {id: "${customerId}"}}
```

O [arquivo](../../acceptance/fixtures/mocks/get-customer.yaml) contém uma
definição. Use um caminho literal de JSON ou YAML relativo à raiz das fixtures.
Ative só uma dessas rotas por vez. Cada cenário tem seus próprios nomes de mock.
Os steps a seguir usam o banco e o endpoint da
[configuração executável](../../acceptance/stepport.yaml).

```gherkin
Given I generate a UUID as "customerId"
And the HTTP mock "customer-recovers" is enabled
And the HTTP mock "authorize-payment" is enabled
When I send an HTTP request to "create-payment" using "requests/payment.json"
Then the HTTP response status should be 201
And the HTTP mock "customer-recovers" should have been called 2 times
And the HTTP mock "authorize-payment" should have been called once
```

<a id="routing"></a>
## Escolha uma resposta

O provider usa método e caminho, além dos pares de strings configurados em
`headers`, `query` e `cookies`. Cada par exige um valor correspondente.
Quando uma chave de consulta se repete, basta um dos valores coincidir.
Use `json` para correspondência estrutural de JSON ou `bodyText` para texto
exato. Os placeholders são resolvidos na ativação do mock. Forneça os parâmetros
de caminho sem codificação, como no [cliente HTTP](http-client.md).
Uma barra inserida vira `%2F`.

Use `response` para uma única resposta ou `responses` para uma sequência.
Depois da última entrada, as chamadas seguintes recebem a mesma resposta.
Cada resposta exige um `status` numérico e aceita `headers` e `cookies`
com valores em string. Escolha no máximo um entre `json`, `bodyText` e
`bodyFile`. Arquivos de corpo JSON e YAML produzem JSON. XML e texto preservam
seus formatos. Um Content-Type explícito substitui o padrão. Use `delay: 250ms`
para um atraso em milissegundos inteiros. Para simular uma falha de conexão,
use `fault: connectionReset` ou `fault: emptyResponse` apenas com o atraso opcional.
Confira as [partes de formulários multipart](http-forms.md#capture) por tentativa
para comparar arquivos e campos repetidos independentemente do delimitador MIME.
Use [dribble](http-resilience.md#dribble) para entregar o corpo em partes com duração limitada.

Para fornecer só a resposta em uma Doc String JSON ou YAML, configure apenas o
provider e a requisição do mock nomeado, como em [P13](../../acceptance/features/resilience.feature).
O [P29](../../acceptance/features/mocks.feature) fornece uma definição completa
no próprio cenário com um nome novo.

<a id="inspection"></a>
## Confira o que chegou

Conte as chamadas atendidas pelo mock desde a ativação, somando todas as respostas.
Use [a contagem numérica](http-observations.md#counts) quando o número de chamadas variar.
Uma verificação negativa imediata consulta o registro naquele instante.
No singular, verificar um header, um campo ou a requisição inteira e extrair um
valor exigem exatamente uma chamada. Use JSONPath ou XPath para um campo do corpo.
Ao salvar um campo, o tipo é preservado.

A [fixture do P29](../../acceptance/fixtures/requests/bank-probe.yaml)
confere os dois valores de consulta na ordem, embora o roteamento exija apenas um.
Ela usa [allowExtraFields](assertions.md) para aceitar headers adicionais.
Uma fixture de requisição compara método, caminho codificado, parâmetros de
consulta, headers, cookies e corpo. Os valores de consulta, headers e cookies
são arrays de strings. Os nomes de headers usam a grafia canônica do Go.
O tipo de mídia determina a decodificação do corpo em JSON ou YAML.
Os demais corpos são texto. Use dados sintéticos nos mocks e registros.

Use a [observação do provider](http-observations.md#scope) para detectar
tráfego inesperado até em outras rotas. Para [inspecionar tentativas](http-observations.md#attempts),
confira todas as chamadas ou selecione uma única requisição com uma fixture.
Esses steps preservam as chamadas visíveis às verificações seguintes.
Use o [número da tentativa](http-observations.md#order) para conferir a
requisição, o status, os headers, o corpo ou a falha registrados em uma
chamada. Compare [duas rotas](http-observations.md#sequence) no mesmo registro.

<a id="waiting"></a>
## Verifique chamadas assíncronas

Os dois [cenários de notificação](../../acceptance/features/notifications.feature)
consultam o histórico desde a ativação, incluindo chamadas anteriores ao step.
Informe uma duração positiva como `"2s"` ou `"${window}"`. Só as leituras do
registro se repetem.

Após a autorização, a espera termina assim que aparece pelo menos uma chamada.
O step seguinte exige, de forma independente, exatamente uma requisição.

```gherkin
Then the HTTP mock "notify-customer" should receive a call within "2s"
And the HTTP mock "notify-customer" request field "$.paymentId" should equal "${paymentId}"
```

Após uma recusa, observe a janela inteira. Qualquer chamada detectada causa
falha. A leitura final começa no fim da janela ou logo depois para detectar
chamadas entre consultas. Uma chamada já visível nessa última leitura também conta.

```gherkin
Then the HTTP mock "notify-customer" should receive no calls for "2s"
```

A espera positiva repete a consulta se o registro estiver vazio, se a conexão
for interrompida ou recusada ou se o WireMock responder com 502, 503 ou 504.
Um registro inválido ou desativado causa falha imediata. A espera negativa
falha em qualquer erro de leitura, pois não é possível confirmar a ausência
de chamadas. Para detectar duplicatas tardias, use uma
[contagem exata durante uma janela](http-observations.md#windows).
Consulte [prazos e cancelamento](assertions.md#wait).

<a id="isolation"></a>
## Isole os cenários

Use instâncias dedicadas do WireMock com registro de requisições ativo,
retenção suficiente e sem tráfego simultâneo nas rotas correspondentes.
Os IDs identificam os recursos de cada cenário, mas rotas sobrepostas podem
atender outro cliente. Se o registro descartar chamadas, a contagem pode
ficar abaixo do total. Conclua as tarefas em segundo plano antes de encerrar o cenário.

O StepPort remove os próprios mapeamentos e os respectivos eventos, inclusive
em caso de falha. Nunca reinicia a instância nem apaga todos os seus dados.
Se o registro estiver indisponível, inválido ou acima do limite de 4 MiB por
consulta de mapeamento, a inspeção falha e podem restar eventos. Confira o erro
de limpeza antes de reutilizar a instância.
