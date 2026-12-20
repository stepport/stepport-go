<a id="overview"></a>
# Observe os mocks HTTP

Uma contagem de zero chamadas ao mock do banco pode esconder uma requisição
à rota errada. Observe todo o provider para detectar esse erro. Inspecione
todas as chamadas de um mock para descobrir se uma tentativa perdeu o ID de
correlação. Para entregas assíncronas, escolha uma janela que permita detectar
duplicatas tardias. Consulte a [configuração dos mocks](http-mock.md) e os
[cenários de pagamento](payments.md#run) para ver os exemplos completos.
Verifique [bytes da requisição, intervalo entre tentativas e tempo de serviço](http-measurements.md#provider)
em cada tentativa.

<a id="scope"></a>
## Observe um provider

No [P04](../../acceptance/features/authorization.feature), ative o mock do banco
e comece a observar seu provider dedicado antes de enviar o pagamento.
Execute as duas asserções após o pagamento. Cada uma lê o registro uma vez.

```gherkin
Given I start observing HTTP provider "bank"
Then the HTTP provider "bank" should have no unmatched requests
And the HTTP provider "bank" should have served only HTTP mock "authorize-payment"
```

O primeiro step guarda o conjunto completo de IDs dos eventos de requisição.
Uma segunda tentativa de iniciar a observação da mesma instância no cenário
falha. Cada asserção considera todos os IDs novos até a própria leitura,
inclusive chamadas com ID de correlação ausente ou incorreto. O conjunto
inicial permanece fixo. Requisições idênticas com IDs distintos contam
separadamente. O WireMock pode atribuir um ID de mapeamento sintético a uma
requisição sem correspondência. Por isso, o StepPort verifica `wasMatched`
antes de usar esse ID.

Use uma instância isolada de outros clientes e preserve o registro completo
até a última verificação. Uma sequência de respostas pode ter vários mapeamentos.

| Verificação no provider | Condição de sucesso |
|---|---|
| Nenhuma requisição | Não há IDs novos em relação ao conjunto inicial. |
| Nenhuma requisição sem correspondência | Todo evento novo correspondeu a algum mapeamento. A verificação também passa se não houver eventos novos. |
| Apenas o mock indicado | Há pelo menos um evento novo e todos os eventos novos pertencem a mapeamentos desse mock ativo no provider. |

Por exemplo, um POST para `/authorizations/v2` pode manter em zero a contagem
de chamadas a `/authorizations` e ainda assim fazer a seguinte verificação
do P05 e do P11 falhar.

```gherkin
Then the HTTP provider "bank" should have received no requests
```

<a id="attempts"></a>
## Inspecione as tentativas

As verificações de um mock continuam a considerar todos os mapeamentos de
uma ativação, inclusive as chamadas anteriores à verificação. As verificações
no singular e as capturas existentes exigem exatamente uma chamada.
Para capturar um valor com um filtro explícito de requisições, o filtro
deve selecionar exatamente uma chamada. A captura falha se nenhuma chamada
ou mais de uma corresponder ao filtro. O filtro vale só para essa verificação.

```gherkin
Then every request to HTTP mock "customer-recovers" should have header "X-Correlation-ID" equal to "${traceId}"
And every request to HTTP mock "customer-recovers" should omit header "Authorization"
And every request to HTTP mock "customer-recovers" should match "requests/customer-lookup.yaml"
```

No P10 e no P11, informe o ID de correlação na requisição original. Cada
verificação com `every` exige pelo menos uma chamada. Os nomes dos headers
ignoram diferenças entre maiúsculas e minúsculas. A igualdade exige um único
valor por chamada, idêntico ao esperado. Um header vazio conta como presente.
Sem dados dos headers, é impossível comprovar a ausência de um deles.
Confira o total separadamente.

A [fixture de consulta](../../acceptance/fixtures/requests/customer-lookup.yaml)
confere o método, o caminho codificado, os headers e o corpo vazio nas duas
tentativas. Use o [formato da requisição](http-mock.md#inspection) para
headers repetidos, parâmetros de consulta, cookies e campos do corpo.
A fixture compara o caminho codificado como foi registrado. Para um único
segmento com `a/b`, forneça `a%2Fb` no placeholder da fixture. O roteamento
codifica os parâmetros brutos do caminho separadamente. O arquivo da fixture
pode ter até 1 MiB. O [limite de comparação de arrays sem ordem](assertions.md#extensions)
vale para toda a seleção.

No [P29](../../acceptance/features/mocks.feature), as duas chamadas correspondem
à rota, mas só uma tem os dois valores de consulta na ordem exigida.

```gherkin
Then I save header "X-Channel" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "capturedChannel"
And I save field "$.amount" from HTTP mock "probe" request matching "requests/bank-probe.yaml" as "selectedAmount"
```

Cada captura lê o mock novamente e avalia a fixture uma vez para o conjunto.
O header selecionado deve ter um valor. Um JSONPath ou XPath deve retornar
um resultado. Números JSON preservam seu tipo. Dados de requisição ausentes,
uma fixture inválida ou um corpo estruturado que não possa ser decodificado
causam falha na seleção mesmo que outra requisição corresponda. A ordem dos
eventos no registro não influencia a seleção.

<a id="order"></a>
## Associe cada tentativa à resposta

No [P10](../../acceptance/features/resilience.feature), confira se a segunda
consulta devolveu o ID esperado do cliente. No P11 as duas tentativas retornam 503.

```gherkin
Then the HTTP mock "customer-recovers" attempt 1 should have recorded status 503
And the HTTP mock "customer-recovers" attempt 2 request should match "requests/customer-lookup.yaml"
And the HTTP mock "customer-recovers" attempt 2 should have recorded status 200
And the HTTP mock "customer-recovers" attempt 2 should have recorded header "Content-Type" equal to "application/json"
And the HTTP mock "customer-recovers" attempt 2 recorded body should match "responses/customer.json"
```

Numere as tentativas a partir de um. Zero e índices fora do intervalo causam
falha. Cada step lê o registro completo do provider uma vez e seleciona os
eventos atendidos pelo mock ativo desde a ativação. Espere as chamadas
terminarem antes da inspeção. A requisição e a resposta registrada têm o
mesmo ID de evento. Uma resposta ausente mantém a requisição na sequência.
O campo `responseDefinition` do evento descreve a configuração.
As verificações da resposta usam o campo `response` do evento.

- A verificação de status, header ou corpo exige um intervalo concluído no
  provider e um status registrado válido. Os nomes dos headers ignoram
  diferenças entre maiúsculas e minúsculas. Exija um único valor exato.
  Use [fixtures de resposta](assertions.md) para JSON ou YAML estruturado,
  XML e texto.
- O WireMock pode truncar o corpo registrado sem aviso. O StepPort dá
  preferência aos bytes registrados em Base64 e compara o tamanho com o da
  resposta estática. Um corpo ausente, truncado, inconsistente ou grande
  demais causa falha na verificação do corpo. O limite após a decodificação
  é de 1 MiB dentro do limite de 4 MiB do registro.
- Uma falha registrada como `emptyResponse` ou `connectionReset` tem
  precedência sobre um status sintético como 200. O P32 confere a falha
  e verifica de forma independente o resultado 502 da aplicação.

```gherkin
Then the HTTP mock "broken-bank" attempt 1 should have recorded fault "emptyResponse"
```

Só o registro da resposta não comprova que a aplicação a leu. Verifique
separadamente o resultado do pagamento e os efeitos da operação.

<a id="sequence"></a>
## Determine a ordem das chamadas

O P10 e o P11 usam sequências de respostas do WireMock. Quando exatamente um
evento corresponde a cada estado, os IDs dos mapeamentos, o nome do cenário
e os estados exigidos e seguintes registrados comprovam a **ordem de
correspondência**. Isso funciona até com duas respostas 503 idênticas ou um
empate de horários. A ordem de entrega continua desconhecida. Se um intervalo
estritamente anterior contradisser essa sequência, a verificação falha.

Sem uma sequência completa e única, várias tentativas exigem intervalos
estritamente separados na mesma instância. O WireMock registra o início em
`request.loggedDate` e a duração em `timing.totalTime`, ambos em milissegundos.
A soma desses valores dá o fim do intervalo. A falta de dados de tempo torna
a ordem indisponível. Limites coincidentes ou sobreposição tornam a ordem
ambígua. A posição no array do registro e a ordem de configuração não
determinam o índice.

No [P29](../../acceptance/features/mocks.feature), duas chamadas de teste
precedem a consulta do recibo em outra rota da mesma instância do banco.

```gherkin
Then the HTTP mock "probe" should have been called before HTTP mock "receipt"
```

Os dois mocks devem estar ativos e ser distintos. Cada um precisa de pelo
menos um evento. Todas as chamadas ao primeiro mock devem terminar antes
do início da primeira chamada ao segundo. A verificação usa uma única leitura
do mesmo registro. O StepPort rejeita comparações entre relógios de providers
independentes.

O [teste de causalidade](../../acceptance/testdata/causal/customer_before_bank_test.go)
usa o handler da revisão fixada do Playground com dois servidores isolados.
Mantém a consulta do cliente em aberto, verifica que o banco não recebeu
chamadas, libera a consulta e exige uma autorização. Uma chamada antecipada
injetada no teste confirma que o detector funciona. O teste observa a chegada
da requisição ao banco.

<a id="counts"></a>
## Escolha a contagem e a comparação

Compile a [CLI desta revisão](steps.md#cli) para usar a forma numérica.
Uma leitura do registro conta as chamadas ao mock habilitado desde a
ativação. Em P69, o banco já recebeu uma chamada no momento da verificação.

```gherkin
Then the HTTP mock "authorize-payment" call count should equal 1
```

Use `call count should equal <calls>` em um Scenario Outline para qualquer
inteiro não negativo. As formas anteriores continuam válidas. Use
`should not have been called` para zero, `should have been called once` para
uma e `should have been called 2 times` para duas ou mais, ajustando o
número. Se a leitura do registro falhar, a verificação imediata falha.

Execute as [três linhas](../../examples/payments/counts.feature) a partir da raiz
do repositório com o [ambiente isolado e as quatro variáveis](run.md#payment).
Use a configuração comum de pagamentos com as notificações desativadas.

```sh
cd acceptance
stepport check --strict ../examples/payments/counts.feature
stepport run ../examples/payments/counts.feature
```

Espere 3 cenários e 18 steps. Um valor zero produz 400 antes de qualquer
consulta ao cliente. Um pagamento válido exige uma consulta. Uma falha
temporária 503 seguida de recuperação exige duas. Cada linha usa novos
mocks e seu próprio ID de cliente.

| Medida | Valor exato | Limites inferior e superior inclusivos | Unidade e abrangência |
|---|---|---|---|
| Contagem imediata | `should equal` | — | Chamadas a um mock em uma leitura |
| [Contagem na janela](#windows) | `should equal` | `at least`, `at most` | Chamadas desde a ativação até a decisão |
| Corpo da resposta em memória ou da requisição capturada | `should be` | `at least`, `at most` | Bytes lidos pelo cliente ou capturados em uma tentativa |
| Download | `should be` | Use `within` para limitar a transferência | Bytes codificados ou decodificados |
| Tempo total da resposta ou tentativa | — | `within` define um limite superior positivo | Duração no cliente até a conclusão ou o desfecho da tentativa |
| Fase da resposta | — | `at least`, `at most` | Tempo desde o início até o marco ou duração da leitura do corpo |
| Tempo de serviço ou intervalo entre tentativas | — | `at least`, `at most` | Milissegundos inteiros no relógio do provedor |

Os limites aceitam igualdade. Use uma duração entre aspas, como `"250ms"`.
Uma [medição de fase](http-measurements.md#client) pode estar indisponível,
como a do primeiro byte de um corpo vazio. Meça o
[intervalo entre tentativas](http-measurements.md#provider) entre inícios
consecutivos, a partir da segunda tentativa. A falta de uma medição não comprova zero.

Para entrega até um prazo, use a [espera pela chegada](http-mock.md#waiting).
Para verificar ausência, observe o intervalo inteiro. Uma segunda janela
tem seu próprio prazo e continua contando desde a ativação. Mantenha a ação
fora das observações. Verifique o provedor para detectar chamadas a outras rotas.

<a id="windows"></a>
## Conte as chamadas durante uma janela inteira

O P14 repete o pagamento autorizado com a mesma chave antes de conferir a contagem.

```gherkin
Then the HTTP mock "notify-customer" call count over "2s" should be at least 1
And the HTTP mock "notify-customer" call count over "2s" should equal 1
```

O P15 limita as chamadas após a recusa e depois aplica a verificação original
de ausência de chamadas. Cada step inicia sua própria janela.

```gherkin
Then the HTTP mock "notify-customer" call count over "2s" should be at most 0
```

Siga as [regras de espera](assertions.md#wait). Conte as chamadas desde a
ativação, inclusive as que já estavam visíveis no início do step. Use uma
duração positiva e comece a medi-la com um relógio monotônico no início do
step. Faça a primeira leitura imediatamente e repita apenas a consulta ao
registro. Inicie a última leitura no fim da janela ou logo depois, com prazo
limitado. Inclua na contagem todas as chamadas visíveis nessa leitura.
Nunca repita a ação.

As contagens aceitam inteiros não negativos. Uma contagem exata ou máxima
falha assim que o total ultrapassa o limite e exige a janela inteira para
passar. A mínima passa assim que uma leitura completa atinge o alvo, inclusive
zero na leitura inicial. Se a última leitura ainda ficar abaixo do alvo,
o step falha. Cancelamento, perda de IDs e erros de leitura causam falha.
Os [steps originais de espera](http-mock.md#waiting) mantêm suas regras
para novas tentativas.

<a id="payments"></a>
## Verifique os resultados dos pagamentos de forma independente

Use a [revisão fixada do Playground](payments.md#run) e ative a configuração
adicional de notificações apenas em P14, P15, P39 e P42.
As [verificações em Go](../../acceptance/authorization_test.go) leem os registros de forma independente.

| Cenário | Observações esperadas |
|---|---|
| P04 | Uma consulta ao serviço de clientes e uma autorização. Ambas levam o ID de correlação original e omitem as credenciais de quem fez a requisição. Confira o cliente, o valor, a moeda e o ID de correlação com base na requisição e na resposta 201. |
| P10 | Duas consultas para o mesmo cliente com o mesmo ID de correlação, com respostas 503 e 200, nessa ordem. Uma requisição ao banco e um pagamento autorizado com status 201. |
| P11 | Duas respostas 503, nenhuma requisição ao banco, nenhum pagamento e HTTP 503 com `CUSTOMER_UNAVAILABLE`. |
| P14 | HTTP 201 e uma notificação com o ID do pagamento salvo e o ID de correlação. A contagem exata deve detectar uma duplicata tardia mesmo que a primeira entrega já tenha satisfeito a espera existente. |
| P15 | Pagamento recusado com HTTP 201 e nenhuma notificação em duas janelas consecutivas de dois segundos. |

<a id="failure"></a>
## Trate evidências incompletas

Considere a leitura indisponível se o registro estiver desativado ou os
dados forem inválidos, excessivos ou incompletos. Confira os totais e procure
IDs duplicados ou ausentes, o desaparecimento de qualquer ID já observado e
lacunas de retenção conhecidas. Uma limpeza total do registro ou o descarte
silencioso de eventos entre leituras podem passar despercebidos. Nunca
garanta que o histórico esteja completo em um registro compartilhado ou
com capacidade insuficiente. Mantenha o limite de 4 MiB por leitura do registro
e o timeout de cinco segundos para operações administrativas. Respeite
cancelamentos e prazos mais curtos definidos por quem fez a chamada.

Informe o nome lógico do provider, o mock, a tentativa ou a contagem e
explique o motivo da falha sem expor dados sensíveis. Omita URLs brutas,
IDs do registro, credenciais, valores de campos e corpos de mensagens dos
erros e relatórios. Encerre as tarefas iniciadas pelo cenário em todas as
formas de saída. Remova apenas os mapeamentos e eventos que comprovadamente
pertencem ao cenário. Preserve eventos sem correspondência, preexistentes ou
de terceiros. Nunca reinicie o provider. Relate as falhas de limpeza
separadamente e descarte o ambiente isolado se necessário.

<a id="offline"></a>
## Confira o contrato offline

Execute este comando na raiz do repositório com Python 3.12.

```sh
python3 -B -m unittest discover -s scripts -p 'test_scenarios_observations.py'
```

Nos [exemplos portáveis](../../spec/http-observations.json), cada caso usa
um provider. As chaves dos eventos representam IDs de requisições e
`mock: null` indica ausência de correspondência. Os intervalos usam o mesmo
relógio do provider. Cada leitura associa o tempo decorrido em milissegundos
a todos os IDs visíveis, a um erro ou a um cancelamento. As verificações especificam
uma operação, seus argumentos e o resultado esperado. Apenas `pass` indica
sucesso.

O [teste offline](../../scripts/test_scenarios_observations.py) usa
`matches` e `fields` como entradas da comparação de fixtures e da seleção de
campos. O objeto `reply` descreve a evidência registrada. O par `transition`
indica a posição verificada do estado e o tamanho da sequência. O teste
confere os exemplos com base no [catálogo](../../spec/steps.json). Verifique
se há [conflitos](design.md#grammar) com steps personalizados antes de atualizar.
