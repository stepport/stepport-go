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

<a id="strict"></a>
## Detecte arquivos e referências ausentes

Acrescente `--strict` a `check` quando tiver as fixtures do projeto na máquina.
Use o binário compilado acima a partir desta cópia do repositório. Experimente
estas [falhas intencionais](../../acceptance/features/diagnostics.feature)
na raiz do repositório. O último comando termina de propósito com código 1.

```sh
(
  cd acceptance
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  "$bin/stepport" check --tags '@P25,@P26,@P27'
  "$bin/stepport" check --strict --tags '@P26,@P27'
  "$bin/stepport" check --strict --tags '@P25'
)
```

A verificação padrão aceita os três cenários. O modo estrito aceita P26 e
P27 porque o valor incorreto e o status inesperado exigem uma resposta real.
P25 falha em `diagnostics.feature:6` no step `httpclient.sendFile` pela
ausência da fixture de requisição. Em um Scenario Outline, o diagnóstico
também indica a linha de Examples. Cada linha selecionada começa com seu
próprio Background e o estado do cenário vazio.

| O que verificar | O que o modo estrito consegue confirmar |
|---|---|
| Destino | Existe um endpoint com o nome indicado ou o destino contém um método com uma URL HTTP ou um caminho relativo a `baseURL`. |
| Arquivos | Caminhos literais apontam para arquivos regulares dentro de `fixtures`. A verificação também lê as definições dos mocks selecionados para localizar os arquivos de resposta. Rejeita links que saem do diretório de fixtures. |
| Preparação | O cenário ativou o mock, nomeou e enviou a requisição ou abriu o stream antes do step que o utiliza. Uma chave do cenário deve existir antes da interpolação. |
| Limites | Alguns exemplos são os códigos de status de 100 a 599, tentativas numeradas a partir de um, timeouts positivos e os [limites de download](http-downloads.md). |

Use [uma contagem numérica](http-observations.md#counts) em todas as linhas do
Scenario Outline. As formas por extenso continuam aceitando `should not have been called`
para zero e `should have been called once` para uma. A forma com `times`
começa em duas. As [contagens durante uma janela](http-observations.md#windows)
seguem regras próprias.

O aviso `deferred:` em stderr indica um valor a conferir durante a execução.
O comando não executa funções de template, não gera UUIDs e não lê respostas.
Ele acompanha quais valores o cenário poderia ter salvo e deixa o conteúdo
e os campos aninhados para a execução. Um aviso por si só preserva o código
de saída 0 e o resumo normal em stdout. Adiar a verificação de um caminho
ou nome não habilita a interpolação em posições que exigem um literal.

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
Use [seu próprio executor](core.md#existing) para verificá-los. A verificação
padrão dispensa as fixtures referenciadas e as validações adicionais acima.
Mesmo no modo estrito, o comando verifica apenas parte dos argumentos
literais. Para confirmar seletores de resposta, dados, tempos e efeitos
colaterais, execute a [suíte de pagamentos](payments.md#run).
