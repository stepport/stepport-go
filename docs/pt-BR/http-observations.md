<a id="overview"></a>
# Proposta de observação de mocks HTTP

Esta é a [proposta da issue #66](https://github.com/stepport/stepport-go/issues/66).
Os steps abaixo são **rascunhos**. A CLI e a suíte Go atuais ainda não os
reconhecem. Consulte o [guia de mocks HTTP](http-mock.md) para ver quais
steps já podem ser executados.

No P10, a feature conta duas consultas ao serviço de clientes. As
[verificações independentes em Go](../../acceptance/authorization_test.go)
também conferem os caminhos, os IDs de correlação e as respostas configuradas.
Como detectar, em uma suíte que usa o StepPort, uma requisição extra ao
caminho errado ou uma nova tentativa que perdeu o ID de correlação?

<a id="scope"></a>
## Observe um provider

Inicie a observação de um provider dedicado antes de enviar o pagamento.
Cada bloco deste guia ilustra os steps propostos para uma verificação
específica. Prepare o cenário antes da ação e faça as asserções depois dela.

```gherkin
Given I start observing HTTP provider "bank"
Then the HTTP provider "bank" should have no unmatched requests
And the HTTP provider "bank" should have served only HTTP mock "authorize-payment"
```

Registre o conjunto inicial completo de IDs dos eventos de requisição.
Cada observação pertence a um cenário e a uma instância do provider.
Rejeite uma segunda tentativa de iniciar a observação desse mesmo par.
Compare cada leitura completa do registro com o conjunto inicial.
Conte cada ID novo uma única vez, mesmo que apareça em várias leituras.
Requisições idênticas com IDs distintos são tentativas separadas.
Os IDs dos mapeamentos identificam as rotas. Cada chamada tem seu próprio ID.

Inclua todas as novas requisições no registro do provider, mesmo as que não
correspondem a nenhum mapeamento ou que outro mapeamento atendeu. Verifique
se há tráfego inesperado antes de filtrar por ID de correlação. Um ID de
correlação incorreto já pode indicar uma falha. O ambiente de teste deve
isolar o provider de outros clientes e manter o registro completo até a
última leitura.

| Verificação no provider | Condição de sucesso |
|---|---|
| Nenhuma requisição | Não há IDs novos em relação ao conjunto inicial. |
| Nenhuma requisição sem correspondência | Todo evento novo correspondeu a algum mapeamento. A verificação também passa se não houver eventos novos. |
| Apenas o mock indicado | Há pelo menos um evento novo e todos os eventos novos pertencem a mapeamentos desse mock ativo no provider. |

Por exemplo, um POST para `/authorizations/v2` pode manter em zero a contagem
de chamadas a `/authorizations` e ainda assim fazer a seguinte verificação
do P11 falhar.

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
And the HTTP mock "customer-recovers" attempt 1 should have recorded status 503
And the HTTP mock "customer-recovers" attempt 2 should have recorded status 200
```

Informe o ID de correlação na requisição original, como no P04. As duas
verificações que se aplicam a todas as requisições exigem pelo menos uma
chamada. Compare os nomes dos headers sem distinguir maiúsculas de minúsculas.
A comparação por igualdade exige um único valor em cada requisição, idêntico ao
esperado. Um header com valor vazio conta como presente. Sem dados sobre os
headers, não é possível comprovar a ausência de um deles. Confira o total
separadamente para detectar uma tentativa extra.

Numere as tentativas a partir de um. Rejeite o índice zero e falhe se a
tentativa selecionada estiver fora do intervalo. Exija evidências de uma
ordem inequívoca no mesmo provider, como intervalos de requisição medidos
pelo mesmo relógio e separados por uma diferença estritamente positiva.
Se o fim de um intervalo coincidir com o início de outro ou se os intervalos
se sobrepuserem, a ordem fica ambígua sem evidências mais fortes. Sem dados
de tempo, a ordem fica indisponível. A posição no array do registro, a ordem
de configuração dos mocks e os horários de servidores distintos não bastam
para estabelecê-la. Para comprovar que a aplicação aguarda a aprovação do
serviço de clientes antes de chamar o banco, mantenha a consulta em aberto,
verifique se o banco não recebe chamadas, libere a consulta e confira a
requisição ao banco.

A resposta configurada descreve o mapeamento. Para verificar o status
registrado, é preciso que a resposta esteja associada ao mesmo ID de evento.
Uma resposta interrompida pode ter status registrado e corpo incompleto.
Nenhum desses dados comprova que a aplicação leu a resposta. Verifique o
resultado do pagamento e os efeitos da operação de forma independente.

<a id="windows"></a>
## Conte as chamadas durante uma janela inteira

```gherkin
Then the HTTP mock "notify-customer" call count over "2s" should equal 1
```

Siga as [regras de espera](assertions.md#wait). Conte as chamadas desde a
ativação, inclusive as que já estavam visíveis no início do step. Use uma
duração positiva e comece a medi-la com um relógio monotônico no início do
step. Faça a primeira leitura imediatamente e repita apenas a consulta ao
registro. Inicie a última leitura no fim da janela ou logo depois, com prazo
limitado. Inclua na contagem todas as chamadas visíveis nessa leitura.
Nunca repita a ação.

Uma contagem exata ou máxima pode falhar assim que o total ultrapassar o
limite. Para confirmar o sucesso, aguarde a janela inteira. Uma contagem
mínima pode passar assim que atingir o mínimo. Preserve as regras atuais
da espera positiva e da verificação de ausência de chamadas. Em caso de
cancelamento ou falha de leitura, não é possível confirmar uma contagem
exata nem a ausência de chamadas.

<a id="payments"></a>
## Verifique os resultados dos pagamentos de forma independente

Use a [revisão fixada do Playground](payments.md#run) e ative a configuração
adicional de notificações apenas no P14 e no P15.
Mantenha as verificações existentes em Go independentes das asserções propostas.

| Cenário | Observações esperadas |
|---|---|
| P04 | Uma consulta ao serviço de clientes e uma autorização. Ambas levam o ID de correlação original e omitem as credenciais de quem fez a requisição. Confira o cliente, o valor, a moeda e o ID de correlação com base na requisição e na resposta 201. |
| P10 | Duas consultas para o mesmo cliente com o mesmo ID de correlação, com respostas 503 e 200, nessa ordem. Uma requisição ao banco e um pagamento autorizado com status 201. |
| P11 | Duas respostas 503, nenhuma requisição ao banco, nenhum pagamento e HTTP 503 com `CUSTOMER_UNAVAILABLE`. |
| P14 | HTTP 201 e uma notificação com o ID do pagamento salvo e o ID de correlação. A contagem exata deve detectar uma duplicata tardia mesmo que a primeira entrega já tenha satisfeito a espera existente. |
| P15 | Pagamento recusado com HTTP 201 e nenhuma notificação até a leitura final ao fim de dois segundos. |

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
## Revise a proposta offline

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

O [teste offline](../../scripts/test_scenarios_observations.py) avalia
evidências sintéticas e confere os steps propostos com base na
[gramática](design.md#grammar). A proposta mantém inalterados os steps, a
API, as opções da CLI, a configuração e a revisão fixada do Playground.
Antes de registrar cada step, verifique se há conflitos com steps
personalizados e inclua o exemplo em um cenário de pagamento que passe.
Acompanhe a implementação nas issues
[#67](https://github.com/stepport/stepport-go/issues/67) a
[#70](https://github.com/stepport/stepport-go/issues/70).
