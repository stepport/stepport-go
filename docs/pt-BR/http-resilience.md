<a id="overview"></a>
# Teste requisições interrompidas e a repetição segura de pagamentos

Use o [executor de pagamentos](payments.md#run) com a revisão fixada do
Playground. Nos [perfis de recibos interrompidos](https://github.com/stepport/stepport-playground/blob/385571a92863ef2d217304f4593993c0fc016696/docs/pt-BR/index.md#interruptions),
conecte-se diretamente por HTTP/1.1. Um proxy pode acumular o corpo em
buffer ou transformar a desconexão em uma resposta HTTP de erro completa.

<a id="attempts"></a>
## Verifique uma falha de transporte esperada

Envios normais continuam parando em caso de erro de transporte. Uma
tentativa explícita permite verificar uma falha prevista e continuar.
No [P44](../../acceptance/features/transport.feature), o servidor declara
quatro bytes, mas envia apenas `PA`. Uma nova requisição ao mesmo serviço
tem sucesso.

```gherkin
When I attempt an HTTP request to "GET /test/receipt/truncated" with timeout "500ms"
Then the HTTP attempt should fail with "incomplete body" during "body read"
And the HTTP attempt should finish within "1500ms"
When I send an HTTP request to "GET /test/receipt/fixed"
Then the HTTP response status should be 200
And the HTTP response body should be 4 bytes
```

Uma tentativa aceita um endpoint sem corpo ou um destino direto. Seu
timeout deve ser positivo e pode reduzir o [prazo configurado](http-client.md#options).
O limite de tempo decorrido é inclusivo. A medição vai do envio até a
conclusão ou falha e usa um relógio monotônico.

| Caso | Perfil | Falha esperada | Fase |
|---|---|---|---|
| P44 | `truncated` | `incomplete body` | `body read` |
| P45 | `stall-headers` | `timeout` | `before headers` |
| P46 | `stall-body` | `timeout` | `body read` |
| P47 | `stall-prefix` | `cancelled` | `body read` |
| P48 | `disconnect` | `connection lost` | `before headers` |

O P47 cancela apenas a requisição após ler um prefixo controlado. O timeout
configurado limita a espera. Escolha de 1 a 1.048.576 bytes do corpo.
Use uma fixture que retenha uma parte final conhecida. Uma leitura que já
informa EOF não demonstra cancelamento.

```gherkin
When I attempt an HTTP request to "GET /test/receipt/stall-prefix" and cancel after 2 body bytes
Then the HTTP attempt should fail with "cancelled" during "body read"
And the HTTP attempt should finish within "1500ms"
```

- Uma resposta completa continua disponível para seleção. Respostas 4xx
  e 5xx ignoram o cancelamento por bytes. Uma resposta de erro completa
  reprova a verificação de falha de transporte. Arquivo ausente, configuração
  inválida ou erro de transporte sem suporte ainda interrompem o step.
- As tentativas usam uma conexão nova com o transporte padrão do Go para
  evitar repetições automáticas em uma conexão reutilizada com defeito.
  Em caso de falha, preservam apenas tipo, fase e tempo decorrido. Nunca
  selecionam ou salvam uma resposta parcial. Um novo envio ou uma seleção
  bem-sucedida limpa a tentativa. Confira o resultado antes de prosseguir.
- A CLI retorna 0 se as verificações passarem. Uma expectativa incorreta
  retorna 1, pula os steps seguintes e grava a falha com dados sensíveis
  ocultos no [JUnit XML](run.md#junit). Consulte os [casos portáteis](../../spec/http-resilience.json).

<a id="replay"></a>
## Verifique quando é possível reutilizar uma chave

A garantia padrão vale durante a vida de **uma instância do Playground**.
Reiniciar a instância limpa as chaves em memória. Reutilize a mesma chave
e os mesmos dados do pagamento.

| Cenário | Comportamento esperado |
|---|---|
| [P36](../../acceptance/features/idempotency.feature) | A repetição após exclusão retorna o ID e o Location originais. Um GET continua retornando 404. |
| [P37](../../acceptance/features/resilience.feature) | Dois 503 do serviço de clientes liberam a chave antes de qualquer chamada ao banco. O próximo envio tem sucesso com uma autorização. |
| P38 | O estorno de um pagamento recusado retorna 409 `NOT_AUTHORIZED`. Uma nova consulta ainda mostra `DECLINED`. |
| [P39](../../acceptance/features/notifications.feature) | O timeout do banco e a repetição retornam 504 `BANK_TIMEOUT`. Há uma tentativa no banco, nenhum pagamento e nenhuma notificação. |

O banco pode ter processado a chamada antes da perda da resposta. P32 e P40
verificam `emptyResponse` e `connectionReset`. P41 registra 429 e
`Retry-After`. Cada caso gera 502 `INVALID_BANK_RESPONSE` com uma tentativa
no banco. A repetição do P10 vale para um 503 na consulta ao serviço de
clientes. Ela não se aplica ao POST do banco. Verificações independentes
inspecionam os históricos e os pagamentos armazenados.

<a id="dribble"></a>
## Atrase partes da resposta de um mock

O P42 usa esta [resposta do banco](../../acceptance/notifications.yaml).
O prazo de 500 ms expira antes da chegada da decisão completa. P39 e P42
verificam dois segundos sem chamadas no ambiente isolado de notificações.

```yaml
response:
  status: 200
  json: {decision: AUTHORIZED}
  dribble: {chunks: 6, duration: 1200ms}
```

Defina `dribble` em uma resposta com corpo. Escolha de 2 a 64 partes, com
pelo menos um byte do corpo codificado por parte. A duração total aceita
milissegundos inteiros até 30 segundos, com no mínimo um milissegundo por
parte. Atraso fixo com `delay`, `fault`, HEAD e status sem corpo são
incompatíveis. O WireMock agenda os envios e pode aguardar antes da
primeira parte. O TCP pode agrupar os envios.

O [P43](../../acceptance/features/mocks.feature) remove `Accept-Encoding`
para a compressão não esconder a primeira parte. Use as [medições do cliente](http-measurements.md#client)
para verificar a entrega. O WireMock 3.13.2-3 pode registrar tempo de serviço
zero enquanto ainda há envios pendentes. O StepPort preserva os dados da
requisição, mas rejeita o tempo de serviço, as verificações da resposta e a
ordenação por tempo em respostas com `dribble`.

O executor também injeta [dois testes de banco em loopback](../../acceptance/testdata/causal/bank_body_test.go)
no serviço fixado por meio de um overlay temporário do Go. Ambos entregam
uma decisão em JSON válido, mas falta um byte declarado no Content-Length.
A leitura incompleta resulta em 502 e a espera excessiva em 504. Nenhum
dos casos cria pagamento, repete a autorização ao reutilizar a chave ou
gera notificação. Consulte os [limites de 64 KiB](http-boundaries.md) para
corpos completos com tamanho excessivo.
