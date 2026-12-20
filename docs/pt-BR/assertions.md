<a id="overview"></a>
# Compare respostas

Use uma [fixture](resources.md) para verificar um corpo JSON. Use um step de
campo para comparar um único valor ou salvá-lo para uso posterior.

```gherkin
Then the HTTP response body should match "responses/payment-created.json"
And the HTTP response field "$.status" should equal "AUTHORIZED"
And I save the HTTP response field "$.id" as "paymentId"
```

Para [corpos de resposta](http-client.md#response), o step aceita fixtures em JSON,
YAML, XML e texto. JSON e YAML seguem as regras abaixo. Por padrão, os objetos
devem ter as mesmas chaves, a ordem dos arrays importa e os tipos devem
coincidir. A comparação usa o valor decimal exato, então `1` é igual a `1.00`
e difere de `"1"`. A falha indica a primeira diferença na ordem das chaves
classificadas ou dos itens do array, como em `$.amount: expected 1251, got 1250`.
Os valores de strings e os detalhes sob chaves sensíveis ficam ocultos.
Caminhos longos são abreviados.

<a id="matchers"></a>
## Escreva uma expectativa

O matcher ocupa todo o valor de uma string. Em YAML, use aspas.

```json
{
  "id": "#{uuid}",
  "customerId": "${customerId}",
  "currency": "#{regex:^[A-Z]{3}$}",
  "amount": "#{number}",
  "status": "AUTHORIZED",
  "error": "#{absent}"
}
```

- `#{ignore}` exige a presença do campo e aceita qualquer valor, inclusive null.
  `#{notNull}` exige um valor não nulo. `#{absent}` só se aplica a campos de
  objetos e rejeita um null presente. Use `null` ou `#{null}` para um null explícito.
- `#{number}`, `#{string}`, `#{boolean}`, `#{array}` e `#{object}` verificam tipos.
  `#{uuid}` verifica a forma hexadecimal 8-4-4-4-12. `#{datetime}` aceita
  RFC 3339 com T e Z maiúsculos ou deslocamento de fuso horário e até nove
  casas decimais nos segundos.
- `#{regex:...}` busca uma correspondência na string com expressões regulares
  de Go. Delimite com `^` e `$` para comparar a string inteira. Matchers
  inválidos ou desconhecidos causam falha.
- Escreva `##{ignore}` para o texto literal `#{ignore}`. Os valores fornecidos
  por placeholders permanecem dados mesmo quando contêm a sintaxe de matchers.

<a id="options"></a>
## Ajuste uma fixture

Em `stepport.yaml`, use um caminho relativo à raiz das fixtures, sem segmentos
redundantes. Escolha apenas as opções necessárias para o arquivo. As regras
valem recursivamente.

```yaml
assertions:
  fixtures:
    responses/summary.json:
      allowExtraFields: true
      unorderedArrays: true
      numberTolerance: "0.01"
      timeTolerance: 25ms
```

Use `allowExtraFields` para permitir campos extras nos objetos. Os arrays
ainda precisam ter o mesmo tamanho. A comparação sem ordem associa cada item
esperado a um item recebido distinto, inclusive nas duplicatas. O limite é de
65.536 pares candidatos por comparação, incluindo arrays aninhados. Um array
de 256 itens consome todo o limite.

As duas tolerâncias são absolutas, não negativas e inclusivas. Coloque a
tolerância decimal entre aspas para preservar a precisão. A comparação numérica
aceita até 4096 bytes por número e expoentes explícitos de −4096 a 4096.
Uma tolerância temporal positiva compara horários RFC 3339 como instantes,
mesmo com fusos diferentes. Zero mantém a igualdade exata entre strings.
Use `literal: true` para desativar a sintaxe de matchers no arquivo.

<a id="selectors"></a>
## Selecione campos

Os steps de campos HTTP exigem exatamente um resultado. Zero ou vários
resultados causam falha. Um null selecionado em JSON conta como um resultado.
`should equal` compara uma string literal ou um placeholder inteiro tipado,
sem matchers ou tolerâncias.

- JSONPath aceita a raiz `$` da RFC 9535, nomes de filhos, nomes entre aspas,
  índices de arrays e curingas. Experimente `$.items[-1].id` ou `$['a.b'][*]`.
  Os índices começam em zero e os negativos contam a partir do fim. Curingas
  em objetos seguem a ordem UTF-8 das chaves. Filtros, fatias, uniões e
  descida recursiva não são suportados.
- XPath aceita caminhos absolutos de filhos, `*`, posições a partir de 1 por
  elemento pai e um atributo ou `text()` no fim. Experimente `/receipt/line[2]/@id`.
  Elementos retornam todo o texto descendente concatenado. `text()` seleciona
  os nós de texto diretos. Nomes sem prefixo só correspondem a nomes sem
  namespace. Use a API Go para associar prefixos. Buscas de descendentes com
  `//` e outros predicados não são suportados.

`stepport.JSONPath(value, path)` e `stepport.XPath(document, path, namespaces)`
retornam todas as correspondências em ordem, inclusive um slice vazio quando
não há resultados. Expressões inválidas retornam erros. Ambos aceitam até
4096 bytes e 128 passos de filhos. JSONPath limita as seleções acumuladas
a 1.048.576 nós.

<a id="wait"></a>
## Espere por uma condição

Estes padrões valem para [esperas de mocks HTTP](http-mock.md#waiting) e
steps personalizados. As duas configurações exigem durações positivas.
O intervalo começa ao fim de cada leitura. Uma duração explícita substitui
o padrão naquela espera.

```yaml
assertions:
  wait:
    timeout: 5s
    interval: 50ms
```

Em um step personalizado, execute a ação uma vez. Coloque no callback apenas
uma leitura que possa ser repetida. Aqui, `countReceipts` consulta a quantidade
atual de recibos no seu serviço. Um recibo ausente ainda pode chegar.
Um recibo extra causa falha imediata.

```go
return sc.Eventually(ctx, 0, func(readCtx context.Context) error {
    count, err := countReceipts(readCtx)
    if err != nil {
        return err
    }
    if count == 0 {
        return stepport.Pending(errors.New("receipt not available"))
    }
    return sc.Match(1, count, stepport.MatchOptions{})
})
```

- `Eventually` faz a primeira leitura imediatamente. Só o retorno direto de
  `stepport.Pending(err)` solicita outra leitura. `Pending(nil)` indica sucesso.
  O prazo inclui as leituras. Ao esgotá-lo, o diagnóstico mostra a última
  diferença observada com as credenciais ocultas.
- `Consistently` recebe os mesmos argumentos. Toda leitura deve ter sucesso,
  inclusive a que começa ao fim da janela. O timeout configurado limita cada
  leitura e o tempo que a verificação final pode acrescentar à janela.
- Em Go, zero seleciona a duração padrão. Passe o contexto do callback às
  operações de E/S. O cancelamento é cooperativo e prevalece o prazo mais
  curto do chamador. `WithClock` controla os dados do cenário sem afetar
  a medição do tempo decorrido.

Mantenha escritas e leituras destrutivas, como o consumo de uma mensagem,
fora dos dois callbacks. Consulte os [casos portáveis de espera](../../spec/waits.json).

Nas [esperas do Redis e do PostgreSQL](persistence.md#observations), mantenha
ações fora da verificação. Em um leitor personalizado, chame
`sc.PrepareFixture(name)` uma vez antes de esperar. Ele resolve a expectativa
de texto, JSON ou YAML uma vez e devolve um predicado para leituras sucessivas
no mesmo cenário. Só `false, nil` indica uma divergência comum. Pare diante
de qualquer erro. Cada leitura tem seu próprio limite de comparação.

<a id="extensions"></a>
## Estenda as verificações

Registre um predicado determinístico uma vez por suíte em `Register`. Ele
recebe uma cópia e pode ser executado mais de uma vez em arrays sem ordem.

```go
r.Matcher("paymentCode", func(value any) bool {
    return value == "AUTHORIZED" || value == "DECLINED"
})
```

Use `#{paymentCode}` em uma fixture. Em um step, chame `sc.MatchFixture(name, actual)`
para um arquivo ou `sc.Match(expected, actual, stepport.MatchOptions{})` para
valores decodificados. Use `Literal: true` para expectativas obtidas de um serviço.

Use `sc.MatchFixtureCandidates(name, candidates)` para comparar um conjunto de
valores decodificados com uma fixture JSON ou YAML. O método resolve os
placeholders uma vez e devolve os índices que correspondem, a partir de zero
e na ordem de entrada. Uma seleção vazia é válida. Uma fixture, um candidato
ou uma comparação inválida causa falha em toda a seleção. Arrays sem ordem
compartilham o limite de 65.536 pares de candidatos em todo o conjunto.

Consulte os casos portáveis de [comparação](../../spec/assertions.json) e
[seleção](../../spec/selectors.json).
