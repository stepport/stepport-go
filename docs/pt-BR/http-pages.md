<a id="overview"></a>
# Verifique a paginação por cursor

Os [cenários P68–P70](../../acceptance/features/pages.feature) cobrem
uma lista vazia, um item e três pagamentos em duas páginas. P70 salva os
IDs das três respostas de criação antes de consultar a coleção.
P17 continua usando o endpoint sem paginação.

```gherkin
Given I set the HTTP request query parameters
  | name       | value         |
  | customerId | ${customerId} |
  | status     | DECLINED      |
  | status     | AUTHORIZED    |
  | limit      | 2             |
Then I check HTTP pages from "list-payments" against "pages/multiple.json" within "3s"
```

A [expectativa](../../acceptance/fixtures/pages/multiple.json) contém
`ids` e a contagem exata `pageCount`. Os dois campos são obrigatórios em uma
[fixture](resources.md#formats) JSON ou YAML. Use até 1.000 IDs distintos,
cada um uma string não vazia. Eles definem a sequência esperada e o limite
de itens. Defina `sortIDs` como true para ordenar apenas os IDs esperados em
ordem crescente de bytes UTF-8. Caso contrário, liste-os na ordem esperada.
O StepPort compara cada ID recebido na posição original. Repetições, omissões
e trocas de posição causam falha. Os diagnósticos indicam a página e a
posição sem exibir os IDs.

<a id="limits"></a>
## Controle a leitura das páginas

- `items`, `id` e `next` são [seletores JSONPath](assertions.md#selectors).
  Os padrões são `$.items` para um único array, `$.id` para uma string por item
  e `$.nextCursor` para uma única string por página. Uma string vazia encerra
  a leitura. Só se aceita uma página sem itens se ela for a primeira e a última.
- `cursor` define o parâmetro da consulta, com o valor padrão `cursor`. Comece
  sem ele. Cada token é um dado opaco limitado a 2.048 bytes. Tokens repetidos
  ou com dois-pontos, barra, barra invertida, espaço, tabulação, CR ou LF
  causam falha. O StepPort codifica o token na URL e mantém a origem, o
  caminho, os cabeçalhos e os filtros repetidos da consulta original.
- Espere de 1 a 100 páginas. Cada GET exige status 200 e tipo de mídia JSON.
  O corpo exposto pelo transporte tem limite de 1 MiB por página e 8 MiB
  no total. Reduza o total com `maxBytes`. A leitura de um byte adicional
  permite detectar excesso. Defina um prazo total positivo de até um minuto.
  Cada GET também respeita o prazo do endpoint e o cancelamento.
- Cada leitura usa uma nova conexão HTTP/1.x com o transporte padrão.
  Redirecionamentos e novas tentativas automáticas ficam desativados.
  A verificação consome as opções pendentes, rejeita um nome de requisição
  pendente e preserva a resposta selecionada e o [histórico](http-client.md#response).

Consulte os [casos portáveis](../../spec/http-pages.json) e as
[verificações independentes](../../acceptance/pages_test.go). Para acompanhar
um único recurso de status, veja a [consulta de relatórios](http-reports.md).
