<a id="overview"></a>
# Gramática dos steps e API Go

O [guia do Core](core.md) descreve o registro e a execução.
Os [testes de pagamento](payments.md#run) usam configurações separadas para
[requisições comuns](../../acceptance/stepport.yaml) e
[notificações](../../acceptance/notifications.yaml).
O [exemplo combinado](../../acceptance/proposal.yaml) serve para revisão de design.
Use as [verificações de cenários](index.md#checks) para validar a linguagem.

<a id="grammar"></a>
## Como um step é reconhecido

O [catálogo integrado](../../spec/steps.json) associa cada ID estável de
operação a um padrão e aos argumentos exigidos. O prefixo identifica o
responsável. Após o Gherkin remover a palavra-chave, o texto deve coincidir
exatamente com o padrão. `{string}` aceita texto não vazio entre aspas duplas
com os escapes `\"` e `\\`. `{int}` aceita dígitos ASCII sem sinal. Restrições
como a faixa de status serão validadas separadamente na execução. Esses
parâmetros descrevem exemplos portáveis sem pressupor uma implementação
específica de expressões no Godog.

[PostgreSQL](../../spec/postgresql.json), [RabbitMQ](../../spec/rabbitmq.json),
[Redis](../../spec/redis.json) e [S3](../../spec/s3.json) têm suas próprias
[gramáticas opcionais](#optional-grammar). Uma suíte Go só reconhece
[`postgresql.row`](postgresql.md#read), [`rabbitmq.send`](rabbitmq.md),
[`redis.record`](redis.md#read) ou [`s3.present`](s3.md#bindings)
após registrar a extensão correspondente. A CLI usa o catálogo integrado
por padrão. Selecione os steps de [persistência](steps.md#storage),
[mensageria](steps.md#messaging) ou [objetos](steps.md#objects) para uso offline.

Use a Data Table com `name` e `value` da operação para configurar a requisição.
Preserve a ordem de parâmetros de consulta repetidos. As opções substituem
os padrões por um envio e depois são descartadas. Use uma Doc String com
identificador de formato para um corpo inline e `using` com caminho relativo
à raiz das fixtures para conteúdo reutilizável. Resolva os placeholders ao
usar o recurso. Um placeholder que ocupa o valor inteiro preserva o tipo.
Um seletor de campo deve retornar um valor da resposta mais recente.

Ative apenas os mocks necessários ao cenário. O [roteamento](http-mock.md#routing)
usa método, caminho e critérios adicionais da requisição. As asserções posteriores inspecionam a requisição
registrada de forma independente. Uma asserção sobre uma requisição no
singular exige exatamente uma chamada. Conte desde a ativação do mock,
incluindo chamadas anteriores ao início da asserção. Use a forma negativa
para zero, `once` para uma e `{int} times` para duas ou mais. A contagem
imediata reflete aquele instante. Uma [espera positiva](http-mock.md#waiting)
pode terminar antes do prazo. A verificação negativa exige ausência de
chamadas durante toda a janela.
Use as [observações HTTP](http-observations.md) para registrar o estado inicial
do provider, conferir todas as requisições, selecionar por fixture e contar
chamadas dentro de uma janela.

Os [exemplos de correspondência](../../spec/step-cases.json) incluem sintaxe
inválida e conflitos com steps próprios. Duas definições compatíveis tornam
o step ambíguo mesmo se uma for mais específica. A verificação cobre exemplos
concretos. O Godog verifica steps nativos na execução em modo estrito.

<a id="scenario-ids"></a>
## Atribua um ID a um cenário de pagamento

Dê a cada cenário compilado um ID único entre a suíte HTTP e todas as
suítes opcionais. Preserve P01–P104. Use de `@P01` a `@P99`, depois `@P100`,
`@P101` e assim por diante, inclusive `@P1000`. Use dígitos ASCII e acrescente
um zero à esquerda apenas de 1 a 9. O verificador rejeita `@P00`, `@P1` e `@P0100`.

Conte as tags herdadas ao conferir se há um único ID e um único pré-requisito
`@needs-…`. Para uma falha intencional, acrescente `@expected-failure` e
registre o ID sem `@` e o ID do último step nos [diagnósticos](../../spec/diagnostics.json).
O [executor HTTP](payments.md#run) conta apenas os cenários de `acceptance/features/`.
Execute os cenários opcionais nas respectivas suítes.

<a id="optional-grammar"></a>
## Adicione uma forma a uma extensão opcional

Mantenha o objeto `step` original e acrescente novas formas ao array opcional
`additionalSteps`. Omitir o array preserva o contrato da v0.6.0.
Conte o original uma única vez. Use um único array `stepCases` para a extensão.
O [exemplo com três formas](../../internal/cataloguetest/testdata/multiple.json)
e sua [feature](../../internal/cataloguetest/testdata/multiple.feature)
exercitam uma extensão fictícia, `sample`, em Go e Python. Ficam fora
das 99 formas integradas e das 20 formas opcionais desta revisão.

Para uma nova extensão, inclua o nome na
[lista ordenada de catálogos opcionais](../../spec/optional-catalogues.json)
junto com `spec/<owner>.json`, o registro Go e as features que passam na
mesma alteração. Liste apenas extensões implementadas. Use um nome em
minúsculas que comece com uma letra e permita depois letras, dígitos,
sublinhados ou hífens. As [definições offline](../../cmd/stepport/catalogues.go)
da CLI cobrem as quatro extensões. Cada definição fornece um contrato, uma
família de tarefas, descrições e suas próprias verificações. A CLI só aceita
formas opcionais com parâmetros no padrão e sem Data Table ou Doc String.
Adicione suporte no verificador e no editor antes de publicar outros formatos
de argumento. A execução exige o registro na suíte Go. `spec.RabbitMQCatalogue`
fornece as cinco formas de mensageria e `spec.S3Catalogue`, as quatro
verificações de objetos e uma captura. `spec.StorageCatalogue` continua específico para
Redis e PostgreSQL.

1. Dê a cada forma um `id` único com o prefixo da extensão, um `pattern`
   único e um `example` concreto sem a palavra-chave do Gherkin. Registre
   o mesmo ID, padrão e exemplo em Go. Acrescente um caso com o exemplo
   exato em `text` e o ID em `expected`. Inclua uma entrada inválida com
   `undefined` em `expected`.
2. Para steps simples, omita os campos de argumento. Para `argument: table`,
   forneça `columns` e `exampleTable` com o mesmo cabeçalho e pelo menos uma
   linha de dados. Use strings e a mesma largura em todas as linhas.
   Para `argument: doc`, forneça `exampleDoc` com `mediaType` (vazio para
   uma Doc String sem tipo) e `content`.
3. Inclua o exemplo completo em um cenário de pagamento bem-sucedido em
   `acceptance/<owner>/features/`. Atribua a cada cenário exatamente uma
   tag `@needs-<owner>` e um [ID de cenário](#scenario-ids) único.
   Confira o texto compilado e todas as células ou a Doc String completa
   com o tipo de mídia. Tudo deve coincidir com o exemplo.
   A tag `@expected-failure` exclui o exemplo mesmo quando herdada.
   Inclua os novos cenários executáveis no respectivo executor de aceitação
   com serviços em execução.

Na raiz do repositório, com as [dependências dos cenários](index.md#checks)
instaladas, verifique HTTP isoladamente, cada catálogo opcional com HTTP e
todas as extensões juntas. Confira os nomes das extensões em ordem alfabética
e as formas na ordem do contrato. As duas linguagens exercitam `sample`
isoladamente e com os catálogos reais de persistência. Essas verificações
detectam conflitos em exemplos concretos sem executar handlers, iniciar o
Docker ou acessar a rede. Apenas P30 e P31 exigem também a verificação de
persistência original após a criação e a repetição.

O [cenário P86](../../acceptance/rabbitmq/features/payment.feature) usa
`@needs-rabbitmq` e as [formas de observação](rabbitmq.md).
[P99–P104](../../acceptance/s3/features/reports.feature) usam `@needs-s3`
e os [steps de presença, ausência, comparação, espera e captura](s3.md#run).

```sh
.venv/bin/python -B scripts/check_scenarios.py
.venv/bin/python -B -m unittest discover -s scripts -p 'test_scenarios.py'
go test -count=1 . ./cmd/stepport ./internal/cataloguetest ./acceptance/internal/catalogue ./acceptance/postgresql ./acceptance/redis ./acceptance/rabbitmq ./acceptance/s3
```

<a id="standalone"></a>
## Inicie um teste em Go

O módulo é `github.com/stepport/stepport-go`. Escolha um ponto de
entrada por suíte. Execute no diretório que contém `stepport.yaml` e
`features/`. Para executar de forma independente, inclua apenas P01 e seu
Background nesse diretório. Para selecionar P01 entre todos os cenários,
use o executor do Godog abaixo.

```go
func paymentSuite() *stepport.Suite {
    suite := stepport.New(stepport.WithConfig("stepport.yaml"))
    suite.Use(httpclient.New(), httpmock.New())
    return suite
}

func TestComponents(t *testing.T) {
    paymentSuite().Run(t)
}
```

<a id="existing"></a>
## Mantenha uma suíte Godog existente

Reutilize a função `paymentSuite` acima. Chame `Validate` antes de iniciar o
Godog para detectar erros de configuração e registro no StepPort. Na execução
sequencial, use um hook `Before` para identificar um filtro que não seleciona
cenários. Mantenha os steps nativos no inicializador. Aqui, `verifyLedger`
é a sua função.

No modo estrito, o Godog verifica conflitos com steps nativos ao executar
o step. Steps anteriores já podem ter enviado requisições.

```go
func TestExistingSuite(t *testing.T) {
    suite := paymentSuite()
    if err := suite.Validate(); err != nil {
        t.Fatal(err)
    }
    var ran bool
    tests := godog.TestSuite{
        Name: "payments",
        ScenarioInitializer: func(sc *godog.ScenarioContext) {
            suite.Register(sc)
            sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
                ran = true
                return ctx, nil
            })
            sc.Step(`^I verify my ledger$`, verifyLedger)
        },
        Options: &godog.Options{
            TestingT: t, Format: "progress", Paths: []string{"features"},
            Concurrency: 1, Strict: true, Tags: "@P01",
        },
    }
    if status := tests.Run(); status != 0 {
        t.Fatalf("Godog exited with status %d", status)
    }
    if !ran {
        t.Fatal("no scenario matched @P01")
    }
}
```
