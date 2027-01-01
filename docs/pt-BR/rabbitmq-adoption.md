<a id="overview"></a>
# Teste uma reserva de estoque com RabbitMQ

Um depósito recebe dez unidades. Publicou uma única atualização de estoque?
Um consumidor consegue reservar duas unidades desse item? Experimente os
[testes de estoque](../../scripts/testdata/warehouse) com a CLI e a biblioteca
deste checkout. O [serviço de exemplo](../../scripts/testdata/warehouse/warehouse_test.go)
usa HTTP e AMQP diretamente e dispensa código do StepPort e do Playground.

Em seu próprio módulo, siga o [guia inicial da candidata à v0.9.0](getting-started.md#consumer)
e [instale a extensão do RabbitMQ](rabbitmq.md#registration) no mesmo commit.
O [StepPort Go v0.8.0](https://github.com/stepport/stepport-go/releases/tag/v0.8.0)
introduziu os cinco steps de RabbitMQ.

<a id="offline"></a>
## Verifique as features offline

Use um shell POSIX na raiz do repositório, Go 1.26 e nenhuma variável
`STEPPORT_` de sobrescrita. A compilação pode baixar dependências Go.
A URL de loopback atende à [configuração HTTP](../../scripts/testdata/warehouse/stepport.yaml).
A verificação dispensa credenciais do broker e não envia requisições.

```sh
bin=$(mktemp -d)
go build -o "$bin/stepport" ./cmd/stepport
"$bin/stepport" steps --catalogue rabbitmq --family messaging
"$bin/stepport" snippets --catalogue rabbitmq --guided > "$bin/warehouse.code-snippets"
(
  cd scripts/testdata/warehouse
  WAREHOUSE_URL=http://127.0.0.1:1 "$bin/stepport" check --strict --catalogue rabbitmq
)
```

Espere [cinco formas de mensageria](steps.md#messaging) e
`Checked 2 scenarios, 19 steps.` Revise cada [verificação adiada](check.md#messaging).
A CLI não consegue verificar bindings ativos, credenciais ou prazos. Confira
os [snippets](snippets.md#messaging) antes de instalá-los. Execute as features
em Go. `stepport run` aceita apenas os steps integrados.

<a id="observe"></a>
## Comece apenas com o observador

Siga `observerOnly` na [suíte Go](../../scripts/testdata/warehouse/suite_test.go).
Registre `httpclient.New()` e [`rabbitmq.New`](rabbitmq.md#registration).
Vincule `stock` a `warehouse.events` com a chave `stock.changed.v1`.
O teste limpa a URL de comandos e exige que o step de envio fique indefinido.
A restrição de leitura vale para AMQP. O cenário ainda escreve via HTTP.

1. Em [observe.feature](../../scripts/testdata/warehouse/features/observe.feature),
   gere um ID de lote e inicie o observador **antes** de registrar a chegada.
   O serviço pode publicar antes de retornar 201.
2. Compare com [changed.json](../../scripts/testdata/warehouse/fixtures/changed.json).
   Confira o lote na propriedade AMQP `correlationId`. O header de mesmo
   nome identifica o importador. Verifique a zona, a revisão int64 exata
   9007199254740993 e o item com dez unidades na mesma entrega.
3. Exija uma cópia ao longo de dois segundos. A verificação de recebimento
   pode passar antes de chegar uma duplicata. A [contagem](rabbitmq.md#count)
   cobre a rota principal desde a prontidão do observador até o fim exclusivo,
   incluindo o tempo do HTTP. Nada garante sobre o tráfego posterior.
   Uma desconexão invalida a evidência.

<a id="command"></a>
## Capture o item e verifique um consumidor

[reserve.feature](../../scripts/testdata/warehouse/features/reserve.feature)
acrescenta um novo `commandId`. Após a correspondência e a contagem de um,
salve `$.body.sku` como `item`. Uma contagem de dois impede a seleção única.
Registre o [publicador](rabbitmq.md#send) com `WithObserver` uma única vez.
Mapeie `reservations` para `warehouse.commands` e `stock.reserve.v1` em Go.

Envie [reserve.json](../../scripts/testdata/warehouse/fixtures/reserve.json)
uma vez com o SKU capturado, quantidade dois, a correlação do lote e um
header booleano de prioridade. Após a confirmação, consulte a reserva via
GET pelo novo ID do comando. Essa leitura aguarda o worker por até dois
segundos. Compare o [resultado](../../scripts/testdata/warehouse/fixtures/reserved.json)
com o ID e o SKU originais, duas unidades reservadas e oito disponíveis.
Mantenha as escritas fora das esperas.

<a id="live"></a>
## Execute o perfil isolado

Na raiz do repositório, use também Python 3.12 e Docker Compose v2 com
`--wait`. Repita para uma segunda execução independente.

```sh
python3 -B scripts/run_warehouse.py
```

O [executor](../../scripts/run_warehouse.py) copia o exemplo para um módulo
Go temporário com `GOWORK=off` e um `replace` local para este checkout.
Executa duas cópias em paralelo em um broker descartável em loopback,
cada uma com vhost e contas próprios. O perfil cria as duas exchanges
diretas e vincula a fila do worker `stock.reservations`. Mantenha as URLs
no ambiente e limite cada conta ao próprio vhost.

| Conta | Escopo |
|---|---|
| `RABBITMQ_OBSERVER_URL` | Declarar, vincular e consumir filas exclusivas com nomes gerados. Ler a exchange de eventos para criar o binding. |
| `RABBITMQ_COMMAND_URL` | Escrever apenas na exchange de comandos. `crossScope` verifica a recusa no outro vhost. |
| `RABBITMQ_APP_URL` | Publicar eventos e consumir a fila do worker. Só a aplicação usa essa conta. |

Espere 14 casos aprovados por escopo. `standalone` usa `suite.Run(t)`.
`existing` usa `suite.Register` no inicializador do Godog e mantém seus
próprios hooks e formatador JUnit. `cancel` interrompe um observador ativo.
A suíte gerencia suas conexões, observadores e o servidor HTTP local.
Após os testes deve restar apenas a fila vazia do worker, sem consumidores.
O executor remove o projeto e os volumes ao sair, inclusive em caso de
interrupção. Após uma interrupção forçada, identifique o projeto exato
`stepport-warehouse-…` com `docker compose ls` e use o arquivo de configuração
listado em `docker compose -p PROJECT -f FILE down --volumes`. Ao terminar,
remova apenas o diretório temporário dessa execução e o da sua CLI.

<a id="troubleshoot"></a>
## Diagnostique quatro falhas controladas

Preveja qual verificação deve falhar e execute o perfil. Cada controle passa
apenas para a falha esperada. O Godog deve produzir um caso com falha no JUnit.
A suíte verifica o XML em memória. O executor verifica a saída da CLI e do Go.
Credenciais, URLs do broker e marcadores privados das fixtures devem ficar fora dos relatórios.

| Controle | Evidência esperada | Onde investigar |
|---|---|---|
| `wrongCorrelation` | `no matching event` apesar da entrega | Compare o lote original com a propriedade, independentemente do header. |
| `lateDuplicate` | `excess deliveries` após uma correspondência | Uma segunda publicação repete o ID 250 ms após a correspondência. Examine a janela inteira. |
| `unroutable` | `RabbitMQ command unroutable`, nenhuma tentativa | A publicação obrigatória para `stock.unbound.v1` retorna ao remetente. Verifique a chave e o binding antes de reenviar. |
| `noEffect` | Envio confirmado, uma tentativa do worker, HTTP 404 em vez de 200 | O worker confirma o recebimento sem reservar. Verifique o estado de negócio antes de decidir se deve tentar novamente. |

Uma duplicata explícita envolve dois envios. Uma reentrega pode ocorrer
após um único envio quando uma mensagem sem confirmação retorna ao worker.
Verifique o indicador do worker e o histórico de tentativas. Uma mensagem
morta resulta de uma decisão de roteamento do broker, como a rejeição sem
reenfileiramento. Confira a rota original, o motivo e o destino. A contagem
mede os encaminhamentos para dead letter. Use o
[perfil de pagamentos](rabbitmq.md#refunds) para exercitar essas diferenças.

O caso separado `cancel` tem dois steps e interrompe uma contagem que
espera zero entregas. Também testamos o cancelamento da contagem final
em um cenário de seis steps com Godog v0.16.0. O executor saiu com código
1 e o caso JUnit continha um elemento `<failure>`, embora o estado fosse
`passed` e o total indicasse zero falhas. Na CI, confira o código de
saída e os elementos de falha de cada caso antes de confiar nos totais.

<a id="comparison"></a>
## Compare com um cliente AMQP direto

Cada execução mede o tempo de cinco testes Godog e [cinco testes diretos](../../scripts/testdata/warehouse/direct_test.go)
por escopo. Ambos os caminhos usam o mesmo serviço, permissões, reserva
bem-sucedida e quatro falhas acima. Os controles diretos têm o prefixo
`direct`, como em `directNoEffect`. Qualquer falha despercebida reprova a execução.

| Trabalho | Suíte Go com StepPort | Cliente direto |
|---|---|---|
| Escrever a reserva | 13 steps, incluindo cinco de mensageria, três fixtures, dois endpoints HTTP e registro em Go | Escrever as chamadas HTTP, as comparações do envelope, a extração do SKU e a verificação do estado final em Go. |
| Gerenciar AMQP | Escolher rotas, prazos e limites de evidência. A extensão gerencia o observador e a publicação obrigatória. | Declarar e vincular a fila, consumir, confirmar o recebimento, controlar a janela de contagem e conciliar devoluções com confirmações. O exemplo compartilha funções de conexão e publicação com o serviço. |
| Diagnosticar falhas | Fixtures estritas e prazo de recebimento. Verificar categorias de falha no JUnit. | O exemplo compara campos selecionados, aceita campos JSON extras e rejeita de imediato a primeira correlação incorreta. |

Esses testes automatizados são reproduzíveis. Os tempos incluem esperas e
escalonamento local. Não medem o tempo de autoria nem a vazão em produção.
Não coletamos opiniões externas de desenvolvedores. Uma equipe nova consegue
provisionar essas permissões sozinha? Consegue escolher uma janela adequada
e diagnosticar um efeito ausente com um relatório que omite dados privados?

<a id="rollback"></a>
## Volte à v0.7.0

Guarde juntos as features, fixtures, arquivos de módulo e configurações
anteriores do editor. Remova o registro do RabbitMQ, as variáveis das contas
e a seleção do catálogo `rabbitmq`. Restaure esses arquivos e use os
[comandos de reversão da v0.8.0](https://github.com/stepport/stepport-go/blob/v0.8.0/docs/pt-BR/release-notes.md#rollback)
para fixar a CLI e a biblioteca na `v0.7.0` sem substituição local.
Execute a suíte HTTP original e as verificações de persistência habilitadas.
Os 99 steps integrados e as 12 formas opcionais de persistência continuam
disponíveis sem broker.
