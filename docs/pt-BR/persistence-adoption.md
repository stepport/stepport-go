<a id="overview"></a>
# Adicione verificações de persistência a uma suíte HTTP

Comece com uma pergunta que a resposta por si só não resolve. O cache
preservou o relatório como ele era no envio? O banco de dados mantém as
duas decisões após a repetição? Experimente os exemplos neste checkout.
A [revisão do ciclo](https://github.com/stepport/stepport-go/issues/142)
usa testes reproduzíveis. Ela não inclui dados de pesquisas ou entrevistas
com usuários.

<a id="prepare"></a>
## Escolha o que ativar

O [StepPort Go v0.7.0](https://github.com/stepport/stepport-go/releases/tag/v0.7.0)
introduziu os leitores por nome e a opção `--catalogue`. Se você usa a
v0.6.0, guarde as features, os arquivos do módulo, a CLI e a configuração
do editor para [voltar a essa versão](#rollback). Os 99 steps integrados
funcionam sem os drivers de persistência.

Para a candidata à v0.8.0, use em `revision` a mesma revisão da biblioteca
no [módulo do guia inicial](getting-started.md#consumer). Instale a CLI com
`go install "github.com/stepport/stepport-go/cmd/stepport@$revision"`.
Ao escolher um leitor, use a mesma revisão nos comandos de instalação do
[Redis](redis.md#register) ou do [PostgreSQL](postgresql.md#read).
Confira a versão do módulo com `go list -m github.com/stepport/stepport-go`.

| Tarefa | Escolha |
|---|---|
| Manter as verificações originais de repetição | [P30 e P31](persistence.md#compatibility) continuam usando `postgresql.New` e `redis.New` com os IDs e as fixtures originais. |
| Verificar uma string do Redis pelo nome | Registre [`redis.NewRecords`](redis.md#records). Inclua a configuração anterior em `Reader.Replay` se também precisar do P31. |
| Verificar um resultado completo | Registre [`postgresql.NewResults`](postgresql.md#rows). Inclua as consultas anteriores em `Reader.Queries` se também precisar do P30. |

Registre cada extensão uma vez com `suite.Use` em um [teste autônomo](core.md#standalone)
ou em uma [suíte Godog existente](core.md#existing). A suíte define nomes,
escopo das chaves, consultas e credenciais. Quem escreve o teste escolhe
um nome e fornece os dados esperados. Use contas separadas para leitura e
preparação dos dados.

Na raiz do repositório, use um shell POSIX sem sobrescritas `STEPPORT_`
e o patch mais recente do Go 1.26. Use o mesmo shell nos dois exemplos.
A compilação pode baixar módulos Go. Consulte os [steps](steps.md) e veja
as [sugestões do editor](snippets.md) offline. Ativar os dois catálogos
adiciona oito formas do Redis e quatro do PostgreSQL às 99 integradas.

```sh
bin=$(mktemp -d)
go build -o "$bin/stepport" ./cmd/stepport
"$bin/stepport" snippets --catalogue redis,postgresql --guided > "$bin/storage.code-snippets"
```

Os valores de loopback abaixo atendem às configurações HTTP dos exemplos.
Execute cada verificação no diretório da configuração para que
`../fixtures` aponte para os arquivos compartilhados.
As [verificações offline](check.md) não enviam requisições. Espere um cenário
selecionado por comando. Confira cada local marcado como `deferred` mesmo se
o comando passar. O registro em Go define os nomes, vínculos e tipos válidos.
Só a execução testa o acesso, o conteúdo real, os prazos e os efeitos colaterais.
Use a suíte Go para os steps de persistência. `stepport run` aceita apenas
steps integrados.

Os dois executores de persistência exigem Git, Python 3.12 e Docker Compose v2.
Cada um compila o [Playground 4b892b4](https://github.com/stepport/stepport-playground/commit/4b892b40162337d4649e880e1848f143f444e2dc)
em projetos isolados. As [verificações independentes da #59](https://github.com/stepport/stepport-playground/issues/59)
entraram em [059df07](https://github.com/stepport/stepport-playground/commit/059df078742cc2f49640ec37d2bfdfe51604e161)
sem mudar o serviço nem os perfis do Compose.

<a id="redis"></a>
## Redis · Confira a contagem no envio

```sh
"$bin/stepport" steps --catalogue redis --id redis.waitMatch
(
  cd acceptance/redis
  APP_URL=http://127.0.0.1:8080 CUSTOMER_URL=http://127.0.0.1:8081 \
  BANK_URL=http://127.0.0.1:8082 PLAYGROUND_TOKEN=offline \
  "$bin/stepport" check --catalogue redis --strict --tags @P84 features
)
```

No [P84](../../acceptance/redis/features/reports.feature), solicite o relatório
com dois pagamentos. Adicione um terceiro e libere o relatório uma única vez. A
[fixture](../../acceptance/fixtures/redis/report.json) ainda espera dois e
o ID do envio. Aguarde a correspondência no cache, capture o ID e consulte
o relatório via HTTP. O [leitor](redis.md#wait) repete apenas leituras e
verifica a expiração original.

```sh
python3 -B scripts/run_redis.py
```

Procure por `TestRedisReports/P84` e `TestRedisReports/waitRecomputed`.
Ambos devem passar. O [segundo teste](../../acceptance/redis/reports_test.go)
grava a contagem de três em uma chave separada. Ele exige que a asserção
esgote o prazo com `last difference: mismatch`, sem capturar o ID. Se isso
acontecer no seu projeto, compare a fixture com os dados no momento do envio
e confira quando a tarefa conta os pagamentos. Esperar mais não corrige
uma contagem calculada e armazenada na liberação.

<a id="postgresql"></a>
## PostgreSQL · Detecte a decisão incorreta com o número certo de linhas

```sh
"$bin/stepport" steps --catalogue postgresql --id postgresql.rows
(
  cd acceptance/postgresql
  APP_URL=http://127.0.0.1:8080 CUSTOMER_URL=http://127.0.0.1:8081 \
  BANK_URL=http://127.0.0.1:8082 PLAYGROUND_TOKEN=offline \
  "$bin/stepport" check --catalogue postgresql --strict --tags @P82 features
)
```

No [P82](../../acceptance/postgresql/features/history.feature), o banco aprova
a primeira requisição válida e recusa a segunda. Ambas retornam 201.
A [consulta](../../acceptance/postgresql/catalogue_test.go) lê todas as
criações desse cliente em ordem estável. Compare as [duas linhas](../../acceptance/fixtures/postgresql/history.json)
após a repetição e o conflito. Os IDs esperados vêm das respostas originais,
os valores das requisições e as decisões do mock do banco.

```sh
python3 -B scripts/run_postgresql.py
```

Procure por `TestPostgreSQLHistory/P82` e `TestPostgreSQLHistory/altered`.
O [segundo teste](../../acceptance/postgresql/history_test.go) insere duas
aprovações. Ele só passa quando o leitor aponta
`mismatch at row 2 column status`. Nesse caso, confira a ordenação da consulta,
a decisão esperada para 9999 centavos e o valor salvo para a segunda
requisição. Mantenha a comparação completa. Conferir apenas a quantidade de
linhas deixaria a falha passar.

<a id="consumer"></a>
## Adapte as verificações a outro domínio

```sh
go test -count=1 -run '^TestInventoryRecords$' ./redis
python3 -B scripts/check_consumer.py
```

O [teste de estoque](../../redis/consumer_test.go) fornece seu próprio vínculo
`sku`. Uma definição lê uma etiqueta em texto. A outra converte o SKU para
maiúsculas na chave do estoque em JSON. Ambas usam o mesmo step de comparação.
Nesse caso, a lógica de domínio se resume a definir o SKU e mapear a chave.
O servidor em loopback verifica as requisições do leitor e fornece respostas
controladas. Use um primário real para testar permissões e expiração.

A [verificação do consumidor](../../scripts/check_consumer.py) exercita testes
autônomos e uma suíte Godog existente em um módulo novo. Ela verifica uma
feature de estoque que combina HTTP e os dois catálogos antes de instalar
os leitores opcionais. Uma verificação estática bem-sucedida
não comprova o comportamento de um serviço que combina os dois bancos.
O Playground usa Redis e PostgreSQL separadamente. Coleções do Redis,
gravações simultâneas nos dois bancos e consultas arbitrárias em Gherkin
ficam fora desse fluxo. Para detectar uma gravação transitória, mantenha um
histórico ou conte as tentativas de forma independente.

<a id="rollback"></a>
## Volte à v0.6.0

Restaure em conjunto as features, fixtures, registros, scripts e snippets
anteriores. Remova as chamadas às novas APIs e opções. Restaure os arquivos
do módulo e a CLI que você guardou. Para ensaiar o retorno no
[módulo temporário do guia inicial](getting-started.md#consumer) sem um
`replace` local, use o shell em que definiu `consumer`.

```sh
cd "$consumer"
go get github.com/stepport/stepport-go@v0.6.0
go mod tidy
go mod verify
GOBIN="$consumer/bin" go install github.com/stepport/stepport-go/cmd/stepport@v0.6.0
go version -m "$consumer/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
```

Confirme que tanto o binário quanto o módulo indicam `v0.6.0`. Repita os
testes originais no seu ambiente. Voltar à versão anterior da biblioteca
mantém o estado externo intacto. Remova apenas os dados da sua execução.
