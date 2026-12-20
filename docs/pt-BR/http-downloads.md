<a id="overview"></a>
# Verifique um download binário

O download lê uma resposta GET de forma incremental, inclusive se o status
HTTP indicar um erro. Ele mantém o status, os cabeçalhos, as contagens de
bytes e os resumos SHA-256. Nenhum arquivo é aberto e o corpo não é salvo.
Compare com um resumo conhecido, calculado de forma independente a partir
da mesma representação.

Os [cenários de recibo](../../acceptance/features/downloads.feature) usam
uma sequência de 2 MiB que repete 8.192 vezes os bytes de 0 a 255. P57
solicita gzip explicitamente para medir as duas representações. A contagem
e o resumo dos dados codificados dependem do compressor usado na imagem
da revisão fixada do Playground. O cliente independente mede outra resposta
bruta e confere os dois valores com os steps de download. Também testa
um limite um byte abaixo do tamanho medido.

```gherkin
Given I set the HTTP request headers
  | name            | value |
  | Accept-Encoding | gzip  |
When I download "GET /test/binary/receipt" within 65536 encoded and 2097152 decoded bytes
Then the HTTP download status should be 200
And the HTTP download header "Content-Encoding" should equal "gzip"
And I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"
And the HTTP download "decoded" SHA-256 should equal "${receiptDigest}"
And the HTTP download "decoded" size should be 2097152 bytes
And the HTTP download "decoded" SHA-256 should equal "91d3beb88a9b2f778a6c44a1c53b63d3c79931845a9aef84b3fb414610bd1938"
```

A primeira comparação confere os bytes decodificados com o resumo informado
pelo servidor. A segunda usa uma constante calculada de forma independente.
Se o servidor devolvesse o arquivo errado e um cabeçalho coerente com esse
arquivo, a primeira verificação passaria. Os bytes gzip têm um resumo
`encoded` próprio.

Use um endpoint GET ou um destino direto e as [opções de requisição](http-client.md#options)
habituais. O download consome essas opções, rejeita um nome de requisição
pendente e usa uma nova conexão HTTP/1.1 com o tempo limite configurado. Ele não
segue redirecionamentos. Limpa a resposta em memória e a tentativa ativas.
Ainda é possível selecionar uma resposta nomeada. As verificações se referem
ao download mais recente do cenário. Cada novo download apaga as medições
anteriores, mesmo em caso de falha. Os downloads ficam fora de
`httpclient.History`. Os envios comuns mantêm o limite de 1 MiB por resposta
e a [semântica de tamanho do corpo](http-measurements.md#client).

<a id="limits"></a>
## Escolha quais bytes limitar

- `encoded` considera o corpo HTTP antes de decodificar o conteúdo. Exclui
  cabeçalhos, a delimitação dos blocos na transferência e os bytes adicionais
  do TLS. `decoded` considera o corpo resultante. As medidas coincidem para
  respostas sem compressão. O cliente também aceita uma única codificação
  gzip. Codificações desconhecidas ou combinadas causam falha.
- Os limites incluem os extremos de 0 a 67.108.864 bytes. O leitor pode
  consumir um byte adicional em cada limite para detectar o excesso. Conta
  os bytes efetivamente lidos e verifica a integridade do gzip até o fim.
  Excesso, leitura interrompida, cancelamento ou corrupção do gzip encerram
  a leitura sem deixar resultados parciais. As mensagens de falha omitem o corpo.
- O valor esperado de SHA-256 deve ter 64 dígitos hexadecimais após a
  interpolação, em maiúsculas ou minúsculas. A [captura de um cabeçalho](http-captures.md#headers)
  exige um único valor e o salva como texto. A captura não envia requisições,
  não guarda o corpo e preserva a seleção da resposta em memória.

P58 deixa a negociação a cargo do transporte Go. Se ele descomprimir o corpo,
removerá os metadados de codificação. O tamanho e o resumo da representação
codificada ficam indisponíveis. Nesse caso, limitar ou comparar os dados
codificados causa falha explícita.

```gherkin
When I download "GET /test/binary/receipt" within 2097152 decoded bytes
Then the HTTP download status should be 200
And the HTTP download encoded measurements should be unavailable
And the HTTP download "decoded" size should be 2097152 bytes
```

A ação que só recebe o limite decodificado também restringe a 64 MiB o
corpo codificado **visível**. Para impor um limite ao corpo codificado,
defina `Accept-Encoding` explicitamente como `identity` ou `gzip` e informe
os dois limites. Os [casos portáteis](../../spec/http-downloads.json)
cobrem zero bytes, dados fora de UTF-8, codificações inválidas e excesso de bytes.

<a id="ranges"></a>
## Retome e verifique um recibo

P56 usa dois intervalos sem sobreposição. A versão fixada do serviço envia
os bytes do intervalo sem compressão mesmo quando o cliente pede gzip.
Verifique o status, o `Content-Range` e o resumo de cada resposta separadamente.
Nas duas respostas, `X-Receipt-SHA256` identifica o recibo completo decodificado.
Salve esse valor da primeira resposta 206 e compare com o cabeçalho da segunda.
Cada parte tem seu próprio resumo do corpo.

```gherkin
Given I set the HTTP request headers
  | name            | value           |
  | Accept-Encoding | gzip            |
  | Range           | bytes=0-1048574 |
When I download "GET /test/binary/receipt" within 1048575 encoded and 1048575 decoded bytes
Then the HTTP download status should be 206
And the HTTP download header "Content-Range" should equal "bytes 0-1048574/2097152"
And I save the HTTP download header "X-Receipt-SHA256" as "receiptDigest"
And the HTTP download "decoded" SHA-256 should equal "d8222d77ac43a9391cb348ce3a3bb3c0221a4a666e907b5bc77de56a41f37848"
Given I set the HTTP request headers
  | name  | value          |
  | Range | bytes=1048575- |
When I download "GET /test/binary/receipt" within 1048577 decoded bytes
Then the HTTP download status should be 206
And the HTTP download header "Content-Range" should equal "bytes 1048575-2097151/2097152"
And the HTTP download header "X-Receipt-SHA256" should equal "${receiptDigest}"
And the HTTP download "decoded" SHA-256 should equal "cf478bc4aee081811ebd7e762a01c8c17331e70ebed5215bbfe482d5cb0d0612"
```

Um intervalo que começa no byte 2.097.152 retorna 416 com corpo vazio.
O [cliente independente](../../acceptance/downloads_test.go) calcula o
resumo dos intervalos em ordem e o compara com uma referência gerada
localmente. Também verifica o recibo descomprimido e rejeita gzip truncado.
P59 usa [cancelamento explícito](http-resilience.md#attempts) após 65.536
bytes e depois lê um novo prefixo.
