<a id="overview"></a>
# Verifique a repetição de pagamentos e os registros de relatórios no Redis

O [P31](../../acceptance/redis/features/payment.feature) envia o mesmo
pagamento duas vezes com a mesma chave de idempotência. As duas respostas
devem identificar o pagamento original. O registro no Redis deve manter o
instante de expiração original e o banco deve receber uma única requisição.

O step do P31 na [extensão Go somente para leitura](../../redis) funciona com a [v0.5.0](https://github.com/stepport/stepport-go/releases/tag/v0.5.0)
e a [v0.6.0](https://github.com/stepport/stepport-go/releases/tag/v0.6.0). A CLI, a [suíte HTTP](payments.md#run)
e a [suíte do PostgreSQL](postgresql.md#run) funcionam sem Redis.

<a id="run"></a>
## Execute os perfis isolados do Redis

Use Go 1.26, Python 3.12, Git e Docker Compose v2 com `--wait`. Execute o
comando abaixo na raiz do repositório. Para obter a mesma revisão de um
clone local, acrescente `../stepport-playground` ao comando.

```sh
python3 -B scripts/run_redis.py
```

O [executor](../../scripts/run_redis.py) verifica uma cópia limpa do
[Playground b55818b](https://github.com/stepport/stepport-playground/tree/b55818ba2bd4fd8704023e6671e9e5bac90f88ea)
e compila o serviço localmente. Ele inicia duas instâncias do WireMock e um
[primário Redis 7.4.12](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/redis/Dockerfile)
dedicado com imagem fixada pelo digest. Cada execução usa credenciais novas
e portas locais temporárias.

O teste `TestRedisPayment` deve passar. A [suíte de integração](../../acceptance/redis)
executa o P31 (`@needs-redis`) e cinco casos de falha. Ela verifica a ausência
de um registro, um pagamento diferente, uma chave sem prazo de validade,
a alteração do instante de expiração e a perda de um registro já observado.
O teste prepara os dados com uma conta separada e confere se um registro
alheio ao cenário permanece intacto após a limpeza. O executor remove seu
projeto mesmo em caso de falha ou inicialização parcial.

Em seguida, o executor inicia outro projeto para `TestRedisReports`.
P78–P81 verificam a contagem de dois pagamentos, a liberação após um terceiro,
uma tarefa com falha e GETs repetidos. Uma conexão independente verifica o
valor e a expiração absoluta. Cinco controles trocam o ID, alteram a contagem,
estendem o prazo em 1 ms, usam uma lista e negam a leitura. Repita o comando
para uma nova execução. As duas suítes exigem cada teste previsto exatamente uma vez.

A suíte de relatórios também cobre o [P84](#wait) e três esperas que devem
estourar o prazo por ID desatualizado, contagem recalculada e relatório ausente.

<a id="records"></a>
## Verifique um registro pelo nome

A [candidata à v0.9.0](getting-started.md#consumer) mantém `NewRecords` e
os [cenários de relatórios](../../acceptance/redis/features/reports.feature)
da v0.7.0. O leitor da v0.6.0 oferece apenas o P31. Para um relatório
retido, registre uma única vez o leitor restrito com o mesmo ID de execução
do [serviço](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/pt-BR/persistence.md#reports).
Use dados sintéticos e uma rede isolada. O leitor usa TCP sem TLS.

```go
suite.Use(redis.NewRecords(redis.Reader{
    Addr: addr, Username: "report_reader", Password: readerPassword,
    MaxBytes: 4096,
}, redis.Record{
    Name: "reportResult", Prefix: "playground:" + runID + ":reports:",
    Bindings: []string{"reportId"}, Format: redis.JSON, TTL: 120 * time.Second,
}))
```

Passe outros argumentos `redis.Record` para registrar mais nomes. Para incluir
o P31 na mesma suíte, forneça em `Reader.Replay` um ponteiro para a
`redis.Config` original. O [teste de estoque](../../redis/consumer_test.go)
usa outro leitor, uma chave personalizada e duas strings persistentes.

Salve o ID opaco da resposta 202 em `reportId`. Escolha a asserção adequada
para cada momento. Use a primeira linha logo antes de liberar o relatório
retido. Use as outras duas após confirmar a conclusão por HTTP. A comparação
com a fixture já verifica a presença.

```gherkin
And the Redis record "reportResult" for "reportId" should be absent
And the Redis record "reportResult" for "reportId" should be present
And the Redis record "reportResult" for "reportId" should match "redis/report.json"
```

- **Chave**. O prefixo contém um ou mais segmentos terminados em dois-pontos,
  com até 256 bytes no total. Nomes de registros e de variáveis permitidas
  são identificadores sensíveis a maiúsculas. Use uma string de 1 a 128 letras
  ASCII, dígitos, pontos, sublinhados ou hífens. Por padrão, o leitor anexa
  esse valor ao prefixo. Uma função pura `Key` pode retornar a chave completa
  com o mesmo prefixo e um único sufixo nesse formato. Nomes desconhecidos,
  vínculos inválidos e chaves fora do escopo falham antes da conexão.
- **Conteúdo**. Use `redis.Text` com uma fixture UTF-8 `.txt` ou `.text` para
  igualdade exata, inclusive espaços. Use `redis.JSON` com uma fixture JSON
  ou YAML para [comparação estrutural](assertions.md), incluindo matchers e
  resultados literais de placeholders. Texto vazio e `null` em JSON são
  valores presentes. A verificação de presença valida a representação.
  Coleções Redis não têm suporte.
- **Tempo**. TTL zero exige uma string persistente. Para um número positivo
  de milissegundos inteiros, confirme a ausência logo antes da criação ou
  forneça em `Record.BeforeCreate` uma amostra de `TIME` do Redis anterior
  ao envio automático. A primeira verificação bem-sucedida de presença ou
  conteúdo exige uma expiração futura no intervalo fechado
  `[before + TTL, now + TTL]`. Uma nova ausência pode estreitar a janela
  inicial. Cada leitura posterior desse registro e dessa chave no cenário
  deve manter a mesma expiração absoluta. O tempo restante diminui naturalmente.
  Verificações malsucedidas nunca definem nem substituem o prazo.

Cada leitura usa uma conexão e tem um segundo ou o prazo menor do chamador.
Dentro de `MULTI` / `EXEC`, leia `GETRANGE key 0 MaxBytes`, `PEXPIRETIME` e
`TIME`. O fim inclusivo detecta um byte excedente. O limite padrão é de
64 KiB e o máximo é de 1 MiB. Só um intervalo vazio com expiração −2 e
relógio válido comprova a ausência naquele instante. Só [esperas explícitas](#wait)
repetem uma leitura. Todas as verificações excluem varreduras e gravações.

Em caso de `clockReversed`, a hora do Redis é anterior à referência ou a uma
leitura bem-sucedida. Confira se as amostras usam o mesmo primário e se o
relógio do host está estável. Mesmo um recuo de 1 ms invalida a observação.
Em caso de `unavailable`, verifique o primário, o escopo, as permissões e a
resposta completa. Para `wrongType`, `tooLarge`, `invalidText` ou `invalidJSON`,
confira a representação e o limite. Para `mismatch`, revise a fixture e as
entradas esperadas. Para `invalidTTL`, confira as amostras de tempo e as
unidades. Um `changedExpiry` após um GET indica mudança do prazo. Consulte
os [casos portáveis](../../spec/redis-records.json) sem expor chaves ou valores.

<a id="wait"></a>
## Aguarde o relatório solicitado e reutilize o ID

Execute o [P84](../../acceptance/redis/features/reports.feature) com o mesmo
registro de `NewRecords`. Solicite um relatório retido com dois pagamentos.
Salve o ID da resposta 202 como `reportId`. Confirme a ausência enquanto a
tarefa aguarda a liberação.

```gherkin
    And the Redis record "reportResult" for "reportId" should be absent within "3s"
```

Adicione o terceiro pagamento. Confira a ausência de novo, imediatamente.
Libere a tarefa uma vez e espere a contagem original de dois e o ID original.
A fixture usa o ID do envio e uma contagem independente. A resposta 204
continua selecionada.

```gherkin
    When I send an HTTP request to "PUT /reports/${reportId}"
    Then the HTTP response status should be 204
    And the Redis record "reportResult" for "reportId" should match "redis/report.json" within "3s"
    And I save the Redis record "reportResult" for "reportId" field "$.id" as "cachedReportId"
    And the HTTP response status should be 204
```

O cache pode ficar visível antes de a tarefa publicar o estado HTTP final.
O P84 consulta o Location original separadamente e usa o ID capturado para
buscar o mesmo relatório. A última verificação confere presença e expiração.

```gherkin
    When I send an HTTP request to "GET /reports/${cachedReportId}"
    Then the HTTP response status should be 200
    And the HTTP response body should match "redis/report.json"
    And the Redis record "reportResult" for "reportId" should be present within "3s"
```

A espera por ausência continua enquanto houver um valor válido, a de presença
enquanto faltar a chave e a de conteúdo enquanto o valor faltar ou divergir.
Dados malformados, tipo incorreto, expiração inválida ou perda de conexão
interrompem a espera. As regras de TTL continuam valendo. Só verificações
bem-sucedidas atualizam o histórico de expiração. Capture após verificar a
presença ou o conteúdo, com o mesmo nome, vínculo e chave resolvida. Use
`$` para o texto completo ou [selecione um nó](persistence.md#observations)
no JSON. Após confirmar ausência, não há valor para capturar.

O executor usa chaves separadas de teste para simular ID desatualizado,
contagem recalculada de três e resultado ausente. Cada espera deve esgotar
o prazo sem capturar. Mesmo em caso de falha, o teste confere um envio,
uma liberação, três pagamentos e três chamadas a cada dependência.

<a id="register"></a>
## Registre a asserção em Go

Para a candidata à v0.9.0, mantenha `revision` em
`46e9572e95995bff199ea9927f08d24c8ee2035e` no [módulo do guia inicial](getting-started.md#consumer).
Use esse commit para o exemplo, a CLI, a biblioteca e a extensão.
Os comandos verificam os steps registrados sem conexão com o Redis.

```sh
go get "github.com/stepport/stepport-go/redis@$revision"
go test -count=1 -v -run '^TestRedisCatalogue$' github.com/stepport/stepport-go/acceptance/redis
```

O teste `TestRedisCatalogue` deve passar. Use o [executor isolado](#run)
para executar o pagamento e verificar o registro no servidor primário.

Importe `github.com/stepport/stepport-go/redis` no teste Go. Use dados
sintéticos em uma rede isolada. A conexão não usa TLS. Forneça o host e a
porta do primário em `addr` e a senha da conta `payment_reader` em
`readerPassword`. Compartilhe com o serviço um novo UUID em minúsculas
(`runID`). Antes do primeiro pagamento, obtenha a hora do primário com
`TIME` e passe esse instante como um valor Go do tipo `time.Time`
(`sampleTime`). O prazo de validade é fixo em 60 segundos.

```go
suite := stepport.New(stepport.WithConfig("stepport.yaml"))
suite.Use(httpclient.New(), httpmock.New(), redis.New(redis.Config{
    Name: "paymentReplay", Addr: addr, Password: readerPassword,
    RunID: runID, BeforeCreate: sampleTime,
}))
```

Use a [configuração HTTP](../../acceptance/redis/stepport.yaml) e um
[executor Go](core.md#standalone). Após cada requisição, repita o mesmo step.

```gherkin
And the Redis record "paymentReplay" for "key" should keep payment "paymentId" and its expiry
```

O primeiro argumento seleciona o registro pelo nome e diferencia maiúsculas
de minúsculas. Comece o nome com uma letra ASCII ou sublinhado, seguido de
até 62 letras ASCII, dígitos ou sublinhados. Os demais argumentos indicam
os nomes das variáveis do cenário. Defina `key` com o UUID enviado em
`Idempotency-Key` e salve o campo `$.id` da primeira resposta como `paymentId`.
Ambos devem ser UUIDs em minúsculas com hífens. Um registro desconhecido ou
uma variável inválida gera uma falha antes da conexão. As features não
podem fornecer endpoints, comandos, prefixos nem padrões de chaves. Mantenha
credenciais fora de features, fixtures e logs.

<a id="replay"></a>
## Verifique a criação e a repetição da requisição

1. Use um novo cliente e uma nova chave. Confirme que a chave exata está ausente no Redis.
2. Envie `POST /payments` com [1250 centavos em BRL](../../acceptance/fixtures/requests/payment.json),
   `Idempotency-Key` e `X-Correlation-ID`. Exija 201, o
   [corpo da resposta de autorização](../../acceptance/fixtures/responses/payment-created.json)
   e o ID de correlação atual. Salve `paymentId`, verifique `Location` e
   leia o registro imediatamente.
3. Defina de novo os dois headers, que valem para uma única requisição.
   Mantenha a chave e os dados de entrada e troque o ID de correlação.
   Exija 201, o corpo e o header Location originais e o novo ID de correlação.
   Leia novamente. Enquanto a chave estiver válida, as duas leituras devem
   retornar o ID original do pagamento e o mesmo instante de expiração.
4. O [teste](../../acceptance/redis/payment_test.go) confere o valor e a
   expiração no Redis de forma independente por outra conexão. Ele consulta
   os dois históricos do WireMock para verificar se houve uma única consulta
   ao cliente e um único `POST /authorizations` ao banco com os dados
   originais e o primeiro ID de correlação. Os
   [testes do serviço](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/internal/payments/redis_replay_test.go)
   contam as tentativas de gravação porque um registro inalterado pode ocultar
   uma segunda tentativa rejeitada.

<a id="record"></a>
## Entenda o registro temporário

A [fixture do Playground](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/pt-BR/redis.md#configuration)
exige Redis 7 ou posterior. Por padrão, o serviço usa a memória e rejeita
a ativação simultânea do Redis e do PostgreSQL.

| Campo | Contrato |
|---|---|
| Chave | `playground:<runId>:idempotency:<digest>` |
| Responsável | Uma instância do serviço por execução descartável. O executor gera um novo UUID `runId` em letras minúsculas e o fornece ao serviço e à suíte. |
| Digest | SHA-256 em hexadecimal minúsculo dos bytes exatos do valor do header recebido pelo handler. Preserve maiúsculas e minúsculas da entrada e exclua os IDs do cliente e de correlação. |
| Valor | String do Redis contendo apenas o ID original do pagamento como UUID em letras minúsculas, sem aspas nem quebra de linha. |
| Validade | 60.000 ms a partir da gravação bem-sucedida no primário. Leituras, repetições e conflitos não renovam o prazo. |

O teste sintético usa um UUID como chave. O serviço HTTP continua aceitando
uma chave opaca que não esteja em branco. Dois clientes que usam a mesma
chave em uma instância compartilham a mesma reserva. Um pagamento sem chave
não gera registro no Redis.

Após uma decisão `AUTHORIZED` ou `DECLINED` para um novo pagamento com chave,
o serviço executa `SET <key> <paymentId> NX PX 60000` uma única vez. Aguarda
a confirmação antes de disponibilizar o pagamento, enviar qualquer notificação
aplicável ou retornar 201. Nesse momento, uma leitura no primário deve
encontrar o registro. Alterações, estornos e exclusões mantêm o registro intacto.

<a id="lifecycle"></a>
## Preserve a garantia de idempotência do pagamento

A [reserva do Playground](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/pt-BR/index.md#lifecycle)
em memória determina se o serviço pode chamar o banco. O Redis expõe o ID
original por tempo limitado. A expiração ou perda do registro nunca libera
a reserva. Na mesma instância, repetir uma requisição idêntica ainda devolve
o resultado original, mesmo após a expiração ou exclusão. A repetição não
restaura o pagamento, não grava no Redis nem chama as dependências de novo.
Reiniciar o serviço ou usar outra instância pode permitir uma nova cobrança.

- Entradas inválidas não geram chamadas. Uma falha na consulta do cliente
  libera a reserva. O serviço guarda erros e timeouts do banco sem gravar no Redis.
- Se o cliente, o valor ou a moeda mudar e a entrada continuar válida, o
  serviço retorna 409 `IDEMPOTENCY_CONFLICT` sem acessar o registro nem chamar
  as dependências, mesmo durante uma tentativa em curso. Requisições idênticas
  simultâneas compartilham uma tentativa. Cancelar uma requisição em espera
  não interrompe a que detém a reserva.
- Sem a confirmação da gravação, o serviço guarda o resultado 503
  `PAYMENT_STORAGE_UNAVAILABLE` para a chave, mesmo se o cliente se desconectar.
  Não há `Location`, pagamento em memória, notificação ou nova tentativa.
  Uma gravação rejeitada para uma chave ausente não deixa registro. Se a
  confirmação se perder, pode haver zero ou um registro. Uma colisão de
  `NX` preserva o registro preexistente.

<a id="read"></a>
## Observe uma chave sem alterá-la

Restrinja a conta `payment_reader` ao prefixo de chaves desta execução
e aos comandos abaixo. Mantenha a preparação, os pagamentos e as gravações
fora da asserção.

A extensão abre uma nova conexão com o primário. Executa `GET`, `PEXPIRETIME`
e `TIME` nessa ordem em uma única transação `MULTI` / `EXEC`. Os dois
comandos que recebem uma chave usam a mesma chave derivada. O relógio usa
a hora Unix em milissegundos, `seconds * 1000 + floor(microseconds / 1000)`.

O prazo de um segundo cobre a conexão, a autenticação, a execução e a leitura.
Prevalecem prazos mais curtos de quem fez a chamada. O cancelamento impede
ou interrompe a leitura. A extensão descarta dados parciais e fecha a conexão
sem consultas em loop nem novas tentativas.

| Resultado | Condição |
|---|---|
| `cancelled`, `timeout` | Cancelamento por quem fez a chamada ou prazo esgotado. |
| `unavailable` | Falha de conexão, permissão, transação ou fluxo de dados, resposta incompleta ou inconsistente ou hora anterior à amostra. |
| `wrongType` | Uma resposta completa informa `WRONGTYPE` para o valor. |
| `missing` | Valor nulo e expiração −2. Uma chave que expirou naturalmente costuma aparecer como ausente. |
| `mismatch` | A comparação byte a byte da string com o ID esperado detecta uma diferença. |
| `persistent` | A expiração −1 indica que o registro não tem prazo. |
| `expired` | O tempo restante do valor retornado é zero ou negativo. |
| `invalidTTL` | Restam mais de 60.000 ms ou o primeiro instante de expiração é anterior a `BeforeCreate.UnixMilli() + 60000`. |
| `changedExpiry` | O instante de expiração difere do observado na primeira leitura bem-sucedida. |
| `match` | O valor esperado está válido e todas as verificações aplicáveis passam. |

Na primeira leitura bem-sucedida, a extensão guarda o ID do pagamento e o
instante de expiração para este cenário, registro da extensão e chave exata.
Falhas de leitura preservam ambos. Nos [exemplos](../../spec/redis.json),
uma renovação pode adiar a expiração em 4.880 ms mesmo com a queda do
tempo restante de 59.920 para 59.500 ms. Verificar apenas o tempo restante
deixaria a renovação passar despercebida.

Os diagnósticos omitem credenciais, endereços, erros brutos, chaves, digests,
IDs, argumentos dos comandos e valores. Os erros de limpeza acompanham a
falha original e omitem os mesmos dados.

<a id="verification"></a>
## Verifique o contrato

Execute a [verificação offline](../../redis_contract_test.go) na raiz do
StepPort Go. Ela compara as requisições e respostas sintéticas com as
fixtures HTTP e avalia os [casos portáveis](../../spec/redis.json) sem Docker.

```sh
go test -run '^TestRedisContract$' .
go test ./redis ./acceptance/redis
```

Os contadores abrangem a criação, a repetição, o conflito e a repetição após
a expiração na mesma instância. `postBankFailure` descreve uma tentativa
separada e sua repetição. Cada caso substitui a segunda leitura de forma
independente, exceto os casos `onCreate`, que substituem a primeira.
Use um relógio controlado nos testes de expiração, sem pausas reais.

<a id="cleanup"></a>
## Isole cada execução

Use um serviço, um primário e mocks descartáveis. Ao adquirir cada recurso,
registre a limpeza com prazo limitado, inclusive para inicialização parcial,
cancelamento e falha. Encerre primeiro os processos que gravam no Redis.
Preserve registros de terceiros ou de propriedade incerta. Se o teste
precisar remover uma chave, confirme o valor e exclua a chave em uma única
operação atômica, apenas se ela pertencer ao teste. Nunca varra as chaves,
exclua por padrão nem esvazie a base. Feche os clientes e remova apenas
os recursos da própria execução.
