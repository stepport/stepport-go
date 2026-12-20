<a id="overview"></a>
# Fixtures e templates

Use um arquivo para dados reutilizáveis ou uma Doc String com indicação de
formato para uma única requisição. O exemplo usa a [configuração de
pagamentos](../../acceptance/stepport.yaml) e os [serviços de pagamento](payments.md#run).

```gherkin
Scenario: Authorise a payment with an inline body
  Given I generate a UUID as "customerId"
  And the HTTP mock "get-customer" is enabled
  And the HTTP mock "authorize-payment" is enabled
  And I set the HTTP request headers
    | name             | value     |
    | X-Correlation-ID | ${uuid()} |
  When I send an HTTP request to "create-payment" with body
    """yaml
    customerId: "${customerId}"
    amount: 1250
    currency: BRL
    """
  Then the HTTP response status should be 201
  And the HTTP response body should match "responses/payment-created.json"
```

Os headers sobrescritos valem apenas para o próximo envio. Use nomes únicos,
sem diferenciar maiúsculas de minúsculas, e valores escalares não nulos.
Para usar um arquivo, substitua o step When e a Doc String pelo step a seguir.

```gherkin
When I send an HTTP request to "create-payment" using "requests/payment.json"
```

<a id="formats"></a>
## Escolha um formato

Defina `fixtures` em `stepport.yaml` com um caminho relativo ao diretório de
execução do teste ou uma raiz absoluta. Informe um nome de arquivo relativo
com barras normais. O StepPort rejeita segmentos de diretório pai, caminhos
absolutos, arquivos não regulares e links simbólicos que escapem da raiz.
[Arquivos multipart](http-forms.md#multipart) seguem as mesmas regras de caminho
e preservam bytes arbitrários. Os formatos abaixo para fixtures e Doc Strings
aceitam entradas UTF-8 de até 1 MiB. Documentos
estruturados permitem até 128 níveis de objetos, arrays ou elementos.

| Arquivo | Formato da Doc String | Requisição HTTP |
|---|---|---|
| `.json` | `json`, `application/json` | `application/json` |
| `.yaml`, `.yml` | `yaml`, `yml`, `application/yaml`, `text/yaml` | `application/json` |
| `.xml` | `xml`, `application/xml`, `text/xml` | `application/xml` |
| `.txt`, `.text` | `text`, `txt`, `text/plain` | `text/plain; charset=utf-8` |

JSON e YAML aceitam um documento com chaves de texto únicas. Números
preservam a representação JSON como `json.Number`. Em YAML, use aspas em
identificadores numéricos. Sem aspas, `true` e `false` são booleanos.
`null`, `~` e valores vazios representam null. Datas, `yes`, `no` e escalares
entre aspas são strings. Âncoras, aliases, chaves de mesclagem, tags
explícitas e formas numéricas fora do JSON como `0xff` são rejeitadas.
Use JSON ou YAML para comparar respostas JSON.

XML 1.0 expande valores de atributos comuns e texto, inclusive CDATA, com
escape de XML. Declare os prefixos. As associações de namespaces são
estáticas. O namespace padrão só se aplica aos elementos. Atributos com
nomes expandidos duplicados e DTDs são rejeitados. A formatação pode mudar.

<a id="expressions"></a>
## Resolva um valor

Quando `${customer.id}` ou `${products[0].id}` ocupa toda a string JSON ou YAML,
o valor preserva o tipo, inclusive objetos, arrays e null. Texto interpolado,
XML, caminhos, headers e chaves de objetos exigem escalares não nulos.
As chaves resolvidas devem ser únicas. Um placeholder não pode gerar uma
chave vazia. Os índices de arrays começam em zero. Referências ausentes falham.

Use `${env.APP_URL}` para obter uma string do ambiente, `${uuid()}` para um
UUID v4 e `${now()}` para o horário UTC em RFC 3339 com até nove casas
fracionárias. Use `$$` para um cifrão. `$${customerId}` produz o texto literal
`${customerId}`. O resultado é um dado e não passa por nova expansão. O StepPort
percorre os objetos em ordem lexicográfica das chaves originais e os arrays
na ordem dos itens. Para valores reproduzíveis, use o [relógio e a fonte de
aleatoriedade do cenário](core.md#state).

<a id="extensions"></a>
## Use recursos em uma extensão

Registre uma função sem argumentos em `Register`. Os nomes das funções são
únicos na suíte, começam com uma letra ASCII ou sublinhado e podem conter
dígitos. Os nomes das funções nativas são reservados. Chamadas recursivas falham.
Evite efeitos externos nas funções. O processamento do XML é incremental,
então uma função pode rodar antes da detecção de um erro de sintaxe posterior.

```go
r.Function("customerLabel", func(sc *stepport.Scenario) (any, error) {
    return sc.Interpolate("customer-${customerId}")
})
```

Use `${customerLabel()}` em uma fixture. Em um step, `sc.Load(name)` e
`sc.Inline(args)` retornam um `Resource` com `Format` e `Value`. O segundo
aceita uma Doc String sem indicação de formato como texto ou uma Data Table
como um `[]any` ordenado com linhas do tipo `map[string]any`. A primeira
linha define nomes de coluna literais, únicos, não vazios e sem `$`.
Inclua pelo menos uma linha de dados com a mesma largura. As células começam
como strings. Um placeholder que ocupa a célula inteira pode fornecer um valor tipado.

Use `sc.Render(value)` para uma árvore e `sc.Interpolate(text)` para texto.
Marque campos de configuração passados a esses métodos com `stepport:"template"`
para que valores de ambiente continuem literais. Evite segredos em features.
Consulte os [casos de recursos](../../spec/resources.json) e os
[casos de templates](../../spec/templates.json).
