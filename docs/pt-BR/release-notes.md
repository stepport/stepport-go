<a id="overview"></a>
# Notas da versão v0.4.0 do StepPort Go (rascunho)

A candidata v0.4.0 adiciona uma asserção somente de leitura no Redis para
suítes Go. [Instale a CLI e a biblioteca](getting-started.md#consumer) pelo
[commit 860eb27](https://github.com/stepport/stepport-go/commit/860eb27d08a4df6ab7fd5d1a4670a44168af1691)
para testá-la antes da criação da tag. A [v0.3.0](https://github.com/stepport/stepport-go/releases/tag/v0.3.0)
continua sendo a versão publicada. Consulte os testes da candidata na
[issue #62](https://github.com/stepport/stepport-go/issues/62).

<a id="changes"></a>
## O que mudou desde a v0.3.0

- [Registre `redis.New`](redis.md#register) com uma conta de leitura restrita
  à execução em um servidor primário isolado com Redis 7 ou posterior.
  Use uma rede de testes confiável, pois a conexão não usa TLS.
  Mantenha as credenciais fora das features e das fixtures.
- O [novo step](../../spec/redis.json) verifica o ID do pagamento e a
  expiração original de 60 segundos. Ele compara os instantes de expiração
  com base na hora do Redis. Cada leitura tem prazo de um segundo, respeita
  prazos mais curtos de quem a solicitou e ocorre uma única vez.
  Os [diagnósticos](redis.md#read) omitem chaves, valores e credenciais.
- O [P31](redis.md#run) envia o mesmo pagamento duas vezes e verifica as duas
  respostas HTTP, o registro no Redis após cada requisição e uma única
  chamada ao banco. O [Playground](redis.md#lifecycle) mantém a reserva em
  memória mesmo após a expiração do registro. Reiniciar o serviço ou mudar
  de instância pode permitir outra cobrança.

<a id="compatibility"></a>
## Atualize a partir da v0.3.0

Use o patch mais recente do Go 1.26. As suítes HTTP e PostgreSQL existentes
dispensam mudanças. A API Go existente, o Godog v0.16.0, as configurações
YAML, os formatos de fixtures e as regras de correspondência permanecem
compatíveis.

O módulo adiciona o Redigo v1.9.3 para o leitor opcional do Redis. A CLI e
o exemplo HTTP dispensam os dois drivers de armazenamento. A CLI mantém os
[30 steps integrados](../../spec/steps.json). Cada step de armazenamento
exige registro explícito em Go.

As suítes de pagamento fixam o [Playground 4996047](https://github.com/stepport/stepport-playground/tree/49960471c1823abc3d259c123b8510d42845a622)
e o WireMock 3.13.2-3. Em ambientes separados, execute a [suíte HTTP](payments.md#run)
sem banco de dados, o [P30](postgresql.md#run) com PostgreSQL 17.12 e o P31
com Redis 7.4.12.

<a id="rollback"></a>
## Volte à v0.3.0

Remova os imports, os registros da extensão e os steps do Redis. Restaure os
testes, os arquivos do módulo e as configurações de CI da v0.3.0. No
[módulo do guia inicial](getting-started.md#consumer), selecione a versão
publicada e execute os testes HTTP novamente.

```sh
revision=v0.3.0
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
GOBIN="$PWD/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$PWD/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
```

A linha `mod` do binário e a saída de `go list -m` devem indicar `v0.3.0`.
A reversão do cliente preserva os dados dos serviços externos.
