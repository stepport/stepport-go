<a id="overview"></a>
# Verifique os limites de 64 KiB dos pagamentos

O Playground aceita requisições de pagamento e respostas do banco de até
65.536 bytes, incluindo o último byte. Esses limites são independentes dos
[limites de 1 MiB para respostas e 4 MiB para o histórico](http-measurements.md)
do StepPort. Aqui, a rejeição é uma resposta HTTP da aplicação.

Execute a [suíte de pagamentos](payments.md#run) para compilar a revisão
fixada do Playground e exercitar os nove casos de
[TestHTTPBodyLimits](../../acceptance/http_boundaries_test.go).
Para uma pilha básica dedicada com as variáveis de ambiente do guia,
execute apenas os testes de limite na raiz do repositório.

```sh
go test -count=1 -race -v -tags=acceptance -run '^TestHTTPBodyLimits$' ./acceptance
```

| Corpo alterado | 65.535 e 65.536 bytes | 65.537 bytes |
|---|---|---|
| JSON enviado a `POST /payments` | 201, um pagamento autorizado | 400 `INVALID_REQUEST`, nenhuma chamada ao serviço de clientes ou ao banco |
| JSON do banco devolvido ao Playground | 201, um pagamento autorizado | 502 `INVALID_BANK_RESPONSE`, uma tentativa de autorização |
| XML enviado a `POST /test/xml` sem `Content-Length` | 200, bytes idênticos | 400 `INVALID_REQUEST` |

<a id="evidence"></a>
## Preserve os bytes

Varie apenas um corpo por vez. Acrescente espaços ASCII depois do documento
completo até atingir cada tamanho. Mesmo os primeiros 65.536 bytes do corpo
maior formam um documento válido. Se o servidor truncar esse corpo
silenciosamente, ele aceitará o documento e o teste falhará. Conte os bytes
UTF-8, incluindo os dois bytes de `é` em `<receipt>café</receipt>`.

Para requisições JSON, use a [Doc String de texto](resources.md#formats)
e defina `Content-Type` como `application/json`. Use
[bodyText](http-mock.md#routing) para a resposta do banco. Passar as
strings preparadas por meio de valores do cenário preserva os espaços
que uma nova serialização de JSON poderia remover. Um receptor em loopback
compara cada requisição com os bytes originais antes de encaminhá-la.
O teste de controle com XML usa HTTP/1.1 em partes para exercitar a
ausência do tamanho declarado.

Os testes leem os históricos das duas instâncias do WireMock antes da
limpeza e comparam o corpo registrado pelo banco com a resposta gerada.
Consultas independentes exigem exatamente um pagamento após o sucesso
e nenhum após a rejeição. Use uma pilha dedicada. Os pagamentos autorizados
em cada execução permanecem na instância até que você a reinicie.
