<a id="overview"></a>
# Experimente duas formas de inspecionar chamadas concluídas aos mocks

**Mantenha a fixture atual no P10. Revise a tabela do P29 antes de adotá-la.**
A tabela agrupa um cabeçalho e um campo do mesmo evento, mas ocupa mais
linhas e muda a forma de usar os valores nos próximos steps. Apenas o
binário de teste a registra. A CLI, o [P10](../../acceptance/features/resilience.feature)
e o [P29](../../acceptance/features/mocks.feature) mantêm a sintaxe atual.

Na raiz do repositório, execute os [blocos em comparação](../../httpmock/testdata/capture.feature)
com um registro local de requisições. Depois, experimente as alternativas nos
cenários completos com o [ambiente descartável](payments.md#run). O segundo
comando requer Docker.

```sh
go test -count=1 -run '^TestCapturePilot$' ./httpmock
python3 scripts/run_payment.py --pilots
```

| Bloco comparado | Steps | Linhas não vazias da feature | Linhas da fixture compartilhada | GETs ao registro |
|---|---:|---:|---:|---:|
| P10 original | 11 | 11 | 7 | 15 |
| P10 reduzido | 8 | 8 | 7 | 10 |
| P29 original | 2 | 2 | 13 | 2 |
| P29 com tabela | 1 | 4 | 13 | 1 |

Conte cada fixture uma vez. Inclua o cabeçalho da tabela e as linhas de dados.
O bloco do P10 vai da contagem de consultas ao segundo status, incluindo os
quatro limites de tempo. No P29, contamos apenas as duas capturas ou a tabela
que as substitui. Medimos os GETs com registros controlados do WireMock. Cada
inspeção de todas as chamadas lê cada mapeamento uma vez (dois no P10). Cada
verificação numerada lê o registro completo uma vez. Esses blocos enviam zero
requisições à aplicação. A preparação, a limpeza e as verificações posteriores
ficam fora da contagem. Não medimos o tempo de uso por pessoas.

<a id="every"></a>
## P10 · Confira cada consulta com uma fixture

O original inclui três verificações do conjunto inteiro.

```gherkin
And every request to HTTP mock "customer-recovers" should have header "X-Correlation-ID" equal to "${traceId}"
And every request to HTTP mock "customer-recovers" should omit header "Authorization"
And every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"
```

A versão reduzida começa com estes steps.

```gherkin
And the HTTP mock "customer-recovers" should have been called 2 times
And every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"
And the HTTP mock "customer-recovers" attempt 1 should have recorded status 503
```

Mantenha as verificações de tempo e o status 200 na segunda tentativa.
Remova a verificação separada da requisição dessa tentativa apenas se o
registro estiver completo e estável. A [fixture de consulta](../../acceptance/fixtures/requests/customer-lookup.yaml)
já exige GET, o caminho do cliente, um único valor de correlação esperado,
a ausência dos cabeçalhos Authorization e Idempotency-Key e o corpo vazio.
Outros campos podem estar presentes. O resultado do pagamento e a contagem
de chamadas ao banco permanecem independentes.

As duas versões rejeitaram todos os oito defeitos com registro estável nos
[casos registrados](../../spec/pilots/captures.json), incluindo caminho errado,
correlações misturadas e vazamento de credenciais. As verificações individuais
identificam o cabeçalho. A fixture informa quantas requisições corresponderam.
Quando o teste substituiu a segunda requisição após oito leituras, o original
detectou o caminho errado na verificação numerada. A versão reduzida deixou
o erro passar. Nenhuma versão garante um histórico consistente entre leituras.
O [piloto de tentativas](pilot-attempts.md) agrupa ordem e tempo em uma leitura.

Confira cada envio separadamente ao reutilizar uma chave após uma falha.
A [repetição no Playground](https://github.com/stepport/stepport-playground/issues/49)
prevê duas consultas por correlação, quatro no total. Um único `every request`
com um só ID de correlação não descreve os dois envios.

<a id="capture"></a>
## P29 · Salve dois valores do mesmo evento

Após duas chamadas, a [fixture de teste](../../acceptance/fixtures/requests/bank-probe.yaml)
seleciona a requisição com os valores de `tag` na ordem `payment, trial`.
O original a seleciona duas vezes.

```gherkin
And I save header "X-Channel" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "capturedChannel"
And I save field "$.amount" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selectedAmount"
```

O piloto a seleciona uma vez. A próxima asserção passa a ler um valor aninhado.

```gherkin
And I save values from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selection"
  | source | selector  | key     |
  | header | X-Channel | channel |
  | field  | $.amount  | amount  |
And the HTTP response field "$.acceptedAmount" should equal "${selection.amount}"
```

Exija exatamente um evento correspondente e um único valor por seletor.
Use uma chave de campo diferente por linha. O step substitui o objeto
`selection` inteiro apenas se todas as linhas passarem. As duas variantes
rejeitaram seis defeitos com registro estável, incluindo zero ou duas
correspondências e valores de query fora de ordem ou em excesso. Com o
segundo campo ausente, o original já havia salvo o cabeçalho. A tabela
indicou a linha 2 sem exibir dados e preservou todos os valores anteriores.

Quando o registro substituiu um evento correspondente entre leituras, as
capturas separadas de propriedades extras combinaram valores de eventos
diferentes. A tabela manteve os dois valores da primeira leitura. Uma
duplicata que chegou depois dessa leitura escapou da tabela e fez a segunda
captura original falhar. Use uma [janela de observação](http-observations.md#windows)
separada para chamadas tardias.

Uma verificação no singular exige uma chamada no total. `every request`
exige pelo menos uma e confere todas. Uma verificação numerada inspeciona uma
tentativa na ordem observada. Uma rota errada pode escapar dos três escopos.
Mantenha separadas as [verificações de silêncio do provider e de requisições sem correspondência](http-observations.md#scope).
