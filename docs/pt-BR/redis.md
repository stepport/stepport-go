<a id="overview"></a>
# Proposta de verificação no Redis ao repetir um pagamento

A segunda requisição devolveu o pagamento original sem prolongar a validade
do registro no Redis nem chamar o banco de novo? Esta proposta para a
[issue #58](https://github.com/stepport/stepport-go/issues/58) inclui exemplos
portáveis e um teste offline. Não adiciona driver, step executável ou
configuração. A CLI, a [suíte HTTP](payments.md#run) e a
[suíte do PostgreSQL](postgresql.md#run) mantêm os contratos atuais e
dispensam um servidor Redis.

<a id="replay"></a>
## Verifique a criação e a repetição da requisição

Use a [repetição do P08 e o conflito do P09](../../acceptance/features/idempotency.feature)
com mocks isolados do cliente e do banco. Configure o banco para aprovar o
pagamento.

1. Gere UUIDs distintos em letras minúsculas para a execução, o cliente, a
   chave de idempotência e a correlação de cada requisição. Confirme que a
   chave exata está ausente no Redis. Antes do primeiro POST, leia a hora
   do servidor primário e salve-a como `beforeCreateMs`.
2. Envie `POST /payments` com [1250 centavos em BRL](../../acceptance/fixtures/requests/payment.json),
   `Idempotency-Key` e `X-Correlation-ID`. Exija 201, o
   [corpo da resposta de autorização](../../acceptance/fixtures/responses/payment-created.json)
   e o ID de correlação atual. Salve apenas `$.id` como `paymentId`. Confira
   se `Location` é igual a `/payments/{paymentId}`. Leia o registro imediatamente.
3. Defina de novo os dois headers, que valem para uma única requisição.
   Mantenha a chave e os dados de entrada e troque o ID de correlação.
   Exija 201, o corpo e o header Location originais e o novo ID de correlação.
   Leia novamente. Enquanto a chave estiver válida, as duas leituras devem
   retornar o ID original do pagamento e o mesmo instante de expiração.
4. Antes da limpeza, examine os [registros do WireMock](../../acceptance/authorization_test.go)
   de forma independente. Exija uma única consulta ao cliente e um único
   `POST /authorizations` ao banco com os dados do teste e o primeiro ID
   de correlação. Confirme o valor e a expiração no Redis por outra conexão,
   sem usar a extensão. Nos testes do serviço, instrumente o código de
   gravação para verificar se houve uma única tentativa. Um registro
   inalterado por si só não revela uma segunda tentativa rejeitada.

<a id="record"></a>
## Defina o registro temporário

A fixture proposta para o Playground usa um servidor primário dedicado com
Redis 7 ou posterior. Mantenha a ativação opcional e separada do PostgreSQL.
Se ambos estiverem habilitados, rejeite a configuração antes de atender
requisições. Por padrão, o serviço continua usando a memória.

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
mantenha a reserva e execute uma única vez `SET <key> <paymentId> NX PX 60000`
com prazo limitado. Exija a confirmação antes de disponibilizar o pagamento
em memória, enviar qualquer notificação aplicável ou retornar 201. Nesse
momento, uma nova leitura no primário deve encontrar o registro. Alterações,
estornos e exclusões mantêm o registro intacto.

<a id="lifecycle"></a>
## Preserve a garantia de idempotência do pagamento

A [reserva do Playground](https://github.com/stepport/stepport-playground/blob/d50e40c37285208368d3e02e2920abae710ee002/docs/pt-BR/index.md#lifecycle)
em memória determina se o serviço pode chamar o banco. O Redis expõe o ID
original por tempo limitado. A expiração ou perda do registro nunca libera
a reserva. Na mesma instância, repetir uma requisição idêntica ainda devolve
o resultado original, mesmo após a expiração ou exclusão. A repetição não
restaura o pagamento, não grava no Redis nem chama as dependências de novo.
Reiniciar o serviço ou usar outra instância pode permitir uma nova cobrança.

- Rejeite entradas inválidas antes de chamar as dependências. Uma falha na
  consulta do cliente libera a reserva. Após qualquer tentativa de chamar
  o banco, guarde o resultado associado à chave, inclusive erros e timeouts.
  Preserve os erros do banco sem gravar no Redis.
- Compare o ID do cliente, o valor e a moeda após a decodificação. Uma
  alteração válida, como outro cliente ou 9999 centavos, retorna 409
  `IDEMPOTENCY_CONFLICT` sem acessar o registro nem chamar as dependências,
  mesmo durante uma tentativa em curso. Requisições idênticas simultâneas
  compartilham uma tentativa. Cancelar uma requisição em espera não
  interrompe a que detém a reserva.
- Se a gravação falhar ou a confirmação se perder, guarde 503
  `PAYMENT_STORAGE_UNAVAILABLE` para a chave, mesmo se o cliente se desconectar.
  Não retorne `Location`, não disponibilize o pagamento em memória nem envie
  notificação. Nunca repita a cobrança ou a gravação. Uma gravação rejeitada
  para uma chave ausente não deixa registro. Se a confirmação se perder,
  pode haver zero ou um registro. Trate uma colisão de `NX` como falha e
  preserve o registro preexistente.

<a id="read"></a>
## Observe uma chave sem alterá-la

A suíte Go registra `paymentReplay` com as configurações de conexão, o ID
da execução, o prazo de validade e a hora coletada antes da requisição.
Vincule a chave sintética e o ID esperado do pagamento a partir do cenário.
Rejeite um nome desconhecido ou UUID inválido antes de abrir a conexão.
As features não podem fornecer endpoints, comandos, prefixos ou padrões de
chaves. Use uma conta de leitura separada com acesso restrito ao prefixo
desta execução e aos comandos abaixo.

Em uma nova conexão com o primário, execute `GET`, `PEXPIRETIME` e `TIME`
nessa ordem em uma única transação `MULTI` / `EXEC`. Os dois comandos que
recebem uma chave usam a mesma chave derivada. Exija uma resposta completa
com as três partes. Use a hora Unix do Redis em milissegundos,
`seconds * 1000 + floor(microseconds / 1000)`. Mantenha a preparação,
os pagamentos e as gravações fora da leitura. Não consulte em loop nem
repita a tentativa.

O prazo de um segundo cobre a conexão, a execução e a leitura. Prevalecem
prazos mais curtos de quem fez a chamada. O cancelamento impede ou interrompe
a leitura. Descarte dados parciais. Feche a conexão em todos os casos.
Verifique os resultados nesta ordem.

| Resultado | Condição |
|---|---|
| `cancelled`, `timeout` | Cancelamento por quem fez a chamada ou prazo esgotado. |
| `unavailable` | Falha de conexão, permissão, transação ou fluxo de dados, resposta incompleta ou inconsistente ou hora anterior à amostra. |
| `wrongType` | Uma resposta completa informa `WRONGTYPE` para o valor. |
| `missing` | Valor nulo e expiração −2. Uma chave que expirou naturalmente costuma aparecer como ausente. |
| `mismatch` | A comparação byte a byte da string com o ID esperado detecta uma diferença. |
| `persistent` | A expiração −1 indica que o registro não tem prazo. |
| `expired` | O tempo restante do valor retornado é zero ou negativo. |
| `invalidTTL` | Restam mais de 60.000 ms ou o primeiro instante de expiração é anterior a `beforeCreateMs + 60000`. |
| `changedExpiry` | O instante de expiração difere do observado na primeira leitura bem-sucedida. |
| `match` | O valor esperado está válido e todas as verificações aplicáveis passam. |

Guarde o instante de expiração da primeira leitura bem-sucedida apenas
para este cenário, registro da extensão e chave exata. Nunca o sobrescreva
em caso de falha. Compare os instantes absolutos em milissegundos nas
leituras seguintes. Nos [exemplos](../../spec/redis.json), uma renovação
pode adiar a expiração em 4.880 ms mesmo com a queda do tempo restante
de 59.920 para 59.500 ms. Verificar apenas o tempo restante deixaria a
renovação passar despercebida.

Informe apenas o nome registrado e o resultado. Omita credenciais, endereços,
erros brutos, chaves, digests, IDs, argumentos dos comandos e valores. Relate
as falhas de limpeza junto à falha original, omitindo os mesmos dados.

<a id="verification"></a>
## Verifique o contrato

Execute a [verificação offline](../../redis_contract_test.go) na raiz do
StepPort Go. Ela compara as requisições e respostas sintéticas com as
fixtures HTTP e avalia os [casos portáveis](../../spec/redis.json) sem Docker.

```sh
go test -run '^TestRedisContract$' .
```

Os contadores abrangem a criação, a repetição, o conflito e a repetição após
a expiração na mesma instância. `postBankFailure` descreve uma tentativa
separada e sua repetição. Cada caso substitui a segunda leitura de forma
independente, exceto os casos `onCreate`, que substituem a primeira.
Use um relógio controlado nos testes de expiração, sem pausas reais.

1. O [Playground #25](https://github.com/stepport/stepport-playground/issues/25)
   verificará a fixture de forma independente, incluindo disputa pela chave,
   expiração, perda do registro e falhas de gravação. Fixe a imagem do Redis
   pelo digest e registre o commit do serviço testado após o merge.
2. O [StepPort Go #59](https://github.com/stepport/stepport-go/issues/59)
   verificará e compilará esse SHA exato em uma cópia limpa, registrará
   explicitamente a extensão em uma suíte Go isolada e exercitará esses casos.
   Execute de novo as suítes HTTP e PostgreSQL separadamente. Até lá,
   mantenha a revisão atual do serviço.
3. Use um servidor Redis, um serviço e mocks descartáveis exclusivos por
   execução. Ao adquirir cada recurso, registre a limpeza com prazo limitado,
   inclusive para inicialização parcial, cancelamento e falha. Encerre
   primeiro os processos que gravam no Redis. O código de teste separado
   da extensão só pode remover uma chave conhecida da própria execução.
   A verificação do valor e a remoção devem ser atômicas. Preserve registros
   de terceiros ou de propriedade incerta. Nunca varra as chaves, exclua
   chaves por correspondência de padrão nem esvazie a base.
   Confirme que um registro de controle alheio ao cenário permanece intacto
   após a limpeza. Em seguida, feche os clientes e remova apenas os recursos
   desta execução.
