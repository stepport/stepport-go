<a id="overview"></a>
# Execute um cenário

Use Go 1.26 na raiz do repositório. O [exemplo](../../examples/core/core_test.go)
executa a mesma [feature](../../examples/core/features/identity.feature) duas vezes,
uma com uma extensão do StepPort e outra com um step nativo do Godog.
Dispensa containers e serviços.

```sh
go test -v ./examples/core
```

<a id="standalone"></a>
## Teste independente

O step nativo `context.uuid` salva um novo UUID. O exemplo registra
`checks{}` para verificar o valor. Configure a suíte antes de usá-la.

```go
func TestStandalone(t *testing.T) {
    suite := stepport.New(stepport.WithConfig("stepport.yaml"))
    suite.Use(checks{})
    suite.Run(t)
}
```

`Run` lê `features/` a partir do pacote de teste, salvo se você fornecer
`WithPaths`. Ignora `@expected-failure`, verifica os steps selecionados antes
da preparação e executa em sequência no modo estrito. Uma seleção vazia falha.

<a id="existing"></a>
## Teste Godog existente

Mantenha o executor e os steps próprios. Neste trecho, `verifyValue` é
sua função. Registre a suíte no inicializador de cada cenário. Valide antes
da execução para detectar erros de configuração mesmo sem cenários.

```go
suite := stepport.New()
if err := suite.Validate(); err != nil {
    t.Fatal(err)
}
runner := godog.TestSuite{
    Name: "identity",
    ScenarioInitializer: func(sc *godog.ScenarioContext) {
        suite.Register(sc)
        sc.Step(`^I have a value named "([^"]+)"$`, verifyValue)
    },
    Options: &godog.Options{
        TestingT: t, Format: "progress", Strict: true,
        Concurrency: 1, Paths: []string{"features"},
    },
}
if status := runner.Run(); status != 0 {
    t.Fatalf("Godog exited with status %d", status)
}
```

O Godog conhece os registros nativos. Use `Strict: true` para que definições
nativas sobrepostas falhem durante a execução. O StepPort não consegue listar
essas definições ou validá-las antes de iniciar o cenário.

<a id="extensions"></a>
## Escreva uma extensão

Implemente `Name() string` e `Register(*stepport.Registry) error`.
Use `Registry.Step` com um ID prefixado pelo nome da extensão, um
[padrão](design.md#grammar), descrição de uso e exemplo compatível. A função
recebe um contexto e `Arguments` com strings em ordem, sequências de dígitos
e uma tabela ou Doc String opcional. Converta números conforme a operação.

`Validate` rejeita nomes de extensão, IDs e definições duplicadas. `Match`
verifica um texto concreto e identifica candidatos sobrepostos e locais de
registro. `Catalogue` devolve uma cópia na ordem de registro. Veja como gerar
a saída no [exemplo de catálogo testado](../../examples/core/core_test.go).

Os hooks registrados com `Registry.Before` rodam em ordem. Para recursos
privados, devolva um contexto derivado com `context.WithValue` e uma chave
de tipo privado. Registre `Scenario.Cleanup` ao adquirir cada recurso.
A limpeza ocorre na ordem inversa mesmo se a preparação ou um step falhar.
Preserva os valores do contexto sem o cancelamento. Defina um prazo próprio
para limpar recursos externos. Erros de limpeza aparecem junto com o erro
original.

<a id="state"></a>
## Compartilhe valores entre steps

Obtenha o cenário atual com `sc, ok := stepport.FromContext(ctx)`.
Use `Set`, `Get` e `Delete` para chaves na raiz. Use `Resolve("payments[0].id")`
para campos e índices a partir de zero. Chaves na raiz não aceitam pontos,
colchetes ou espaços nas extremidades. Um null armazenado retorna `nil, true`.
A ausência retorna `nil, false`. Objetos (`map[string]any`) e arrays (`[]any`)
são copiados na gravação e na leitura. Use `json.Number` para preservar a
precisão decimal. Veja os [casos portáveis](../../spec/context.json).

Use `Now`, `UUID` e `RandomInt(max)` para o horário, UUIDs de versão 4 e
inteiros em [0, max). Forneça `WithClock` e `WithRandom` para testes
reproduzíveis. O fluxo de bytes pertence à suíte. Use um cenário por vez.

<a id="config"></a>
## Configure uma extensão

`WithConfig` ativa a leitura de um único mapeamento YAML. O Core reserva
`fixtures` para um caminho e `assertions` para [comparações de fixtures](assertions.md#options)
e [esperas](assertions.md#wait).
Cada extensão declara sua seção ao chamar
`Registry.Config` com um ponteiro para uma struct com tags YAML simples.
Campos ausentes mantêm os padrões. Seções e campos de struct desconhecidos,
duplicações, aliases e tipos inválidos causam falha de validação.

```yaml
checks:
  allowNull: false
```

Para um escalar existente, `STEPPORT_CHECKS__ALLOWNULL=true` sobrescreve o
exemplo acima. Converta cada segmento do caminho para maiúsculas, substitua
hífens por sublinhados e una com `__`. Os índices de arrays começam em zero.
A sobrescrita tem precedência sobre referências explícitas `${env.NAME}`,
resolvidas uma vez e com falha em caso de ausência. Outros placeholders
permanecem intactos. Veja os [casos de configuração](../../spec/config.json).

O StepPort oculta credenciais conhecidas e valores de ambiente resolvidos
em seus diagnósticos e relatórios de falha da execução independente.
Evite segredos em features, exemplos e anexos. O filtro não cobre todas as
codificações, logs de steps nativos, saídas do parser do Godog ou formatadores
de terceiros. Em uma suíte existente você controla a saída e deve aplicar
suas próprias proteções.
