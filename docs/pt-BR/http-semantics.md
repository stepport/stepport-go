<a id="overview"></a>
# Confira metadados e contratos de resposta dos pagamentos

Execute [P63–P67](../../acceptance/features/semantics.feature) com a
[suíte de pagamentos](payments.md#run). Cada cenário cria um pagamento uma vez.
Verificações independentes leem o estado final e contam as chamadas ao cliente e ao banco.

<a id="headers"></a>
## Confira campos e cookies da resposta

Os nomes dos cabeçalhos ignoram maiúsculas e minúsculas. Conte os valores
expostos pelo cliente HTTP de Go. Um campo ausente tem contagem zero. Um
campo vazio tem contagem um. Uma vírgula dentro de um valor não o divide.
Use um índice a partir de um para valores repetidos. Igualdade, captura e
diferença exigem exatamente um valor. As verificações usam a resposta
selecionada em memória. Para capturar um valor anterior, primeiro
[selecione a troca nomeada](http-client.md#response). A captura guarda uma
string no cenário. Só uma opção explícita de requisição encaminha esse valor.
Mantenha as credenciais fora dos arquivos de cenários.

P21 define o cookie `locale` como `pt-BR` na requisição e confere a resposta.

```gherkin
When I send an HTTP request to "echo-cookie"
Then the HTTP response status should be 200
And the HTTP response cookie "locale" should equal "pt-BR"
And the HTTP response cookie "locale" attribute "Secure" should equal "true"
And the HTTP response cookie "locale" attribute "HttpOnly" should equal "true"
And the HTTP response cookie "locale" attribute "SameSite" should equal "Lax"
And the HTTP response cookie "locale" attribute "Path" should equal "/"
```

Nomes de cookies diferenciam maiúsculas de minúsculas. Cada campo Set-Cookie
é interpretado separadamente. Um nome ambíguo causa falha mesmo com caminhos
distintos. Os nomes dos atributos ignoram maiúsculas e minúsculas. Confira
`Secure` e `HttpOnly` como `true` ou `false`, `SameSite` como `Strict`,
`Lax` ou `None` e `Path` e `Domain` como strings. Compare `Expires` em UTC
no formato RFC 3339, por exemplo `2027-06-09T10:18:14Z`. A ausência de um
atributo não booleano causa falha. Consulte os [casos de metadados](../../spec/http-metadata.json).

<a id="cache"></a>
## Revalide e edite um pagamento

Preserve o validador exatamente como recebido, incluindo as aspas. O Playground
usa um ETag forte por representação e verifica o PATCH com a representação
JSON completa. P63 começa com `paymentId` salvo no Background.

```gherkin
When I send an HTTP request to "get-payment"
Then the HTTP response status should be 200
And the HTTP response header "ETag" value count should be 1
And I save the HTTP response header "ETag" as "validator"
Given I set the HTTP request headers
  | name          | value        |
  | If-None-Match | ${validator} |
When I send an HTTP request to "get-payment"
Then the HTTP response status should be 304
And the HTTP response body should be empty
And the HTTP response header "ETag" should equal "${validator}"
And the HTTP response header "Cache-Control" should equal "private, no-cache"
And the HTTP response header "Vary" value 1 should equal "Accept"
Given I set the HTTP request headers
  | name     | value        |
  | If-Match | ${validator} |
When I send an HTTP request to "update-payment" with body
  """json
  {"description":"Order 714"}
  """
Then the HTTP response status should be 200
And the HTTP response should match operation "updatePayment" in "contracts/payments.json"
And the HTTP response header "ETag" should differ from "${validator}"
```

P63 reutiliza o validador antigo em outra edição, espera 412 e confere o valor
vencedor com um novo GET. P64 rejeita validadores malformados e permite edições
incondicionais. Para tentativas simultâneas, consulte
[requisições concorrentes](http-concurrency.md). P66 compara HEAD com GET
e confere OPTIONS. P67 verifica a consulta prévia de CORS nos casos permitido e negado.

<a id="contract"></a>
## Confira uma resposta com um contrato OpenAPI local

Para ativar a validação, adicione a asserção abaixo. Ela lê o
[perfil local](../../acceptance/fixtures/contracts/payments.json) como
dados literais sob a [raiz das fixtures](resources.md#formats), sem acesso
à rede. A verificação offline da CLI confere a gramática do step. A asserção
carrega o contrato durante a execução. O executor de pagamentos verifica se o
contrato e os [exemplos](../../acceptance/fixtures/contracts/examples.json)
correspondem ao serviço fixado.

```gherkin
When I send an HTTP request to "get-payment"
Then the HTTP response status should be 200
And the HTTP response should match operation "getPayment" in "contracts/payments.json"
```

- Use OpenAPI 3.1.0 em JSON ou YAML. Informe um operationId único. O método
  efetivo e o caminho completo devem corresponder à operação. Cada parâmetro
  de caminho ocupa um segmento não vazio. A consulta não seleciona operações.
- O status numérico exato e um único Content-Type selecionam uma resposta
  JSON. As chaves usam `application/json` ou `application/*+json` em minúsculas
  com subtipo concreto. Os parâmetros são ignorados. Não há alternativa
  automática com `default` ou curingas. Um cabeçalho declarado usa um esquema
  de string e deve ter valor único quando presente. Use `required: true` para exigi-lo.
- O subconjunto de JSON Schema 2020-12 exige `type`. Aceita objeto, lista,
  string, inteiro, número, booleano e nulo. Para aceitar nulos, use um par
  como `["string","null"]`. Objetos aceitam `properties`, `required` para
  propriedades declaradas e `additionalProperties` booleano. Listas exigem
  `items`. Strings não anuláveis aceitam `enum`. A descrição é opcional.
- Um esquema pode conter apenas um `$ref` local para
  `#/components/schemas/Name`. Referências remotas ou a arquivos não são
  resolvidas. Referências ausentes e cíclicas, palavras-chave de esquema sem
  suporte e esquemas inválidos de propriedades opcionais causam falha.
  Cada resposta selecionada permite 4.096 nós expandidos e 64 níveis de
  aninhamento. Identificadores usam até 128 letras ASCII, dígitos, sublinhados,
  pontos ou hífens e começam com letra ou sublinhado.
- Uma nova propriedade opcional preserva respostas existentes. Uma propriedade
  desconhecida é permitida, exceto com `additionalProperties: false`.
  O diagnóstico identifica a operação e o caminho do campo declarado sem
  imprimir valores. Consulte os [casos portáveis](../../spec/http-contracts.json).

P65 verifica o JSON completo, o resumo e as respostas de erro para Accept (406)
e Content-Type (415) sem suporte. A asserção avalia apenas a resposta selecionada.
Use os steps comuns para conferir o comportamento das requisições e respostas
sem corpo como 304.
