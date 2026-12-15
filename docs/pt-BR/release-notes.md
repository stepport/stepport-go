<a id="overview"></a>
# Notas da versão v0.3.0 do StepPort Go (rascunho)

A candidata adiciona uma asserção opcional de leitura no PostgreSQL para
suítes Go. Use o [commit testado](getting-started.md#consumer) para
experimentá-la antes da criação da tag. A [v0.2.0](https://github.com/stepport/stepport-go/releases/tag/v0.2.0)
continua sendo a versão publicada. Acompanhe os resultados da verificação
na [issue #54](https://github.com/stepport/stepport-go/issues/54).

<a id="changes"></a>
## O que mudou desde a v0.2.0

- [Registre uma consulta por nome](postgresql.md#read) em Go com SQL fixo,
  parâmetros vinculados e uma conta de leitura. O step exige exatamente uma
  linha com valores não nulos dos tipos `UUID`, `BigInt` ou `Text`. As
  features e as fixtures não contêm SQL nem credenciais.
- Cada asserção abre uma nova transação somente de leitura. O prazo de um
  segundo cobre a conexão, a execução e a leitura. Não há novas tentativas.
  Os [diagnósticos](postgresql.md#verification) distinguem linhas ausentes,
  duplicadas e divergentes sem expor o conteúdo.
- O [P30](postgresql.md#run) verifica o pagamento gravado após a criação e
  novamente após a repetição. As duas leituras devem encontrar um único
  pagamento com os mesmos dados. O mock do banco deve receber uma solicitação
  de autorização. O Playground mantém as [chaves de idempotência](postgresql.md#storage)
  em memória durante a execução de uma instância.

<a id="compatibility"></a>
## Atualize a partir da v0.2.0

[Instale a CLI e a biblioteca juntas](getting-started.md#consumer) com o
patch mais recente do Go 1.26. As suítes HTTP existentes dispensam mudanças.
A API Go continua compatível. O Godog v0.16.0, as configurações YAML, os
formatos de fixtures e as regras de correspondência permanecem iguais.

O módulo agora requer o pgx v5.13.0. A CLI e o exemplo HTTP dispensam o
driver. A CLI mantém os [30 steps integrados](../../spec/steps.json).
Apenas suítes Go que registram `postgresql.New` podem usar o
[step do PostgreSQL](../../spec/postgresql.json).

A [suíte HTTP](payments.md#run) e o P30 fixam o
[Playground d50e40c](https://github.com/stepport/stepport-playground/tree/d50e40c37285208368d3e02e2920abae710ee002) e o WireMock 3.13.2-3.
Apenas o P30 inicia o PostgreSQL 17.12. O Playground tem ciclo de versões próprio.

<a id="rollback"></a>
## Volte à v0.2.0

Restaure os testes, as features, o `go.mod`, o `go.sum` e a configuração de CI
da v0.2.0. Remova os novos imports e registros do PostgreSQL. Em um diretório
novo do [guia inicial](getting-started.md#consumer), use estes comandos para
selecionar a v0.2.0 da biblioteca e da CLI e executar os testes novamente.

```sh
go get github.com/stepport/stepport-go@v0.2.0
go mod tidy
GOBIN="$PWD/bin" go install github.com/stepport/stepport-go/cmd/stepport@v0.2.0
go test -count=1 ./...
```

Você pode manter os snippets existentes da CLI. A reversão do cliente
preserva os dados dos serviços externos.
