<a id="overview"></a>
# Verifique um único pagamento no PostgreSQL

O [P30](../../acceptance/postgresql/features/payment.feature) envia a mesma
requisição duas vezes com a mesma chave. As duas respostas devem identificar
o mesmo pagamento. A base deve conter um único registro de criação para o
cliente e o banco deve ter recebido uma única solicitação de autorização.

A [extensão Go](../../postgresql) está disponível na
[v0.3.0](https://github.com/stepport/stepport-go/releases/tag/v0.3.0)
e na [candidata v0.4.0](release-notes.md). A CLI e a [suíte HTTP](payments.md#run)
mantêm o catálogo integrado e dispensam banco de dados.

<a id="run"></a>
## Execute P30 em ambiente isolado

Na raiz do repositório, use Go 1.26, Python 3.12, Git e Docker Compose v2
com `--wait`. Não é preciso fornecer credenciais nem iniciar os serviços.

```sh
python3 -B scripts/run_postgresql.py
```

O [executor](../../scripts/run_postgresql.py) verifica uma cópia limpa do
[Playground 4996047](https://github.com/stepport/stepport-playground/tree/49960471c1823abc3d259c123b8510d42845a622)
e compila o serviço localmente. Para obter o mesmo commit de um clone local,
acrescente `../stepport-playground` ao comando. Cada projeto tem seu próprio
serviço, duas instâncias do WireMock e o [PostgreSQL 17.12](https://github.com/stepport/stepport-playground/blob/49960471c1823abc3d259c123b8510d42845a622/postgres/Dockerfile)
com imagem fixada por digest. O executor gera credenciais, usa portas
temporárias de loopback e remove seus recursos mesmo se o teste ou a
inicialização falhar.

Espere que `TestPostgreSQLPayment` passe. A [suíte de integração](../../acceptance/postgresql)
usa a tag de compilação `acceptance`. Ela também testa linhas ausentes,
duplicadas e divergentes e confere se a linha de outro cliente permanece
intacta após a limpeza em todos os casos. Só o código de teste precisa de
acesso administrativo para inserir e remover seus próprios dados.
Use bases descartáveis e dados sintéticos.

<a id="read"></a>
## Registre uma consulta somente de leitura

No [módulo do guia inicial](getting-started.md#consumer), mantenha `revision`
com o commit ou a tag da biblioteca. Instale a extensão e verifique o
registro do step do P30 sem banco de dados.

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

A [fixture opcional](https://github.com/stepport/stepport-playground/blob/49960471c1823abc3d259c123b8510d42845a622/docs/pt-BR/postgresql.md#configuration)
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

A [chave de idempotência](https://github.com/stepport/stepport-playground/blob/49960471c1823abc3d259c123b8510d42845a622/docs/pt-BR/index.md#lifecycle)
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

Cada asserção abre uma conexão nova e executa uma consulta em uma transação
somente de leitura. O prazo de um segundo cobre conexão, execução e leitura.
Prevalecem prazos mais curtos de quem fez a chamada. O cancelamento impede
ou interrompe a leitura. A extensão descarta resultados parciais, fecha o
conjunto de resultados e libera a conexão. Ela não consulta em loop nem
repete a tentativa.

| Resultado | Significado |
|---|---|
| `missing` | Nenhuma linha para o cliente |
| `duplicate` | Uma segunda linha, mesmo que a primeira corresponda ao esperado |
| `mismatch` | Uma linha com valor nulo, tipo incorreto ou valor diferente. Compare UUIDs por valor, quantias como inteiros de 64 bits com sinal e textos por igualdade exata |
| `unavailable` | Falha de conexão, consulta ou fluxo de dados, mesmo após uma linha correta |
| `timeout`, `cancelled` | Prazo esgotado ou cancelamento por quem fez a chamada |

Os diagnósticos omitem SQL, credenciais, erros brutos, parâmetros e conteúdo
das linhas. O encerramento da conexão tem seu próprio prazo de um segundo.
Falhas de limpeza acompanham a falha original. Verifique os
[casos portáveis](../../spec/postgresql.json) e a extensão sem banco de dados.

```sh
go test -run '^TestPostgreSQLContract$' .
go test ./postgresql ./acceptance/postgresql
```
