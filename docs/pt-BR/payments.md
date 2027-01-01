<a id="overview"></a>
# Cenários de pagamento

Comece pelo [P01](../../acceptance/features/authorization.feature). Siga
`create-payment` na [configuração executável](../../acceptance/stepport.yaml)
até `POST /payments`. A [requisição](../../acceptance/fixtures/requests/payment.json)
usa a menor unidade da moeda (1250 representa R$ 12,50).
A [resposta](../../acceptance/fixtures/responses/payment-created.json)
verifica cliente, valor e decisão e aceita um UUID gerado.
A última asserção conta as chamadas ao banco independentemente da resposta.
O [teste de integração P30](postgresql.md#run) combina P01 e P08 para detectar
linhas duplicadas no PostgreSQL. P01–P29 e P32–P77 dispensam banco de dados.
O [teste de integração P31](redis.md#run) verifica o ID do pagamento e o
instante de expiração no Redis após cada requisição. Os
[exemplos offline](redis.md#verification) dispensam um servidor Redis.
[P78–P81](redis.md#records) verificam o cache de relatórios em outro projeto Redis.
[P82 e P83](postgresql.md#rows) verificam o histórico completo e uma projeção tipada.
[P84](redis.md#wait) e [P85](postgresql.md#wait) reutilizam IDs verificados via HTTP.

<a id="run"></a>
## Execute os testes de aceitação HTTP

Na raiz do repositório, use Go 1.26, Python 3.12, Git e Docker Compose v2
com `--wait`. O [executor](../../scripts/run_payment.py) obtém a
[revisão fixada do Playground](https://github.com/stepport/stepport-playground/tree/8a5197b97bb3394c0b74298ebbf43f2807947019),
compila a aplicação localmente e inicia duas instâncias do WireMock 3.13.2-3
com imagem fixada por digest. Para P14, P15, P39 e P42, adiciona uma terceira instância
e recria o Playground com notificações ativadas. Usa portas locais temporárias
e remove os recursos do próprio projeto Compose ao terminar.

```sh
python3 scripts/run_payment.py
```

Antes de iniciar o Compose, o executor usa `-overlay` do Go para executar o
[teste de consulta antes da autorização](http-observations.md#sequence) com o
handler da revisão fixada. O fluxo normal e o controle negativo precisam passar.
Também executa os [testes do banco em loopback](http-resilience.md#dribble)
para decisões truncadas ou interrompidas. O [teste de repetição pendente](../../acceptance/testdata/causal/concurrent_test.go)
cancela uma duplicata enquanto o banco está bloqueado e deixa outra chave concluir.
O executor também compara o [contrato local](http-semantics.md#contract) e os
exemplos com o serviço fixado. Os arquivos do Playground permanecem
intactos. Executar apenas os comandos para serviços externos abaixo deixa
esses testes com overlay de fora.

Ao ativar as notificações, o RootlessKit pode indicar uma porta local
ocupada no Playground ou no mock de notificações deste projeto. Nesse
caso, o executor tenta configurar esses serviços mais uma vez com outra
porta, sem repetir a suíte inicial. A execução termina se houver outro
conflito ou se falhar uma verificação de saúde ou um teste.

O executor compara os testes Go concluídos com os cenários encontrados pelo
Godog. Cada cenário deve passar na etapa prevista, com uma execução extra
de P01. Um teste ignorado, um cenário ausente ou uma repetição inesperada
causa falha. Em P25–P27, o sucesso consiste em observar a
[falha especificada](../../spec/diagnostics.json). Os testes conferem o step
que falhou, os detalhes do diagnóstico e a ocultação de credenciais sem
depender dos matchers do StepPort.

Para obter a mesma revisão de um clone local, acrescente `../stepport-playground`
ao comando. Para usar serviços existentes, dispense o script e ajuste as URLs
e o token sintético abaixo. Use instâncias dedicadas sem tráfego concorrente.
Preserve o histórico completo de requisições até a limpeza. Enquanto estiver
ativo, o mock do banco aceita qualquer POST para `/authorizations`. Defina
`BANK_TIMEOUT=500ms` e mantenha as notificações desativadas. Reinicie a
aplicação para descartar os pagamentos.

Os testes de referência comparam as URLs abaixo com eventuais sobrescritas
de destino do StepPort antes de acessar os serviços. Remova as sobrescritas
conflitantes para que os steps e as verificações independentes usem os mesmos
servidores. A verificação é específica dos testes de aceitação.

```sh
unset NOTIFICATION_URL STEPPORT_HTTPCLIENT__BASEURL
unset STEPPORT_HTTPMOCK__PROVIDERS__CUSTOMER__URL STEPPORT_HTTPMOCK__PROVIDERS__BANK__URL
unset STEPPORT_HTTPMOCK__PROVIDERS__NOTIFICATION__URL
export APP_URL=http://127.0.0.1:9090
export CUSTOMER_URL=http://127.0.0.1:9091
export BANK_URL=http://127.0.0.1:9092
export PLAYGROUND_TOKEN=local-example
go test -count=1 -race -v -tags=acceptance -skip '^TestNotifications$' ./acceptance
```

O [teste](../../acceptance/authorization_test.go) executa P01 duas vezes e cobre
P02–P13, P16–P24, P26, P28, P32–P38, P40–P41, P44–P48, P60 e P63–P67. Requisições GET independentes verificam
decisões persistidas, atualizações, estornos, exclusões e ausência de duplicatas.
Os registros dos dois mocks permitem conferir cliente, valor, ID de correlação
e contagem de chamadas. Cenários de transporte devem manter ambos os registros
inalterados. P26 deve indicar em
`$.amount` o valor esperado de 1251 e o recebido de 1250. Cada execução remove
apenas os mapeamentos criados por ela e os registros das respectivas chamadas,
inclusive em caso de falha. Os testes preparam outros mapeamentos, chamadas
e estados de sequência e verificam se permanecem intactos.

P04, P05 e P11 começam a observar o banco antes de enviar o pagamento.
P04 exige uma única requisição nova, atendida por `authorize-payment` com o
cliente e o ID de correlação esperados. P05 e P11 exigem que não haja novas
requisições. Uma chamada à rota errada causa falha mesmo que a contagem do
mock pareça correta.

P10 e P11 comparam as duas consultas ao serviço de clientes com a
[fixture de consulta](../../acceptance/fixtures/requests/customer-lookup.yaml).
Cada uma deve levar o ID de correlação original e omitir `Authorization` e
`Idempotency-Key`. Em P10, a segunda consulta tem sucesso após um erro 503
e o banco recebe uma requisição. Em P11, as duas consultas retornam 503 e
o Playground responde com 503 sem criar um pagamento. Confira as
[respostas registradas](http-observations.md#order) em cada tentativa.
O P10 também verifica o tipo de mídia e o
[cliente retornado](../../acceptance/fixtures/responses/customer.json).
O P32 simula o encerramento da conexão sem resposta. Verifique a falha
`emptyResponse` registrada, o status 502 da aplicação e a ausência de pagamento.

O [P29](../../acceptance/mocks_test.go) envia duas requisições diretamente
ao WireMock do banco. Ambas correspondem a `tag=trial`. Só a requisição com
os valores `payment, trial` nessa ordem corresponde à [fixture](../../acceptance/fixtures/requests/bank-probe.yaml)
usada para extrair `X-Channel` e o valor numérico do pagamento. As duas
chamadas devem preceder uma terceira requisição à rota de recibos na mesma instância.

As [medições HTTP](http-measurements.md) conferem o tamanho das duas chamadas
de teste e do corpo enviado ao banco em P20, a nova tentativa após o atraso
em P10 e o prazo em P12. P33–P35 distinguem corpos vazios, multibyte,
atrasados e enviados em partes. Um [cliente independente](../../acceptance/receipt_test.go)
verifica os bytes, o tamanho declarado e as pausas de cada perfil.

Use `httpclient.New()` e `httpmock.New()` dos pacotes `httpclient` e `httpmock`
do módulo com o [exemplo de suíte](design.md#standalone). Veja os [formatos de
requisição](resources.md#formats) aceitos. Consulte o [guia do cliente HTTP](http-client.md)
para respostas nomeadas, redirecionamentos e [asserções](assertions.md).
Consulte o [guia de mocks](http-mock.md) para roteamento, inspeção e isolamento.

<a id="notifications"></a>
## Verifique as notificações

Para serviços externos, termine primeiro a execução acima. Inicie o Playground
com a [configuração de notificações](https://github.com/stepport/stepport-playground/blob/8a5197b97bb3394c0b74298ebbf43f2807947019/docs/pt-BR/index.md#notifications).
Mantenha as demais variáveis de ambiente e atualize as portas que mudaram.
Execute apenas os [testes de notificação](../../acceptance/notifications_test.go)
com [notifications.yaml](../../acceptance/notifications.yaml).

```sh
export NOTIFICATION_URL=http://127.0.0.1:9093
go test -count=1 -race -v -tags=acceptance -run '^TestNotifications$' ./acceptance
```

P14 aguarda uma notificação com o ID do pagamento e o ID de correlação
original. Repete o pagamento com a mesma chave e um novo ID de correlação.
As duas respostas 201 identificam o mesmo pagamento. A primeira entrega já
satisfaz o mínimo de uma notificação. A contagem exata continua por dois
segundos após a repetição para detectar duplicatas tardias.

P15 verifica um pagamento recusado em duas janelas consecutivas de dois
segundos. Primeiro define o limite de zero chamadas e depois aplica a
verificação original de ausência de notificações. P39 e P42 verificam a ausência
de chamadas após a repetição de um timeout e a interrupção da resposta do banco.
Nos quatro cenários, os testes medem a duração do último step e conferem de
forma independente os históricos dos três serviços, o estado dos pagamentos e a limpeza.
Sem `NOTIFICATION_URL`, esse grupo é ignorado.

<a id="contract"></a>
## O que o Playground precisa oferecer

O [contrato de pagamentos](https://github.com/stepport/stepport-playground/issues/2) cobre os resultados a seguir.
Cada cenário tem um [ID único](design.md#scenario-ids), como `@P01`.
A tag `@needs-…` indica o grupo abaixo. Consulte o Background e os steps
Given para a preparação e os steps Then para os resultados observáveis.
Execute cada exemplo com dados e histórico de mocks isolados. Ative o
envio de notificações só em P14, P15, P39 e P42.

| Feature | Cenários e resultados esperados | Dependência do Playground |
|---|---|---|
| [Autorização](../../acceptance/features/authorization.feature) | P01 autorizar, P02 registrar recusa, P03 rejeitar cliente desconhecido antes da cobrança, P04 propagar correlação e identidade | [Chamadas ao cliente e ao banco](https://github.com/stepport/stepport-playground/issues/4) |
| [Validação](../../acceptance/features/validation.feature) | P05 rejeitar valor zero, P06 exigir correlação, P07 exigir credenciais antes de chamar dependências | [Validação da entrada](https://github.com/stepport/stepport-playground/issues/4) |
| [Idempotência](../../acceptance/features/idempotency.feature) | P08 devolver o resultado original, P09 rejeitar outro valor com a mesma chave | [Armazenamento isolado de chaves](https://github.com/stepport/stepport-playground/issues/6) |
| [Resiliência](../../acceptance/features/resilience.feature) | P10 recuperar na segunda tentativa, P11 parar após duas consultas, P12 esgotar o prazo do banco, P13 rejeitar JSON malformado, P32 detectar uma conexão encerrada | [Tratamento de falhas](https://github.com/stepport/stepport-playground/issues/7) |
| [Notificações](../../acceptance/features/notifications.feature) | P14 notificar uma única vez mesmo com a repetição do pagamento, P15 observar ausência de notificações após recusa | [Envio assíncrono](https://github.com/stepport/stepport-playground/issues/7) |
| [Ciclo de vida](../../acceptance/features/lifecycle.feature) | P16 consultar por ID, P17 filtrar por status repetido, P18 persistir alteração, P19 impedir segundo estorno, P20 excluir e confirmar ausência | [Operações sobre o recurso](https://github.com/stepport/stepport-playground/issues/6) |
| [Transporte](../../acceptance/features/transport.feature) | P21 conferir um cookie e seus atributos, P22 inspecionar redirecionamento, P23 segui-lo até o health check, P24 preservar texto XML, P28 retomar uma resposta e conferir seu tempo | [Rotas exclusivas para testes](https://github.com/stepport/stepport-playground/issues/6) |
| [Recibos](../../acceptance/features/transport.feature) | P33 contar bytes em respostas nomeadas e vazias, P34 distinguir atrasos nos headers e no corpo, P35 verificar uma resposta em duas partes | [Perfis de entrega](https://github.com/stepport/stepport-playground/issues/29) |
| [Resiliência de transporte](http-resilience.md) | P36–P39 repetição e estorno, P40–P43 falhas e respostas em partes do banco, P44–P48 falhas de transporte e recuperação | [Recibos interrompidos](https://github.com/stepport/stepport-playground/issues/30) |
| [Limites de tamanho](http-boundaries.md) | Nove casos de JSON e XML gerados com 64 KiB, um byte acima e um abaixo | Ambiente básico com verificação independente dos bytes |
| [Eventos ao vivo](http-streams.md#sse) | P49–P50 leem o estado pendente antes da liberação e retomam uma vez sem outra autorização | [Progresso por escopo](https://github.com/stepport/stepport-playground/issues/31) |
| [Exportações](http-streams.md#ndjson) | P51–P54 verificam ordem dos registros, cancelamento, CSV e resultado vazio | [Exportações com liberação controlada](https://github.com/stepport/stepport-playground/issues/32) |
| [Recibos binários](http-downloads.md) | P55–P59 verificam intervalos, tamanhos e resumos com gzip, cancelamento e recuperação | [Variantes do recibo](https://github.com/stepport/stepport-playground/issues/33) |
| [Formulários](http-forms.md) | P60 compara os metadados do upload. P61–P62 verificam os corpos brutos de formulários multipart e codificados para URL em chamadas diretas ao mock do banco | [Anexos de pagamentos](https://github.com/stepport/stepport-playground/issues/34) |
| [Validadores](http-semantics.md#cache) | P63–P64 verificam 304, 412, validadores inválidos e escritas incondicionais | [Atualizações condicionais](https://github.com/stepport/stepport-playground/issues/35) |
| [Contratos de resposta](http-semantics.md#contract) | P65–P67 negociam JSON e conferem 406, 415, HEAD, OPTIONS e CORS | [Representações](https://github.com/stepport/stepport-playground/issues/36) |
| [Paginação por cursor](http-pages.md) | P68–P70 verificam resultado vazio, página única e múltiplas páginas com filtros | [Paginação](https://github.com/stepport/stepport-playground/issues/37) |
| [Consulta de relatórios](http-reports.md) | P71–P73 acompanham uma única solicitação até o sucesso ou a falha e liberam um relatório pendente | [Tarefas assíncronas](https://github.com/stepport/stepport-playground/issues/38) |
| [Concorrência](http-concurrency.md) | P74–P77 sobrepõem criações duplicadas ou conflitantes, estornos e escritas condicionais | [Atualizações atômicas](https://github.com/stepport/stepport-playground/issues/35) e [armazenamento](https://github.com/stepport/stepport-playground/issues/6) |
| [Diagnósticos](../../acceptance/features/diagnostics.feature) | P25 falhar antes do envio, P26 localizar divergência, P27 ocultar token | P25 e P27 usam um servidor local. P26 usa a [criação de pagamento](https://github.com/stepport/stepport-playground/issues/4). |
| [Mocks](../../acceptance/features/mocks.feature) | P29 selecionar uma entre duas requisições e extrair o canal e o valor | Chamadas diretas ao WireMock do banco |
| [PostgreSQL](../../acceptance/postgresql/features/payment.feature) | P30 autorizar e repetir com uma única linha gravada e uma chamada ao banco | [Registro de criação opcional](https://github.com/stepport/stepport-playground/issues/21) |
| [Resultados do PostgreSQL](../../acceptance/postgresql/features/history.feature) | P82 histórico misto, P83 valores exatos, nulos e linhas repetidas | [Verificação independente do histórico](https://github.com/stepport/stepport-playground/issues/58) |
| [Redis](../../acceptance/redis/features/payment.feature) | P31 repetir com o ID original do pagamento, a mesma expiração e uma chamada ao banco | [Registro temporário opcional](https://github.com/stepport/stepport-playground/issues/25) |
| [Relatórios no Redis](../../acceptance/redis/features/reports.feature) | P78–P81 contagem no envio, liberação, falha e expiração inalterada | [Cache opcional de relatórios](https://github.com/stepport/stepport-playground/issues/56) |
| [Espera no Redis](../../acceptance/redis/features/reports.feature) | P84 aguarde a contagem do envio e capture o ID do relatório | [Verificações independentes de tempo](https://github.com/stepport/stepport-playground/issues/59) |
| [Espera no PostgreSQL](../../acceptance/postgresql/features/wait.feature) | P85 confira a criação, capture o ID e consulte o pagamento | [Commit antes do 201](postgresql.md#storage) |
| [Relatórios no S3](../../acceptance/s3/features/reports.feature) | P99–P104 verificam presença, ausência, integridade com base nos pagamentos enviados, [publicação antes das consultas HTTP](s3.md#wait) e [reutilização do ID capturado no HTTP](s3.md#capture) | [Verificações independentes dos relatórios](https://github.com/stepport/stepport-playground/issues/79) |
| [Publicação adiada no S3](../../acceptance/s3/features/reports.feature) | P105 confere o ID capturado com o da resposta 202 original e o do cabeçalho `Location`. HTTP e S3 mostram dois pagamentos no relatório liberado e três em um novo relatório. A segunda retenção expira sem publicação. | [Retenções simultâneas e expiração](https://github.com/stepport/stepport-playground/issues/80) |
| [Falha e recuperação no S3](s3.md#recovery) | Controles privados distinguem uma chave ausente, um objeto preexistente e um relatório gravado cuja resposta se perdeu. Confira um novo relatório bem-sucedido após cada falha. | [Injeção independente de falhas](https://github.com/stepport/stepport-playground/issues/81) |

Uma recusa cria um registro de pagamento, por isso P02 espera 201 com `DECLINED`.
P03 não cria registro. Repita o GET de cliente uma vez em caso de 503. Não
repita automaticamente o POST ao banco. Em P12, limite a espera pelo banco a
500 ms, abaixo do atraso do mock de 2 s e do limite do cliente de 5 s.
Exija o status 504 e `BANK_TIMEOUT` em até 1,5 s, incluindo a consulta ao cliente.
Verifique chamadas tardias ao banco de forma independente quando o serviço
concluir as tarefas pendentes.

<a id="diagnostics"></a>
## Falhas esperadas

Mantenha `@expected-failure` fora da suíte de sucesso. Execute
`go test -v ./acceptance` para testar [P25 e P27](../../acceptance/diagnostics_test.go)
com um servidor HTTP local. Uma fixture ausente deve impedir qualquer envio.
O servidor verifica se o token sintético chega no header. O teste verifica
se o relatório indica a divergência de status 401 sem revelar o token.
Consulte os [diagnósticos esperados](../../spec/diagnostics.json).
Mantenha credenciais fora das fixtures.
