<a id="overview"></a>
# Compatibilidade do S3 com o StepPort Go v0.8.0

**A extensão está pronta para um teste isolado em Go.** Faça a solicitação
pela API pública e confira o objeto na chave exata com um cliente S3
independente de leitura. A aplicação continua como uma caixa preta.
Mantenha os perfis atuais das suítes de HTTP, persistência e RabbitMQ.
**A validação na AWS continua pendente.** Os [resultados locais](#results)
abrangem duas aplicações com armazenamento simulado.

<a id="inputs"></a>
## Reproduza a análise

- Compare a [tag v0.8.0](https://github.com/stepport/stepport-go/releases/tag/v0.8.0)
  em `ac6d7b00827a34b67d1fcc9b6ce4cee2dc206518` com a cópia local.
  A [issue #192](https://github.com/stepport/stepport-go/issues/192) registra
  a revisão testada, as execuções da CI e as verificações feitas a partir da
  [base validada](https://github.com/stepport/stepport-go/commit/23a510511af7f0b9c365524f9b3c5fdd08c9f52e/checks).
- As cinco suítes de aceitação usam [a mesma revisão](../../scripts/run_payment.py)
  do Playground, [`b55818ba2bd4fd8704023e6671e9e5bac90f88ea`](https://github.com/stepport/stepport-playground/commit/b55818ba2bd4fd8704023e6671e9e5bac90f88ea).
  Confira a [CI do serviço](https://github.com/stepport/stepport-playground/actions/runs/53180529872)
  e [recalcule o hash dos arquivos de construção da fixture](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/docs/pt-BR/s3-run.md#compatibility).
  O SHA-256 desses arquivos é `0f4958b42828d214b526ed2ef535ef578b677415c61ff6d8efbd921c672a3bce`.
  A compilação usa `golang:1.27.4-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280`.
  Os mocks de pagamentos usam `wiremock/wiremock:3.13.2-3@sha256:0d4ecb3e4dc8213fd7a4d37d6a78f6e6b553a6d2e15bd51b0999781282ac61b3`.
- As ferramentas locais incluíram Go 1.26.12, Git 2.56.1, Python 3.12.14,
  Docker Engine 29.9.2, Compose 2.40.3, golangci-lint 2.16.0 e govulncheck
  v1.11.0. As suítes usaram Godog v0.16.0 e o cliente S3 v1.119.4 do AWS SDK para Go v2.

Use um clone completo com a tag e as [ferramentas de contribuição](../../CONTRIBUTING.md).
Comece na raiz do repositório sem credenciais da AWS. Os quatro primeiros
comandos dispensam Docker. A compilação pode baixar dependências. Os demais
comandos criam projetos descartáveis com o Compose. Para usar um clone local
do Playground, acrescente o caminho ao fim de cada um desses comandos.
O script continua usando o commit fixado.

```sh
python3 -B scripts/compare_s3.py
python3 -B scripts/check_consumer.py
python3 -B scripts/run_inventory.py
python3 -B scripts/check_s3_plan.py --rehearse
python3 -B scripts/run_payment.py
python3 -B scripts/run_payment.py --pilots
python3 -B scripts/run_postgresql.py
python3 -B scripts/run_redis.py
python3 -B scripts/run_rabbitmq.py
python3 -B scripts/run_rabbitmq.py
python3 -B scripts/run_s3.py
python3 -B scripts/run_s3.py
```

<a id="compare"></a>
## O que muda para uma suíte existente?

A [comparação](../../scripts/compare_s3.py) confere a tag antes de compilar,
compara os contratos, exemplos, fixtures, configurações e cenários P01–P98
anteriores e verifica 52 resultados. Os seis pacotes de execução existentes
preservam suas APIs públicas. O pacote spec acrescenta `S3Catalogue()`.
A ajuda da CLI inclui S3 na lista de catálogos offline. Passaram os exemplos
independentes e os de integração com suítes Godog existentes.
Cada revisão faz 11 consultas locais de saúde durante a execução e nenhuma
durante as verificações offline.

Os 99 steps integrados, as 12 formas de persistência e as cinco do RabbitMQ
mantêm as listas de steps e os dois formatos de snippets nas oito seleções
anteriores. A validação estrita, a precedência das configurações, os códigos
de saída, o texto e o JUnit coincidem nos casos testados. A comparação do XML
ignora apenas o tempo decorrido. As cinco novas formas elevam o total para
121 steps e 123 snippets guiados. Use `--catalogue s3` para escrever cenários
offline. O comando `stepport run` continua executando apenas steps integrados.

O módulo acrescenta três dependências diretas e oito indiretas do AWS SDK e do
Smithy. As versões anteriores e a lista de dependências da CLI compilada
permanecem iguais. O [consumidor limpo](../../scripts/check_consumer.py)
confirma que o core, o exemplo HTTP e a CLI instalada não incorporam o SDK da AWS.

<a id="results"></a>
## Interprete as evidências locais

As duas [execuções de S3](s3.md#run) levaram 69 s cada, incluindo a obtenção
do código, a interrupção na inicialização e a limpeza. Cada uma cobriu sete
cenários (P99–P105, 168 steps) e os controles, com 41 execuções de casos
em quatro projetos completos. O script confere os totais de tentativas com
os registros de cada caso e os contadores de gravações da fixture.

| Grupo | Casos por execução | GETs do leitor por execução | PUTs da aplicação por execução | Execução 1 | Execução 2 |
|---|---:|---:|---:|---:|---:|
| P99–P104 e controles | 27 | 35 | 5 | 18,28 s | 17,16 s |
| P105 e controles | 6 | 19 | 2 | 20,35 s | 20,24 s |
| Dois projetos simultâneos com falhas | 8 | 32 | 12 | 26,39 s | 27,63 s |

Cada execução registrou **86 tentativas de GET**, incluindo uma falha de
transporte injetada antes do envio, e **19 tentativas de PUT da aplicação**,
incluindo rejeições. A contagem exclui preparação, sondagens independentes e
limpeza. P103 e P105 podem exigir de uma a oito tentativas cada, por isso o
total pode variar de 84 a 98. P104 reutilizou a resposta verificada em duas
capturas após a exclusão independente. Acesso negado, respostas incompletas
e divergências fizeram a leitura falhar. Apenas a [ausência confirmada](s3.md#wait)
permitiu outra tentativa. Os [testes de falha](s3.md#recovery) distinguiram
gravação rejeitada, colisão e perda de confirmação. Em seguida verificaram
recuperação, isolamento e limpeza. Os diagnósticos mostraram as contagens
sem repassar a saída bruta do SDK.

As [verificações do próprio Playground](https://github.com/stepport/stepport-playground/issues/82)
levaram 38,44 s e 37,27 s localmente. Elas contaram 15 tentativas autenticadas
de gravação por projeto em dois projetos por execução. A carga de trabalho é
diferente. A [exportação independente de estoque](s3-adoption.md#comparison)
passou em 13 casos em cada um dos dois escopos simultâneos em 5,3 s no total.
Cada escopo fez 13 solicitações de exportação, 13 gravações, 16 leituras e
três consultas públicas. As implementações com Godog e com o SDK direto
detectaram as mesmas alterações de dados e falhas de acesso.

A mesma revisão do Playground também passou nos 75 cenários HTTP em 76
execuções com a repetição de P01. Apenas P14, P15, P39 e P42 usaram a
configuração adicional de notificações. P25 falhou na validação estrita como
previsto. P26 e P27 falharam apenas na execução. Os três pilotos ficaram
separados. Passaram quatro cenários de PostgreSQL e seis de Redis. As duas
execuções do RabbitMQ cobriram P86–P98 e os [testes de reserva de estoque](rabbitmq-adoption.md#comparison)
com 14 casos em cada um dos dois escopos simultâneos. Consulte os tempos na
[issue #192](https://github.com/stepport/stepport-go/issues/192). O cache de
compilação e o escalonamento afetam essas medições.

<a id="migration"></a>
## Experimente uma leitura e saiba como reverter

1. Guarde uma cópia dos arquivos do módulo, fixtures, features e snippets
   anteriores ao teste. [Instale a CLI e a biblioteca na v0.9.0](getting-started.md#consumer)
   ou, para o exemplo, compile ambas a partir da [mesma revisão](s3-adoption.md#install).
   A v0.8.0 é anterior ao S3.
2. Registre [`s3.New`](s3.md#bindings) uma vez. Defina a região, o endpoint
   local, as credenciais sintéticas de leitura, um prefixo exclusivo e um
   limite de bytes. Vincule uma chave ao ID da solicitação HTTP. Ative
   `ConfirmMissing` apenas após [verificar respostas `NoSuchKey` autorizadas](s3.md#evidence).
3. Compare corpo e metadados com expectativas independentes.
   [Capture um valor verificado](s3.md#capture) para outra consulta HTTP pública.
   Mantenha as gravações fora da espera. Confira o código de saída, o progresso
   e os elementos de falha do JUnit. Em casos longos, o [Godog v0.16.0](s3-adoption.md#troubleshooting)
   pode indicar sucesso junto de uma falha. Termine os controles negativos no
   step que falha. [Essa limitação é anterior ao S3](rabbitmq-adoption.md#troubleshoot).
4. Para reverter, remova o registro e qualquer substituição local do módulo.
   Restaure os arquivos salvos, a CLI e a biblioteca na v0.8.0 em conjunto.
   Repita o [teste HTTP após a reversão](release-notes.md#rollback). Mantenha a
   verificação direta com o SDK se ainda precisar testar a exportação.

<a id="limits"></a>
## O que falta verificar?

O [ensaio offline](s3-aws.md#budget) contabilizou cinco chamadas ao STS,
cinco PUTs, 18 GETs e quatro DELETEs com limite de 4 MiB para os corpos,
60 s para verificação e 30 s para limpeza. O ensaio não fez chamadas à AWS.
Ainda faltam validar TLS regional, decisões de IAM, expiração de sessões,
operações condicionais, cobrança e limpeza persistente. O Playground só grava
na fixture. O leitor não envia `ExpectedBucketOwner`. Exija [adaptadores
revisados e aprovação explícita](s3-aws.md#approval) da conta, do escopo,
do custo e da limpeza antes de qualquer execução real.
Consulte as [notas da v0.9.0](release-notes.md) e o
[roadmap](https://github.com/stepport/stepport-go/issues/16) para o próximo ciclo.
