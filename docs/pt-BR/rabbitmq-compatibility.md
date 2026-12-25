<a id="overview"></a>
# Compatibilidade do RabbitMQ com o StepPort Go v0.7.0

A extensão opcional está pronta para um ensaio numa suíte Go isolada.
Comece com [um observador](rabbitmq-adoption.md#observe). Acrescente um
comando apenas quando o teste puder confirmar o efeito de forma independente.
Mantenha os perfis atuais das suítes de HTTP e persistência.

<a id="inputs"></a>
## Identifique os componentes

- A [tag v0.7.0](https://github.com/stepport/stepport-go/releases/tag/v0.7.0)
  aponta para `81f4cebcea5b3ffc4d541f1685d1c303df33a3ee`.
- Os quatro scripts de integração compilam o Playground
  [`4b892b40162337d4649e880e1848f143f444e2dc`](https://github.com/stepport/stepport-playground/commit/4b892b40162337d4649e880e1848f143f444e2dc/checks)
  a partir da [revisão compartilhada](../../scripts/run_payment.py). Compare as
  [verificações independentes](https://github.com/stepport/stepport-playground/actions/runs/51858949573/job/160329147966)
  com as [instruções do serviço](https://github.com/stepport/stepport-playground/blob/4b892b40162337d4649e880e1848f143f444e2dc/docs/pt-BR/rabbitmq-run.md).
- A revisão local usou Go 1.26.12, Python 3.12.14, Docker Compose v2.40.3,
  Godog v0.16.0 e amqp091-go v1.17.0. Os dois perfis de mensageria usam
  `rabbitmq:4.4.2-alpine@sha256:7238c0fb55d0f18f338b675113e8d09222a2bf9749cd3bccc74e88a8fae99151`.
  Os mocks de pagamentos usam `wiremock/wiremock:3.13.2-3@sha256:0d4ecb3e4dc8213fd7a4d37d6a78f6e6b553a6d2e15bd51b0999781282ac61b3`.
- Antes da inicialização, o [script](../../scripts/run_rabbitmq.py) verifica o
  digest do broker, os contratos e exemplos HTTP, os [envelopes das mensagens](../../spec/rabbitmq-review.json)
  e a [reentrega](../../acceptance/fixtures/rabbitmq/redelivered.json).
  A [gramática](../../spec/rabbitmq.json) descreve os cinco steps opcionais.

<a id="compare"></a>
## Reproduza a comparação

Use uma cópia completa com a tag. Comece na raiz do repositório com as
[ferramentas de contribuição](../../CONTRIBUTING.md) instaladas. Os dois
primeiros comandos usam loopback e podem baixar dependências. Eles dispensam
o Docker. Os demais comandos criam projetos descartáveis do Compose.

```sh
python3 -B scripts/compare_messaging.py
python3 -B scripts/check_consumer.py
python3 -B scripts/run_payment.py
python3 -B scripts/run_postgresql.py
python3 -B scripts/run_redis.py
python3 -B scripts/run_rabbitmq.py
python3 -B scripts/run_rabbitmq.py
```

| Verificação | Evidência necessária |
|---|---|
| [Comparação com a versão publicada](../../scripts/compare_messaging.py) | Mesmas features e gramática anteriores. Compare 28 resultados que cobrem a documentação pública do núcleo, HTTP, PostgreSQL e Redis, listas de steps, snippets comuns e guiados, verificações estritas, execuções HTTP com sucesso e falha, texto e JUnit. Ignore apenas o tempo decorrido no XML. |
| [Consumidor limpo](../../scripts/check_consumer.py) | Os exemplos autônomo e com Godog existente funcionam. O caminho HTTP e a CLI dispensam o driver AMQP. Preserve os 99 steps integrados e 12 formas opcionais de persistência. As cinco formas de mensageria não geram colisões de prefixos. A nova ajuda explica a seleção. A execução na CLI continua restrita a HTTP. |
| Suítes existentes ao vivo | Conte 75 cenários HTTP em 76 execuções com a repetição do P01, seis cenários de Redis e quatro de PostgreSQL. Apenas os casos de notificação exigem o perfil de notificações. Repita todas as suítes quando a revisão do serviço mudar. |
| [Mensageria de pagamentos](rabbitmq.md#run) | Verifique P86–P98 em projetos novos, incluindo repetição, eventos ausentes e tardios, rota incorreta, acesso negado, perda da confirmação, reentrega e mensagens reais na fila de rejeições. Um segundo leitor e o estado via HTTP revelam efeitos ausentes ou extras. |
| [Estoque](rabbitmq-adoption.md#comparison) | Execute 14 casos por escopo em dois vhosts simultâneos. Ambas as abordagens devem detectar correlação errada, duplicata tardia, comando sem rota e comando confirmado sem o efeito esperado. Cancele uma observação, rejeite o acesso entre escopos e verifique se restaram filas e consumidores. |

<a id="decision"></a>
## Interprete os resultados

Analise em conjunto as [verificações do framework](https://github.com/stepport/stepport-go/issues/167)
e as [do serviço](https://github.com/stepport/stepport-playground/issues/70).
O [fluxo de CI](../../.github/workflows/go.yml) repete a execução de
mensageria, incluindo o módulo externo. Consulte as durações de cada escopo
no log do job. As duas verificações independentes do serviço levaram
cerca de 147 s e 80 s no mesmo executor de CI. Ambas recuperaram uma
entrega pendente após SIGTERM. O cache do build, o escalonamento e as
janelas de observação influenciam as medições.

Uma execução local do exemplo de estoque levou 67,7 s com preparação
e limpeza. Os dois escopos simultâneos concluíram 14 casos cada em 23,91 s
e 24,00 s. Os mesmos cinco ensaios levaram 10,66 s e 10,61 s com Godog,
8,51 s e 8,63 s com o cliente direto. O cliente direto rejeita a correlação
incorreta imediatamente. O observador espera até o prazo por um evento
correspondente. Consulte a [ressalva sobre JUnit](rabbitmq-adoption.md#troubleshoot).

Uma fila vazia ao final do teste não comprova o efeito do comando.
Consulte o estado separadamente. Uma contagem limitada só cobre sua janela
de observação. A deduplicação do serviço de exemplo termina ao reiniciar.
Os ensaios e o detector de corridas não comprovam desempenho em produção
nem processamento exatamente uma vez. Ainda falta ouvir usuários externos
sobre provisionamento, escolha da janela e interpretação de falhas com
dados ocultos. Use as [instruções de reversão](rabbitmq-adoption.md#rollback)
para voltar à v0.7.0.

Avalie a [próxima integração](https://github.com/stepport/stepport-go/issues/16)
separadamente. Comece com um relatório no sistema de arquivos e verificações
independentes de conteúdo, tamanho, digest e gravações parciais. Revise as
permissões do S3, o custo e a limpeza antes de usar recursos de nuvem.
A escolha da versão, a criação da tag e a publicação exigem outra decisão.
