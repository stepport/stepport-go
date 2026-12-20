<a id="overview"></a>
# Piloto de verificações agrupadas de resposta

**Mantenha as verificações individuais e as fixtures de corpo.** Cinco
asserções de pagamento ocupam sete linhas na tabela. Ambas as formas deixam
passar uma troca de moeda que a fixture de corpo atual detecta. As frases do
piloto funcionam apenas nos [testes Go](../../httpclient/response_pilot_test.go).
A CLI e os [cenários originais](payments.md) mantêm a gramática atual.

O primeiro comando usa recibos em um servidor local e observações gravadas.
O segundo executa os três pilotos na [pilha descartável de pagamentos](payments.md#run).

```sh
go test -count=1 -run ResponsePilot ./httpclient
python3 scripts/run_payment.py --pilots
```

<a id="payment"></a>
## Confira um pagamento com um único envio

A [feature comparativa](../../httpclient/testdata/pilot/responses.feature)
gera o ID de cliente, ativa dois mocks e envia o
[pagamento](../../acceptance/fixtures/requests/payment.json) uma vez.
As duas listas verificam a mesma resposta, sem precisar de outro POST.

```gherkin
Then the HTTP response status should be 201
And the HTTP response header "Content-Type" should equal "application/json"
And the HTTP response field "$.status" should equal "AUTHORIZED"
And the HTTP response body should be at most 256 bytes
And the HTTP response time for "completion" should be at most "5s"
And the selected response should satisfy
  | property            | comparison | expected         |
  | status              | exactly    | 201              |
  | header Content-Type | exactly    | application/json |
  | field $.status      | exactly    | "AUTHORIZED"     |
  | bytes               | at most    | 256              |
  | completion          | at most    | 5s               |
```

Mantenha a contagem de chamadas ao banco e a [fixture do corpo completo](../../acceptance/fixtures/responses/payment-created.json)
nas duas variantes. A fixture verifica ID, cliente, valor, moeda e decisão.
Trocar apenas BRL por USD preserva a decisão, o status, o tipo de conteúdo,
o tamanho e o tempo decorrido. A fixture aponta `$.currency`. O piloto
mantém a verificação separada da decisão para medir o custo de uma asserção de campo.

<a id="receipts"></a>
## Compartilhe o contrato dos recibos

Os perfis `fixed` e `streamed` entregam os mesmos quatro bytes. Confira cada
resposta após a conclusão com estes steps.

```gherkin
Then the HTTP response status should be 200
And the HTTP response header "Content-Type" should equal "text/plain; charset=utf-8"
And the HTTP response body should be 4 bytes
And the HTTP response time for "completion" should be at most "2s"
```

Uma linha do piloto transfere as mesmas quatro verificações para [receipt.json](../../httpclient/testdata/pilot/receipt.json).

```gherkin
Then the selected response should satisfy "receipt.json"
```

Uma resposta de quatro bytes como `FAIL` ainda atende ao requisito de
tamanho. Confira o conteúdo separadamente quando ele importar. Mantenha os
[limites de tempo do P35](http-measurements.md#client) para distinguir um
atraso no primeiro byte de um atraso na conclusão.

<a id="rules"></a>
## Leia uma linha

As duas formas validam de 1 a 32 linhas antes de inspecionar a resposta
selecionada e armazenada em memória. A tabela exige os três cabeçalhos
acima na ordem indicada. O arquivo contém trios ordenados de strings na
pasta de fixtures do piloto. O [leitor de fixtures](resources.md) limita o
tamanho e exige um caminho relativo para um arquivo JSON. Arquivos inválidos,
acessos fora da pasta, tabelas ou Doc Strings extras no step de arquivo e
linhas malformadas falham. O piloto verifica campos apenas em JSON. Use
verificações individuais para respostas YAML. Os literais seguem os limites
numéricos atuais, inclusive dentro de arrays, sem interpolação.

| Propriedade | Comparação | Significado |
|---|---|---|
| `status` | `exactly` | Inteiro de 100 a 599 |
| `header Name` | `exactly` | Nome sem distinção entre maiúsculas e minúsculas, uma única string exata. Valores ausentes ou repetidos falham. |
| `field $.path` | `exactly` | Um resultado JSONPath e um literal JSON. Número difere de string. Um nulo selecionado corresponde a `null`. A ausência ou multiplicidade de resultados falha. |
| `bytes` | `exactly`, `at least`, `at most` | Bytes lidos do corpo, inclusive zero para um corpo vazio |
| `completion`, `first body byte` | `at least`, `at most` | Duração Go não negativa com unidade, medida a partir do início da requisição. Um corpo vazio não tem primeiro byte. |

Os limites são inclusivos. A execução para na primeira falha. Diagnósticos
como `file row 3: bytes mismatch` identificam a linha de dados, contada a
partir de um, e a propriedade sem expor valores de cabeçalhos, corpos,
seletores ou caminhos.

<a id="results"></a>
## Compare a cobertura e o esforço de leitura

Conte as linhas não vazias de asserção, incluindo cabeçalhos. Nas duas
variantes, o pagamento acrescenta quatro linhas de preparo e envio, uma
verificação de fixture e uma contagem de chamadas ao banco. Cada recibo
exige um GET. Os dois perfis compartilham um único Scenario Outline, então
as quatro verificações atuais já são escritas uma vez só.

| Verificação | Linhas individuais | Linhas da tabela | Expectativa externa |
|---|---:|---:|---|
| Pagamento | 5 | 7 | Ambas mantêm a fixture de corpo com cinco campos |
| Recibo compartilhado | 4 | 6 | 1 linha na feature e 6 no JSON, incluindo 4 verificações |
| Recibo vazio | 1 | 3 | Nenhuma |

Os [15 casos comparativos](../../spec/pilots/response.json) concordam em
cinco sucessos e dez falhas. Cobrem status, valores ausentes ou repetidos,
tipos JSON, tamanho em UTF-8, tempo e medições indisponíveis. Os testes
selecionam uma resposta anterior pelo nome e conferem a preservação do
histórico e dos valores salvos em caso de sucesso ou falha. Alterar cada
propriedade do recibo compartilhado separadamente também gera falha na
linha correspondente do arquivo. A execução integrada exige um POST de
pagamento e três GETs de recibos. O servidor local conta os três GETs de
forma independente.

- **Mantenha** os steps individuais e as fixtures estritas de corpo pela
  cobertura e pela indicação direta da falha. O recibo vazio exige só um step.
- **Descarte** esta tabela genérica. A [tabela de tentativas](pilot-attempts.md)
  alinha tentativas comparáveis. Aqui cada linha exige regras diferentes e
  a tabela acrescenta duas linhas sem detectar outros defeitos.
- **Revise** a ideia do arquivo apenas se várias features independentes
  repetirem um contrato. Mostre as verificações no ponto de uso antes de
  considerar a adoção. Aqui o Scenario Outline já elimina a repetição.

Essas contagens descrevem exemplos e verificações automatizadas. Os [tempos
de aprendizado e diagnóstico por pessoas](author-baseline.md) ainda não foram medidos.
