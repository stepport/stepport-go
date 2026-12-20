<a id="overview"></a>
# Notas da versão v0.7.0 do StepPort Go (rascunho)

Um pagamento e sua repetição podem retornar 201 e ainda assim gerar dois
registros de criação. Um relatório pode ter o ID correto e a contagem errada.
A candidata à v0.7.0 acrescenta **dez steps opcionais** para verificar o que
o serviço armazenou e reutilizar dados verificados em requisições HTTP.
Os 99 steps integrados e as duas verificações de repetição continuam disponíveis.

[Instale a candidata](getting-started.md#consumer) pelo [commit 6fec443](https://github.com/stepport/stepport-go/commit/6fec44300d143cf4b041418f2c3e78543673fa43).
A última versão publicada é a [v0.6.0](https://github.com/stepport/stepport-go/releases/tag/v0.6.0).
Acompanhe as verificações na [issue #149](https://github.com/stepport/stepport-go/issues/149).

<a id="changes"></a>
## O que mudou desde a v0.6.0

| Etapa | O que experimentar |
|---|---|
| 1. Contratos | Os [exemplos compartilhados](persistence.md#examples) distinguem um registro ausente de um leitor indisponível. Os catálogos portáteis aceitam várias formas por extensão. |
| 2. Redis | [P78–P81](redis.md#records) verificam ausência, conteúdo JSON e expiração absoluta original. Registros nomeados também aceitam texto. Uma leitura posterior não pode renovar o prazo. |
| 3. PostgreSQL | [P82–P83](postgresql.md#rows) comparam resultados completos, inclusive conjuntos vazios, quantidade de repetições de cada linha e valores tipados. Só contar as linhas deixaria passar uma segunda aprovação no lugar de uma recusa. |
| 4. Espera e captura | [P84](redis.md#wait) confere a contagem do momento da solicitação mesmo após um terceiro pagamento. [P85](postgresql.md#wait) lê o ID do pagamento já gravado e o usa em um GET. Só a leitura se repete. |
| 5. Escrita de testes | [Encontre um step](steps.md#storage), [exporte snippets](snippets.md#storage) e [verifique uma feature](check.md#storage) sem instalar leitores. O [guia de adoção](persistence-adoption.md) investiga duas falhas deliberadas e mostra um exemplo de estoque com chaves próprias. |

<a id="steps"></a>
## Escolha um step de persistência

| Tarefa | Redis | PostgreSQL |
|---|---|---|
| Manter as verificações da v0.6.0 | `redis.record` (P31) | `postgresql.row` (P30) |
| Verificar agora | `redis.absent`, `redis.present`, `redis.match` | `postgresql.rows` |
| Aguardar com prazo | `redis.waitAbsent`, `redis.waitPresent`, `redis.waitMatch` | `postgresql.wait` |
| Salvar um campo sem repetir a leitura | `redis.capture` | `postgresql.capture` |

No [P85](../../acceptance/postgresql/features/wait.feature), o resultado
da consulta registrada deve corresponder à fixture completa antes de o
cenário poder salvar o ID.

```gherkin
    And the PostgreSQL query "paymentHistory" should return rows using "postgresql/first.json" within "3s"
    And I save the PostgreSQL result "paymentHistory" field "$[0].id" as "storedPaymentId"
```

Só uma diferença que ainda pode desaparecer permite outra tentativa.
Erro de leitura, fixture inválida ou cancelamento interrompem a espera.
A captura usa o último resultado verificado com sucesso no cenário.
Uma nova leitura pela mesma extensão invalida esse resultado, mesmo
que a leitura falhe. [Observações repetidas](persistence.md#observations)
não descartam uma gravação transitória entre leituras.

<a id="preview"></a>
## Verifique os dez cenários de persistência sem Docker

Após seguir o [guia inicial em shell POSIX](getting-started.md#consumer),
volte à raiz do repositório no mesmo terminal. Mantenha `consumer` com o
caminho do módulo temporário e `revision` com o commit da candidata.
Comece sem sobrescritas `STEPPORT_`. Os endereços locais atendem à
configuração HTTP. Nenhuma requisição é enviada.

```sh
(
  set -e
  preview=$(mktemp -d)
  git archive "$revision" acceptance | tar -xf - -C "$preview"
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  cli="$consumer/bin/stepport"
  "$cli" steps --catalogue redis --id redis.waitMatch
  "$cli" steps --catalogue postgresql --id postgresql.rows
  "$cli" snippets --catalogue redis,postgresql --guided > "$preview/storage.code-snippets"
  for store in redis postgresql
  do
    cd "$preview/acceptance/$store"
    "$cli" check --catalogue "$store" --strict features
  done
)
```

Espere `Checked 6 scenarios, 173 steps.` para Redis e
`Checked 4 scenarios, 98 steps.` para PostgreSQL. Juntos, os catálogos
oferecem oito formas de Redis e quatro de PostgreSQL além dos 99 steps
integrados. A exportação guiada inclui dois modelos de feature e totaliza
113 entradas.

Os dois modos verificam fixtures de persistência. Acrescente `--strict`
para verificar as fixtures HTTP. Um aviso `deferred:` em stderr mantém o
código de sucesso. Só a suíte Go com os leitores registrados pode confirmar
vínculos, permissões, dados reais e tempos. O `stepport run` aceita apenas
os steps integrados.

Execute as suítes de [HTTP](payments.md#run), [Redis](redis.md#run) e
[PostgreSQL](postgresql.md#run) separadamente. As três usam a mesma
[revisão do Playground](https://github.com/stepport/stepport-playground/commit/9d4d583e93f9f7fd89a4c0ce052b2c3bf71eed8c)
e o WireMock 3.13.2-3. A suíte HTTP cobre 75 cenários e uma repetição do P01.

<a id="compatibility"></a>
## Atualize a partir da v0.6.0

- Use Go 1.26.12 ou um patch mais recente da série 1.26. Mantenha a CLI,
  a biblioteca e as extensões na mesma revisão. O Godog v0.16.0, as dependências
  do módulo, as fixtures existentes e o catálogo HTTP padrão continuam iguais.
  A CLI e o consumidor HTTP dispensam drivers de persistência. Verifique se os
  novos padrões conflitam com steps próprios nas [suítes Godog existentes](core.md#existing).
- Mantenha `redis.New` e `postgresql.New` para as verificações originais.
  Registre cada provedor uma vez. Para combinar verificações antigas e novas,
  use `Reader.Replay` com [`redis.NewRecords`](redis.md#records) ou
  `Reader.Queries` com [`postgresql.NewResults`](postgresql.md#rows).
  Defina em Go o escopo das chaves, as credenciais e as consultas SELECT
  parametrizadas. Autorize `GETRANGE` para limitar a leitura dos registros
  nomeados no Redis. O leitor original de repetição usa `GET`.
- As [colunas de resultado no PostgreSQL](postgresql.md#types) agora aceitam
  booleanos, decimais exatos, datas, timestamps com fuso horário, JSON e JSONB.
  Declare explicitamente as colunas que admitem nulos. NULL do SQL e null do
  JSON são distintos. Os parâmetros continuam aceitando apenas UUID, BigInt
  e Text. Text exige UTF-8 válido sem NUL. O leitor impõe o modo somente
  leitura e o prazo mesmo se as opções de conexão variarem entre maiúsculas
  e minúsculas. Leituras fora do prazo e erros de limpeza podem causar falha.
- Quem cria extensões pode usar [`(*Scenario).PrepareFixture`](../../assertion.go)
  para resolver uma expectativa uma única vez e repetir as comparações.
  Ferramentas podem consultar [`spec.StorageCatalogue`](../../spec/storage.go)
  com `redis` ou `postgresql`. Consumidores com esquema JSON rígido devem
  aceitar o array opcional [`additionalSteps`](design.md#optional-grammar),
  contar o `step` original uma vez e associar os casos por ID.

<a id="rollback"></a>
## Volte à v0.6.0

Restaure em conjunto as features, fixtures, configurações de registro,
scripts e preferências do editor. Remova as chamadas às novas APIs e a opção
`--catalogue`. Para ensaiar a reversão no módulo temporário do guia inicial,
execute os comandos abaixo.

```sh
cd "$consumer"
revision=v0.6.0
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$consumer/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check
```

A CLI e o módulo devem indicar `v0.6.0`. Espere que os dois testes Go passem
e que a CLI exiba `Checked 1 scenario, 3 steps.` No seu projeto, restaure
os arquivos do módulo que você guardou. A reversão do framework preserva
os dados do serviço.
