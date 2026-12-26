<a id="overview"></a>
# Revise o contrato de persistência

Mesmo um pagamento bem-sucedido pode deixar duas linhas de criação ou renovar
uma chave que deveria expirar. Neste checkout, use [P30](postgresql.md#replay),
[P31](redis.md#replay) e o [cache de relatórios em P78–P81](redis.md#records).
Verifique [históricos mistos e valores tipados em P82–P83](postgresql.md#rows).
Aguarde [um relatório em cache no P84](redis.md#wait) ou [um resultado completo no P85](postgresql.md#wait)
e use um ID verificado em outra requisição HTTP. A
[candidata à v0.8.0](getting-started.md#consumer) mantém as 12 formas de
persistência da [v0.7.0](https://github.com/stepport/stepport-go/releases/tag/v0.7.0).
Use o [guia de adoção](persistence-adoption.md) para conferir os exemplos offline
e executá-los com os leitores registrados.

<a id="compatibility"></a>
## Preserve as suítes existentes

| Disponível na v0.6.0 | Evidência após um pagamento e sua repetição |
|---|---|
| [P30](../../spec/postgresql.json) · `postgresql.row` | Consulte pelo cliente após cada 201. Espere uma única linha idêntica com os IDs originais do pagamento e do cliente, 1250 centavos em BRL e `AUTHORIZED`. A ausência gera `missing`, uma segunda linha gera `duplicate` e um campo incorreto ou nulo gera `mismatch`. |
| [P31](../../spec/redis.json) · `redis.record` | Leia a chave exata da repetição no primário. O UUID original do pagamento e o instante de expiração permanecem iguais. Preserve a verificação da validade inicial de 60 segundos e as [categorias de falha atuais](redis.md#read). |

Cada par usa a mesma chave de idempotência e um novo ID de correlação por
requisição. Confira de forma independente as respostas, a única consulta ao
cliente e a única chamada ao banco. Execute os perfis separadamente. Por
padrão, o Playground mantém os pagamentos em memória e rejeita a ativação
simultânea dos perfis PostgreSQL e Redis.

Preserve `postgresql.New(readerURL, queries...)`, `redis.New(cfg)`, os
tipos e a ordem dos campos de `postgresql.Query` e `redis.Config` (inclusive
para literais posicionais), IDs, formatos dos argumentos, fixtures e categorias
de erro. Cada verificação imediata faz uma só leitura com prazo de um segundo.
Prevalece qualquer prazo mais curto de quem fez a chamada. Descarte dados
parciais em caso de falha ou cancelamento. Mantenha separado o
[prazo para fechar a conexão do PostgreSQL](postgresql.md#verification).

<a id="registration"></a>
## Registre verificações por nome

Registre cada extensão opcional uma vez por suíte Go. Um registro pode
conter vários nomes distintos, sensíveis a maiúsculas e minúsculas. Valide
as definições offline. Ofereça novas opções em definições separadas para
preservar a compilação de literais antigos. Mantenha os clientes de cada
provedor fora do core, da suíte exclusiva de HTTP e da CLI padrão. Os 99
padrões integrados continuam disponíveis sem banco de dados.

| Responsável | O que fornece |
|---|---|
| Suíte | Conexão e credenciais de leitura, escopo por execução, parâmetros tipados, representações aceitas e limites de tempo, bytes e linhas. No Redis, construa uma chave exata dentro desse escopo e declare texto ou JSON e a política de expiração. No PostgreSQL, associe valores a um SELECT parametrizado fixo e declare nomes, tipos e aceitação de nulos nas colunas. |
| Cenário | Escolha um nome registrado, forneça valores tipados ou variáveis do cenário, uma expectativa, um prazo de espera opcional e o seletor de captura desejado. Nunca forneça strings de conexão, padrões de chaves, comandos Redis, SQL ou expressões de colunas. |

Rejeite definições duplicadas, nomes desconhecidos, chaves fora do escopo
e parâmetros inválidos antes da conexão. Restrinja as permissões de leitura.
Proíba varreduras e gravações. Diferencie registro ausente, texto vazio,
null em JSON, NULL em SQL e campo ausente. Rejeite JSON malformado e tipos
incorretos. Compare números exatos sem convertê-los para ponto flutuante.

<a id="examples"></a>
## Compare os exemplos do serviço

Coordene estas observações com as [verificações independentes do Playground](https://github.com/stepport/stepport-playground/issues/55).
A aplicação realiza todas as alterações. Determine o conteúdo esperado a
partir das entradas e dos identificadores HTTP originais, independentemente
do leitor.

| Ação | Evidência exigida | Controle de falha |
|---|---|---|
| Solicite um relatório retido com dois pagamentos ativos | Salve o ID opaco do 202. A chave exata `playground:<runId>:reports:<reportId>` está ausente enquanto a tarefa aguarda liberação. | Uma leitura negada não comprova ausência. |
| Acrescente um pagamento e libere uma vez | Compare estruturalmente a string JSON concluída com `{"id":"<reportId>","status":"COMPLETED","count":2}`. Use o ID da solicitação. | Uma contagem de três refletiria o momento da liberação. Um GET posterior deve preservar a expiração absoluta. |
| Envie zero centavos com a chave A | Espere 400 e um resultado vazio para um cliente novo, sem chamadas externas. | Uma consulta incompleta ou com erro não comprova zero linhas. |
| Envie 1250 centavos em BRL com A e depois 9999 com B para o mesmo cliente | Confira uma criação e depois dois IDs distintos. Ambas retornam 201. Espere `AUTHORIZED` e `DECLINED`, respectivamente. | Duas autorizações ou a primeira linha repetida teriam a contagem certa e o conteúdo errado. |
| Repita A com 1250 e depois reutilize A com 9999 | Espere o 201 original e depois 409. Mantenha exatamente as mesmas duas linhas, duas consultas ao cliente e duas chamadas ao banco no total. | Filtrar pelos IDs retornados ou limitar o resultado pode ocultar outra criação. |

Para o perfil de relatórios, registre uma validade positiva em
segundos inteiros, por exemplo 120. A tarefa confirma uma gravação atômica
com expiração antes de publicar o sucesso. Meça a hora do Redis logo antes
da liberação e na primeira leitura coerente de valor, expiração e hora do
servidor. A expiração absoluta deve estar no futuro e entre essas duas
medições acrescidas da validade, incluindo os limites. Compare as leituras
posteriores com a primeira expiração verificada com sucesso para o mesmo
cenário, registro e chave exata. Uma observação com falha não define nem
renova essa referência.

Tarefas com falha e cancelamentos antes do envio não geram gravação no
cache. Uma gravação rejeitada preserva qualquer valor anterior. A perda
da confirmação ou o cancelamento após o envio pode deixar zero ou um novo
resultado. Da mesma forma, um rollback confirmado no SQL não acrescenta
linha, enquanto a perda da confirmação do commit pode deixar uma. Em caso
de dúvida, faça o teste falhar e verifique de forma independente antes da
limpeza. Não reenvie a operação.

No PostgreSQL, leia todo o resultado pelo cliente. Valide as colunas
declaradas mesmo com zero linhas. Compare por posição com `ORDER BY amount, id`
ou ignore explicitamente a ordem das linhas, preservando a quantidade de
duplicatas. Rejeite excesso de dados e erros tardios no stream mesmo quando
as primeiras linhas correspondem ao esperado.

<a id="observations"></a>
## Espere e capture com segurança

1. Por padrão, leia uma vez. Em uma [espera limitada](assertions.md#wait)
   explícita, repita apenas uma diferença pendente, como um resultado ainda
   ausente após a liberação. Use um prazo único entre as tentativas, incluindo
   conexão e leitura. Interrompa em caso de cancelamento, acesso negado,
   dados corrompidos ou resposta incompleta. Nunca repita um POST, liberação
   ou pagamento dentro da espera. Uma observação só comprova ausência naquele
   instante.
2. Capture da mesma leitura completa e validada. Exija um único valor
   selecionado. Rejeite linhas ambíguas, posições em resultados sem ordem
   definida e leituras desatualizadas. Copie o valor tipado como dado literal
   para o cenário somente após sucesso. Uma seleção malsucedida preserva a
   variável anterior. Por exemplo, mantenha a contagem do relatório como
   número ou reutilize um ID de pagamento único em uma consulta HTTP posterior.
3. Isole leituras e capturas por cenário. Informe o nome da operação, a
   categoria de falha e a localização ou medição de tempo segura. Omita
   erros brutos, endereços, credenciais, chaves, SQL, parâmetros, IDs e dados.
   Feche os recursos em todos os caminhos com prazo limitado. Preserve a
   falha original e qualquer falha de limpeza. Remova apenas os recursos
   da execução.

Acrescente `within "3s"` à verificação de um registro nomeado ou resultado
completo. Use uma duração positiva do Go. A primeira leitura é imediata.
Cada tentativa usa até um segundo e compartilha o prazo restante entre
conexão, leitura, comparação e encerramento. Prevalece o prazo mais curto
do chamador. Só uma leitura completa com divergência pendente permite nova
tentativa após `assertions.wait.interval` (50 ms por padrão). Fixtures
inválidas e erros de operação ou limpeza interrompem a verificação. Ao
esgotar o prazo, confira tempo decorrido, tentativas e a última divergência
segura disponível. Para provar mudanças transitórias, mantenha um histórico
ou conte as gravações de forma independente.

Cada extensão mantém sua última leitura verificada até o início da próxima
leitura dessa extensão, mesmo se ela falhar, ou até o fim do cenário. A
captura seleciona exatamente um nó por [JSONPath](assertions.md) e o copia
com `Scenario.Set`. Seleções vazias ou múltiplas falham. Um nulo salvo
continua presente. A captura mantém a seleção HTTP atual. Os
[exemplos portáveis](../../spec/storage-captures.json) exercitam os formatos
dos dois leitores, precisão, texto literal e invalidação.

<a id="verification"></a>
## Verifique os exemplos offline

Na raiz do repositório, execute os testes de contrato com Go 1.26. Eles
dispensam Docker, credenciais de banco de dados e serviços em execução.

```sh
go test -count=1 -run '^Test(PersistenceReview|PostgreSQLContract|RedisContract)$' .
go test -count=1 ./acceptance/postgresql ./acceptance/redis
go test -count=1 ./internal/storage ./postgresql ./redis
```

Os [casos para revisão](../../spec/persistence-review.json) estão separados
dos catálogos executáveis. Leia as amostras de relatório em ordem dentro
de cada cenário sintético. `missing: true` indica que a ausência da chave
foi confirmada. Exija o marcador de expiração correspondente (−2) e a hora
do servidor na mesma resposta. A simples omissão do valor nada comprova.
Os arrays de histórico indicam linhas completas por rótulo.
Um array vazio representa uma consulta bem-sucedida sem linhas.
O [teste offline](../../persistence_contract_test.go) verifica os exemplos
com as comparações do core, o seletor e um relógio controlado. Apenas os
executores separados de [PostgreSQL](postgresql.md#run) e [Redis](redis.md#run)
verificam os leitores atuais com bancos de dados em execução.
