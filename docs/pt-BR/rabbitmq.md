<a id="overview"></a>
# Observe eventos e envie comandos pelo RabbitMQ em uma suíte Go

Um evento pode chegar antes da resposta HTTP. Registre a
[extensão opcional de AMQP 0-9-1](../../rabbitmq/rabbitmq.go), inicie o
observador e acione a aplicação uma vez. Use os [steps de observação](../../spec/rabbitmq.json)
para verificar o recebimento até o prazo e contar as entregas no intervalo completo.

<a id="registration"></a>
## Registre um observador

Para a candidata à v0.9.0, mantenha `revision` em
`46e9572e95995bff199ea9927f08d24c8ee2035e` no [módulo do guia inicial](getting-started.md#consumer).
Use esse commit para o exemplo, a CLI, a biblioteca e a extensão.
Instale a extensão e confira o registro sem um broker.

```sh
go get "github.com/stepport/stepport-go/rabbitmq@$revision"
go test -count=1 -v -run '^TestRabbitMQCatalogue$' github.com/stepport/stepport-go/acceptance/rabbitmq
```

O teste `TestRabbitMQCatalogue` deve passar. Ele verifica a correspondência
dos steps. Use o [executor isolado](#run) para verificar as entregas reais.

Importe `github.com/stepport/stepport-go/rabbitmq` na suíte Go.
Use um vhost isolado e uma conta dedicada ao observador. Mantenha a URL
no ambiente da suíte. Nunca inclua credenciais ou comandos de fila no Gherkin.

```go
suite := stepport.New(stepport.WithConfig("stepport.yaml"))
suite.Use(httpclient.New(), httpmock.New(), rabbitmq.New(rabbitmq.Config{
    URL: os.Getenv("RABBITMQ_OBSERVER_URL"),
    SetupTimeout: 5 * time.Second, CleanupTimeout: 3 * time.Second,
    MaxWait: 10 * time.Second,
    MaxDeliveries: 32, MaxBodyBytes: 64 << 10, MaxTotalBytes: 1 << 20,
}, rabbitmq.Binding{
    Name: "authorizations", Exchange: "payment.events",
    Key: "payment.authorized.v1", AdditionalKeys: []string{"payment.authorized.v2"},
}))
```

O nome diferencia maiúsculas de minúsculas. A validação confere nomes,
vínculos duplicados, credenciais explícitas, limites e prazos sem abrir
conexões. Use uma URL `amqp` ou `amqps` sem parâmetros nem fragmento.
Informe o nome da exchange de eventos. O observador não tem step de
publicação. Restrinja as permissões no broker às filas nomeadas pelo
servidor e aos vínculos de eventos autorizados.

<a id="observe"></a>
## Observe antes de enviar

O [cenário P86 completo](../../acceptance/rabbitmq/features/payment.feature)
define a correlação e a chave de idempotência e ativa os dois mocks HTTP
antes destes steps. O observador aguarda a criação do vínculo e o registro
do consumidor em uma fila exclusiva dedicada. Ele preserva os eventos que
chegam durante a chamada HTTP.

```gherkin
Given I start the RabbitMQ observer "authorizations"
When I send an HTTP request to "create-payment" using "requests/payment.json"
Then the HTTP response status should be 201
And I save the HTTP response field "$.id" as "paymentId"
And the RabbitMQ observer "authorizations" should receive an event matching "rabbitmq/authorized.json" within "2s"
```

Uma chave principal exata define a rota relevante. Até 15 chaves adicionais
distintas permitem detectar erros de roteamento. Eventos nessas outras rotas
não satisfazem a verificação. Se a chave principal usar curingas em uma
exchange do tipo topic, omita as chaves adicionais e confira a rota real
na fixture. Não é possível distinguir uma rota sem vínculo de uma publicação
ausente. Um vínculo de teste pode, por si só, tornar uma publicação roteável.
Verifique sempre a rota da aplicação com um assinante independente.

O prazo do recebimento inclui a resolução da fixture e a comparação.
Prevalece um prazo anterior do chamador. A preparação e a limpeza têm prazos
positivos independentes de até um minuto cada. `MaxWait` limita cada espera
a no máximo um minuto e tem valor padrão de 30 segundos. Todas as entregas,
inclusive as de outras rotas, contam para os limites de 1 a 4096 eventos,
1 byte a 16 MiB por corpo e até 64 MiB no total, incluindo metadados retidos.
Reserve espaço total para pelo menos um corpo completo e seus metadados.
Os limites valem após a montagem da mensagem AMQP. O broker descartável
também limita cada mensagem a 1 MiB.

<a id="select"></a>
## Compare uma entrega completa

A [fixture de autorização](../../acceptance/fixtures/rabbitmq/authorized.json)
verifica a exchange, a chave, quatro propriedades AMQP, os headers tipados
da aplicação e o corpo JSON em conjunto. Ela compara a correlação HTTP
original e o ID de pagamento retornado usando [templates](resources.md).
O novo ID da mensagem deve satisfazer `#{uuid}`. A versão do esquema deve
ser int32. Um header não pode substituir uma propriedade de mesmo nome.
Expectativas JSON e YAML seguem as [regras de fixtures](assertions.md),
com números exatos por padrão. Ausência, nulo e texto são distintos.
Os headers aceitam `longstr`, `bool`, `void` e inteiros com largura
preservada pelo cliente. Tipos incompatíveis ou JSON malformado na rota
principal causam falha imediata. Nos demais casos o step aguarda uma
correspondência completa e distingue ausência, tráfego alheio e divergências,
sem imprimir o conteúdo das mensagens.

Para estoque, siga o [exemplo do depósito](rabbitmq-adoption.md#observe).
A [fixture com broker](../../scripts/testdata/warehouse/fixtures/changed.json)
e os [testes offline](../../rabbitmq/match_test.go) verificam o header de
correlação separado e a revisão exata 9007199254740993.

<a id="count"></a>
## Detecte entregas ausentes ou duplicadas

P86 também verifica a contagem de entregas. Use zero para exigir ausência
durante todo o intervalo ou um inteiro até `MaxDeliveries` para indicar o
número esperado de cópias.

```gherkin
And the RabbitMQ observer "authorizations" delivery count over "2s" should equal 1
```

A contagem começa na confirmação de prontidão do consumidor e inclui as
entregas registradas durante a ação HTTP. O instante final é exclusivo.
O relógio mede o momento em que o observador registra a cópia localmente.
A publicação, a entrada na fila do broker e o transporte podem ocorrer
antes desse instante. Uma verificação posterior lê o mesmo histórico e
aguarda apenas o tempo restante. Dimensione a janela para cobrir todas as
ações de interesse e dar tempo para a entrega.

Conte todas as cópias na rota principal, inclusive IDs repetidos,
correlações alteradas e corpos malformados. Um curinga inclui toda a
assinatura. Isole a rota ou o vhost para cada teste. Verifique os campos
com o step de recebimento separado, cujo prazo começa na execução do
próprio step. A correspondência pode ocorrer fora da janela de contagem.
Nenhum dos steps reenvia a requisição, publica mensagens ou remove
entregas do histórico.

O excesso causa falha imediata. O sucesso e a constatação de entregas
ausentes exigem uma janela completa. Os [exemplos portáveis](../../spec/rabbitmq-review.json)
exercitam o [contador com relógio virtual](../../rabbitmq/count_test.go).

| Chegadas em ms | Expectativa | Decisão |
|---|---|---|
| 0 | Uma | Sucesso após 2000 ms se a observação continuou íntegra |
| 40 e 1999 | Uma | Falha na segunda entrega, mesmo com IDs idênticos |
| 40 e 2000 | Uma | Só a primeira pertence a esse intervalo |
| Nenhuma | Zero ou uma | Após o intervalo completo, zero passa e uma fica faltando |
| Nenhuma antes da desconexão em 800 | Zero | Evidência incompleta. Não é possível comprovar ausência |

Prazo mais curto, cancelamento, perda do consumidor, lacuna na reconexão
ou estouro do histórico invalidam uma observação pendente. Uma falha do
observador nunca comprova ausência. A conclusão vale apenas para o
intervalo medido.

<a id="capture"></a>
## Salve um campo do evento verificado

Após conferir a fixture e contar uma entrega, P86 usa o ID do pagamento
contido no evento no [endpoint GET](../../acceptance/rabbitmq/stepport.yaml).
A consulta confere o ID da resposta HTTP original. O ID da mensagem AMQP
identifica o evento e tem outra finalidade.

```gherkin
And I save the RabbitMQ observer "authorizations" field "$.body.paymentId" as "eventPaymentId"
When I send an HTTP request to "get-event-payment"
Then the HTTP response status should be 200
And the HTTP response field "$.id" should equal "${paymentId}"
And the HTTP response body should match "responses/payment-created.json"
```

Cada observador mantém sua própria seleção em cada cenário. O step de
recebimento seleciona a única entrega do histórico que satisfaz a fixture
no momento do sucesso. Duas correspondências comprovam o recebimento, mas
deixam a seleção ambígua. Uma contagem bem-sucedida de uma entrega seleciona
a única cópia da rota principal na janela. A contagem por si só não verifica
campos. Contagens de zero ou maiores que um não permitem captura. Iniciar
qualquer uma dessas verificações limpa a seleção anterior daquele observador,
mesmo se a nova verificação falhar. A perda de evidência e o fim do cenário
também a apagam. Chegadas posteriores não substituem a entrega selecionada.

A captura lê apenas essa cópia imutável. Não há espera, pedido de nova
entrega ao broker ou confirmação de recebimento. Use [JSONPath](assertions.md#selectors)
no mesmo envelope da fixture. Por exemplo, `$.properties.correlationId`
seleciona uma string e `$.headers.schemaVersion.value` seleciona um número.
Um placeholder que ocupa todo o valor preserva o tipo, inclusive booleanos
e números exatos. O sucesso substitui a variável de cenário. Valores ausentes,
nulos, múltiplos ou sem suporte mantêm a variável intacta. Veja os
[casos portáveis](../../spec/rabbitmq-capture.json).

<a id="run"></a>
## Execute a integração de pagamentos

Na raiz do repositório, use Go 1.26, Python 3.12 e Docker Compose
com `--wait`. Apenas o segundo comando precisa de Docker.

```sh
go test -race ./rabbitmq ./acceptance/rabbitmq
python3 -B scripts/run_rabbitmq.py
```

O [script](../../scripts/run_rabbitmq.py) compila o [Playground b55818b](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/pt-BR/rabbitmq-run.md)
na revisão compartilhada. Ele confere o digest da imagem e o contrato,
inicia projetos novos com credenciais descartáveis e os remove ao sair.
P86 verifica o 201, as duas chamadas externas e uma cópia independente.
Os controles exercitam chave, correlação ou corpo incorretos, falha na
preparação, desconexão do consumidor e início tardio. Outro projeto sem
nenhum dos vínculos deve registrar a devolução da publicação obrigatória.
Repita o comando para uma segunda execução isolada.

<a id="replay"></a>
## Verifique a repetição até o fim do intervalo

Execute os [cenários de pagamento](../../acceptance/rabbitmq/features/replay.feature)
com o comando acima. Cada cenário inicia um observador novo antes do primeiro
POST. O [teste](../../acceptance/rabbitmq/replay_test.go) conta as requisições
em um proxy local. Assim detecta um POST repetido por uma asserção mesmo
quando a idempotência oculta essa repetição nos dois históricos dos mocks.

| Caso | Evidência HTTP | Chamadas ao cliente / banco | Entregas em dois segundos |
|---|---|---|---|
| P87 | Criação e repetição devolvem 201 com o mesmo ID e suas próprias correlações. Alterar o valor resulta em 409. O GET pelo ID do pagamento no evento confirma o ID original. | 1 / 1 | 1 com a correlação original |
| P88 | As duas requisições concorrentes devolvem 201 com o mesmo ID. Cada uma devolve sua própria correlação. | 1 / 1 | 1 com a correlação vista pelos dois mocks, seja qual for a vencedora |
| P89 | Duas chaves geram IDs de pagamento distintos para o mesmo cliente. | 2 / 2 | 2, verificadas separadamente por ID e correlação |
| P90 | 201 com decisão de recusa | 1 / 1 | 0 |
| P91 | 400 para um valor inválido | 0 / 0 | 0 |

O script exige que cada controle negativo falhe pelo motivo esperado.
Esperar uma autorização para uma recusa indica uma entrega ausente. Uma
entrega na rota adicional mantém a contagem da rota principal em zero e
falha na verificação de recebimento. Após a primeira correspondência em
P87, um publicador de teste aguarda 500 ms e copia a entrega de referência.
Tanto a cópia idêntica quanto uma com novo ID de mensagem e outra correlação
causam excesso na contagem. A captura após a contagem de dois pagamentos
falha por ambiguidade. O controle separado de desconexão rejeita a contagem
zero após a perda do observador. As verificações cobrem entregas locais
dentro de um intervalo limitado. Elas não garantem que o serviço nunca
voltará a publicar.

<a id="future"></a>
## Revise os exemplos portáveis

A [revisão offline](../../rabbitmq_contract_test.go)
usa [exemplos gravados](../../spec/rabbitmq-review.json) sem broker.

```sh
go test -count=1 -run '^TestRabbitMQReview$' .
```

| Exemplo | Evidência necessária | Controle de falha |
|---|---|---|
| `authorization` | Compare `properties.correlationId` com a correlação HTTP original `auth-01`, o header `schemaVersion` com o inteiro 1 do tipo int32 e o corpo com o ID do pagamento retornado, 1250 centavos de BRL e `AUTHORIZED`. | A correlação da repetição, um header int64 ou o valor em texto causam falha. |
| `refund` | Use o `paymentId` verificado no corpo do comando com um novo ID de mensagem e uma correlação própria. | Reutilizar o ID do evento ou enviar à exchange de eventos causa falha. |
| `stock` | Em `warehouse.events`, a propriedade `correlationId` vale `batch-42`. O header de mesmo nome contém `import-8`. | Usar o header no lugar da propriedade ou arredondar a revisão 9007199254740993 causa falha. |

<a id="send"></a>
## Separe publicação de processamento

Ative o [publicador](../../rabbitmq/publisher.go) explicitamente. A suíte
define os nomes e as rotas de destino. Provisione as filas fora do Gherkin.
Conceda à conta de comandos permissão de escrita apenas na exchange necessária.

```go
publisher := rabbitmq.NewPublisher(rabbitmq.PublisherConfig{
    URL: os.Getenv("RABBITMQ_COMMAND_URL"),
    Timeout: 3 * time.Second, CleanupTimeout: time.Second,
    MaxBodyBytes: 64 << 10,
}, rabbitmq.Destination{
    Name: "refunds", Exchange: "payment.commands", Key: "payment.refund.v1",
})
suite.Use(publisher.WithObserver(observerConfig, authorizations))
```

Passe a configuração e o vínculo do observador da seção de [registro](#registration)
a `WithObserver` para combinar as duas capacidades em um registro. Para enviar
apenas, use `suite.Use(publisher)`. O observador isolado continua restrito à
leitura. A exchange de comandos deve ter um segmento `commands` no nome
separado por pontos. Os observadores excluem essas exchanges para evitar que
um vínculo de teste oculte uma rota de comando ausente. Use uma chave de
roteamento exata e um nome único que diferencie maiúsculas de minúsculas.

No [P92](../../acceptance/rabbitmq/features/refund.feature), gere
`commandId` e `commandTrace` uma vez e capture `eventPaymentId` de uma
autorização verificada. Use a [fixture de estorno](../../acceptance/fixtures/rabbitmq/refund.json)
em uma ação explícita fora de qualquer espera.

```gherkin
When I send a RabbitMQ command to "refunds" using "rabbitmq/refund.json"
```

Forneça um [template](resources.md) JSON ou YAML com exatamente três objetos.
Destinos desconhecidos e entradas inválidas causam falha antes da conexão.

| Objeto | Regras após a expansão |
|---|---|
| `properties` | Defina `contentType` como `application/json`. Informe `messageId`, `correlationId` e `type` como strings UTF-8 não vazias de até 255 bytes cada, sem NUL, CR ou LF e com pelo menos um caractere que não seja espaço em branco. |
| `headers` | Até 16 nomes no formato `[A-Za-z_][A-Za-z0-9_-]{0,62}`, sem o prefixo `x-` em maiúscula ou minúscula. Use `type` e `value` em cada header. Escolha `longstr`, `bool`, `void` com null ou um inteiro com sinal do tipo `int8`, `int16`, `int32` ou `int64`. A tabela codificada tem limite de 2 KiB. |
| `body` | Apenas esse objeto forma o corpo JSON. Configure `MaxBodyBytes` entre 2 bytes e 16 MiB, respeitando o limite do broker. |

Cada ação faz uma publicação obrigatória em uma conexão dedicada. A expansão,
a abertura da conexão e a [confirmação de publicação](https://www.rabbitmq.com/docs/confirms)
compartilham um prazo. Prazos menores do chamador prevalecem. A limpeza tem
prazo próprio, inclusive após cancelamento. Ambos os prazos devem ser positivos
e de no máximo um minuto. Uma devolução indica falta de rota mesmo com
confirmação positiva. A confirmação negativa indica rejeição. Há diagnósticos
distintos para acesso negado e cancelamento antes do envio. A perda da
confirmação após o envio deixa o resultado incerto. O publicador nunca
repete o envio automaticamente.

Experimente a reserva de estoque nos [casos portáveis](../../spec/rabbitmq-send.json).
Os [testes com o broker](../../rabbitmq/publisher_acceptance_test.go) interrompem
as respostas enquanto uma fila separada recebe o comando. Confira o efeito
no consumidor de forma independente mesmo após a confirmação positiva.

| Pergunta | Verificação independente |
|---|---|
| O estorno foi aplicado? | Repita apenas a consulta HTTP até obter `REFUNDED`. Confira uma transição aplicada no histórico restrito do serviço e nenhuma chamada extra ao cliente ou ao banco. A confirmação da publicação por si só não comprova o processamento. |
| Houve reentrega do comando? | Após o efeito, interrompa o consumidor antes da confirmação. Exija um envio, duas tentativas do consumidor com o mesmo ID, a segunda marcada como reentrega, e uma transição. Compare com dois envios explícitos. O indicador do próprio observador só descreve a sua cópia. |
| O comando inválido foi rejeitado? | Confira zero efeitos. Na exchange de mensagens rejeitadas, verifique a identidade original e a [entrada de rejeição](https://www.rabbitmq.com/docs/dlx) da fila `payment.refunds` com motivo `rejected`. A contagem mede os encaminhamentos por rejeição. Use o ambiente de teste do serviço para confirmar de forma independente a chegada a `payment.refunds.dead`. |

<a id="refunds"></a>
## Verifique o consumidor de forma independente

O script cria um terceiro projeto para comandos, com novas credenciais
para os controles do consumidor. Compara a revisão compartilhada do
Playground com o [contrato dos comandos](../../spec/rabbitmq-review.json)
e o [registro de tentativas](../../acceptance/fixtures/rabbitmq/redelivered.json).
Execute o [mesmo comando](#run) duas vezes. A [suíte de aceitação](../../acceptance/rabbitmq/commands_test.go)
conta as escritas HTTP em um proxy local. Apenas o GET entra na verificação
`Eventually` de dois segundos. Os steps HTTP seguintes conferem a resposta
novamente.

Cada caso cria um pagamento e exige exatamente uma consulta ao cliente
e uma chamada ao banco. Comece com um evento verificado, exceto em
[P94](../../acceptance/rabbitmq/features/ineligible.feature), cujo pagamento
recusado não gera autorização. Compare o ID e o estado via HTTP com a
sequência de tentativas e o número de transições aplicadas pelo comando.

| Caso | Resultado esperado nos [cenários](../../acceptance/rabbitmq/features/refund.feature) |
|---|---|
| P92 | Um envio, um `APPLIED`, um efeito. O mesmo pagamento passa a `REFUNDED`. Um estorno posterior via HTTP retorna 409 `ALREADY_REFUNDED`. |
| P93 | Dois envios explícitos com o mesmo ID geram `APPLIED` e `DUPLICATE`, ambos com indicador de reentrega falso. Mudar o destino gera `ID_CONFLICT`. Um novo ID de comando gera `ALREADY_REFUNDED` e zero efeitos. |
| P94 | O consumidor registra `NOT_AUTHORIZED` e zero efeitos. O pagamento permanece `DECLINED`. |
| P95 | Interrompa o consumidor uma vez entre a transição e a confirmação. Um envio gera duas tentativas com o mesmo ID e a segunda sinaliza reentrega. Confira um efeito e zero mensagens rejeitadas em dois segundos. |
| P96, P98 | Uma versão incompatível ou a ausência de `paymentId` gera `INVALID_COMMAND`. Confira zero efeitos e a autorização inalterada. O cliente independente do Playground também envia JSON inválido. |
| P97 | Devolva à fila uma vez e depois rejeite. Confira `RETRY`, `EXHAUSTED`, zero efeitos e uma mensagem rejeitada. Um novo ID permite estornar o mesmo pagamento. |

O indicador sugere reentrega da cópia do **consumidor**. Combine a
interrupção controlada, o número de envios e a sequência de tentativas
daquele comando. A evidência em memória expira com a instância. Reiniciar
o serviço descarta a deduplicação e exige um novo teste.

<a id="deaths"></a>
## Confira a rota original e a atual

Vincule um observador dedicado a `payment.dead` antes do envio. Compare a
[entrega](../../acceptance/fixtures/rabbitmq/rejected.json) na rota
`payment.refund.rejected.v1` com o ID, a correlação e o corpo originais.
O observador nunca consome as filas do serviço. O script verifica o
tamanho delas separadamente. Os testes do Playground na revisão fixada
também leem a fila real `payment.refunds.dead` com credencial exclusiva
para comprovar o recebimento. Um vínculo de teste pode ocultar a ausência
da rota da aplicação.

Use o step de recebimento existente com uma fixture que permita campos
extras para os demais metadados do broker. A [projeção](../../rabbitmq/death.go)
exige um array `x-death` não vazio com até 256 tabelas. Cada entrada é
indexada pela fila de origem e pelo motivo. Exija uma contagem positiva
do tipo AMQP int64, a exchange original e um array não vazio de chaves de
roteamento. Pares duplicados, entradas malformadas e tipos incorretos
invalidam a evidência. A contagem mede os encaminhamentos daquele par
para a fila de rejeitadas. Pode valer um após duas tentativas de
processamento. Veja o [exemplo de estoque](../../spec/rabbitmq-death.json)
e os [testes](../../rabbitmq/death_test.go) com outras entradas no início.

Se a publicação for confirmada e o pagamento continuar autorizado, confira
a saúde do consumidor e a chave de destino. Uma rota exclusiva de referência
reproduz essa falha. Um observador sem o vínculo correto informa ausência
de entregas, um motivo incorreto gera divergência e uma desconexão invalida
a observação. Outros controles injetam um efeito extra ou uma terceira
tentativa na resposta HTTP real e exigem que a comparação exata falhe.
O script rejeita controles ausentes ou ignorados, verifica se houve exposição
de dados privados e remove cada projeto após sucesso, falha ou cancelamento.

<a id="compatibility"></a>
## Encerre com segurança e preserve as suítes atuais

Registre a limpeza a cada recurso adquirido, inclusive em caso de preparação
parcial. Em sucesso, falha ou cancelamento, pare as tarefas e feche os
recursos próprios em ordem inversa com um prazo finito independente.
Preserve a falha original junto com erros de limpeza. Informe só nomes
seguros, contagens, tempo decorrido e categorias de falha. Omita strings
de conexão, credenciais, headers brutos, corpos e valores capturados dos
erros, da saída da CLI e do JUnit.

O núcleo, a CLI padrão e as suítes apenas HTTP não importam o cliente AMQP.
Continuam disponíveis os 99 steps integrados e as 12 [formas de persistência](persistence.md).
Selecione o [catálogo RabbitMQ](steps.md#messaging) para autoria offline.
Use uma suíte Go registrada para [executar o exemplo](rabbitmq-adoption.md#live).
Consulte as [verificações de compatibilidade e as limitações](rabbitmq-compatibility.md).
