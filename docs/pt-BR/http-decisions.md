<a id="overview"></a>
# Quais steps HTTP ensinar primeiro?

Comece com a [verificação de saúde em três steps](learn-http.md#health).
Envie uma requisição, verifique o status e compare o corpo inteiro. Em seguida,
use P01 e P16 para ensinar a criar um pagamento, conferir uma chamada ao banco
e confirmar a identidade do pagamento consultado. Um UUID válido pode
pertencer a outro pagamento.

Mantenha todos os steps atuais. **Nenhum é candidato à descontinuação**
com base nas [seis tarefas](author-review.md#counts) e nas
[verificações de compatibilidade](http-compatibility.md#controls).
Cinco tarefas mantiveram o tamanho. P49 usa oito linhas a mais para destacar
as leituras e as verificações repetidas. Não houve sessões com autores para
medir o efeito no tempo de aprendizado ou de correção.

<a id="choices"></a>
## Escolha pela evidência necessária

| Pergunta | Caminho recomendado | Conveniência ou limite |
|---|---|---|
| O corpo está vazio? | Use `empty` para ausência de conteúdo e `0 bytes` para um limite numérico. Mantenha ambos. | Um espaço faz ambos falharem. [Os diagnósticos diferem](http-equivalence.md#response). O tamanho não comprova o conteúdo. |
| A resposta terminou a tempo? | Use `within` para um tempo total positivo. Escolha a fase de conclusão para limite zero ou mínimo. | Mantenha ambos. Uma tentativa com falha pode ter duração e nenhuma resposta. Separe o tempo até os cabeçalhos, o primeiro byte e a leitura do corpo. |
| Quantas chamadas ocorreram? | Use [contagem numérica](http-observations.md#counts) para uma coluna de Examples. | Mantenha as formas naturais para zero, uma e N vezes (N ≥ 2) nas contagens fixas. Todas fazem uma observação do mock ativo. |
| Ainda pode chegar outra chamada? | Use uma [janela](http-observations.md#windows) para silêncio, contagem exata ou máxima. Use um mínimo para verificar progresso. | Rejeite a troca pela leitura imediata em P14. O mínimo pode passar antes do fim. A espera pela chegada pode repetir uma leitura com erro. Observe outras rotas no provedor. |
| Qual relógio e quais bytes importam? | Meça [tempo de serviço e intervalo](http-measurements.md#provider) em tentativas ordenadas. Para bytes, use a requisição capturada ou o corpo selecionado. | O intervalo parte do início anterior. Preserve milissegundos inteiros e limites inclusivos. A falta de evidência não comprova zero. |
| Qual resultado está ativo? | Verifique o [status por nome](http-client.md#selection) para preservar a seleção. Selecione explicitamente para conferir um campo ou corpo. | Mantenha [capturas](http-captures.md) para reutilização. Um download completo tem cabeçalhos e contagem de bytes codificados ou decodificados próprios. Mantenha o limite de transferência e uma verificação independente do resumo criptográfico. |
| Este step avança o stream? | Ensine a [leitura com verificações separadas](http-streams.md#current) para SSE. Confira novamente o evento atual depois de outra ação. | Mantenha o step combinado para uma leitura com tipo e ID. Exija IDs em ordem, estados e fim do stream. Rejeite conferir apenas o último estado. |

Consulte as [sete famílias de medições](http-equivalence.md#families)
para ver limites e categorias de falha.

<a id="pilots"></a>
## Mantenha os experimentos fora do catálogo público

| Candidato | Decisão e motivo |
|---|---|
| [Tentativas concluídas](pilot-attempts.md#comparison) | **Experimental.** P10 cai de sete linhas para quatro. P11 sobe de três para quatro. Experimente apenas com histórico completo e estável, em ordem consecutiva a partir de 1. Uma única leitura pode perder uma substituição ou chamada tardia. Mantenha visíveis a contagem, a ordem e os limites de tempo. |
| [Tabela de resposta](pilot-responses.md#payment) | **Rejeitada como substituta geral.** Cinco verificações passam a ocupar sete linhas. Ambas as versões deixam passar uma troca de moeda. Prefira verificações individuais com a fixture atual do corpo. |
| [Arquivo de resposta](pilot-responses.md#receipts) | **Experimental.** Mantenha o outline atual dos recibos. Reavalie o arquivo se cenários independentes repetirem o mesmo contrato e os autores conseguirem localizar uma falha nele. |
| [Todas as requisições](pilot-captures.md#every) | **Recomenda-se a fixture atual** para verificações idênticas em um histórico estável e não vazio. P10 cai de onze linhas para oito. Mantenha a contagem e as respostas numeradas. Rejeite a troca em um histórico que muda. |
| [Capturas múltiplas](pilot-captures.md#capture) | **Experimental.** P29 sobe de duas linhas para quatro. Uma leitura salva um objeto de forma atômica. Steps separados podem preservar um valor anterior se o seguinte falhar. Mantenha capturas individuais até esclarecer o comportamento desejado para gravações e duplicatas. |

<a id="examples"></a>
## Mude uma decisão por vez

Use a preparação dos cenários indicados. Em cada par, o trecho original
vem primeiro e a alternativa em seguida. Escolha a versão adequada à
próxima verificação.

Para [uma chamada ao banco](../../acceptance/features/pages.feature),
use a segunda forma se quiser variar a quantidade entre linhas.

```gherkin
And the HTTP mock "authorize-payment" should have been called once
```

```gherkin
And the HTTP mock "authorize-payment" call count should equal 1
```

Após a [consulta repetida em P71](../../acceptance/features/reports.feature),
a primeira versão seleciona o POST. A segunda preserva o GET final, por isso
a próxima verificação espera 200. Mantenha a seleção explícita quando o
campo seguinte pertencer ao POST. O P71 completo usa as duas formas.
Ele confere COMPLETED no GET antes de selecionar o POST para verificar PENDING.

```gherkin
When I select the HTTP response for "submission"
Then the HTTP response status should be 202
```

```gherkin
Then the HTTP response status for "submission" should be 202
And the HTTP response status should be 200
```

Para o [primeiro evento](../../acceptance/features/streams.feature), troque
o step combinado por uma leitura e duas verificações. Para conferir o
mesmo evento de novo, repita apenas as verificações.

```gherkin
Then HTTP stream "progress" should deliver event "payment" with ID "${customerId}-1"
```

```gherkin
When I read the next SSE event from HTTP stream "progress"
Then HTTP stream "progress" event type should equal "payment"
And HTTP stream "progress" event ID should equal "${customerId}-1"
```

<a id="rollback"></a>
## Verifique e desfaça uma mudança

Guarde juntos a feature original, as fixtures e a revisão fixada do módulo.
Compare as versões em execuções limpas separadas com o mesmo defeito,
contagem de requisições, seleção, janela de observação e relatórios.
Restaure os arquivos e a revisão originais em conjunto se a cobertura,
os efeitos ou os diagnósticos mudarem de modo inesperado. Nunca reenvie
um pagamento para conferir uma asserção nem encurte a janela para ganhar tempo.

Antes de propor uma remoção, demonstre um caminho equivalente com suporte
e diagnósticos claros, colete [relatos de autores](author-review.md#sessions)
e avalie a compatibilidade e o impacto no SemVer em decisão separada.
Quem está começando consegue prever o fim de P14? Quem já usa o framework
encontra uma linha de tentativa incorreta mais rápido? Essas perguntas
seguem abertas. Esta revisão não autoriza remoção, lançamento nem publicação.
