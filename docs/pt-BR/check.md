<a id="overview"></a>
# Verifique cenários offline

Antes de iniciar um serviço, use `stepport check` para detectar um filtro
sem cenários, um erro de configuração ou um step que a suíte HTTP padrão
não reconhece. O comando lê arquivos locais e variáveis de ambiente. Ele
não inicia cenários nem envia requisições ao serviço ou ao WireMock.
Use [stepport run](run.md) para os steps integrados. Para [persistência](#storage),
[RabbitMQ](#messaging) e [S3](#objects), execute os cenários em Go.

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
O primeiro comando verifica P01 com seu Background. O segundo exige e
exclui P01 ao mesmo tempo, por isso não seleciona cenários e deve terminar
com código 1.

```sh
(
  cd acceptance
  export APP_URL=http://127.0.0.1:9090 CUSTOMER_URL=http://127.0.0.1:9091
  export BANK_URL=http://127.0.0.1:9092 PLAYGROUND_TOKEN=local-example
  "$bin/stepport" check --config stepport.yaml --tags '@P01' features
  "$bin/stepport" check --tags '@P01 && ~@P01' features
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

<a id="storage"></a>
## Verifique Redis e PostgreSQL offline

Use a [CLI desta revisão](steps.md#cli). Informe `--catalogue redis`,
`--catalogue postgresql` ou `--catalogue redis,postgresql` antes dos caminhos.
Comece na raiz do repositório sem sobrescrever a configuração com variáveis
`STEPPORT_`. Execute a verificação no diretório a partir do qual o caminho
das fixtures é válido. O exemplo usa valores locais nas opções HTTP obrigatórias.

```sh
(
  cd acceptance/redis
  APP_URL=http://127.0.0.1:8080 CUSTOMER_URL=http://127.0.0.1:8081 \
  BANK_URL=http://127.0.0.1:8082 PLAYGROUND_TOKEN=offline \
  stepport check --strict --catalogue redis --tags @P84 features
)
```

Com ou sem `--strict`, cada step de persistência selecionado deve corresponder
a uma única forma e não aceita tabela nem Doc String. A CLI verifica caminhos
relativos de fixtures, formatos aceitos, nomes literais, sintaxe de placeholders,
prazos positivos e seletores JSONPath. Confere matchers estáticos de Redis
e, no PostgreSQL, parâmetros, estrutura das linhas, compatibilidade entre tipos
de células e modo de ordenação. Acrescente `--strict` para as
[verificações adicionais de HTTP](#strict).

Cada step de persistência que passa por essas verificações gera um aviso
em stderr. O P84 inclui a linha abaixo.

```text
stepport check: features/reports.feature:114: redis.capture: deferred: run the registered Go suite to verify the selected snapshot and field
```

O resumo permanece em stdout. O código 0 admite verificações pendentes.
Só a [suíte Go com os leitores registrados](persistence-adoption.md) pode
confirmar nomes, valores gerados, matchers personalizados, definições das
colunas, linhas retornadas, expiração, capturas e tempos. Arquivo ausente,
step fora dos catálogos selecionados ou filtro sem cenários resultam em 1.
Nome de catálogo desconhecido ou repetido resulta em 2. O `stepport run`
rejeita a opção e detecta steps de persistência na seleção antes de enviar requisições.

<a id="messaging"></a>
## Verifique cenários RabbitMQ offline

Na raiz do repositório, use a [CLI desta revisão](steps.md#cli) sem
sobrescritas `STEPPORT_`. Use URLs distintas para os mocks porque os
cenários observam ambos os providers. A verificação dispensa a URL do
broker e as credenciais.

```sh
(
  cd acceptance/rabbitmq
  APP_URL=http://127.0.0.1:8080 CUSTOMER_URL=http://127.0.0.1:8081 \
  BANK_URL=http://127.0.0.1:8082 PLAYGROUND_TOKEN=offline \
  stepport check --strict --catalogue rabbitmq features
)
```

Espere `Checked 13 scenarios, 382 steps.` em stdout. Cada [step do
RabbitMQ](steps.md#messaging) selecionado deve corresponder a uma única
forma, sem Data Table ou Doc String. A CLI verifica nomes literais,
sintaxe JSONPath, durações positivas de até um minuto, contagens de 0 a
4096 e arquivos JSON ou YAML sob a raiz das fixtures. Confere a sintaxe dos
placeholders, os matchers estáticos de eventos e as propriedades, os headers
tipados e a estrutura do corpo dos comandos. Rejeita caminhos de captura
impossíveis como `$.properties.typo` e nomes de headers reservados mesmo
quando o sufixo vem de um placeholder. Os campos do corpo do evento ainda
dependem da entrega.

Acrescente `--strict` para verificar as referências do cenário e a preparação
dos observadores. Inicie cada observador uma vez antes de usá-lo. Antes da
captura, verifique um evento por fixture ou confirme uma contagem igual a um
nesse observador. Um erro de digitação, uma fixture ausente ou um argumento
inválido resulta em 1. O diagnóstico indica o arquivo e a linha e omite o
texto do step e os dados da fixture.

Um aviso `deferred:` em stderr preserva o código 0 em caso de sucesso.
Só a [suíte Go com a extensão registrada](rabbitmq-adoption.md#overview)
pode verificar os vínculos, os limites configurados, os valores dinâmicos,
a topologia do broker, as entregas reais e a unicidade da captura. Nos
comandos, verifique o roteamento, a confirmação e o efeito no consumidor.
A CLI não executa hooks nem publica mensagens. Para verificar uma feature
mista, selecione `--catalogue rabbitmq,redis,postgresql` antes dos caminhos.
Nomes desconhecidos ou repetidos resultam em 2. O `stepport run` rejeita
a opção e aceita apenas steps integrados.

<a id="objects"></a>
## Verifique cenários do S3 offline

Na raiz do repositório, use a [CLI desta revisão](steps.md#cli) sem
sobrescritas `STEPPORT_`. A verificação dispensa endpoint e credenciais do S3.

```sh
(
  cd acceptance/s3
  APP_URL=http://127.0.0.1:8080 PLAYGROUND_TOKEN=offline \
  stepport check --strict --catalogue s3 features
)
```

Espere `Checked 7 scenarios, 168 steps.` na saída padrão. Com ou sem
`--strict`, cada [step do S3](steps.md#objects)
exige um nome de vínculo literal que siga `^[A-Za-z_][A-Za-z0-9_]{0,62}$`
e não aceita Data Table nem Doc String. O aviso `deferred:` indica que
a [suíte Go](s3.md#bindings) ainda precisa conferir o vínculo, os valores
das variáveis e a leitura real. Por exemplo, ao verificar o
[cenário P99](../../acceptance/s3/features/reports.feature) sem alterações,
a CLI exibe esta linha em stderr e termina com código 0.

```text
stepport check: features/reports.feature:17: s3.present: deferred: run the registered Go suite to verify the S3 binding, exact key, permissions and object availability
```

Se o código de saída for 1, use o arquivo, a linha e o ID do step para
localizar o erro. Para `cannot read the local S3 descriptor under the fixture root`,
confira o caminho relativo no step e a raiz das fixtures do projeto.
Trocar as credenciais da AWS não resolve um erro de arquivo local.

Para [`s3.waitMatch`](s3.md#wait), ambos os modos exigem uma duração literal
no formato do Go, positiva e de até `3s`. Rejeitam placeholders como
`${timeout}`. Para `s3.match` e `s3.waitMatch`, validam o [descritor](s3.md#match), os
arquivos locais indicados, os tamanhos estáticos e a sintaxe de templates
e matchers de JSON. Também conferem o formato de `sha256` ou a fixture
indicada em `sha256From`. `--strict` confere se o cenário já definiu as
referências nos valores dos metadados, em `lengthFrom` e no corpo estruturado.
Os arquivos binários permanecem literais nos dois modos. O modo estrito
também rejeita um SHA-256 conhecido que diverge dos bytes locais ou um
template de tamanho cujo texto literal já excede o tamanho do arquivo.
Confira os bytes exatos, inclusive as quebras de linha finais. A suíte
verifica os valores resolvidos, o limite configurado de bytes e a resposta do S3.

Para [`s3.capture`](s3.md#capture), ambos os modos conferem o JSONPath e
o nome da variável de primeiro nível. `--strict` exige uma comparação
anterior no mesmo vínculo e cenário. Uma verificação de presença ou
ausência nesse vínculo limpa a seleção. A última comparação deve usar
`json` para um campo do corpo ou indicar o metadado solicitado no
descritor. Os próximos steps podem usar a variável. Somente a suíte pode
confirmar a chave exata e um único valor não nulo.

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
