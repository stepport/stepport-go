<a id="overview"></a>
# Revise a proposta de contrato do RabbitMQ

Um segundo evento de pagamento pode passar despercebido depois que o
primeiro satisfaz a verificação? O broker pode aceitar um comando de estorno
que a aplicação nunca processa? Cada pergunta exige evidências diferentes.

Esta proposta de AMQP 0-9-1 **não acrescenta steps executáveis**. Revise os
[exemplos portáveis](../../spec/rabbitmq-review.json) com as asserções Go
atuais. Na raiz do repositório, execute o teste offline.

```sh
go test -count=1 -run '^TestRabbitMQReview$' .
```

O [teste](../../rabbitmq_contract_test.go) verifica comparações tipadas, um
ID de pagamento compartilhado entre mensagens e contagens sobre sequências
de entregas registradas. Dispensa o broker. O [contrato do Playground](https://github.com/stepport/stepport-playground/issues/64)
define as evidências independentes de HTTP e mensageria.

<a id="registration"></a>
## Decida o que um cenário pode fazer

Registre a extensão opcional uma vez por suíte Go. Uma suíte de leitura
pode observar eventos sem permissão para enviar comandos. Mantenha o
registro independente da aplicação e da redação dos futuros steps.

| Responsável | Decisão |
|---|---|
| Suíte | Define a conexão, as credenciais restritas ao ambiente, a exchange, a chave de vínculo, o formato do corpo, os limites e os prazos. Registra nomes sensíveis a maiúsculas e minúsculas. Autoriza a publicação separadamente por destino, com rota fixa e lista de propriedades e headers permitidos. |
| Feature | Seleciona um observador ou destino registrado. Fornece expectativas, valores tipados, [fixtures ou templates](resources.md) e um intervalo limitado. Usa um valor salvo em outro step. |
| Responsável pelo ambiente | Cria o virtual host isolado, as filas do serviço e as rotas. Limita o acesso do observador às próprias filas e aos vínculos necessários para eventos. Verifica o roteamento da aplicação de forma independente. |

Por exemplo, vincule `authorizations` a `payment.events` com a chave
`payment.authorized.v1`. Só as suítes que exercitam um consumidor também
registram `refunds` para `payment.commands` com a chave `payment.refund.v1`.
Antes de abrir qualquer conexão, rejeite definições duplicadas, nomes
desconhecidos, envios sem permissão, limites inválidos e tentativas de
fornecer URLs, credenciais, comandos de fila ou topologia arbitrária na
feature. Valide os valores dinâmicos antes do envio. Só uma fixture de
teste autorizada separadamente pode usar um esquema de negócio sem
suporte para exercitar a rejeição. Todo envio deve respeitar as regras
de registro e tamanho.

Estabeleça prazos finitos para preparação, observação, envio e limpeza.
Para um teste pequeno, permita 32 entregas, 64 KiB por corpo e 1 MiB no
total, incluindo os metadados retidos. São limites de exemplo. Considere
todas as entregas armazenadas, inclusive o tráfego alheio ao caso. Falhe
se exceder os limites, sem descartar parte do histórico silenciosamente.
Limite a decodificação e rejeite JSON inválido.

<a id="observe"></a>
## Inicie a observação antes da ação

1. Abra um canal dedicado e uma fila exclusiva com nome gerado pelo servidor
   no escopo da execução. Vincule a fila e inicie o consumidor. Aguarde
   a confirmação do registro antes da ação HTTP. A conexão por si só é
   insuficiente.
2. Guarde cópias imutáveis com instantes de chegada medidos por um relógio
   monotônico desde a confirmação. Isole o estado por cenário e observador.
   Tarefas em segundo plano não devem acessar as variáveis do cenário.
   Nunca consuma, expurgue ou confirme mensagens das filas da aplicação.
   Nunca vincule um observador a uma rota de comandos.
3. Execute a ação uma vez. Nas [esperas](assertions.md#wait), consulte
   apenas as cópias. Conte cada entrega do escopo escolhido, inclusive IDs
   repetidos e chegadas anteriores à resposta HTTP. Confira o conteúdo
   separadamente para que outra correlação não esconda uma entrega extra.
   Cada vínculo só revela o tráfego que recebe. Verifique rotas ausentes
   de forma independente.

A **espera por uma entrega** pode terminar no primeiro resultado que
satisfaz a expectativa. Ela não comprova a contagem final. Para provar
**contagem exata ou ausência**, observe todo o intervalo a partir da
confirmação, incluindo o início e excluindo o fim. Os exemplos usam
2000 ms. Se o prazo do chamador vencer antes, respeite esse limite.

| Chegadas em ms | Expectativa | Decisão |
|---|---|---|
| 0 | Uma | Sucesso após 2000 ms se a observação continuou íntegra |
| 40 e 1999 | Uma | Falha na segunda entrega, mesmo com IDs idênticos |
| 40 e 2000 | Uma | Só a primeira pertence a esse intervalo |
| Nenhuma | Zero ou uma | Após o intervalo completo, zero passa e uma fica faltando |
| Nenhuma antes da desconexão em 800 | Zero | Evidência incompleta. Não é possível comprovar ausência |

Prazo mais curto, cancelamento, perda do consumidor, lacuna na reconexão
ou estouro do histórico invalidam uma observação pendente. Uma falha do
observador nunca comprova ausência. A conclusão vale apenas para o
intervalo medido.

<a id="select"></a>
## Verifique uma entrega e capture um valor

Compare a exchange, a chave de roteamento, as propriedades AMQP, os
headers tipados da aplicação e o corpo JSON **na mesma entrega**. Nos
exemplos normalizados, apenas `body` representa o corpo JSON. Os objetos
dos headers indicam os tipos AMQP. Compare números JSON de forma exata
e diferencie campos ausentes, valores nulos e strings.

| Exemplo | Evidência necessária | Controle de falha |
|---|---|---|
| `authorization` | Compare `properties.correlationId` com a correlação HTTP original `auth-01`, o header `schemaVersion` com o inteiro 1 do tipo int32 e o corpo com o ID do pagamento retornado, 1250 centavos de BRL e `AUTHORIZED`. | A correlação da repetição, um header int64 ou o valor em texto causam falha. |
| `refund` | Use o `paymentId` verificado no corpo do comando com um novo ID de mensagem e uma correlação própria. | Reutilizar o ID do evento ou enviar à exchange de eventos causa falha. |
| `stock` | Em `warehouse.events`, a propriedade `correlationId` vale `batch-42`. O header de mesmo nome contém `import-8`. | Usar o header no lugar da propriedade ou arredondar a revisão 9007199254740993 causa falha. |

A captura exige exatamente uma entrega verificada e um valor selecionado.
Se várias entregas já satisfizerem a verificação quando ela passar, o
recebimento fica comprovado, mas nenhuma entrega é selecionada. Chegadas
posteriores não substituem uma seleção já feita. Use uma contagem durante
todo o intervalo para detectar essas duplicatas.
Resolva uma propriedade, um header tipado ou um [caminho JSON](assertions.md)
a partir da cópia imutável, sem nova leitura. Por exemplo, use
`$.body.paymentId` em `GET /payments/{id}` e compare com o resultado HTTP
original. Rejeite valores ambíguos, ausentes, nulos ou sem suporte sem
alterar uma variável existente. Limpe a seleção antes de cada nova
verificação naquele observador, em caso de perda de evidência e ao final
do cenário. Uma falha não permite reutilizar o resultado anterior.
As variáveis já salvas continuam válidas durante o cenário.

<a id="send"></a>
## Separe publicação de processamento

Envie uma vez por ação explícita. Combine devoluções com `mandatory` e
[confirmações de publicação](https://www.rabbitmq.com/docs/confirms)
sob um único prazo. Uma devolução indica falta de rota mesmo com uma
confirmação positiva. Informe a confirmação negativa separadamente.
O cancelamento antes do envio impede a publicação. A perda da confirmação
após o envio deixa o resultado incerto. Nunca republique automaticamente.

| Pergunta | Verificação independente |
|---|---|
| O estorno foi aplicado? | Repita apenas a consulta HTTP até obter `REFUNDED`. Confira uma transição aplicada no histórico restrito do serviço e nenhuma chamada extra ao cliente ou ao banco. A confirmação da publicação por si só não comprova o processamento. |
| Houve reentrega do comando? | Após o efeito, interrompa o consumidor antes da confirmação. Exija um envio, duas tentativas do consumidor com o mesmo ID, a segunda marcada como reentrega, e uma transição. Compare com dois envios explícitos. O indicador do próprio observador só descreve a sua cópia. |
| O comando inválido foi rejeitado? | Confira zero efeitos. Na exchange de mensagens rejeitadas, verifique a identidade original e a [entrada de rejeição](https://www.rabbitmq.com/docs/dlx) da fila `payment.refunds` com motivo `rejected`. A contagem mede os encaminhamentos por rejeição. Use o ambiente de teste do serviço para confirmar de forma independente a chegada a `payment.refunds.dead`. |

<a id="compatibility"></a>
## Encerre com segurança e preserve as suítes atuais

Registre a limpeza a cada recurso adquirido, inclusive em caso de preparação
parcial. Em sucesso, falha ou cancelamento, pare as tarefas e feche os
recursos próprios em ordem inversa com um prazo finito independente.
Preserve a falha original junto com erros de limpeza. Informe só nomes
seguros, contagens, tempo decorrido e categorias de falha. Omita strings
de conexão, credenciais, headers brutos, corpos e valores capturados dos
erros, da saída da CLI e do JUnit.

Preserve os registros e tipos públicos Go da [v0.7.0](release-notes.md),
os 99 steps integrados e as 12 [formas de persistência](persistence.md)
opcionais. Mantenha clientes AMQP fora do Core, das suítes que usam apenas
HTTP e da CLI padrão. A proposta preserva o catálogo, os snippets, a
configuração, o modo de execução e a revisão fixada do serviço. A CLI
atual não executa esses exemplos.
