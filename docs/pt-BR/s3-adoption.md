<a id="overview"></a>
# Confira uma exportação de estoque em CSV

Um depósito publica um retrato do estoque de forma assíncrona. Um cliente
consegue ler o arquivo certo e usar o ID do lote que veio nos metadados?
Experimente o [consumidor](../../scripts/testdata/inventory) com Go 1.26,
Python 3.12 e um compilador C em um sistema POSIX. Na raiz do repositório, execute

```sh
python3 -B scripts/run_inventory.py
```

O [script](../../scripts/run_inventory.py) cria um módulo novo com
`GOWORK=off` e um `replace` local para esta revisão. Ele inicia dois
processos de teste simultâneos com o detector de corrida. Cada caso
inicia a [aplicação](../../scripts/testdata/inventory/app/main.go) em um processo
separado e usa um novo serviço de objetos em loopback. A aplicação importa
apenas a biblioteca padrão do Go. O teste dispensa Playground, Docker e
conta AWS. O build pode baixar módulos.

<a id="install"></a>
## Instale o exemplo em um módulo temporário

Em seu próprio módulo, siga o [guia inicial da v0.9.0](getting-started.md#consumer)
e [instale a extensão do S3](s3.md#bindings) com a mesma tag.

O exemplo abaixo compila a CLI e a biblioteca a partir da mesma revisão.
Deixe as variáveis `STEPPORT_` sem definir. Os comandos mantêm uma cópia
para edição em `$tmp`.

```sh
root=$(pwd)
tmp=$(mktemp -d)
cp -R scripts/testdata/inventory "$tmp/consumer"
go build -o "$tmp/stepport" ./cmd/stepport
(
  cd "$tmp/consumer"
  export GOWORK=off
  go mod init example.test/inventory
  "$tmp/stepport" steps --catalogue s3 --family objects
  "$tmp/stepport" snippets --catalogue s3 --guided > "$tmp/inventory.code-snippets"
  INVENTORY_URL=http://127.0.0.1:1 "$tmp/stepport" check --strict --catalogue s3
  go mod edit -require=github.com/stepport/stepport-go@v0.0.0 -replace=github.com/stepport/stepport-go="$root"
  go mod tidy
  go mod verify
  go build -o "$tmp/inventory" ./app
  INVENTORY_APP="$tmp/inventory" go test -race -count=1 -timeout=45s .
)
```

Espere cinco formas opcionais, 106 sugestões guiadas e
`Checked 1 scenario, 7 steps.` O endereço provisório em loopback atende
à configuração HTTP. As [verificações adiadas](check.md#objects) ocorrem
na suíte Go. O caminho do executável é absoluto. O teste fornece o endereço
local real ao [stepport.yaml](../../scripts/testdata/inventory/stepport.yaml).

<a id="flow"></a>
## Confira uma exportação

1. A [feature](../../scripts/testdata/inventory/features/export.feature)
   envia um único `POST /exports` e espera 202. A aplicação envia um PUT
   condicional. A [simulação](../../scripts/testdata/inventory/fixture_test.go)
   retém a escrita até o primeiro GET autorizado retornar `NoSuchKey`.
2. Na [suíte](../../scripts/testdata/inventory/suite_test.go),
   `s3.New` vincula `stock` a `snapshots/north.csv` sob um prefixo aleatório
   por execução em `inventory-exports`. O [descritor](../../scripts/testdata/inventory/fixtures/stock.json)
   especifica `text/csv`, 22 bytes, o metadado `batch=lot-42` e o SHA-256
   do [CSV esperado](../../scripts/testdata/inventory/fixtures/stock.csv),
   calculado de forma independente do serviço. Preserve as quebras de
   linha LF, inclusive a final. Uma única resposta completa precisa
   satisfazer todas as verificações.
3. Capture `$.metadata.batch` como `batchId` sem outro GET no S3. O endpoint
   HTTP usa esse valor em `GET /batches/${batchId}`. Exija status 200 e um corpo
   JSON com dois itens. A suíte Godog existente acrescenta um step nativo
   para conferir o ID capturado. A execução independente usa os sete
   steps públicos sem alteração.

<a id="comparison"></a>
## Compare os dois leitores

A [implementação direta](../../scripts/testdata/inventory/direct_test.go)
e a suíte Godog existente usam a mesma configuração do cliente SDK, as
mesmas permissões e as mesmas entradas da aplicação. Cada leitura tem
500 ms e limite de 1 KiB. Os dois caminhos admitem até oito tentativas em
três segundos, com intervalo de 100 ms, e só repetem após ausência confirmada.

| Caso | GETs do objeto | StepPort | Comparação direta com o SDK |
|---|---:|---|---|
| Exportação atrasada | 2 | CSV verificado e lote capturado | Mesmo CSV e mesma consulta |
| Prefixo errado | 1 | Leitura indeterminada | Acesso negado |
| Alteração de mesmo tamanho | 1 | Corpo divergente | CSV divergente |
| Lote errado | 1 | Metadado divergente | Lote divergente |
| Leitura negada | 1 | Leitura indeterminada | Acesso negado |
| GET cancelado | 1 | Contexto cancelado | Contexto cancelado |

Cada grupo de seis faz seis solicitações de exportação, seis escritas,
sete leituras de objetos e uma consulta pública. O caso independente
acrescenta uma solicitação, uma escrita, duas leituras e uma consulta.
Cada processo confere as contagens exatas, aguarda o processo filho,
remove apenas a chave própria e verifica a sentinela externa.
A simulação confere o ID do leitor do SDK, o método e a chave.
Aceita um token local separado para a escrita. Não valida assinaturas
da AWS nem políticas do IAM.

O caso independente exigiu sete steps na feature, duas definições de
endpoints, três arquivos de fixture e um vínculo em Go. O caminho direto
usa 123 linhas de Go, incluindo as tentativas e as comparações. O arquivo
de testes do StepPort tem 141 linhas, incluindo o step personalizado, a
matriz compartilhada e as verificações de progresso e JUnit. Os dois
caminhos compartilham aplicação e simulação. As contagens descrevem
apenas este exemplo.

Três execuções locais com Go 1.26.12 no Linux levaram 4,8, 4,6 e 4,6 segundos
incluindo build e limpeza. Nos seis processos, os seis casos Godog somaram
0,24 a 0,32 s por processo e os seis casos diretos, 0,15 a 0,19 s. O caso
independente levou 0,13 a 0,14 s. Os dois processos se sobrepõem. Essas execuções
curtas com serviço local e cache de build aquecido não permitem prever o
desempenho em produção.

<a id="troubleshooting"></a>
## Diagnostique falhas e reverta a adoção

- Se o build falhar, confira o Go, o compilador C e o acesso aos módulos
  na cópia mantida para edição. Para erros no vínculo, confira o prefixo
  e a chave relativa. Para leitura indeterminada, investigue o acesso e
  o escopo antes de tentar novamente.
- O Godog v0.16.0 pode indicar sucesso no status do JUnit junto de uma
  falha em um cenário longo. Após um cancelamento, os próximos steps podem
  ocultar o primeiro erro. Os controles negativos terminam na comparação
  S3. Eles exigem código de falha, a mensagem esperada no progresso e uma
  falha correspondente no JUnit. O script omite a saída bruta dos processos
  filhos. Nunca repita a solicitação só para obter um segundo relatório.
- Ao terminar, descarte o módulo temporário e a CLI. Em um consumidor
  existente, restaure as features, o registro, as fixtures e os arquivos
  do módulo anteriores ao ensaio. Remova o `replace` local, restaure a
  biblioteca e a CLI juntas na v0.8.0 e repita o [teste HTTP após a reversão](release-notes.md#rollback).
  Essa versão é anterior ao S3. Mantenha a verificação direta com o SDK se necessário.
