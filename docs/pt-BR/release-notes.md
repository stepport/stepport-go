<a id="overview"></a>
# Notas da versão v0.8.0 do StepPort Go (rascunho)

Uma autorização pode retornar HTTP 201 e publicar dois eventos. O broker
pode confirmar um comando de estorno sem que o pagamento mude de estado.
A candidata à v0.8.0 acrescenta **cinco steps opcionais de RabbitMQ**
para testar a entrega e verificar o que o consumidor fez. Os 99 steps
integrados e as 12 formas opcionais de Redis e PostgreSQL continuam disponíveis.

[Instale a candidata](getting-started.md#consumer) a partir do
[commit integrado a426e6f](https://github.com/stepport/stepport-go/commit/a426e6f0570206160c17eca472c60d5e7cfd695a).
A versão publicada mais recente é a [v0.7.0](https://github.com/stepport/stepport-go/releases/tag/v0.7.0).
Acompanhe as verificações da versão na [issue #174](https://github.com/stepport/stepport-go/issues/174).

<a id="changes"></a>
## O que mudou desde a v0.7.0

| Etapa | O que experimentar |
|---|---|
| 1. Contratos e isolamento | Compare os [envelopes portáveis](rabbitmq.md#future). Uma propriedade AMQP e um header tipado podem ter o mesmo nome e valores diferentes. Use um virtual host por execução. |
| 2. Observação | No [P86](rabbitmq.md#observe), inicie um observador com fila própria antes de enviar a requisição HTTP. Confira a rota, os metadados e o corpo JSON em uma única entrega. Um assinante independente verifica a rota da aplicação. |
| 3. Contagens e capturas | [P87–P91](rabbitmq.md#replay) verificam repetição, requisições concorrentes e ausência. Conte as entregas durante toda a janela e reutilize um ID de pagamento verificado em um GET. |
| 4. Comandos e efeitos no consumidor | [P92–P98](rabbitmq.md#refunds) distinguem um segundo envio de uma reentrega pelo broker. Verifique de forma independente as tentativas, as mudanças de estado e as [mensagens rejeitadas](rabbitmq.md#deaths). |
| 5. Autoria e adoção | [Encontre steps](steps.md#messaging), [exporte snippets](snippets.md#messaging) e [verifique features](check.md#messaging) offline. Experimente o [exemplo de estoque](rabbitmq-adoption.md) em um módulo Go separado e compare com um cliente AMQP direto. |

<a id="steps"></a>
## Escolha a evidência que deseja coletar

| ID do step | O que ele comprova |
|---|---|
| `rabbitmq.observe` | O observador indicado vinculou uma fila exclusiva e iniciou o consumo. |
| `rabbitmq.match` | Pelo menos um evento correspondeu à fixture dentro do prazo de recebimento. |
| `rabbitmq.count` | A rota principal teve a quantidade esperada de entregas na janela que começa quando o observador fica pronto. |
| `rabbitmq.capture` | O step salvou um campo não nulo de uma única entrega selecionada, sem nova leitura. |
| `rabbitmq.send` | O broker roteou e confirmou um comando explícito. Verifique o processamento separadamente. |

No [P86](../../acceptance/rabbitmq/features/payment.feature), o observador
está pronto antes da criação do pagamento. Após verificar a resposta HTTP
e as duas chamadas às dependências, o cenário procura duplicatas tardias.

```gherkin
    And the RabbitMQ observer "authorizations" should receive an event matching "rabbitmq/authorized.json" within "2s"
    And the RabbitMQ observer "authorizations" delivery count over "2s" should equal 1
    And I save the RabbitMQ observer "authorizations" field "$.body.paymentId" as "eventPaymentId"
```

O prazo de recebimento começa no step de comparação. A [janela de contagem](rabbitmq.md#count)
inclui o tempo gasto no HTTP e exclui o instante final. Um observador
desconectado não comprova ausência. Uma contagem igual a um seleciona a única
entrega da janela sem conferir os campos. Para reutilizar um campo do evento
que correspondeu à fixture, [capture-o](rabbitmq.md#capture) imediatamente
após uma correspondência única, como na [preparação dos estornos](../../acceptance/rabbitmq/features/refund.feature).

<a id="preview"></a>
## Verifique os 23 cenários opcionais sem Docker

Depois do [guia rápido em POSIX](getting-started.md#consumer), mantenha o
mesmo terminal com `repo`, `consumer` e `revision` definidos. Comece sem
sobrescritas `STEPPORT_`. Os endereços de loopback atendem à configuração
HTTP. Os comandos não enviam requisições e dispensam credenciais de banco
de dados e do broker.

```sh
(
  set -e
  cd "$repo"
  preview=$(mktemp -d)
  git archive "$revision" acceptance | tar -xf - -C "$preview"
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  cli="$consumer/bin/stepport"
  "$cli" steps --catalogue rabbitmq --family messaging
  "$cli" steps --catalogue rabbitmq --id rabbitmq.send
  "$cli" snippets --catalogue rabbitmq,redis,postgresql --guided > "$preview/optional.code-snippets"
  for owner in redis postgresql rabbitmq
  do
    cd "$preview/acceptance/$owner"
    "$cli" check --catalogue "$owner" --strict features
  done
)
```

Espere seis cenários de Redis (173 steps), quatro de PostgreSQL (98 steps)
e 13 de RabbitMQ (382 steps). A exportação guiada tem 118 entradas,
incluindo dois modelos de feature. Um aviso `deferred:` preserva o código
de saída zero quando a verificação passa. O registro, as permissões, as
entregas reais e os efeitos no consumidor exigem a execução da suíte Go.

Execute [HTTP](payments.md#run), [Redis](redis.md#run), [PostgreSQL](postgresql.md#run)
e [RabbitMQ](rabbitmq.md#run) separadamente. As quatro suítes usam a mesma
[revisão do Playground](https://github.com/stepport/stepport-playground/commit/4b892b40162337d4649e880e1848f143f444e2dc).
A suíte HTTP cobre 75 cenários e uma repetição do P01. O script de
mensageria inclui os [ensaios de estoque](rabbitmq-adoption.md#live).

<a id="compatibility"></a>
## Atualize a partir da v0.7.0

- Use Go 1.26.12 ou um patch mais recente da série 1.26 e a mesma revisão
  para o exemplo, a CLI, a biblioteca e as extensões. O Godog permanece na
  v0.16.0. O módulo acrescenta `github.com/rabbitmq/amqp091-go` v1.17.0.
  O núcleo, a CLI e o exemplo HTTP não vinculam esse driver. Os registros
  e as features de persistência existentes dispensam mudanças.
  `stepport run` continua executando apenas os steps integrados.
- Comece com [`rabbitmq.New`](rabbitmq.md#registration), `Config` e
  `Binding` para observar em modo somente leitura. Para comandos, use
  [`rabbitmq.NewPublisher`](rabbitmq.md#send), `PublisherConfig` e
  `Destination`. Com `Publisher.WithObserver`, reúna as duas capacidades
  em um registro. Verifique conflitos com steps personalizados do Godog.
- Provisione exchanges, filas da aplicação e permissões fora da feature.
  Mantenha credenciais separadas para o observador e o publicador no ambiente.
  Limite as esperas, a limpeza, o histórico de entregas e o tamanho das mensagens.
  Um retorno de publicação obrigatória indica que o comando ficou sem rota.
  Se a confirmação se perder após o envio, o resultado fica incerto.
  O publicador não repete o envio automaticamente. Verifique o efeito de
  negócio antes de decidir se deve tentar de novo.
- As ferramentas podem ler [`spec.RabbitMQCatalogue()`](../../spec/rabbitmq.go)
  e a [lista de catálogos opcionais](../../spec/optional-catalogues.json).
  Considere `step` e `additionalSteps` em conjunto na [gramática](../../spec/rabbitmq.json).
  `spec.StorageCatalogue` continua cobrindo apenas Redis e PostgreSQL.
- O serviço de exemplo mantém o estado de deduplicação em memória. A garantia
  termina ao reiniciar. Para cenários cancelados, confira o código de saída
  e as falhas individuais do JUnit. O Godog v0.16.0 pode omitir falhas nos
  [totais do relatório](rabbitmq-adoption.md#troubleshoot). Consulte as
  [evidências de compatibilidade](rabbitmq-compatibility.md) antes da adoção.

<a id="rollback"></a>
## Volte à v0.7.0

Restaure em conjunto as features, fixtures, arquivos do módulo, registros,
scripts e configurações do editor anteriores. Remova as importações, as
credenciais e a seleção do catálogo de RabbitMQ. Redis e PostgreSQL continuam
disponíveis. Ensaie a reversão no módulo HTTP temporário do guia rápido.

```sh
cd "$consumer"
revision=v0.7.0
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$consumer/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check
```

A CLI e o módulo devem indicar `v0.7.0`. Espere que os dois testes Go
passem e que a CLI mostre `Checked 1 scenario, 3 steps.` A reversão da
biblioteca preserva os dados do serviço e os recursos do broker. Limpe o
[perfil de teste](rabbitmq-adoption.md#live) separadamente.
