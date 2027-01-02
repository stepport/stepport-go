<a id="overview"></a>
# Notas da versão v0.9.0 do StepPort Go

A API informa que o relatório está pronto. Um cliente independente consegue
lê-lo na chave prometida? O conteúdo reflete os pagamentos que existiam na
hora da solicitação? A v0.9.0 acrescenta **cinco steps opcionais de S3
para leitura** que respondem a essas perguntas pela mesma API usada pelo consumidor.

[Instale a CLI e a biblioteca](getting-started.md#consumer) a partir da
[tag v0.9.0](https://github.com/stepport/stepport-go/releases/tag/v0.9.0).
Use a mesma tag para o exemplo e as extensões opcionais. Em um módulo Go
existente, execute `go install github.com/stepport/stepport-go/cmd/stepport@v0.9.0`
e `go get github.com/stepport/stepport-go@v0.9.0`.

Consulte as verificações da versão na [issue #210](https://github.com/stepport/stepport-go/issues/210).
A [análise de compatibilidade](s3-compatibility.md) recomenda testes isolados em Go.
**A validação na AWS continua pendente.**

<a id="changes"></a>
## O que mudou desde a v0.8.0

| Etapa | O que experimentar |
|---|---|
| 1. Contrato e isolamento | [Vincule um nome a uma única chave](s3.md#bindings) sob um prefixo exclusivo. Derive a chave do ID da solicitação. Configure o bucket, o endpoint e as permissões em Go. |
| 2. Publicação | [P99–P101](s3.md#run) conferem a presença, a ausência antes da liberação e a ausência após uma falha de publicação. Acesso negado deixa o resultado incerto. |
| 3. Integridade | [Compare corpo e metadados](s3.md#match) em uma só resposta. P102 verifica a contagem de pagamentos. Use uma fixture independente para o tamanho e o SHA-256. Trate o ETag como opaco. |
| 4. Relatórios atrasados e recuperação | [P103–P105](s3.md#delayed) cobrem leituras limitadas, reutilização de campos verificados e o estado no momento da solicitação. Confira [gravações rejeitadas, conflitos e perda de confirmação](s3.md#recovery) antes de repetir uma ação. |
| 5. Escrita e adoção | [Encontre os steps](steps.md#objects), [exporte snippets](snippets.md#objects) e [verifique features](check.md#objects) offline. Em outra aplicação, compare a verificação de uma [exportação de estoque em CSV](s3-adoption.md) com o uso direto do SDK. |

<a id="steps"></a>
## Escolha a evidência que deseja coletar

| ID do step | O que comprova |
|---|---|
| `s3.present` | O leitor obteve o objeto completo dentro dos limites configurados. |
| `s3.absent` | Uma leitura autorizada retornou `NoSuchKey` naquele instante. |
| `s3.match` | Uma única resposta correspondeu à expectativa local. |
| `s3.waitMatch` | A primeira resposta completa correspondeu à expectativa antes do prazo. Só a ausência confirmada permite outra tentativa. |
| `s3.capture` | A resposta verificada forneceu um campo não nulo sem outro GET. |

No [P104](../../acceptance/s3/features/reports.feature), o serviço já devolveu
o ID da solicitação e informou a conclusão por HTTP. Leia o objeto uma vez.
Use o ID do corpo para consultar o relatório. Compare o resultado com o ID
original e o valor dos metadados do objeto.

```gherkin
    And the S3 object "report" should match "report.json"
    And I save the S3 object "report" field "$.body.id" as "objectReportId"
    And I save the S3 object "report" field "$.metadata['report-id']" as "metadataReportId"
    When I send an HTTP request to "GET /reports/${objectReportId}"
    Then the HTTP response status should be 200
    And the HTTP response field "$.id" should equal "${reportId}"
    And the HTTP response field "$.id" should equal "${metadataReportId}"
```

Registre [`s3.New`](s3.md#bindings) uma vez com leitor explícito, prefixo,
limite de bytes e vínculos nomeados. Ative `ConfirmMissing` apenas depois de
[verificar o acesso a chaves ausentes](s3.md#evidence). O leitor permite até
64 KiB e 500 ms por GET. Uma [espera](s3.md#wait) admite no máximo oito
tentativas em até três segundos. Divergência, acesso negado, resposta
incompleta ou cancelamento encerram a espera. Mantenha as gravações fora do laço.

<a id="preview"></a>
## Verifique os 30 cenários opcionais sem Docker

Após o [guia inicial em POSIX](getting-started.md#consumer), mantenha o mesmo
terminal com `repo`, `consumer` e `revision` definidos. Deixe as substituições
`STEPPORT_` desativadas. Os endereços locais atendem à configuração HTTP.
Esses comandos dispensam credenciais de nuvem e não fazem chamadas aos serviços.

```sh
(
  set -e
  cd "$repo"
  preview=$(mktemp -d)
  git archive "$revision" acceptance | tar -xf - -C "$preview"
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  cli="$consumer/bin/stepport"
  "$cli" steps --catalogue s3 --family objects
  "$cli" steps --catalogue s3 --id s3.waitMatch
  "$cli" snippets --catalogue s3,rabbitmq,redis,postgresql --guided > "$preview/optional.code-snippets"
  for owner in redis postgresql rabbitmq s3
  do
    cd "$preview/acceptance/$owner"
    "$cli" check --catalogue "$owner" --strict features
  done
)
```

Espere seis cenários de Redis (173 steps), quatro de PostgreSQL (98 steps),
13 de RabbitMQ (382 steps) e sete de S3 (168 steps). A exportação guiada tem
123 entradas, incluindo dois modelos de feature. Um aviso `deferred:` mantém
o código de saída zero quando a verificação passa. Confira o registro,
as permissões e os efeitos externos em Go.

Execute [HTTP](payments.md#run), [PostgreSQL](postgresql.md#run),
[Redis](redis.md#run), [RabbitMQ](rabbitmq.md#run) e [S3](s3.md#run) em
perfis separados na mesma [revisão do Playground](https://github.com/stepport/stepport-playground/commit/b55818ba2bd4fd8704023e6671e9e5bac90f88ea).
Os 75 cenários HTTP e os 30 opcionais cobrem P01–P105. A suíte HTTP também
repete P01. O Playground tem versionamento independente.

<a id="compatibility"></a>
## Atualize a partir da v0.8.0

- Mantenha as APIs Go existentes, as integrações com Godog v0.16.0, a
  configuração, os 99 steps integrados, as 12 formas de persistência e as
  cinco do RabbitMQ. Os snippets padrão e a execução continuam iguais.
  `stepport run` executa apenas os steps integrados. A ajuda agora lista
  o S3 para escrever cenários offline.
- O módulo acrescenta dependências do AWS SDK para Go v2 e do Smithy,
  incluindo o cliente S3 v1.119.4. O núcleo, a CLI e o exemplo HTTP não
  incorporam o SDK. Ferramentas podem consultar [`spec.S3Catalogue()`](../../spec/s3.go),
  a [gramática](../../spec/s3.json) e os [catálogos opcionais](../../spec/optional-catalogues.json).
- Nos [casos negativos](s3-adoption.md#troubleshooting), verifique o código de
  saída e as falhas individuais do JUnit. O Godog pode indicar sucesso junto
  de uma falha em um cenário longo.
- A aplicação local só grava na fixture. O leitor não envia
  `ExpectedBucketOwner`. O [ensaio offline](s3-aws.md#offline) não comprova
  decisões de acesso na AWS, cobrança ou limpeza de objetos persistentes.
  Exija [adaptadores revisados e aprovação explícita](s3-aws.md#approval)
  antes de qualquer execução na AWS.

<a id="rollback"></a>
## Volte à v0.8.0

Restaure as features, fixtures, registros, arquivos do módulo, scripts e
snippets anteriores. Remova as importações, os vínculos, as substituições
locais e a seleção do catálogo do S3. Ensaie a reversão no módulo HTTP
temporário do guia inicial.

```sh
cd "$consumer"
revision=v0.8.0
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$consumer/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check
```

A CLI e a biblioteca devem indicar `v0.8.0`. Os dois testes Go devem passar
e a CLI deve exibir `Checked 1 scenario, 3 steps.` A troca de versão mantém
os dados da aplicação. Remova apenas os objetos do teste com a
[permissão separada de limpeza](s3.md#safety).
