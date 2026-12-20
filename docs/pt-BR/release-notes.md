<a id="overview"></a>
# Notas da versão v0.5.0 do StepPort Go

A v0.5.0 adiciona **63 steps HTTP** e amplia o [catálogo nativo](../../spec/steps.json)
de 30 para 93. Um teste de pagamento agora pode provar que as tentativas
preservaram os dados da requisição, que um stream entregou dados antes de
fechar ou que apenas uma de duas alterações concorrentes teve sucesso.

[Instale a CLI e a biblioteca](getting-started.md#consumer) a partir da
[tag v0.5.0](https://github.com/stepport/stepport-go/releases/tag/v0.5.0).
Consulte as verificações da versão na [issue #97](https://github.com/stepport/stepport-go/issues/97).

<a id="changes"></a>
## O que mudou desde a v0.4.0

| Etapa | Novos steps | O que você pode verificar |
|---|---:|---|
| Confiabilidade dos mocks | 18 | Detecte [chamadas inesperadas ao provedor](http-observations.md), associe requisições a respostas, confira a ordem das chamadas e identifique duplicatas tardias. |
| Medições HTTP | 12 | Meça [bytes do corpo e tempos de entrega](http-measurements.md). Identifique se o atraso ocorre nos cabeçalhos ou no corpo e confira o tempo de atendimento do provedor e o intervalo entre tentativas. A contagem exclui cabeçalhos e delimitadores da transferência. |
| Resiliência do transporte | 4 | Diferencie [timeouts, cancelamentos, desconexões e corpos incompletos](http-resilience.md). Verifique a repetição segura e os [limites de 64 KiB](http-boundaries.md). |
| Streams e arquivos | 18 | Leia [SSE, NDJSON e CSV](http-streams.md) de forma incremental. Confira trailers, [intervalos de bytes, tamanhos com gzip e SHA-256](http-downloads.md) e inspecione [formulários e uploads multipart](http-forms.md). |
| Semântica HTTP e concorrência | 11 | Verifique [cookies, ETags, negociação de conteúdo e contratos de resposta](http-semantics.md), percorra [páginas por cursor](http-pages.md), [acompanhe uma resposta 202](http-reports.md) sem reenviar o pedido e [teste duas edições concorrentes](http-concurrency.md). |

<a id="preview"></a>
## Verifique cinco cenários sem Docker

Depois de seguir o [guia inicial](getting-started.md#consumer),
volte à raiz do repositório no mesmo terminal. Mantenha a variável `consumer`
definida. Use os cenários da mesma tag da CLI. Na revisão atual, o P49 usa
steps mais recentes.

```sh
(
  set -e
  preview=$(mktemp -d "$consumer/preview.XXXXXXXX")
  git archive v0.5.0 acceptance | tar -xf - -C "$preview"
  cd "$preview/acceptance"
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  "$consumer/bin/stepport" check --tags '@P04,@P34,@P44,@P49,@P77'
)
```

Espere `Checked 5 scenarios, 75 steps.` A [verificação local](check.md)
lê a configuração e confere a correspondência dos steps. Para testar o
comportamento HTTP, execute os [75 cenários HTTP](payments.md#run) com o
[Playground 32356f1](https://github.com/stepport/stepport-playground/tree/32356f1fb97abb5fa043a48d43616f5cdcfe7830) e o WireMock 3.13.2-3.
[P30](postgresql.md#run) e [P31](redis.md#run) usam ambientes separados
de PostgreSQL e Redis, totalizando 77 cenários.

<a id="compatibility"></a>
## Atualize a partir da v0.4.0

1. Use o patch mais recente do Go 1.26. Atualize a CLI e a biblioteca juntas.
   As dependências do módulo, o Godog v0.16.0, os padrões de steps existentes,
   as configurações YAML e os formatos de fixtures permanecem iguais. As
   extensões de armazenamento continuam opcionais nas suítes Go. O novo método
   [Scenario.MatchFixtureCandidates](assertions.md#extensions) retorna os índices
   a partir de zero de todos os valores compatíveis, na ordem de entrada.
2. Gere novamente os [snippets do VS Code](snippets.md) e execute as suítes
   Godog existentes para detectar conflitos com [steps personalizados](core.md#existing).
   Use `stepport check` nas features que só usam steps nativos.
3. Mantenha um [registro dedicado e completo do WireMock](http-observations.md#scope).
   IDs de evento duplicados, eventos de outros mapeamentos e cabeçalhos ausentes na
   comparação de requisições podem causar falhas. Os erros administrativos
   omitem os IDs dos mapeamentos. Revise os simuladores e as asserções
   que comparam mensagens de erro.
4. Use uma [tentativa explícita](http-resilience.md#attempts) para inspecionar
   uma falha de transporte. Envios comuns continuam falhando nesses casos.
   Streams, paginação, consultas de relatórios e grupos concorrentes usam
   conexões HTTP/1.x novas, com redirecionamentos e repetições implícitas
   desativados. Cada grupo reúne de 2 a 8 requisições no mesmo cenário.
   A suíte continua sequencial.
5. Ative a [validação de respostas](http-semantics.md) quando necessário.
   Ela cobre um subconjunto do OpenAPI 3.1.0 e do JSON Schema 2020-12 para
   respostas JSON selecionadas. As referências de esquema devem permanecer
   no próprio documento local.

<a id="rollback"></a>
## Volte à v0.4.0

Restaure as features, os steps personalizados, os arquivos do módulo e a
configuração de CI anteriores. Remova os usos do novo método e dos novos
steps HTTP. Mantenha as duas extensões opcionais se precisar delas. No
terminal do guia inicial, reinstale a biblioteca e a CLI publicadas.

```sh
cd "$consumer"
revision=v0.4.0
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$consumer/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check
mkdir -p "$consumer/.vscode"
"$consumer/bin/stepport" snippets > "$consumer/.vscode/stepport.code-snippets"
```

A linha `mod` do binário e a saída de `go list -m` devem indicar `v0.4.0`.
Os dois testes Go devem passar e a CLI deve informar `Checked 1 scenario, 3 steps.`
A reversão do StepPort preserva os dados dos serviços externos.
