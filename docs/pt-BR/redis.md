<a id="overview"></a>
# Verifique a repetição de um pagamento no Redis

O [P31](../../acceptance/redis/features/payment.feature) envia o mesmo
pagamento duas vezes com a mesma chave de idempotência. As duas respostas
devem identificar o pagamento original. O registro no Redis deve manter o
instante de expiração original e o banco deve receber uma única requisição.

A [candidata v0.4.0](release-notes.md) adiciona a [extensão Go somente para leitura](../../redis).
A [v0.3.0 publicada](https://github.com/stepport/stepport-go/releases/tag/v0.3.0)
é anterior a esse step. A CLI, a [suíte HTTP](payments.md#run) e a
[suíte do PostgreSQL](postgresql.md#run) funcionam sem Redis.

<a id="run"></a>
## Execute o P31 isoladamente

Use Go 1.26, Python 3.12, Git e Docker Compose v2 com `--wait`. Execute o
comando abaixo na raiz do repositório. Para obter a mesma revisão de um
clone local, acrescente `../stepport-playground` ao comando.

```sh
python3 -B scripts/run_redis.py
```

O [executor](../../scripts/run_redis.py) verifica uma cópia limpa do
[Playground 385571a](https://github.com/stepport/stepport-playground/tree/385571a92863ef2d217304f4593993c0fc016696)
e compila o serviço localmente. Ele inicia duas instâncias do WireMock e um
[primário Redis 7.4.12](https://github.com/stepport/stepport-playground/blob/385571a92863ef2d217304f4593993c0fc016696/redis/Dockerfile)
dedicado com imagem fixada pelo digest. Cada execução usa credenciais novas
e portas locais temporárias.

O teste `TestRedisPayment` deve passar. A [suíte de integração](../../acceptance/redis)
executa o P31 (`@needs-redis`) e cinco casos de falha. Ela verifica a ausência
de um registro, um pagamento diferente, uma chave sem prazo de validade,
a alteração do instante de expiração e a perda de um registro já observado.
O teste prepara os dados com uma conta separada e confere se um registro
alheio ao cenário permanece intacto após a limpeza. O executor remove seu
projeto mesmo em caso de falha ou inicialização parcial.

<a id="register"></a>
## Registre a asserção em Go

No [módulo do guia inicial](getting-started.md#consumer), mantenha `revision`
com o commit da candidata. Os comandos verificam a correspondência dos
steps do P31 sem conexão com o Redis.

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
   [testes do serviço](https://github.com/stepport/stepport-playground/blob/385571a92863ef2d217304f4593993c0fc016696/internal/payments/redis_replay_test.go)
   contam as tentativas de gravação porque um registro inalterado pode ocultar
   uma segunda tentativa rejeitada.

<a id="record"></a>
## Entenda o registro temporário

A [fixture do Playground](https://github.com/stepport/stepport-playground/blob/385571a92863ef2d217304f4593993c0fc016696/docs/pt-BR/redis.md#configuration)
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

A [reserva do Playground](https://github.com/stepport/stepport-playground/blob/385571a92863ef2d217304f4593993c0fc016696/docs/pt-BR/index.md#lifecycle)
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
