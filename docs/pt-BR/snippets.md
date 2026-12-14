<a id="overview"></a>
# Complete steps Gherkin no VS Code

Use `stepport snippets` para gerar sugestões no workspace a partir do
[catálogo de steps](../../spec/steps.json) integrado. O comando escreve JSON
na saída padrão. Dispensa configuração, features, credenciais, serviços em
execução e Docker. Steps personalizados em Go ficam fora desse catálogo.

<a id="install"></a>
## Experimente em um novo workspace

Em um checkout que contenha [o comando](../../cmd/stepport), compile com o
patch mais recente do Go 1.26. A tag v0.1.0 é anterior à CLI. A compilação pode
baixar módulos. A geração de snippets funciona sem acesso à rede.

```sh
demo=$(mktemp -d)
go build -o "$demo/stepport" ./cmd/stepport
mkdir "$demo/.vscode" "$demo/features"
cp examples/http/stepport.yaml "$demo/"
"$demo/stepport" snippets > "$demo/.vscode/stepport.code-snippets"
printf '%s\n' "$demo"
```

Abra o diretório exibido como uma pasta no VS Code. Use uma extensão de
linguagem que reconheça arquivos `.feature` como `cucumber` ou `gherkin`, como
a [Cucumber](https://github.com/cucumber/vscode). Em um workspace existente,
copie o arquivo gerado para `.vscode/`. Confira se já existe um arquivo com
esse nome e revise o conteúdo antes de substituí-lo. Gere o arquivo novamente
ao mudar a revisão do StepPort. Para remover as sugestões, exclua só esse arquivo.

<a id="example"></a>
## Escreva uma verificação de saúde do serviço

Crie `features/health.feature`. Após cada palavra-chave e um espaço, digite
`sp-` e acione **Trigger Suggest**. Selecione o prefixo indicado abaixo e use
Tab para passar de um valor a outro. Mantenha as aspas ao redor das strings.

| Palavra-chave | Prefixo | Edição |
|---|---|---|
| When | `sp-httpclient-send` | Mantenha `GET /health`. |
| Then | `sp-httpclient-status` | Troque `201` por `200`. |
| And | `sp-httpclient-field` | Mantenha `$.status` e substitua `DECLINED` por `UP`. |

Salve o resultado abaixo e [verifique-o sem acessar a rede](check.md) no mesmo terminal.

```gherkin
Feature: Service health

  Scenario: The service is up
    When I send an HTTP request to "GET /health"
    Then the HTTP response status should be 200
    And the HTTP response field "$.status" should equal "UP"
```

```sh
(
  cd "$demo"
  unset STEPPORT_HTTPCLIENT__BASEURL
  EXAMPLE_URL=http://127.0.0.1:9090 ./stepport check
)
```

O resultado esperado é `Checked 1 scenario, 3 steps.` Para [executar o cenário](run.md),
use um serviço de teste dedicado que retorne HTTP 200 e `{"status":"UP"}`.

<a id="format"></a>
## Entenda a saída

Cada chave do JSON é o ID de um step. A entrada contém o escopo de linguagem,
um prefixo (`sp-` seguido do ID com pontos trocados por hífens), uma descrição
e um array com as linhas do corpo. Veja os [exemplos portáveis](../../spec/snippets.json).
O editor expande os campos numerados e preserva textos como `${customerId}`
para o StepPort. As tabelas incluem linhas de dados editáveis. Edite as
Doc Strings JSON e YAML diretamente após a inserção.

Os valores iniciais vêm dos [cenários de pagamento](payments.md). Ajuste os
nomes dos mocks, as fixtures, os valores e os resultados esperados ao seu
serviço antes de executar. Por exemplo, `sp-httpclient-sendInline` usa um valor
zero para testar a rejeição. Os snippets não validam referências do projeto
nem criam fixtures.

| Saída | Significado |
|---|---|
| 0 | Snippets gerados ou ajuda solicitada. |
| 1 | Falha na geração ou na escrita. Descarte a saída incompleta. |
| 2 | Argumentos inesperados. Só são aceitos `-h` e `--help`. |
