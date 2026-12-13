<a id="overview"></a>
# Cenários de pagamento propostos

Comece pelo [P01](../../acceptance/features/authorization.feature). Siga
`create-payment` na [configuração proposta](../../acceptance/stepport.yaml)
até `POST /payments`. A [requisição](../../acceptance/fixtures/requests/payment.json)
usa a menor unidade da moeda (1250 representa R$ 12,50).
A [resposta](../../acceptance/fixtures/responses/payment-created.json)
verifica cliente, valor e decisão e aceita um UUID gerado.
A última asserção conta as chamadas ao banco independentemente da resposta.

<a id="contract"></a>
## O que o Playground precisa oferecer

Os resultados abaixo são propostas para a [revisão do contrato](https://github.com/stepport/stepport-playground/issues/2).
Cada `@Pnn` identifica um cenário. A tag herdada `@needs-…` indica o grupo
abaixo. Consulte o Background e os steps Given para a preparação e os steps
Then para os resultados observáveis. Execute cada exemplo com dados e histórico
de mocks isolados. Ative o envio de notificações só em P14–P15. Use uma revisão
fixa do Playground quando for possível executar os testes de aceitação.

| Feature | Cenários e resultados esperados | Dependência do Playground |
|---|---|---|
| [Autorização](../../acceptance/features/authorization.feature) | P01 autorizar, P02 registrar recusa, P03 rejeitar cliente desconhecido antes da cobrança, P04 propagar correlação e identidade | [Chamadas ao cliente e ao banco](https://github.com/stepport/stepport-playground/issues/4) |
| [Validação](../../acceptance/features/validation.feature) | P05 rejeitar valor zero, P06 exigir correlação, P07 exigir credenciais antes de chamar dependências | [Validação da entrada](https://github.com/stepport/stepport-playground/issues/4) |
| [Idempotência](../../acceptance/features/idempotency.feature) | P08 devolver o resultado original, P09 rejeitar outro valor com a mesma chave | [Armazenamento isolado de chaves](https://github.com/stepport/stepport-playground/issues/6) |
| [Resiliência](../../acceptance/features/resilience.feature) | P10 recuperar na segunda tentativa, P11 parar após duas consultas, P12 esgotar o prazo do banco, P13 rejeitar JSON malformado | [Tratamento de falhas](https://github.com/stepport/stepport-playground/issues/7) |
| [Notificações](../../acceptance/features/notifications.feature) | P14 notificar após autorização, P15 observar ausência de notificações após recusa | [Envio assíncrono](https://github.com/stepport/stepport-playground/issues/7) |
| [Ciclo de vida](../../acceptance/features/lifecycle.feature) | P16 consultar por ID, P17 filtrar por status repetido, P18 persistir alteração, P19 impedir segundo estorno, P20 excluir e confirmar ausência | [Operações sobre o recurso](https://github.com/stepport/stepport-playground/issues/6) |
| [Transporte](../../acceptance/features/transport.feature) | P21 enviar e receber um cookie, P22 inspecionar redirecionamento, P23 segui-lo até o health check, P24 preservar texto XML | [Rotas exclusivas para testes](https://github.com/stepport/stepport-playground/issues/6) |
| [Diagnósticos](../../acceptance/features/diagnostics.feature) | P25 falhar antes do envio, P26 localizar divergência, P27 ocultar token | P25 dispensa o serviço. P26–P27 usam [criação e autenticação](https://github.com/stepport/stepport-playground/issues/4). |

Uma recusa cria um registro de pagamento, por isso P02 espera 201 com `DECLINED`.
P03 não cria registro. Repita o GET de cliente uma vez em caso de 503. Não
repita automaticamente o POST ao banco. Em P12, limite a espera pelo banco a
500 ms, abaixo do atraso do mock de 2 s e do limite do cliente de 5 s.
Verifique chamadas tardias ao banco de forma independente quando o serviço
concluir as tarefas pendentes.

<a id="diagnostics"></a>
## Falhas esperadas

Separe `@expected-failure` da suíte de sucesso. O futuro executor deverá
verificar de forma independente o step exato da falha e os
[campos esperados do diagnóstico](../../spec/diagnostics.json).
Uma falha anterior ou um sucesso inesperado reprova o teste.
Em P25, mantenha `requests/absent.json` ausente de propósito. Em P27, injete
o token inválido sintético do caso de teste e verifique todas as saídas,
inclusive logs e relatórios, para detectar vazamentos. Mantenha credenciais
reais fora das fixtures.
