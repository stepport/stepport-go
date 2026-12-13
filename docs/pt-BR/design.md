<a id="overview"></a>
# Proposta de gramática dos steps e API Go

O [guia do Core](core.md) descreve o registro e a execução disponíveis.
As extensões HTTP e a suíte de pagamentos abaixo são propostas.
Use as [verificações de cenários](index.md#checks) para validar a linguagem.

<a id="grammar"></a>
## Como um step é reconhecido

A [proposta de catálogo](../../spec/steps.json) associa cada ID estável de
operação a um padrão e aos argumentos exigidos. O prefixo identifica o
responsável. Após o Gherkin remover a palavra-chave, o texto deve coincidir
exatamente com o padrão. `{string}` aceita texto não vazio entre aspas duplas
com os escapes `\"` e `\\`. `{int}` aceita dígitos ASCII sem sinal. Restrições
como a faixa de status serão validadas separadamente na execução. Esses
parâmetros descrevem exemplos portáveis sem pressupor uma implementação
específica de expressões no Godog.

Use a Data Table com `name` e `value` da operação para configurar a requisição.
Preserve a ordem de parâmetros de consulta repetidos. As opções substituem
os padrões por um envio e depois são descartadas. Use uma Doc String com
identificador de formato para um corpo inline e `using` com caminho relativo
à raiz das fixtures para conteúdo reutilizável. Resolva os placeholders ao
usar o recurso. Um placeholder que ocupa o valor inteiro preserva o tipo.
Um seletor de campo deve retornar um valor da resposta mais recente.

Ative apenas os mocks necessários ao cenário. O roteamento escolhe a resposta
pelo método e caminho. As asserções posteriores inspecionam a requisição
registrada de forma independente. Uma asserção sobre uma requisição no
singular exige exatamente uma chamada. Conte desde a ativação do mock,
incluindo chamadas anteriores ao início da asserção. Use a forma negativa
para zero, `once` para uma e `{int} times` para duas ou mais. A contagem
imediata reflete aquele instante. A espera positiva pode terminar antes
do prazo. A negativa deve observar a janela inteira e falhar se houver
qualquer chamada correspondente.

Os [exemplos de correspondência](../../spec/step-cases.json) incluem sintaxe
inválida e conflitos com steps próprios. Duas definições compatíveis tornam
o step ambíguo mesmo se uma for mais específica. A verificação cobre exemplos
concretos. O Godog verifica steps nativos na execução em modo estrito.

<a id="standalone"></a>
## Inicie um teste em Go

O módulo é `github.com/stepport/stepport-go`. Escolha um ponto de
entrada por suíte. Execute no diretório que contém `stepport.yaml` e
`features/`. A suíte normal deve excluir os exemplos `@expected-failure`.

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

Registre uma vez por contexto de cenário e preserve o executor, as opções
e as funções personalizadas existentes. Neste exemplo, o consumidor fornece
`verifyLedger`. O registro deve preservar os demais hooks e isolar os dados
de cada cenário. A suíte deve informar conflitos de configuração ou registro
antes de qualquer chamada HTTP.

```go
func TestExistingSuite(t *testing.T) {
    suite := paymentSuite()
    tests := godog.TestSuite{
        Name: "payments",
        ScenarioInitializer: func(sc *godog.ScenarioContext) {
            suite.Register(sc)
            sc.Step(`^I verify my ledger$`, verifyLedger)
        },
        Options: &godog.Options{
            TestingT: t, Format: "progress", Paths: []string{"features"},
            Concurrency: 1, Strict: true, Tags: "~@expected-failure",
        },
    }
    if status := tests.Run(); status != 0 {
        t.Fatalf("Godog exited with status %d", status)
    }
}
```
