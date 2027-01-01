<a id="overview"></a>
# StepPort Go

O StepPort Go executa testes de componentes em Gherkin com Godog.
Experimente o [guia do Core](core.md) com o patch mais recente do Go 1.26
(no mínimo o 1.26.12 para as correções de segurança do `net/http`). O exemplo
inclui uma extensão com configuração tipada e uma suíte Godog existente.
Dispensa Docker.

Veja no [exercício de HTTP](learn-http.md) como um pagamento se recupera de uma falha na consulta ao cliente.
[Execute seu primeiro cenário HTTP](getting-started.md) em um módulo Go
limpo ou contra um serviço externo. [Encontre um step por tarefa](steps.md)
para verificar uma resposta, inspecionar uma nova tentativa ou detectar
uma notificação duplicada. Leia as [notas da candidata à v0.9.0](release-notes.md)
para [verificar os 30 cenários opcionais offline](release-notes.md#preview)
ou [voltar à v0.8.0](release-notes.md#rollback).
[Busque um step offline](steps.md#cli) por tarefa, ID ou família.
[Complete steps Gherkin no VS Code](snippets.md) ao escrever features.
[Verifique a seleção sem acessar a rede](check.md) antes de iniciar serviços.
[Execute os cenários HTTP selecionados](run.md) no seu ambiente de teste.
[Colete relatórios JUnit XML na CI](run.md#junit) para ver os resultados individuais.
[Diagnostique falhas](run.md#details) com medições seguras e a linha de Examples.
Com a [CLI](getting-started.md#consumer), [escolha uma comparação](http-observations.md#counts),
[identifique o resultado ativo](http-client.md#selection) e
[salve um campo ou cabeçalho](http-captures.md). Veja [como avançar em um stream SSE](http-streams.md#current).

<a id="design"></a>
## Execute um pagamento via HTTP

Siga o [guia de pagamentos](payments.md#run) para autorizar um pagamento com
`httpclient` e duas instâncias do WireMock controladas pelos [mocks HTTP](http-mock.md).
Veja o [guia de fixtures e templates](resources.md) para corpos de requisição
e headers. Configure o [cliente HTTP](http-client.md) e use [asserções](assertions.md)
para comparar respostas e salvar campos. Consulte a [gramática](design.md) e
os [exemplos de notificações](http-mock.md#waiting) para verificações assíncronas.
Meça [bytes, tempos de entrega e intervalos entre tentativas](http-measurements.md).
Teste [falhas de transporte e repetição](http-resilience.md) e os [limites de 64 KiB](http-boundaries.md).
Leia [streams ao vivo](http-streams.md), verifique [downloads binários](http-downloads.md)
e confira [formulários e uploads](http-forms.md).
Confira [cabeçalhos, cookies e respostas OpenAPI](http-semantics.md),
[percorra páginas](http-pages.md), [acompanhe um relatório](http-reports.md)
ou [envie requisições concorrentes](http-concurrency.md).
Use a [extensão opcional do PostgreSQL](postgresql.md) em uma suíte Go para
confirmar que a criação e a repetição deixam uma só linha de pagamento.
Compare [históricos completos e resultados tipados](postgresql.md#rows) de um cliente.
Use a [extensão opcional do Redis](redis.md) para verificar se a repetição
preserva o ID do pagamento e o instante de expiração original.
Verifique [relatórios](redis.md#records) pelo nome do registro e confira o
[contrato de persistência](persistence.md#overview) com seus exemplos offline.
Siga o [guia de adoção da persistência](persistence-adoption.md) para descobrir
steps opcionais, diagnosticar duas falhas simuladas e voltar à v0.6.0.

[Observe eventos do RabbitMQ](rabbitmq.md#overview) em uma suíte Go.
O cenário P86 compara a autorização com a resposta HTTP e confirma que
um assinante independente recebeu sua própria cópia. [P87–P91](rabbitmq.md#replay)
contam as entregas durante a repetição e as requisições concorrentes e
consultam o pagamento pelo ID salvo a partir do evento. [P92–P98](rabbitmq.md#refunds)
enviam comandos de estorno e distinguem repetição, reentrega e rejeição.

[Experimente uma reserva de estoque](rabbitmq-adoption.md) em um módulo externo.
Consulte a [compatibilidade da mensageria com a v0.7.0](rabbitmq-compatibility.md)
antes de adotar a extensão.

Use os [steps opcionais do AWS S3](s3.md) para conferir a chave exata
derivada do ID original do relatório. [Compare o corpo e os metadados](s3.md#match)
em uma leitura após a conclusão ou [aguarde a publicação](s3.md#wait)
antes de consultar o status HTTP. Só a ausência confirmada permite outra
leitura. Uma leitura negada faz a verificação falhar. Após uma comparação
bem-sucedida, [salve o ID do relatório](s3.md#capture) para uma nova
requisição HTTP sem outra leitura no S3.
No [P105](s3.md#delayed), um terceiro pagamento
chega antes da liberação. O relatório retido continua com dois pagamentos.
Um novo relatório registra três. Se a publicação falhar, [confira a chave
antes de solicitar outro relatório](s3.md#recovery). A perda da confirmação
pode deixar um objeto completo no armazenamento.

Para uma exportação CSV, [compare um consumidor de estoque com o cliente direto do S3](s3-adoption.md).
Leia o ID do lote nos metadados verificados e use-o em uma consulta HTTP pública.
Antes de experimentar a extensão, confira a [compatibilidade com a v0.8.0
e os limites dos testes locais de S3](s3-compatibility.md).

<a id="compatibility"></a>
## Verifique a compatibilidade

Use a [referência da v0.5.0 e a planilha de comparação](author-baseline.md) para
comparar o esforço de escrever um teste e os defeitos que ele detecta.
Veja [o que ensinar primeiro](http-decisions.md), as [seis tarefas](author-review.md),
a [matriz de comparação](http-equivalence.md) e os [resultados de compatibilidade](http-compatibility.md).

Compare três experimentos restritos aos testes com os steps atuais para
[tentativas em ordem](pilot-attempts.md), [verificações de resposta](pilot-responses.md)
e [capturas de mocks](pilot-captures.md). Execute-os separadamente com
`python3 scripts/run_payment.py --pilots`. O catálogo público permanece inalterado.

Fixe a revisão do StepPort Go no seu módulo. A API pode mudar antes da
v1.0.0. Ao atualizar, compare a API pública Go, os [padrões dos steps](../../spec/steps.json),
as configurações YAML, os formatos de fixtures e as regras de comparação.
Execute suas features e seus [steps personalizados](core.md#existing) com a
versão candidata. O Playground tem versão própria e o
[executor de aceitação](payments.md#run) fixa o commit usado.

<a id="checks"></a>
## Verifique uma contribuição

Use Go 1.26, Git e Python 3.12. Na raiz do repositório em Linux ou macOS,
atualize `origin/main`, adicione os arquivos novos à área de preparação
do Git e execute os comandos abaixo. O ambiente virtual Python é necessário apenas para as verificações de design.

```sh
go vet ./...
go test -race -shuffle=on -cover ./...
python3 scripts/check_consumer.py
python3 -m venv .venv
.venv/bin/python -m pip install --only-binary=:all: --require-hashes -r scripts/requirements.txt
.venv/bin/python -B -m unittest discover -s scripts -p 'test_*.py'
.venv/bin/python -B scripts/check_scenarios.py
python3 scripts/check_docs.py --base origin/main
```

A verificação dos cenários analisa o Gherkin, expande os passos de preparação
e verifica a correspondência dos steps. Os testes Go exigem que cada exemplo
registrado apareça em um cenário de sucesso e verificam P25 e P27 localmente.
Execute a [suíte HTTP](payments.md#run) para P01–P29 e P32–P77, a
[suíte do PostgreSQL](postgresql.md#run) para P30, P82, P83 e P85 e a
[suíte do Redis](redis.md#run) para P31, P78–P81 e P84.
Execute a [suíte do RabbitMQ](rabbitmq.md#run) duas vezes para P86–P98 e
o [exemplo de estoque](rabbitmq-adoption.md#live).
Execute a [suíte do S3](s3.md#run) duas vezes para P99–P105 e os testes de recuperação.
Consulte o [guia de contribuição](../../CONTRIBUTING.md) para executar o
lint, a verificação de vulnerabilidades e o fuzzing. Confira se as traduções
têm o mesmo sentido antes de enviar um pull request.
