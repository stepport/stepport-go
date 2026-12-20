<a id="overview"></a>
# Avalie uma tabela de tentativas concluídas

**Mantenha a tabela de tentativas em avaliação no P10.** Ela alinha dois
status e quatro limites de tempo em quatro linhas. No P11, prefira as três
verificações atuais. A CLI e a biblioteca não registram as frases do piloto.

Na raiz do repositório, execute a comparação local e depois os três
pilotos em um [ambiente de pagamentos](payments.md#run) novo. Execute a suíte
estável separadamente com a mesma [revisão fixada](../../scripts/run_payment.py).

```sh
go test -count=1 -run '^TestAttemptPilot(Cases|Wire)$' ./httpmock
python3 scripts/run_payment.py --pilots
python3 scripts/run_payment.py
```

<a id="comparison"></a>
## Compare as mesmas evidências

Estas sete verificações do [P10](../../acceptance/features/resilience.feature)
cobrem a contagem, a ordem e os tempos do provedor. O trecho omite as
asserções independentes de requisição, cabeçalho, corpo e banco.

```gherkin
And the HTTP mock "customer-recovers" should have been called 2 times
And the HTTP mock "customer-recovers" attempt 1 should have recorded status 503
And the HTTP mock "customer-recovers" attempt 1 service time should be at least "50ms"
And the HTTP mock "customer-recovers" attempt 1 service time should be at most "2s"
And the HTTP mock "customer-recovers" attempt 2 should start at least "50ms" after the previous attempt started
And the HTTP mock "customer-recovers" attempt 2 should start at most "2s" after the previous attempt started
And the HTTP mock "customer-recovers" attempt 2 should have recorded status 200
```

A [feature do piloto](../../httpmock/testdata/attempts.feature) substitui apenas
essas verificações. As duas versões mantêm a mesma preparação e as mesmas fixtures.

```gherkin
And the HTTP mock "customer-recovers" should have these completed attempts
  | attempt | status | service min | service max | gap min | gap max |
  | 1       | 503    | 50ms        | 2s          |         |         |
  | 2       | 200    |             |             | 50ms    | 2s      |
```

| Bloco | Linhas individuais | Linhas da tabela | Leituras lógicas do histórico | POSTs de pagamento |
|---|---:|---:|---:|---:|
| P10 · 503 → 200 | 7 | 4 | 7 → 1 | 1 |
| P11 · 503 → 503 | 3 | 4 | 3 → 1 | 1 |
| Mesma chave, dois envios, contagem e status finais | 5 | 6 | 5 → 1 | 2 |

Conte as linhas não vazias, incluindo o cabeçalho e os dados. A comparação
conta leituras do histórico completo e estável, sem preparação e limpeza.
No WireMock, a contagem individual lê cada mapeamento separadamente. Cada
verificação numerada e cada tabela lê o histórico completo uma vez. Um proxy
local conta os POSTs efetivos na execução integrada do piloto.

<a id="rules"></a>
## Leia o histórico uma vez

Valide todas as linhas antes da leitura. Mantenha as seis colunas na ordem.
Use uma linha por chamada desde a ativação, a partir de 1, com status
registrado obrigatório de 100 a 599. Células de tempo vazias omitem o limite.
Use durações Go não negativas em milissegundos inteiros, com limites inclusivos.
O mínimo não pode superar o máximo. O tempo de serviço mede o intervalo no
provedor. O intervalo entre inícios consecutivos usa o mesmo relógio, a partir
da linha 2. Inícios empatados não comprovam esse intervalo.

O [step experimental](../../httpmock/attempt_pilot_test.go) exige a quantidade
exata de linhas e [ordem inequívoca](http-observations.md#order) comprovada por
transições observadas ou intervalos distintos sem sobreposição. Histórico
incompleto, falha de transporte ou resposta ausente causam falha. Uma leitura
isolada não revela substituições anteriores nem duplicatas posteriores.
Mantenha independentes a observação do provedor e a [janela de tempo](http-observations.md#windows)
completa. Nunca repita o envio para satisfazer uma asserção.

<a id="replay"></a>
## Diferencie envios e tentativas

A [verificação do Playground](https://github.com/stepport/stepport-playground/issues/49)
usa o cliente indisponível e comprova duas respostas 503 por correlação,
sem pagamento salvo, chamadas ao banco ou notificações por dois segundos.
O piloto usa um cliente novo e quatro mapeamentos 503 ordenados para distinguir
tentativas rápidas em um relógio com precisão de milissegundos. Envia os mesmos
dados e a mesma chave duas vezes. Após o primeiro envio, confira duas consultas
com a primeira correlação. Após o segundo, confira quatro no total e valide as
tentativas 3 e 4 com a nova correlação. Confira separadamente se o provedor
perdeu eventos, se o banco recebeu chamadas e qual foi a resposta de cada envio.

Os [18 casos comparativos](../../spec/pilots/attempts.json) concordam em quatro
sucessos e quatorze falhas. Nove tabelas inválidas falham antes da leitura. Um
intervalo de 49 ms indica linha 2, tentativa 2, coluna `gap min`, limite de
50 ms e valor observado de 49 ms. As verificações individuais apontam a linha
da feature que falhou. Os resultados são automatizados. Ainda não medimos o
tempo de diagnóstico por pessoas.

Compare as [verificações de resposta](pilot-responses.md) e as [capturas de mocks](pilot-captures.md)
antes de escolher o que agrupar. Mantenha disponíveis os steps individuais.
