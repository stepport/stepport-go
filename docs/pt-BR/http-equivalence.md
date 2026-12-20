<a id="overview"></a>
# Quando uma verificação HTTP pode substituir outra?

Compare primeiro o resultado selecionado, o período de observação e a
quantidade de chamadas. Mesmo quando duas verificações passam e falham nos
mesmos casos, mudar a [categoria do diagnóstico](run.md#details) pode
afetar um relatório.

Execute os [pares de entradas](../../spec/http-equivalence.json) e os casos
dos pilotos a partir da raiz do repositório, sem o serviço de pagamentos.

```sh
go test -count=1 -run 'Equivalence|Pilot' ./httpclient ./httpmock
```

Os [testes do cliente](../../httpclient/equivalence_test.go) executam cada
forma em um cenário Godog separado. Eles selecionam uma resposta anterior
mesmo com outra mais recente disponível. Nas entradas, o status 0 indica
ausência de seleção. Os [testes de mock](../../httpmock/equivalence_test.go)
reiniciam o relógio e o histórico a cada verificação. Cada amostra indica
quantas chamadas estavam visíveis naquela leitura. O valor −1 provoca uma
falha transitória de leitura. Essas comparações dispensam requisições à aplicação.

<a id="response"></a>
## Compare dois pares na mesma resposta

Leia cada trecho após `Then the HTTP response`. Use uma resposta concluída,
com o corpo em memória, inclusive no caso de um 503. Sem ela, as quatro
verificações com entradas válidas falham com `selection`.

| Par | Comportamento comum | Contraexemplo |
|---|---|---|
| `body should be empty` e `body should be 0 bytes` | Mesmo resultado. Ambas exigem zero bytes lidos. | Um espaço faz ambas falharem. A primeira tem a categoria genérica `step`. A segunda informa `mismatch`, com 0 byte esperado e 1 byte observado. |
| `time should be within "5ms"` e `time for "completion" should be at most "5ms"` | Mesmo resultado e mesma comparação para qualquer duração literal positiva de Go. Ambas medem do envio até o fim da leitura do corpo. Exatamente 5 ms passam. Um ns a mais produz `mismatch` em ns. | Só a fase aceita `"0s"`. Uma amostra de zero passa e uma de 1 ns falha. A forma de tempo total rejeita esse limite na validação estrita e falha com `step` em tempo de execução. |

Use os dois pares sem argumentos extras. A CLI rejeita uma tabela adicional
com `argument`. No Godog nativo, as verificações de corpo vazio e de tempo
total ignoram a tabela adicional do teste negativo. As de bytes e de fase
a rejeitam. Exclua entradas malformadas de qualquer substituição.

<a id="families"></a>
## Compare as sete famílias de medidas

Todos os [limites](http-observations.md#counts) incluem a igualdade.
Um valor medido fora do limite produz `mismatch`. A ausência de evidência
não comprova um zero.

| Família | Entradas e seleção | Limite da substituição |
|---|---|---|
| Contagem imediata | Uma consulta ao histórico de um mock desde a ativação. A igualdade numérica aceita qualquer contagem não negativa. | Equivale às formas por extenso para zero, uma ou N chamadas (N ≥ 2). Chamadas posteriores escapam a todas. |
| Contagem em janela | Mesmo escopo, duração positiva desde o início do step. A igualdade e o máximo precisam da leitura final para passar. O excesso falha de imediato. O mínimo pode passar na primeira leitura, até para zero. | A ausência de chamadas equivale ao máximo zero com histórico completo. A espera pela chegada pode repetir uma leitura após erro transitório. O mínimo na janela falha nessa leitura. |
| [Bytes do corpo](http-measurements.md#client) | Valor exato, mínimo ou máximo de 0 a 2⁶³−1. Use a resposta selecionada (até 1 MiB) ou uma tentativa ordenada do mock a partir da primeira. | O tamanho declarado pode diferir dos bytes lidos. A falta da captura da requisição produz `unavailable` mesmo para zero. |
| [Download](http-downloads.md#limits) | Tamanho exato codificado ou decodificado do último download concluído. Os limites de transferência vão de 0 a 64 MiB. | `within` limita um novo GET. A verificação de tamanho consulta a medição existente. A decodificação automática pode deixar o tamanho codificado indisponível (`unavailable`). |
| Tempo total | Limite superior positivo na resposta selecionada ou na tentativa explícita atual. | Uma tentativa com timeout pode respeitar o limite e deixar o cenário sem resposta concluída (`selection`). |
| Fase da resposta | Mínimo ou máximo não negativo em uma resposta selecionada. | A leitura do corpo começa após os cabeçalhos finais. A conclusão inclui o tempo até os cabeçalhos. Um corpo vazio não tem primeiro byte (`unavailable`). |
| [Tempo de serviço e intervalo](http-measurements.md#provider) | Milissegundos inteiros não negativos no relógio de um provedor. O serviço exige uma tentativa concluída. O intervalo exige inícios consecutivos a partir da segunda tentativa. | Um serviço de 123 ms e um intervalo de 159 ms entre inícios deixam 36 ms após a resposta. Uma tentativa ausente produz `selection`. Ordem ambígua ou inícios simultâneos na medição do intervalo produzem `unavailable`. |

Se o histórico mostrar 1, 1 e 2 chamadas em 0, 50 e 100 ms, a contagem
imediata de uma chamada e o mínimo de uma passam na primeira leitura.
A igualdade e o máximo de uma falham na leitura final. Uma queda de 1
para 0 faz a janela falhar por perda de evidência (`step`). Confira as
[outras rotas](http-observations.md#scope) separadamente. Veja os limites
individuais nos [casos de medição](../../spec/http-measurements.json).

<a id="pilots"></a>
## Classifique os três pilotos

Essas alternativas só rodam nos testes. Os pares de casos comparam as
mesmas observações. O mesmo resultado por si só não garante as mesmas
gravações, leituras ou informações de falha.

| Piloto e pares de entradas | Quando os resultados coincidem | Contraexemplo e falha |
|---|---|---|
| [Tentativas](pilot-attempts.md) · [18 casos](../../spec/pilots/attempts.json) | Contagem, status e limites opcionais de tempo de P10 em histórico completo e estável. Uma linha consecutiva por chamada concluída, a partir de 1. | Uma única leitura deixa passar duplicatas posteriores. Uma quantidade incorreta de linhas gera erro genérico. Um limite violado mantém `mismatch` e identifica linha, tentativa e coluna. |
| [Resposta](pilot-responses.md) · [15 casos](../../spec/pilots/response.json) | Mesma resposta selecionada e de 1 a 32 verificações com valores literais, na tabela ou em arquivo. Verificações de campos exigem JSON. | A primeira linha que falha gera erro genérico com a propriedade. Ambas as listas deixam passar a mudança de BRL para USD que a fixture completa detecta. |
| [Requisições e capturas](pilot-captures.md) · [casos](../../spec/pilots/captures.json) | P10 compara cada requisição com uma fixture em histórico estável e não vazio. Mantenha a contagem e a ordem. P29 exige exatamente uma requisição correspondente e um valor por seletor. | Substituir a segunda requisição após oito leituras escapa ao bloco mais curto de P10. P29 salva um objeto de forma atômica. Se a linha 2 falhar, a tabela indica a linha e não salva nada. As capturas separadas já salvaram o cabeçalho. Uma duplicata após a leitura única da tabela pode passar despercebida. |
