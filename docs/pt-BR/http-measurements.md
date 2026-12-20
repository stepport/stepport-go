<a id="overview"></a>
# Meça corpos e tempos de entrega HTTP

Um recibo pode enviar os headers de imediato e só depois entregar o primeiro
byte do corpo. Uma nova tentativa pode começar tarde porque a consulta
anterior demorou. Escolha onde observar cada evento.
[Execute a suíte de pagamentos](payments.md#run) com os
[perfis de recibo](https://github.com/stepport/stepport-playground/blob/de2c1cb077ee5003a60b4820e36baf698fe439ac/docs/pt-BR/index.md#receipt)
da revisão fixada. Todos os limites abaixo são inclusivos. Quando uma
verificação falha, ela informa o limite esperado e a medida, se disponível.

<a id="client"></a>
## Inspecione a resposta selecionada

O [P33](../../acceptance/features/transport.feature) verifica os dois limites
para os quatro bytes de `PAID`. O P20 verifica zero bytes após a exclusão.

```gherkin
Then the HTTP response body should be at least 4 bytes
And the HTTP response body should be at most 4 bytes
```

Selecione a resposta salva como `accented` para verificar `café`. São
quatro caracteres e cinco bytes em UTF-8. A seleção dispensa novo envio.

```gherkin
Then the HTTP response body should be 5 bytes
```

Conte os bytes lidos do corpo da resposta final, excluindo headers e
a estrutura da transferência. O `Content-Length` pode estar ausente ou
descrever o conteúdo comprimido. O Go normalmente descomprime gzip quando
ele próprio adiciona o header de negociação. Se você solicitar gzip de
forma explícita, o cliente lerá os bytes comprimidos. Nenhuma das medidas
representa o tráfego total na rede. O limite de 1 MiB se aplica aos bytes
lidos. Erro de leitura ou excesso de dados faz o envio falhar sem salvar
um resultado parcial.

Todos os tempos usam o relógio monotônico do cliente. A contagem começa
imediatamente antes do envio, após preparar a requisição. Os quatro
primeiros tempos da tabela incluem a espera pela conexão.

| Medida | Ponto final |
|---|---|
| `first response byte` | Primeiro sinal do transporte, que pode vir de uma resposta 1xx ou de um redirecionamento. Indisponível sem o sinal. |
| `headers` | O cliente HTTP devolve os headers da resposta final, incluindo o tempo dos redirecionamentos seguidos. |
| `first body byte` | Primeira leitura que retorna dados do corpo final. Indisponível para um corpo vazio. |
| `completion` | Leitura bem-sucedida até o fim do corpo, como no step de tempo total já existente. |
| `body read` | Duração entre os headers finais e o fim da leitura, incluindo a espera por dados do corpo. |

Use uma duração literal não negativa no formato do Go. Zero é uma medida
válida. Uma amostra ausente nunca vira zero. A resposta selecionada mantém
as medidas. O [histórico Go](http-client.md#response) continua expondo
apenas a duração total.

O P34 atrasa os headers em 400 ms. Quando os headers chegam, o corpo já
está pronto.

```gherkin
Then the HTTP response time for "first response byte" should be at least "300ms"
And the HTTP response time for "headers" should be at least "300ms"
And the HTTP response time for "body read" should be at most "250ms"
```

Para `late-body`, o P34 seleciona uma resposta cujos headers foram enviados
antes da pausa de 400 ms.

```gherkin
Then the HTTP response time for "headers" should be at most "250ms"
And the HTTP response time for "first body byte" should be at least "300ms"
And the HTTP response time for "body read" should be at least "300ms"
```

O P35 recebe `PA` e depois `ID`, sem tamanho declarado. Espera o primeiro
byte do corpo em até 250 ms e o fim da leitura entre 300 ms e 2 s.
Esses limites pressupõem um ambiente de testes local. O escalonamento,
os buffers de proxies e a descompressão podem afetar o instante em que a
leitura retorna. O envio continua lendo o corpo inteiro dentro do limite
antes de executar o próximo step.

O P12 exige 504 com `BANK_TIMEOUT` em até 1,5 s. Isso acomoda a consulta
ao cliente e o prazo de 500 ms do banco, mas rejeita um 504 que demore
os 2 s de atraso do mock.

<a id="provider"></a>
## Inspecione uma tentativa registrada

Use a [ordem das tentativas](http-observations.md#order) de um mesmo mock
ativo, começando em 1. O [P29](../../acceptance/features/mocks.feature)
confere os 67 bytes de uma chamada de teste. O P20 limita a autorização
enviada ao banco a 84 bytes.

```gherkin
Then the HTTP mock "probe" attempt 1 request body should be 67 bytes
And the HTTP mock "probe" attempt 1 request body should be at least 67 bytes
And the HTTP mock "probe" attempt 1 request body should be at most 67 bytes
```

O WireMock precisa manter a captura da requisição em `bodyAsBase64`.
Uma captura explicitamente vazia conta como zero. Headers, campos de texto
e JSON serializado novamente não substituem dados ausentes ou inválidos.
O WireMock pode descomprimir gzip antes do registro. Por exemplo, uma
requisição de 25 bytes comprimidos pode resultar em cinco bytes capturados.
Mantenha históricos completos, sem cortes ou descarte de registros. Cada
consulta tem limite de 4 MiB. Os limites de bytes aceitam inteiros
decimais sem sinal até 9223372036854775807.

O [P10](../../acceptance/features/resilience.feature) atrasa a primeira
resposta do serviço de clientes em 100 ms. Um 503 provoca uma nova tentativa.
Um 200 permite a autorização. O teste preserva a política de repetição da aplicação.

```gherkin
Then the HTTP mock "customer-recovers" attempt 1 service time should be at least "50ms"
And the HTTP mock "customer-recovers" attempt 1 service time should be at most "2s"
And the HTTP mock "customer-recovers" attempt 2 should start at least "50ms" after the previous attempt started
And the HTTP mock "customer-recovers" attempt 2 should start at most "2s" after the previous attempt started
```

O WireMock registra a chegada em `request.loggedDate` e a duração do
serviço em `timing.totalTime`. A soma indica o fim do intervalo no
provider. Use milissegundos inteiros não negativos, como `50ms` ou `2s`.
O intervalo entre inícios é a diferença entre os registros de chegada
consecutivos. Com 123 ms de serviço e 159 ms entre os inícios, a pausa
após a primeira resposta é de apenas 36 ms. O atraso configurado não
fornece nenhuma dessas medidas.

A medição exige registros concluídos no provider, com status e sem falha de
transporte. O intervalo exige dois inícios distintos em ordem crescente.
Intervalos sobrepostos exigem uma ordem independente comprovada pela
sequência completa de mapeamentos. Tempos ausentes, inícios simultâneos e
comparações entre relógios de providers diferentes impedem medir o intervalo.
Um registro pode ser concluído mesmo após a desconexão do cliente.
Só quem fez a chamada pode confirmar o consumo.

Consulte os [casos portáteis](../../spec/http-measurements.json) para
conferir limites, dados indisponíveis e controles negativos.
