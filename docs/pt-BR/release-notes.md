<a id="overview"></a>
# Notas da versão v0.2.0 do StepPort Go (rascunho)

A versão candidata v0.2.0 adiciona uma CLI à biblioteca Go. A versão
publicada v0.1.0 contém apenas a biblioteca. A criação da tag e a publicação
aguardam aprovação separada na [#46](https://github.com/stepport/stepport-go/issues/46).

<a id="changes"></a>
## O que mudou desde a v0.1.0

- [`stepport check`](check.md) valida offline a configuração, a seleção de
  cenários e a sintaxe dos steps do catálogo integrado. As fixtures são
  resolvidas na execução.
- [`stepport run`](run.md) valida a seleção e executa os cenários HTTP em
  sequência contra serviços já ativos. Para na primeira falha.
- [`stepport snippets`](snippets.md) gera sugestões em JSON para os 30 steps
  do catálogo no VS Code sem ler a configuração do projeto.
- [`stepport run --format junit`](run.md#junit) grava XML na saída padrão e
  preserva o código de saída. Os relatórios identificam os cenários por
  arquivo e linha. Evite segredos em caminhos e chaves de configuração.

<a id="compatibility"></a>
## Experimente a versão candidata

[Instale a CLI e a biblioteca](getting-started.md#consumer) com o mesmo SHA
completo do commit e o patch mais recente do Go 1.26. A API pública
Go, a dependência do Godog v0.16.0, os padrões de steps, a configuração,
os formatos de fixtures e as regras de correspondência permanecem iguais.
Mantenha os [steps personalizados na sua suíte Go](core.md#existing).

A [suíte de pagamentos](payments.md#run) continua usando o
[Playground 3ee229c](https://github.com/stepport/stepport-playground/tree/3ee229c63bd27c3c7e0066c0e28000aac178fbc0)
e o WireMock 3.13.2-3. Se o RootlessKit indicar uma porta local ocupada ao
ativar as notificações de P14 e P15, o executor tenta essa configuração
mais uma vez com outra porta, sem repetir os pagamentos concluídos ([#45](https://github.com/stepport/stepport-go/issues/45)).

<a id="rollback"></a>
## Volte à v0.1.0

Restaure as versões anteriores de `go.mod`, `go.sum` e da configuração de CI.
Remova o binário da versão candidata e os snippets que ele gerou. Em seguida,
execute `go test ./...`. A reversão do cliente mantém as alterações feitas
nos serviços de teste.
