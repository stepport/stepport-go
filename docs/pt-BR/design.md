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

Os contratos do [PostgreSQL](../../spec/postgresql.json) e do
[Redis](../../spec/redis.json) definem seus próprios `step` e `stepCases`.
Uma suíte Go só reconhece [`postgresql.row`](postgresql.md#read) ou
[`redis.record`](redis.md#read) após registrar a extensão correspondente.
A CLI usa o catálogo integrado.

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
