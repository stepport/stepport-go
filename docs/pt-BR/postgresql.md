<a id="overview"></a>
# Proposta de verificação da criação de pagamentos no PostgreSQL

Após duas requisições idênticas, o serviço gravou um único pagamento e chamou
o banco uma só vez? A proposta da [#47](https://github.com/stepport/stepport-go/issues/47)
define como verificar cada resultado de forma independente. Ela não adiciona
steps executáveis, chaves de configuração ou drivers. A CLI e a
[suíte HTTP](payments.md#run) mantêm o catálogo atual e dispensam banco de dados.

<a id="replay"></a>
## Observe a criação e a repetição da requisição

Use o [pagamento bem-sucedido de P01](../../acceptance/features/authorization.feature)
e envie as requisições com chave de idempotência como em [P08](../../acceptance/features/idempotency.feature).
O executor usa clientes diferentes nas duas execuções de P01. Só P08
repete uma requisição com a mesma chave.

1. Gere um UUID para o cliente e outro, ainda sem uso, para
   `Idempotency-Key`. Confirme que não há linhas para esse cliente. Use
   mocks isolados para o cliente e o banco. Configure o banco para aprovar
   o pagamento.
2. Envie `POST /payments` com a [fixture da requisição](../../acceptance/fixtures/requests/payment.json)
   e a chave. Exija HTTP 201 e o [corpo da resposta de autorização](../../acceptance/fixtures/responses/payment-created.json).
   Salve `$.id` como `paymentId`. Verifique se `Location` é igual a
   `/payments/{paymentId}` e leia imediatamente a linha de criação.
3. Defina de novo o header, que vale para uma única requisição. Repita
   o cliente, o valor, a moeda e a chave. Espere 201 com o mesmo corpo,
   ID e `Location` e o header de correlação desta requisição. Faça
   outra leitura. Cada leitura deve encontrar exatamente uma linha com o
   ID original, o cliente de teste, 1250 centavos (R$ 12,50), `BRL` e
   `AUTHORIZED`.
4. Antes da limpeza, confira os [registros independentes do WireMock](../../acceptance/authorization_test.go)
   para as duas requisições. Espere uma única consulta ao cliente e um
   único `POST /authorizations` ao banco com os dados de teste. Em outra
   conexão, sem usar a extensão, conte todas as linhas desse cliente
   e confira os campos gravados.
   Uma consulta HTTP bem-sucedida por si só não comprova a persistência.

<a id="storage"></a>
## Registro de criação no Playground

Por padrão, o Playground continua usando a memória. Ao ativar explicitamente
a fixture do PostgreSQL, cada nova decisão com resposta 201 gera um registro
imutável em `playground.payment_creations`. As rotas existentes permanecem
iguais. Alterações, estornos e exclusões posteriores afetam apenas o estado
atual do pagamento. Repetir a requisição de criação nunca restaura um
pagamento excluído nem grava outra linha.

| Coluna | Tipo no PostgreSQL | Valor obrigatório |
|---|---|---|
| `id` | `uuid PRIMARY KEY` | ID do pagamento gerado e retornado pelo primeiro POST |
| `customer_id` | `uuid NOT NULL` | Cliente da requisição, sem restrição de unicidade |
| `amount` | `bigint NOT NULL` | Inteiro positivo em centavos |
| `currency` | `text NOT NULL` | `BRL` |
| `status` | `text NOT NULL` | Decisão inicial do banco, `AUTHORIZED` ou `DECLINED` |

Preserve as [regras de idempotência do Playground](https://github.com/stepport/stepport-playground/blob/3ee229c63bd27c3c7e0066c0e28000aac178fbc0/docs/pt-BR/index.md#lifecycle).
A chave vale para todos os clientes de uma mesma instância em execução.
Mantenha a chave na memória e fora da tabela. Uma requisição sem chave,
como em P01, não tem proteção contra repetição. Reenviá-la após uma falha
de gravação pode causar outra cobrança. Não há garantia de deduplicação
entre reinicializações ou entre instâncias.

- Rejeite entradas inválidas antes de chamar dependências ou gravar dados.
  Uma falha na consulta do cliente libera a chave. Se os dados mudarem,
  mas continuarem válidos, o uso de uma chave reservada retorna 409
  `IDEMPOTENCY_CONFLICT` sem chamadas ou gravações adicionais.
- Requisições idênticas simultâneas compartilham uma única tentativa.
  Mantenha a reserva até o fim da gravação. Se uma requisição em espera
  for cancelada, a que reservou a chave continua em execução.
- Após uma decisão válida do banco, gere o ID uma única vez e confirme
  uma única inserção dentro de um prazo limitado. Só após a confirmação
  do commit o serviço pode disponibilizar o pagamento em memória, enviar
  a notificação quando aplicável e retornar 201. Nesse momento, uma nova
  leitura no servidor primário deve encontrar a linha.
- Após qualquer tentativa de chamar o banco, guarde o resultado associado
  à chave, inclusive em caso de erro. Preserve os erros atuais do banco.
  Se a persistência falhar após a chamada, retorne 503
  `PAYMENT_STORAGE_UNAVAILABLE` sem `Location`, pagamento em memória ou
  notificação. Guarde essa falha mesmo se o cliente se desconectar. Um
  rollback confirmado deixa zero linhas. Se a confirmação do commit se
  perder, pode haver zero ou uma linha. Em caso de dúvida, faça o teste
  falhar e inspecione o banco de dados isolado. Nunca repita a cobrança
  nem a inserção para a mesma chave.

<a id="read"></a>
## Uma asserção somente de leitura

A asserção proposta recebe o nome de uma consulta registrada, os valores
dos parâmetros em ordem e uma linha esperada com tipos definidos. A suíte
de testes define o SQL fixo de `paymentByCustomer`. As features não podem
fornecer SQL, identificadores ou strings de conexão. Use o driver para
vincular o `customerId` do cenário ao parâmetro `$1` como UUID. Rejeite um
UUID ausente ou inválido antes de abrir a conexão.

```sql
SELECT id, customer_id AS "customerId", amount, currency, status
FROM playground.payment_creations
WHERE customer_id = $1
LIMIT 2
```

Use uma role separada com permissão apenas para acessar o esquema e
executar SELECT nessa tabela. Faça uma única consulta somente de leitura
no servidor primário com um novo snapshot. O prazo total de um segundo
inclui a obtenção da conexão, a execução e a leitura do resultado.
Respeite prazos mais curtos de quem fez a chamada. O cancelamento antes
da leitura impede seu início. Durante a leitura, ele interrompe a operação
e descarta os resultados parciais. Não consulte em loop nem repita a tentativa.
Mantenha a preparação, as requisições HTTP e as gravações fora da leitura.

Confira primeiro o número de linhas. A ausência de linhas indica `missing`. Uma
segunda linha indica `duplicate`, mesmo que só a primeira corresponda ao
esperado. Filtrar por ID, valor ou status poderia ocultar essa segunda
linha. Compare UUIDs por valor, quantias como inteiros de 64 bits com sinal
e textos por igualdade exata. Um valor nulo, tipo incorreto ou valor
diferente indica `mismatch`. Extraia apenas o ID da primeira resposta.
Obtenha as demais expectativas a partir do cenário e do mock que aprova
o pagamento.

Qualquer falha de leitura reprova o teste, inclusive uma falha no fluxo
de dados após a primeira linha. Distinga `unavailable`, `timeout` e
`cancelled` de divergências nos dados. Informe apenas o nome registrado,
o resultado e, quando útil, uma coluna conhecida ou uma contagem limitada.
Omita SQL, detalhes de conexão, erros brutos, chaves, IDs, parâmetros e
conteúdo das linhas. Em todos os casos, feche o conjunto de resultados
e libere a conexão. Quem gerencia o pool deve fechá-lo. Relate falhas de
limpeza junto com o erro original, omitindo os mesmos dados sensíveis.

<a id="verification"></a>
## Verifique a proposta e selecione uma revisão do serviço

Os [exemplos portáveis](../../spec/postgresql.json) usam IDs sintéticos.
`responses` registra a criação e a repetição nessa ordem. `postBankFailure`
descreve um caso separado de falha na inserção ou no commit e sua repetição.
Cada caso fornece linhas da consulta por cliente, um erro simulado de leitura
ou ambos. A verificação offline compara os exemplos com as fixtures HTTP
e os resultados esperados. Execute-a na raiz do StepPort Go, sem banco de dados.

```sh
go test -run '^TestPostgreSQLContract$' .
```

1. A [#21 do Playground](https://github.com/stepport/stepport-playground/issues/21)
   testará a fixture opcional, repetições simultâneas e conflitantes e
   falhas antes e depois do commit. Após o merge, verifique os dois modos
   de armazenamento e registre o commit testado.
2. A [#48 do StepPort Go](https://github.com/stepport/stepport-go/issues/48)
   fixará esse SHA completo, obterá a revisão em uma cópia local limpa,
   verificará HEAD e compilará o serviço localmente. Fixe a imagem do
   PostgreSQL por digest. Mantenha o [executor HTTP](../../scripts/run_payment.py)
   atual independente. Registre a extensão explicitamente em uma suíte Go
   de integração separada, com features e configuração próprias. Execute
   a suíte HTTP novamente sem PostgreSQL.
3. Use um banco de dados descartável, um serviço e mocks exclusivos para
   cada execução. Insira uma linha para outro cliente e verifique se ela
   permanece intacta tanto em caso de sucesso quanto de falha. Ao adquirir
   cada recurso, registre sua limpeza com prazo limitado, inclusive para
   casos de preparação parcial, cancelamento e falha. Pare o serviço e
   feche as conexões da execução antes de remover apenas os recursos dela.
   Nunca trunque tabelas com dados compartilhados.
