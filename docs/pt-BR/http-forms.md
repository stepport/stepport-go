<a id="overview"></a>
# Envie e confira formulários

Os [cenários de pagamento](../../acceptance/features/forms.feature) usam os
[destinos, opções de requisição e respostas nomeadas](http-client.md) habituais.
Cada formulário exige de 1 a 32 linhas de dados e no máximo 1 MiB após a
codificação, incluindo os delimitadores multipart. O codificador define
Content-Type e substitui o padrão configurado. Definir ou remover esse
cabeçalho explicitamente na requisição causa falha antes do envio. Evite
valores confidenciais no texto dos cenários.

<a id="multipart"></a>
## Envie arquivos de fixtures em fluxo

P60 cria um pagamento e salva o ID. O servidor devolve o tamanho em bytes
e o SHA-256 de cada parte, na ordem de envio. O teste também verifica se o
serviço rejeita a ausência da parte de arquivo e mantém o pagamento original.

```gherkin
When I send a multipart form to "POST /payments/${paymentId}/attachments"
  | name | type                     | value | file               |
  | note | text/plain               | first |                    |
  | note | text/plain               | café  |                    |
  | file | application/octet-stream |       | uploads/sample.bin |
  | file | application/octet-stream |       | uploads/empty.bin  |
Then the HTTP response status should be 200
And the HTTP response body should match "responses/attachments.json"
```

Use as quatro colunas na ordem indicada. Informe um token HTTP literal como
nome do campo e um tipo de mídia sem parâmetros. Deixe `file` em branco
para interpolar o texto de `value`, que pode ser vazio. Para um arquivo,
deixe `value` em branco e use um caminho literal relativo à [raiz das
fixtures](resources.md). O nome final do arquivo deve ser um token HTTP e
será o nome transmitido. O cliente abre apenas arquivos regulares e envia os
bytes sem interpretá-los ou interpolá-los. O codificador envia as partes com
tamanho total desconhecido e fecha os arquivos em caso de sucesso, erro ou
cancelamento. Ele não cria arquivos temporários e não consegue reenviar o
arquivo após redirecionamentos 307 ou 308.

O Playground aceita até 12 partes, 64 KiB por parte e 256 KiB por requisição.
Exige ao menos uma nota e um arquivo. Consulte a [fixture do
recibo](../../acceptance/fixtures/responses/attachments.json).

<a id="capture"></a>
## Confira uma requisição capturada

P61 envia os mesmos dados diretamente a um mock separado do banco. Confira a
[tentativa registrada](http-observations.md) com uma lista ordenada de partes.

```gherkin
Then the HTTP mock "attachments" should have been called once
And the HTTP mock "attachments" attempt 1 multipart parts should match "requests/parts.json"
```

Os [metadados esperados](../../acceptance/fixtures/requests/parts.json)
incluem o nome do campo, o nome opcional do arquivo, os demais cabeçalhos
como listas, a contagem de bytes e o SHA-256. O leitor interpreta
Content-Disposition e usa o delimitador MIME recebido. Calcula o resumo dos
bytes brutos antes de decodificar as partes. Se a captura dos bytes estiver
ausente ou não for confiável, a verificação informa a indisponibilidade da
evidência. Ela não exibe os dados nem abre arquivos indicados pelo remetente.

<a id="url"></a>
## Codifique chaves repetidas

P62 envia outro formulário. As chaves são ordenadas e os valores repetidos
preservam a ordem das linhas. O corpo codificado é
`tag=caf%C3%A9+%2B+10%25&tag=a%26b%3Dc`.

```gherkin
When I send a URL-encoded form to "POST ${env.BANK_URL}/form/${customerId}"
  | name | value      |
  | tag  | café + 10% |
  | tag  | a&b=c      |
Then the HTTP response status should be 204
And the HTTP mock "form" request should match "requests/form.yaml"
```

As [verificações independentes](../../acceptance/forms_test.go) decodificam os
bytes originais do registro. Compare com os [casos portáveis](../../spec/http-forms.json).
