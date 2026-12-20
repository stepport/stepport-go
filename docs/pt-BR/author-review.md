<a id="overview"></a>
# Compare seis tarefas de escrita de testes HTTP

Cinco tarefas de referência mantêm as contagens de código da v0.5.0. O
exemplo de stream acrescenta oito linhas para mostrar quando uma leitura
avança e quando uma verificação reutiliza um evento. **Ainda não podemos
concluir que as pessoas aprendem ou corrigem os testes mais rápido.**
Não recebemos dados de sessões de iniciantes nem de pessoas experientes.

<a id="counts"></a>
## Reproduza as contagens

Use o [preparo da referência](author-baseline.md#release) com Python 3.12
e o parser na versão fixada. Use um clone completo com o
[commit da v0.5.0](https://github.com/stepport/stepport-go/commit/a35756e48c8e501871bedfdd561464ed7b9501c3)
e a [candidata 7223bd6](https://github.com/stepport/stepport-go/commit/7223bd615c27fd95bfb739a2255b8efc09bfb54a).
Em um clone raso, obtenha antes o histórico com `git fetch --unshallow origin --tags`.
Execute na raiz do repositório.

```sh
.venv/bin/python -B scripts/compare_http_authoring.py
```

A [comparação local](../../scripts/compare_http_authoring.py) lê os dois
commits em diretórios temporários, confere cada versão com seu próprio
catálogo de steps e verifica se os dados em comum são idênticos. Ela para
se faltar algum commit. Um valor único vale para ambas as versões. Nas
células que mudaram, a ordem é v0.5.0 / 7223bd6.

| Tarefa | Steps | IDs distintos | Linhas de feature | Linhas de fixtures | Total de linhas |
|---|---:|---:|---:|---:|---:|
| health | 3 | 3 | 5 | 1 | 6 |
| P01+P16 | 18 | 9 | 28 | 16 | 44 |
| P27 | 4 | 4 | 10 | 5 | 15 |
| P10 | 22 | 19 | 29 | 14 | 43 |
| P14 | 28 | 14 | 39 | 9 | 48 |
| P49 | 23 / 31 | 16 / 18 | 34 / 42 | 9 | 43 / 51 |

Conte cada step com tabela uma vez. Conte todas as linhas não vazias do
cenário selecionado, incluindo tags, títulos, preâmbulo da feature,
Background e linhas da tabela. P01 e P16 têm preparações independentes.
Considere a união dos IDs de steps e conte cada arquivo compartilhado uma
vez por tarefa. Inclua os arquivos de requisição e resposta, o mock de
cliente e o arquivo de resposta do banco quando usados. Confira se a
configuração YAML compartilhada mudou, mas exclua suas linhas do total.
As contagens consideram os exemplos como estão, inclusive a falha
intencional do P27. O exercício de correção usa uma cópia separada do P01.

<a id="coverage"></a>
## Compare os resultados antes de encurtar um teste

Use os [mesmos seis defeitos](author-baseline.md#tasks) nas duas versões.
Consulte os resultados das execuções, os controles e as limitações no
[relatório de compatibilidade](http-compatibility.md). O teste de saúde
usa um servidor local. Nas execuções comparativas com o serviço, use o
[Playground c1f05cd](https://github.com/stepport/stepport-playground/commit/c1f05cdbd8203320068a0fecff029c21d0030c02)
das [verificações independentes](https://github.com/stepport/stepport-playground/issues/50)
com um ambiente limpo para cada versão.

| Tarefa | O que conferir com quem escreve o teste |
|---|---|
| Saúde | Um 200 pode ocultar DOWN. Mantenha os três steps do [teste de saúde](learn-http.md#health) com a fixture do corpo. |
| P01 + P16 | Conte uma chamada ao banco. No P16, compare o ID do GET ao ID salvo na criação. Outro UUID válido ainda corresponde ao modelo de corpo. |
| P27 | Identifique o 401 e remova a substituição inválida. Mantenha o 201 esperado. O receptor original sempre rejeita a requisição. |
| P10 | Exija 503 e depois 200 com a mesma correlação. Uma segunda consulta com outro ID de correlação ainda pode resultar em 201. |
| P14 | Observe uma notificação durante toda a [janela](http-observations.md#windows). Uma segunda entrega após 1,8 segundo pode escapar de uma contagem imediata. |
| P49 | Exija PENDING antes da liberação, PROCESSING, AUTHORIZED, três IDs em ordem e fim do stream. O status final isolado deixa passar um evento pulado. |

No [P49](../../acceptance/features/streams.feature), separar cada uma das
três verificações combinadas em leitura, tipo e ID acrescenta seis linhas.
As outras duas conferem novamente o evento 1 após o PUT. Use a
[leitura explícita](http-streams.md#current) para ensinar o avanço do
cursor. A verificação combinada continua consumindo um evento.

A [tabela de tentativas](pilot-attempts.md) reduz o bloco de medições do
P10 de sete linhas para quatro. A [fixture de consulta atual](pilot-captures.md#every)
também economiza três linhas com o histórico estável. Os dois experimentos
se sobrepõem. Não some as reduções. A [tabela do P29](pilot-captures.md#capture)
ocupa quatro linhas para duas capturas, mas salva os dois valores do mesmo
evento. A [tabela de resposta](pilot-responses.md) ocupa sete linhas para
cinco verificações. Ambas as listas deixam passar uma troca de moeda que a
fixture completa detecta. O Scenario Outline dos recibos já compartilha as
expectativas. Consulte as [recomendações](http-decisions.md) antes de
alterar a suíte.

<a id="sessions"></a>
## Mantenha as observações de pessoas separadas

Iniciantes **n = 0**. Pessoas experientes **n = 0**. Nenhum participante
iniciou ou concluiu tarefas. Faltam medições nos dois grupos para os tempos
de descoberta, primeiro sucesso e correção, as consultas, os erros de edição,
as explicações e os defeitos não detectados. Os exemplos de referência não
permitem concluir o grau de adoção nem prever esses resultados.

1. Copie apenas as doze linhas de sessão da [planilha](../../examples/http-comparison.csv)
   com o cabeçalho para uma planilha local. Use códigos anônimos. Registre
   a revisão exata de cada variante e o SHA comum do serviço em `service_commit`.
   Alterne a versão inicial em cada grupo de experiência e varie a primeira
   tarefa. Mantenha os dados, o tempo disponível e as regras de ajuda.
2. Dê ao grupo da versão publicada os guias da tag. Na candidata, permita o
   [exercício](learn-http.md), a [busca local](steps.md#cli), os [snippets guiados](snippets.md),
   a [verificação estrita](check.md#strict) e os [detalhes da falha](run.md#details).
   Registre os testes dos pilotos separadamente. A CLI pública não inclui
   as frases experimentais.
3. Acrescente `discovery_s`, `result_ok`, `scope_ok` e `finish_ok` à cópia local.
   No P14, meça a descoberta desde a entrega da tarefa até a pessoa localizar
   pela primeira vez a contagem exata na janela. Continue a medir `first_pass_s`
   até o primeiro sucesso correto sem o defeito. Meça `repair_s` desde a falha
   até a correção verificada. Conte consultas deliberadas e edições seguidas
   de novas execuções.
4. Pergunte qual resultado é verificado, quais chamadas entram na contagem e
   quando a verificação termina. Atribua a cada resposta 1 para acerto, 0 para
   erro e deixe em branco o que não foi observado. No P14, espere o histórico de
   notificações, todas as chamadas desde a ativação e uma leitura final a partir
   de dois segundos do início do step para confirmar o sucesso. O excesso pode
   causar falha antes. No P49, o PUT seleciona sua própria resposta e mantém o
   primeiro evento atual até a próxima leitura.
5. Siga as [regras de avaliação](author-baseline.md#record). Informe quantas
   tentativas foram concluídas e as medianas por grupo, variante e tarefa. Conte falsos
   sucessos apenas para defeitos comprovados de forma independente. Mostre os
   dados ausentes e os resultados inconclusivos. Não armazene nomes, tokens,
   históricos brutos nem anotações que possam identificar alguém.
