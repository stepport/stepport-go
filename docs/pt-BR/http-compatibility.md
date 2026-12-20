<a id="overview"></a>
# Verifique uma atualização a partir da v0.5.0

As duas versões executaram os mesmos 75 cenários HTTP. A candidata também
executou as features da versão publicada sem alterações. O resultado cobre
a suíte de referência. Execute suas features e seus registros personalizados
antes de atualizar. A [matriz de comparação](http-equivalence.md) mostra quais
trocas mudam o resultado, o diagnóstico ou o momento em que a verificação termina.

<a id="inputs"></a>
## Reproduza a comparação

| Entrada | Commit |
|---|---|
| StepPort Go v0.5.0 | [a35756e48c8e501871bedfdd561464ed7b9501c3](https://github.com/stepport/stepport-go/commit/a35756e48c8e501871bedfdd561464ed7b9501c3) |
| StepPort Go DX 04 | [7223bd615c27fd95bfb739a2255b8efc09bfb54a](https://github.com/stepport/stepport-go/commit/7223bd615c27fd95bfb739a2255b8efc09bfb54a) |
| Playground | [c1f05cdbd8203320068a0fecff029c21d0030c02](https://github.com/stepport/stepport-playground/commit/c1f05cdbd8203320068a0fecff029c21d0030c02) |

Usamos Ubuntu no WSL, Go 1.26.12 com detector de condições de corrida,
Godog v0.16.0, Python 3.12.3, Docker Compose v5.5.1 e WireMock 3.13.2-3.
Em um clone completo com ambos os commits e os scripts de revisão, siga
a [configuração do parser](author-baseline.md#release). O Docker precisa
compilar a revisão fixada do serviço e publicar portas locais temporárias.

```sh
.venv/bin/python -B scripts/compare_http_authoring.py
python3 -B scripts/review_http.py
go test -race -count=1 ./...
```

Passe `../stepport-playground` ao [script de revisão](../../scripts/review_http.py)
para buscar a revisão em um clone local. Ele extrai cada commit do StepPort
em um diretório temporário, acrescenta o mesmo arquivo de teste e confere
as duas fixtures dos contratos. Cada revisão usa um ambiente novo para os
dois comandos da CLI, com e sem a correção. Cada suíte recebe seu próprio
ambiente novo. Outra execução verifica os [três pilotos](http-equivalence.md#pilots)
na candidata. A última usa todo o diretório de features da v0.5.0 com a
candidata. Os arquivos de trabalho permanecem intactos.

Em uma execução local anterior, P14, P15, P39 e P42 falharam no envio após
o Compose recriar o serviço para as notificações. A execução parou.
A repetição completa em ambientes novos passou sem alterações. A causa
permanece indeterminada.

As [verificações independentes do Playground](https://github.com/stepport/stepport-playground/issues/50)
validaram a mesma revisão do serviço e rejeitaram históricos com tentativas
ausentes ou correlações trocadas. Apenas a documentação e as verificações
independentes diferiam da revisão habitual na época (`32356f1`).
O [workflow Go da DX 04](https://github.com/stepport/stepport-go/actions/runs/50634952388)
também verificou essa revisão. Execute as suítes a seguir separadamente na
[revisão atual](../../scripts/run_payment.py), que inclui o cache de relatórios.
Os cenários de PostgreSQL e Redis ficam fora da comparação HTTP.

```sh
python3 -B scripts/run_payment.py
python3 -B scripts/run_payment.py --pilots
python3 -B scripts/run_postgresql.py
python3 -B scripts/run_redis.py
```

<a id="results"></a>
## Interprete os resultados

Cada uma das três rodadas HTTP cobriu P01–P29 e P32–P77.
Foram **76 execuções por rodada**, incluindo uma segunda execução de P01
para verificar o isolamento. O [contrato de diagnóstico](../../spec/diagnostics.json)
exige três falhas intencionais. As [verificações do receptor e do relatório](../../acceptance/diagnostics_test.go)
rejeitam uma causa diferente, erro na limpeza ou exposição de credenciais.

| Caso | Resultado exigido nas duas versões |
|---|---|
| P25 | Falta `requests/absent.json` em `httpclient.sendFile`. Nenhum envio. |
| P26 | `httpclient.body` em `$.amount` esperava 1251 e recebeu 1250. |
| P27 | Um POST ao receptor que sempre rejeita. `httpclient.status` esperava 201 e recebeu 401. |

Para testar a correção no serviço real, o script insere o cabeçalho inválido
de P27 em uma cópia temporária de P01 e depois executa P01 original.
Um observador local confere o cabeçalho de autorização recebido e conta os
POSTs. Cada versão falhou uma vez com 401 e passou uma vez com 201, com
um POST por execução. Nenhum dos tokens apareceu na saída da CLI. A versão
publicada identificou o step que falhou. Na candidata, `--details` também
informou `mismatch` e os dois códigos de status. Testamos uma correção
conhecida. O [tempo para encontrá-la](author-review.md#sessions) segue desconhecido.

<a id="controls"></a>
## Tente fazer as verificações deixarem um defeito passar

Os mesmos [casos controlados](../../httpmock/author_control_test.go) rodaram
em cada versão. Os seis casos sem defeitos passaram. As verificações completas
detectaram os cinco defeitos injetados abaixo. Três verificações enfraquecidas
de propósito deixaram passar um defeito cada. As contagens incluem requisições
à aplicação e excluem a administração dos mocks.

| Tarefa | Entrada independente e tráfego por execução | O que revelou o defeito |
|---|---|---|
| Saúde | Um GET, 200 com DOWN | A fixture do corpo. Só o status passou. |
| P01 e P16 | Um POST em P01. Um POST seguido de GET com outro UUID válido em P16 | A comparação com o ID salvo. Só o template do corpo passou. |
| P10 | Um POST, consultas com respostas 503 e 200, correlação trocada na segunda tentativa | A comparação do cabeçalho em ambas as tentativas, mesmo com 201. |
| P14 | Uma entrega já registrada na repetição, segundo evento com o mesmo corpo em 1,8 s | A contagem exata ao longo de 2 s. A contagem imediata passou. |
| P49 | POST, GET do stream e PUT de liberação. O evento 3 chegou no lugar do 2 | A versão publicada falhou no step combinado. A candidata leu o evento 3 e falhou ao conferir o ID mesmo com o estado AUTHORIZED. |

P14 isola a observação após a repetição com `testing/synctest`.
Um observador independente permanece até dois segundos mesmo que a
verificação termine antes. A suíte com o serviço cobre a repetição inteira.
Os casos locais substituem as evidências do provedor para controlar um
defeito por vez.

Execute também os [pares de entradas](http-equivalence.md#families) e
os testes de [rotas erradas](../../httpmock/observation_test.go),
[perda de eventos e novas leituras](../../httpmock/wait_test.go),
[tentativas ausentes ou ambíguas](../../httpmock/attempt_test.go),
[violações de tamanho e tempo](../../httpclient/equivalence_test.go) e
[seleção da resposta errada](../../httpclient/history_test.go).
Repetir a leitura do histórico nunca deve repetir uma escrita. Uma leitura
isolada não garante o que ocorre depois. As [comparações dos pilotos](http-equivalence.md#pilots)
indicam mudanças na quantidade de leituras e nas gravações parciais.

<a id="consumers"></a>
## Verifique um projeto consumidor

Execute em uma cópia limpa de cada revisão do StepPort.

```sh
go test -count=1 -race -run '^Test(Standalone|ExistingGodog|ValidationAndCatalogue|Preflight)$' . ./examples/core ./examples/http
go run ./cmd/stepport snippets
python3 -B scripts/check_consumer.py
```

Passaram as suítes independentes e as integradas ao Godog, as verificações
de registro personalizado, o módulo externo, a saída de texto padrão da CLI
e o JUnit. As 93 chaves originais dos snippets mantiveram prefixos e corpos.
As descrições mudaram. A candidata exporta 99 snippets por padrão. PostgreSQL
e Redis continuam opcionais. Verifique se as seis frases adicionais coincidem
com expressões da sua suíte. Esta revisão não pode garantir compatibilidade
com expressões personalizadas ou provedores de terceiros que não foram testados.
Veja as [decisões para quem escreve testes](http-decisions.md).
