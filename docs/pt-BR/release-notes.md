<a id="overview"></a>
# Notas da versão v0.6.0 do StepPort Go (rascunho)

Encontre um step por tarefa, detecte uma fixture ausente antes do envio
e diagnostique uma falha sem repetir o pagamento. A candidata acrescenta
**seis steps HTTP** e mantém os 93 padrões da v0.5.0.

[Instale a candidata](getting-started.md#consumer) pelo
[commit 8b12992](https://github.com/stepport/stepport-go/commit/8b129920d33cbb2779e2200e21c46202f313fadb).
A versão publicada é a [v0.5.0](https://github.com/stepport/stepport-go/releases/tag/v0.5.0).
Acompanhe a verificação na [issue #125](https://github.com/stepport/stepport-go/issues/125).

<a id="changes"></a>
## O que mudou desde a v0.5.0

| Etapa | O que experimentar |
|---|---|
| 1. Aprender | Comece com o [teste de saúde em três steps](learn-http.md#health), crie um pagamento e acompanhe uma nova tentativa. O [índice por tarefa](steps.md) agrupa os 99 steps integrados em 29 famílias e quatro níveis. |
| 2. Encontrar e diagnosticar | Busque offline com [`stepport steps retry`](steps.md#cli). Gere [snippets guiados](snippets.md) com `snippets --guided`. Execute [`check --strict`](check.md#strict) antes de enviar e use [`run --details`](run.md#details) já na primeira execução. |
| 3. Escolher a evidência | Conte chamadas com uma única forma numérica, confira uma resposta por nome sem trocar a seleção, salve um cabeçalho de download e separe a leitura de um evento SSE da sua verificação. |
| 4. Comparar alternativas | A [tabela de tentativas](pilot-attempts.md) economiza três linhas em P10 e acrescenta uma em P11. As [verificações agrupadas de resposta](pilot-responses.md) deixam passar uma troca de moeda que a fixture do corpo detecta. As [capturas agrupadas](pilot-captures.md) mudam quando os valores são salvos. Os três pilotos continuam restritos aos testes. |
| 5. Decidir o que manter | A [matriz de comparação](http-equivalence.md) e as [recomendações](http-decisions.md) mostram onde verificações mais curtas perdem evidências. Nenhum step foi marcado para descontinuação. As [seis tarefas](author-review.md) não têm sessões registradas com autores. Os tempos de aprendizado e correção seguem desconhecidos. |

<a id="steps"></a>
## Experimente as seis adições

| ID do step | Comportamento e exemplo |
|---|---|
| `httpmock.countExact` | [P69](http-observations.md#counts) compara uma única observação com qualquer contagem não negativa. Mantenha uma [janela](http-observations.md#windows) para detectar duplicatas tardias. |
| `httpclient.namedStatus` | [P71](http-client.md#selection) verifica o 202 do POST e mantém o GET final selecionado. Para conferir o corpo do POST, selecione-o explicitamente. |
| `httpclient.downloadSaveHeader` | [P55](http-captures.md#headers) salva um cabeçalho do último download concluído. A verificação do digest agora aceita um placeholder. Mantenha um digest esperado independente para os bytes solicitados. |
| `httpclient.nextEvent` | [P49](http-streams.md#current) lê um evento SSE. O step combinado existente também avança. Use apenas uma forma por evento. |
| `httpclient.eventType` | Confira o tipo do evento atual sem avançar a leitura. |
| `httpclient.eventID` | Confira o mesmo ID novamente após outra requisição. Mesmo que um evento seja pulado, o estado final pode ser o esperado. |

<a id="preview"></a>
## Verifique cinco cenários sem Docker

Após o [guia inicial da candidata](getting-started.md#consumer), volte à raiz
do repositório no mesmo terminal POSIX. Mantenha `consumer` definido. Busque
o step de status por nome e verifique os exemplos de nova tentativa, stream,
download, paginação e relatório da mesma revisão da CLI.

```sh
(
  set -e
  preview=$(mktemp -d)
  git archive 8b129920d33cbb2779e2200e21c46202f313fadb acceptance | tar -xf - -C "$preview"
  cd "$preview/acceptance"
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  "$consumer/bin/stepport" steps --id httpclient.namedStatus
  "$consumer/bin/stepport" check --strict --tags '@P10,@P49,@P55,@P69,@P71'
)
```

A saída padrão deve informar `Checked 5 scenarios, 97 steps.` A
[verificação estrita](check.md#strict) também escreve avisos `deferred:`
em stderr para valores dinâmicos. Eles dependem da execução com o serviço
e não alteram o código de sucesso. Nenhuma requisição é enviada.

A [suíte de pagamentos](payments.md#run) executa 75 cenários HTTP e repete
P01 uma vez com o [Playground 32356f1](https://github.com/stepport/stepport-playground/tree/32356f1fb97abb5fa043a48d43616f5cdcfe7830)
e o WireMock 3.13.2-3. [P30](postgresql.md#run) e [P31](redis.md#run)
rodam separadamente. A [comparação de compatibilidade](http-compatibility.md#inputs)
usa a mesma revisão do Playground, verificada de forma independente, para as duas versões.

<a id="compatibility"></a>
## Atualize a partir da v0.5.0

1. Use Go 1.26.12 ou um patch mais recente da série 1.26. Instale a CLI e
   a biblioteca na mesma revisão. A API Go existente, as dependências,
   o Godog v0.16.0, as configurações YAML e os formatos de fixtures seguem
   compatíveis. PostgreSQL e Redis ainda exigem registro explícito em Go.
   Ferramentas podem ler o [mapa de tarefas](../../spec/step-families.json)
   como uma string JSON com [`spec.StepFamilies()`](../../spec/families.go).
2. Execute suas [suítes Godog existentes](core.md#existing) para detectar
   conflitos com os seis novos padrões. Use `check` sem opções para verificar
   a correspondência dos steps. Acrescente `--strict` quando as fixtures
   estiverem disponíveis localmente.
3. Mantenha a exportação padrão de `snippets` para ferramentas que esperam
   um único prefixo por step. As 93 chaves originais mantêm os prefixos e
   corpos. As descrições mudaram. Com `--guided`, cada step tem uma lista
   de prefixos. Os dois modelos adicionais, `sp-health` e `sp-payment`,
   usam strings.
4. A saída padrão em texto, o JUnit e os códigos de saída permanecem iguais.
   Com `run --details`, uma falha gera JSON em stderr. O JUnit inclui o
   diagnóstico no XML em stdout. Mantenha as saídas separadas. Confira
   a unidade ao comparar tempos. O cliente usa ns e o provedor usa ms.

<a id="rollback"></a>
## Volte à v0.5.0

Restaure as features, definições personalizadas, arquivos do módulo e comandos
de CI anteriores. Remova as chamadas a `spec.StepFamilies()`, as novas opções
da CLI e o comando `steps`. Restaure os digests literais dos downloads e os
snippets anteriores. Execute o bloco a seguir no módulo temporário do
[guia inicial](getting-started.md#consumer) para reinstalar a versão publicada
e gerar uma prévia dos snippets.

```sh
cd "$consumer"
revision=v0.5.0
go get "github.com/stepport/stepport-go@$revision"
go mod tidy
go mod verify
GOBIN="$consumer/bin" go install "github.com/stepport/stepport-go/cmd/stepport@$revision"
go version -m "$consumer/bin/stepport"
go list -m github.com/stepport/stepport-go
go test -count=1 ./...
EXAMPLE_URL=http://127.0.0.1:9090 "$consumer/bin/stepport" check
snippets=$(mktemp "$consumer/snippets.XXXXXXXX")
"$consumer/bin/stepport" snippets > "$snippets"
echo "$snippets"
```

A linha `mod` do binário e a saída de `go list -m` devem indicar `v0.5.0`.
Os dois testes Go devem passar e a CLI deve informar `Checked 1 scenario, 3 steps.`
Revise a prévia antes de substituir a [exportação do projeto](snippets.md#install).
A reversão do StepPort preserva os dados dos serviços externos.
