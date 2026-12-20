<a id="overview"></a>
# Verifique cenários HTTP sem acessar a rede

Antes de iniciar um serviço, use `stepport check` para detectar um filtro
sem cenários, um erro de configuração ou um step que a suíte HTTP padrão
não reconhece. O comando lê arquivos locais e variáveis de ambiente. Ele
não inicia cenários nem envia requisições ao serviço ou ao WireMock.
Para executar os cenários verificados, use [stepport run](run.md).

<a id="example"></a>
## Experimente o exemplo HTTP

Use uma cópia do repositório que contenha [o comando](../../cmd/stepport/main.go)
e o patch mais recente do Go 1.26. A tag v0.1.0 é anterior à CLI. Na raiz
do repositório, compile uma vez e verifique a [feature de saúde](../../examples/http/features/health.feature).
A compilação pode baixar módulos Go. O binário dispensa Go e Docker.

```sh
bin=$(mktemp -d)
go build -o "$bin/stepport" ./cmd/stepport
(
  cd examples/http
  unset STEPPORT_HTTPCLIENT__BASEURL
  EXAMPLE_URL=http://127.0.0.1:9090 "$bin/stepport" check
)
```

O resultado esperado é `Checked 1 scenario, 3 steps.` mesmo com o serviço
parado. Copie o binário para um diretório do PATH para verificar outro projeto.
Execute-o no diretório que contém `stepport.yaml` e `features/` ou informe
`--config FILE` e um ou mais arquivos ou diretórios de features. Os caminhos
são relativos ao diretório de execução. Informe as opções antes dos caminhos.
Informe cada arquivo uma vez. A verificação de features inteiras rejeita
caminhos diferentes para o mesmo arquivo.
Valem as [regras de configuração](core.md#config) habituais, inclusive as
sobrescritas por variáveis de ambiente.

<a id="selection"></a>
## Selecione um pagamento

Use o mesmo binário a partir da raiz do repositório. As URLs e o token
abaixo atendem à [configuração de pagamentos](../../acceptance/stepport.yaml).
O primeiro comando verifica P01 com seu Background. O segundo seleciona
zero cenários de propósito e deve terminar com código 1.

```sh
(
  cd acceptance
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  "$bin/stepport" check --config stepport.yaml --tags '@P01' features
  "$bin/stepport" check --tags '@P99' features
)
```

Espere `Checked 1 scenario, 8 steps.` seguido de `no scenarios selected`.
O filtro padrão é `~@expected-failure`. A opção `--tags` substitui esse filtro.
Use `@P01,@P02` para qualquer uma das tags, `&&` para exigir as duas condições
e `~` para negar uma tag. Coloque expressões como
`'@needs-authorization && ~@expected-failure'` entre aspas. O prefixo `@` é opcional. Os nomes das tags
aceitam letras, dígitos e `_ . : + / -` sem espaços. O Godog analisa os arquivos
antes de filtrar, inclui tags herdadas e conta cada exemplo de um Scenario
Outline separadamente.

| Código | Significado |
|---|---|
| 0 | Todos os steps selecionados passaram nas verificações locais ou foi solicitada ajuda. |
| 1 | Houve falha na configuração, na análise das features, na seleção ou na validação dos steps. |
| 2 | Comando, opções ou expressão de tags inválidos. |

<a id="limits"></a>
## Interprete o resultado

O comando valida a configuração com o Core, `httpclient` e `httpmock`.
Confere os [padrões dos steps](../../spec/steps.json) e exige pelo menos
uma linha de dados nos steps com tabela. [Formulários multipart](http-forms.md#multipart)
usam `name`, `type`, `value`, `file`. As demais tabelas usam `name`, `value`. As Doc Strings
exigem um [identificador de formato](resources.md#formats) aceito. Os steps
de mock e [requisições concorrentes](http-concurrency.md) aceitam apenas JSON e YAML. Indica o arquivo e a linha do
primeiro step inválido sem repetir o texto. Evite dados sensíveis em
nomes de arquivos e chaves.

Extensões personalizadas e steps nativos do Godog ficam fora desse catálogo.
Use [seu próprio executor](core.md#existing) para verificá-los. A resolução de placeholders de cenário,
a leitura de fixtures, a verificação de referências a endpoints ou mocks
e a interpretação dos valores dos argumentos e das asserções de resposta
ficam para a execução dos testes. Por exemplo, P25 corresponde à gramática mesmo
com a ausência intencional da fixture de requisição. Execute a
[suíte de pagamentos](payments.md#run) para verificar o comportamento real.
