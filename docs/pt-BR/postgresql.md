<a id="overview"></a>
# Verifique pagamentos e históricos completos no PostgreSQL

O [P30](../../acceptance/postgresql/features/payment.feature) envia a mesma
requisição duas vezes com a mesma chave. As duas respostas devem identificar
o mesmo pagamento. A base deve conter um único registro de criação para o
cliente e o banco deve ter recebido uma única solicitação de autorização.

O step do P30 na [extensão Go](../../postgresql) funciona com a [v0.5.0](https://github.com/stepport/stepport-go/releases/tag/v0.5.0)
e a [v0.6.0](https://github.com/stepport/stepport-go/releases/tag/v0.6.0). A CLI e a [suíte HTTP](payments.md#run)
dispensam banco de dados.

<a id="run"></a>
## Execute a suíte isolada de PostgreSQL

Na raiz do repositório, use Go 1.26, Python 3.12, Git e Docker Compose v2
com `--wait`. Não é preciso fornecer credenciais nem iniciar os serviços.

```sh
python3 -B scripts/run_postgresql.py
```

O [executor](../../scripts/run_postgresql.py) verifica uma cópia limpa do
[Playground b55818b](https://github.com/stepport/stepport-playground/tree/b55818ba2bd4fd8704023e6671e9e5bac90f88ea)
e compila o serviço localmente. Para obter o mesmo commit de um clone local,
acrescente `../stepport-playground` ao comando. Cada projeto tem seu próprio
serviço, duas instâncias do WireMock e o [PostgreSQL 17.12](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/postgres/Dockerfile)
com imagem fixada por digest. O executor gera credenciais, usa portas
temporárias de loopback e remove seus recursos mesmo se o teste ou a
inicialização falhar.

Espere que `TestPostgreSQLPayment` passe. A [suíte de integração](../../acceptance/postgresql)
usa a tag de compilação `acceptance`. Ela também testa linhas ausentes,
duplicadas e divergentes e confere se a linha de outro cliente permanece
intacta após a limpeza em todos os casos. Só o código de teste precisa de
acesso administrativo para inserir e remover seus próprios dados.
Use bases descartáveis e dados sintéticos.

O mesmo comando executa `TestPostgreSQLHistory` com
[P82 e P83](../../acceptance/postgresql/features/history.feature) e dez
controles negativos. Repita o comando para verificar o isolamento. O P82
consulta o banco de dados após cada um dos cinco POSTs. Uma entrada inválida
não cria linhas nem aciona dependências. Uma autorização e uma recusa para
o mesmo cliente retornam 201. A repetição do primeiro pagamento e o conflito
com a mesma chave preservam as duas linhas, as duas consultas ao cliente
e as duas chamadas ao banco. Uma segunda conexão verifica os IDs originais,
valores, moeda e decisões de forma independente. O P83 usa uma projeção
controlada. O esquema de pagamentos e os centavos inteiros permanecem iguais.

`TestPostgreSQLWait` cobre o [P85](#wait), visibilidade tardia, prazo
excedido e cancelamento. A suíte confirma que a espera não repete o POST.

<a id="rows"></a>
## Compare um resultado completo

A [candidata à v0.9.0](getting-started.md#consumer) mantém `NewResults`
da v0.7.0. Para uma linha na v0.6.0, mantenha [o registro existente](#read).
Se bastar contar pagamentos, a consulta registrada `SELECT COUNT(*) AS n FROM playground.payment_creations WHERE customer_id = $1`
retorna uma linha com um `BigInt` mesmo quando a contagem é zero. Compare
o resultado completo para detectar um ID repetido, uma quantia alterada ou
uma decisão incorreta com a mesma contagem.

Na suíte Go, importe `github.com/stepport/stepport-go/postgresql` e forneça
a URL da conta de leitura dedicada. Registre a consulta uma vez.

```go
history := postgresql.Result{
    Query: postgresql.Query{
        Name: "paymentHistory",
        SQL: `SELECT id, customer_id AS "customerId", amount, currency, status
              FROM playground.payment_creations
              WHERE customer_id = $1 ORDER BY amount, id`,
        Bindings: []postgresql.Type{postgresql.UUID},
        Columns: map[string]postgresql.Type{
            "id": postgresql.UUID, "customerId": postgresql.UUID,
            "amount": postgresql.BigInt, "currency": postgresql.Text,
            "status": postgresql.Text,
        },
    },
    MaxRows: 10, MaxBytes: 4096,
}
suite.Use(postgresql.NewResults(postgresql.Reader{
    URL: os.Getenv("POSTGRES_READER_URL"),
}, history))
```

Passe outros resultados como argumentos. Para incluir o step do P30 na mesma
suíte, forneça as consultas originais em `Reader.Queries`. Os nomes devem ser
únicos. Na feature, escolha o nome e uma fixture JSON ou YAML. O
[exemplo](../../acceptance/fixtures/postgresql/history.json) usa o cliente
da entrada e os dois IDs salvos das respostas originais.

```gherkin
And the PostgreSQL query "paymentHistory" should return rows using "postgresql/history.json"
```

```json
{
  "bindings": ["${customerId}"],
  "order": "ordered",
  "expected": [
    {"id":"${paymentId}", "customerId":"${customerId}", "amount":1250, "currency":"BRL", "status":"AUTHORIZED"},
    {"id":"${declinedId}", "customerId":"${customerId}", "amount":9999, "currency":"BRL", "status":"DECLINED"}
  ]
}
```

- Para [nenhuma linha](../../acceptance/fixtures/postgresql/empty.json), use
  `"expected": []`. O leitor verifica os nomes e tipos PostgreSQL das colunas
  mesmo quando não recebe linhas. Leituras negadas ou interrompidas sempre falham.
- Sempre especifique `order`. Use `ordered` com `ORDER BY` determinístico
  e um critério de desempate. Evite filtrar pelos IDs esperados ou limitar
  a consulta à contagem esperada. Use [`unordered`](../../acceptance/fixtures/postgresql/unordered.json)
  para ignorar a ordem das linhas. Duas cópias exigem duas correspondências.
  A ordem das colunas é livre.
- Inclua cada coluna uma única vez. Os valores são literais após a expansão
  dos placeholders. Somente as colunas em `Result.Nullable` aceitam SQL NULL,
  escrito como `null`. Omitir uma coluna falha mesmo que ela aceite nulos.

<a id="types"></a>
### Escolha os tipos das colunas

Os parâmetros são posicionais e não aceitam nulos. Apenas `UUID`, `BigInt` e
`Text` são válidos como parâmetros. A [projeção tipada](../../acceptance/fixtures/postgresql/details.json)
usa os tipos adicionais **apenas nos resultados**. Cada tipo SQL deve
corresponder exatamente ao tipo registrado.

| Tipo Go | PostgreSQL | Fixture |
|---|---|---|
| `UUID`, `BigInt`, `Text` | `uuid`, `bigint`, `text` | UUID com hífens, inteiro de 64 bits com sinal, string UTF-8 sem NUL. Texto vazio é um valor. |
| `Boolean` | `boolean` | `true` ou `false` |
| `Numeric` | `numeric` | Número exato ou string decimal com sintaxe de número JSON. `"1.20"` equivale a `1.2`. Não há arredondamento. |
| `Date` | `date` | Data de calendário como `"2024-02-29"` |
| `TimestampTZ` | `timestamptz` | RFC 3339 com `T`, fuso (`Z` ou ±HH:MM) e até seis casas decimais. Compare instantes em UTC. |
| `JSON`, `JSONB` | `json`, `jsonb` | Envolva o documento em `{"json":valor}`. `{"json":null}` representa nulo JSON. A ordem das chaves é livre, os arrays preservam a ordem e campos ausentes diferem de nulos. |

Os anos devem estar entre 0001 e 9999, inclusive após a conversão para UTC.
Decimais, inclusive números JSON, aceitam até 4096 bytes e expoente explícito
de −4096 a 4096. JSON permite até 128 níveis de objetos e arrays. Chaves
duplicadas no JSON recebido, valores não finitos, números de ponto flutuante
fornecidos por Go e tipos sem suporte falham. O PostgreSQL pode normalizar
JSONB antes da leitura.

<a id="limits"></a>
### Diagnostique o resultado

As [consultas registradas](../../acceptance/postgresql/catalogue_test.go)
aceitam até 64 colunas. `MaxRows` tem padrão de 100 linhas e máximo de 1000.
`MaxBytes` tem padrão de 1 MiB e máximo de 4 MiB para os dados dos campos
em formato texto, somados em todas as linhas. As células esperadas normalizadas
têm limite total separado de 4 MiB. O leitor usa UTF-8, datas ISO e UTC.
Os [prazos de leitura e encerramento](#verification) valem para os dois
steps. A comparação sem ordem conta linhas completas sem testar permutações.

Para `invalid columns`, confira os aliases e tipos SQL. Para `invalid value`,
confira a coluna indicada e se ela aceita nulos. Para `missing rows` ou
`extra rows`, verifique o filtro e o histórico de criações. Uma divergência
indica a primeira linha e coluna diferentes no modo ordenado ou a primeira
linha esperada sem correspondência no modo sem ordem. A numeração começa em um.
Ultrapassar o limite de linhas ou bytes faz a asserção falhar sem aceitar um
resultado truncado. Execute os [casos de linhas](../../spec/postgresql-rows.json)
e [casos de valores](../../spec/postgresql-values.json) com `go test ./postgresql`.

<a id="wait"></a>
## Aguarde as linhas e reutilize o ID do pagamento

No [P85](../../acceptance/postgresql/features/wait.feature), envie um pagamento.
Uma conexão separada confere a criação já confirmada logo após o 201.
Mantenha o ID original como `paymentId` em [first.json](../../acceptance/fixtures/postgresql/first.json).
A [consulta registrada](../../acceptance/postgresql/catalogue_test.go) usa
ordem determinística. Só linhas ausentes, extras ou diferentes permitem
outro SELECT completo dentro do [prazo único](persistence.md#observations).

```gherkin
    And the PostgreSQL query "paymentHistory" should return rows using "postgresql/first.json" within "3s"
    And I save the PostgreSQL result "paymentHistory" field "$[0].id" as "storedPaymentId"
```

O [endpoint de GET](../../acceptance/postgresql/stepport.yaml) usa
`/payments/${storedPaymentId}`. Compare a resposta com ID, valor, moeda,
cliente e decisão originais. O executor também confere um POST, um GET,
uma consulta ao cliente e uma autorização.

Capture a partir de `postgresql.rows` ou `postgresql.wait`. A raiz é o
array observado. Use posições a partir de zero para linhas ordenadas.
Sem ordem, só um resultado com uma linha permite captura. Resultados
vazios e a verificação legada de uma linha não deixam dados para captura.
BigInt e Numeric preservam os dígitos exatos como `json.Number`. Booleanos
continuam booleanos. Texto, UUID, data ISO e instante UTC são strings.
SQL NULL vira um nulo armazenado. Uma coluna JSON mantém o objeto
`{"json": ...}`, o que distingue JSON null de SQL NULL. Selecione o
valor interno pelo membro `.json`. Um membro ausente faz a seleção falhar.

Para testar visibilidade tardia, o teste isolado mantém uma inserção em
uma transação. Só o administrador lê os contadores de varreduras e confirma
após duas leituras, mantém a linha invisível até o prazo ou cancela a chamada.
Esses controles não executam ações HTTP. A aplicação continua confirmando
antes do 201. Execute a suíte duas vezes para testar novos clientes e reversões.

<a id="read"></a>
## Registre uma consulta de uma linha

Para a candidata à v0.9.0, mantenha `revision` em
`46e9572e95995bff199ea9927f08d24c8ee2035e` no [módulo do guia inicial](getting-started.md#consumer).
Use esse commit para o exemplo, a CLI, a biblioteca e a extensão.
Instale a extensão e verifique o registro dos steps sem banco de dados.

```sh
go get "github.com/stepport/stepport-go/postgresql@$revision"
go test -count=1 -v -run '^TestPostgreSQLCatalogue$' github.com/stepport/stepport-go/acceptance/postgresql
```

O teste `TestPostgreSQLCatalogue` deve passar. Ele verifica a correspondência
dos steps. Use o [executor isolado](#run) para executar o pagamento e ler a linha.

Importe `github.com/stepport/stepport-go/postgresql` no teste Go. Use uma URL
`postgres://` ou `postgresql://` com usuário, host e nome da base no servidor
primário. Conceda ao usuário de leitura acesso ao esquema e apenas `SELECT`
na tabela consultada. Mantenha credenciais fora de features, fixtures e logs.
A [configuração](../../acceptance/postgresql/stepport.yaml) cobre HTTP e fixtures.
A suíte fornece a URL e o SQL fixo e confiável diretamente em Go.

```go
suite := stepport.New(stepport.WithConfig("stepport.yaml"))
suite.Use(httpclient.New(), httpmock.New(), postgresql.New(
    os.Getenv("POSTGRES_READER_URL"),
    postgresql.Query{
        Name: "paymentByCustomer",
        SQL: `SELECT id, customer_id AS "customerId", amount, currency, status
              FROM playground.payment_creations
              WHERE customer_id = $1
              LIMIT 2`,
        Bindings: []postgresql.Type{postgresql.UUID},
        Columns: map[string]postgresql.Type{
            "id": postgresql.UUID, "customerId": postgresql.UUID,
            "amount": postgresql.BigInt, "currency": postgresql.Text,
            "status": postgresql.Text,
        },
    },
))
```

Use esta suíte no [teste autônomo ou no executor Godog existente](core.md#standalone).
A feature seleciona um nome registrado e uma [fixture](../../acceptance/fixtures/postgresql/payment.json).
Ela não pode fornecer SQL, identificadores de colunas nem strings de conexão.

```gherkin
And the PostgreSQL query "paymentByCustomer" should return one row using "postgresql/payment.json"
```

```json
{
  "bindings": ["${customerId}"],
  "expected": {
    "id": "${paymentId}", "customerId": "${customerId}",
    "amount": 1250, "currency": "BRL", "status": "AUTHORIZED"
  }
}
```

Use um único `SELECT` fixo por [consulta registrada](../../acceptance/postgresql/catalogue_test.go).
Os nomes diferenciam maiúsculas de minúsculas. Use nomes únicos para as
consultas e os nomes exatos das colunas. Comece cada nome com uma letra ASCII
ou sublinhado, seguido de até 62 letras ASCII, dígitos ou sublinhados. Use
um alias no SQL para adaptar outros nomes de coluna.
Os tipos aceitos são `UUID`, `BigInt` e `Text`. A fixture JSON ou YAML contém
apenas `bindings` na ordem dos parâmetros e `expected` com um valor não nulo
por coluna. Use um UUID com hífens e um inteiro de 64 bits com sinal sem
aspas. Um UUID ausente ou inválido causa falha antes da conexão.
O driver vincula `customerId` a `$1`. Filtre apenas pelo cliente para que um
ID diferente não oculte uma duplicata. `LIMIT 2` basta para distinguir zero,
uma ou várias linhas. Só `paymentId` vem da resposta. Os dados de entrada
do teste e o mock que aprova o pagamento definem os demais valores esperados.

<a id="replay"></a>
## Observe a criação e a repetição da requisição

1. Gere um UUID para o cliente e outro para `Idempotency-Key`.
   Comece sem linhas para esse cliente.
2. Envie o [pagamento](../../acceptance/fixtures/requests/payment.json).
   Exija 201 e o [corpo da resposta de autorização](../../acceptance/fixtures/responses/payment-created.json).
   Salve `$.id` como `paymentId`, verifique `Location` e leia a linha imediatamente.
3. Defina de novo o header da chave, que vale para uma única requisição.
   Repita o mesmo pagamento. Exija 201, o mesmo ID, corpo e `Location` e o
   header de correlação da requisição atual. Leia de novo. Cada leitura deve
   encontrar uma única linha correspondente a 1250 centavos (R$ 12,50).
4. Confira a contagem e os campos de forma independente em outra conexão.
   Verifique nos dois registros do WireMock se houve uma única consulta ao
   cliente e um único `POST /authorizations` ao banco com os dados do teste.

<a id="storage"></a>
## Registro de criação no Playground

A [fixture opcional](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/pt-BR/postgresql.md#configuration)
grava cada nova decisão com resposta 201 em `playground.payment_creations`.
Alterações, estornos e exclusões afetam apenas o estado atual do pagamento.
Repetir a criação nunca restaura um pagamento excluído nem insere outra linha.

| Coluna | Tipo no PostgreSQL | Valor obrigatório |
|---|---|---|
| `id` | `uuid PRIMARY KEY` | ID do pagamento gerado e retornado pelo primeiro POST |
| `customer_id` | `uuid NOT NULL` | Cliente da requisição, sem restrição de unicidade |
| `amount` | `bigint NOT NULL` | Inteiro positivo em centavos |
| `currency` | `text NOT NULL` | `BRL` |
| `status` | `text NOT NULL` | Decisão inicial do banco, `AUTHORIZED` ou `DECLINED` |

A [chave de idempotência](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/pt-BR/index.md#lifecycle)
vale para todos os clientes de uma instância em execução e fica apenas na
memória. Dados inválidos não geram chamadas nem gravações. Uma falha na
consulta do cliente libera a chave. Reutilizar a chave com outros dados
válidos retorna 409 `IDEMPOTENCY_CONFLICT` sem chamadas ou gravações adicionais.
Requisições idênticas simultâneas compartilham uma tentativa até o commit,
mesmo se uma requisição em espera for cancelada.

Após tentar chamar o banco, o serviço guarda até os erros associados à
chave, mesmo se o cliente se desconectar. Só após confirmar a inserção o
serviço disponibiliza o pagamento em memória, envia a notificação quando
aplicável e retorna 201. Uma falha de gravação retorna 503
`PAYMENT_STORAGE_UNAVAILABLE` sem `Location`, pagamento em memória ou
notificação. Um rollback confirmado deixa zero linhas. Se a confirmação do commit se
perder, pode haver zero ou uma linha. Em caso de dúvida, faça o teste falhar.
Repetir com a mesma chave não refaz a cobrança nem a inserção. Tentar de
novo sem chave, após reiniciar o serviço ou em outra instância pode causar
outra cobrança.

<a id="verification"></a>
## Interprete os resultados

Cada asserção imediata abre uma conexão nova e executa uma consulta em uma transação
somente de leitura. O prazo de um segundo cobre conexão, execução e leitura.
Prevalecem prazos mais curtos de quem fez a chamada. O cancelamento impede
ou interrompe a leitura. A extensão descarta resultados parciais, fecha o
conjunto de resultados e libera a conexão. Só [esperas explícitas](#wait)
repetem uma consulta completa.

| Resultado | Significado |
|---|---|
| `missing` | Nenhuma linha para o cliente |
| `duplicate` | Uma segunda linha, mesmo que a primeira corresponda ao esperado |
| `mismatch` | Uma linha com valor nulo, tipo incorreto ou valor diferente. Compare UUIDs por valor, quantias como inteiros de 64 bits com sinal e textos por igualdade exata |
| `unavailable` | Falha de conexão, consulta ou fluxo de dados, mesmo após uma linha correta |
| `timeout`, `cancelled` | Prazo esgotado ou cancelamento por quem fez a chamada |

Os diagnósticos omitem SQL, credenciais, erros brutos, parâmetros e conteúdo
das linhas. Nas verificações imediatas, o encerramento tem prazo próprio de um segundo.
Falhas de limpeza acompanham a falha original. Verifique os
[casos portáveis](../../spec/postgresql.json) e a extensão sem banco de dados.

```sh
go test -run '^TestPostgreSQLContract$' .
go test ./postgresql ./acceptance/postgresql
```
