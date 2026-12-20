<a id="overview"></a>
# Compare a escrita de testes HTTP com a v0.5.0

Uma pessoa que acabou de chegar consegue detectar uma duplicata sem ler o catálogo inteiro?
Use as mesmas tarefas e os mesmos defeitos nas duas versões. [Copie a planilha de comparação](../../examples/http-comparison.csv)
para um diretório local. As seis linhas do conjunto de referência descrevem os exemplos originais.
As linhas de sessão são modelos em branco. **Ainda não houve participantes observados (n = 0).**
Não há tempos medidos de aprendizado ou correção nem taxas de aprovação com defeito.

<a id="release"></a>
## Reproduza o ambiente de referência

Faça a [instalação em um módulo novo](getting-started.md#consumer). Confira a CLI com
`go version -m` e a biblioteca com `go list -m` nesse módulo. A execução de referência
usou Go 1.26.12 em Linux e Windows com Godog v0.16.0, sem substituição local.

- [StepPort Go v0.5.0](https://github.com/stepport/stepport-go/releases/tag/v0.5.0) · `a35756e48c8e501871bedfdd561464ed7b9501c3`
- `github.com/stepport/stepport-go` · `github.com/stepport/stepport-go/cmd/stepport`
- Soma de verificação do módulo nas duas instalações · `h1:xz3bCzudP6xqrjr2/VAY/uKMC2ZLBlBVO6RoaE+O8q0=`
- [Playground](https://github.com/stepport/stepport-playground/tree/32356f1fb97abb5fa043a48d43616f5cdcfe7830) · `32356f1fb97abb5fa043a48d43616f5cdcfe7830` · WireMock 3.13.2-3

Na raiz do **checkout atual**, use Git e Python 3.12. Se faltar a tag, execute
`git fetch origin tag v0.5.0` uma vez. Use um dos blocos abaixo. Pule as duas primeiras
linhas se as dependências Python do projeto já estiverem instaladas.

```sh
python3 -m venv .venv
.venv/bin/python -m pip install --only-binary=:all: --require-hashes -r scripts/requirements.txt
.venv/bin/python -B scripts/measure_http_baseline.py
```

```powershell
python -m venv .venv
.venv\Scripts\python.exe -m pip install --only-binary=:all: --require-hashes -r scripts/requirements.txt
.venv\Scripts\python.exe -B scripts/measure_http_baseline.py
```

Após a preparação, a [medição](../../scripts/measure_http_baseline.py) funciona offline.
Ela lê um arquivo Git em memória e confere o commit. Se a tag estiver ausente ou apontar
para outro commit, a medição para. O script preserva o checkout, dispensa Docker e não envia telemetria.

<a id="counts"></a>
## Interprete as contagens

Compile o Gherkin da tag. Inclua o Background uma vez por cenário. Um step com tabela
ou Doc String conta uma vez. Use a gramática da tag e conte IDs distintos independentemente
dos valores dos argumentos. Exclua dos totais HTTP o exemplo de saúde e a repetição de P01.

| Amostra | Cenários | Steps | IDs distintos |
|---|---:|---:|---:|
| HTTP sem falhas intencionais | 72 | 889 | 93 |
| Falhas intencionais P25–P27 | 3 | 11 | 6 |
| Total HTTP | 75 | 900 | 93 |
| PostgreSQL P30 e Redis P31 opcionais, em separado | 2 | 48 | 12 |

Na primeira linha, a mediana por cenário é de 10 steps e 8 IDs distintos. Ordene os
IDs por frequência e desfaça empates em ordem alfabética. Os dez primeiros somam
569 das 889 ocorrências e cobrem sete cenários inteiros como estão escritos.
Esses números descrevem a suíte. A frequência de uso por equipes reais continua desconhecida.

Para reproduzir a execução, rode `python3 scripts/run_payment.py` em um **checkout limpo
e separado da v0.5.0** com os [pré-requisitos de pagamento](payments.md#run). Verificamos
75 cenários HTTP em 76 execuções, incluindo a repetição de P01. O executor exige as
[falhas esperadas](../../spec/diagnostics.json) de P25 (fixture ausente, nenhum envio),
P26 (valor incorreto) e P27 (401 em vez de 201, um envio, token oculto).
Uma falha genérica é insuficiente. A [receita curta](learn-http.md#retry) é um exemplo
didático posterior. Seus 13 steps omitem algumas verificações de P10 e ficam fora desta medição.

<a id="tasks"></a>
## Aplique as mesmas seis tarefas aos dois grupos

Use apenas dados sintéticos. Prepare uma cópia de trabalho isolada por tentativa.
Forneça configurações e fixtures idênticas. Remova a solução do cenário em estudo
e guarde a referência com quem conduz a sessão. Para o diagnóstico, entregue o caso
com falha. Altere um comportamento do serviço ou mock por vez em uma simulação privada
ou nos registros de entrada. Preserve a suíte original. Confirme o defeito de forma
independente antes de avaliar o resultado.

| Tarefa e referência | Resultado correto | Defeito que o teste precisa detectar |
|---|---|---|
| Saúde · [3 steps](../../examples/http/features/health.feature) | GET retorna 200 e o corpo indica UP. | Retorne 200 com DOWN. Conferir só o status deixa o defeito passar. |
| Pagamento · [P01](../../acceptance/features/authorization.feature) e [P16](../../acceptance/features/lifecycle.feature) | Autorize uma vez e consulte o pagamento criado em P16 pelo ID capturado. Cada cenário tem sua própria preparação. | Retorne outro ID válido no GET. Confira o ID mesmo se o corpo satisfizer o modelo. |
| Diagnóstico · [P27](../../acceptance/features/diagnostics.feature) | Identifique o 401 e restaure a autorização válida para obter 201. Nunca mostre o token. | Substitua o valor de Bearer por um token sintético inválido. Mantenha o status esperado em 201. |
| Nova tentativa · [P10](../../acceptance/features/resilience.feature) | Duas consultas em ordem, 503 e depois 200, mesma correlação e uma chamada ao banco. | Troque a correlação apenas na segunda consulta. As contagens e o status final continuam corretos. |
| Duplicata · [P14](../../acceptance/features/notifications.feature) | Repita a mesma chave, preserve o ID do pagamento e exija exatamente uma notificação durante toda a janela de dois segundos. | Entregue outra notificação para o mesmo pagamento com um novo ID de evento 1,8 segundo após a resposta à repetição. Uma leitura imediata pode não detectar a duplicata. |
| Stream · [P49](../../acceptance/features/streams.feature) | Observe PENDING antes da liberação, depois PROCESSING e AUTHORIZED, com três IDs na ordem e fim do stream. | Omita o evento intermediário, preservando o status final. Inspecionar o mesmo registro duas vezes não deve avançar a leitura. |

Para P14, inicie um observador independente antes da repetição. Mantenha-o ativo por
pelo menos dois segundos após a resposta à repetição, mesmo se o teste terminar antes.
Só avalie o defeito se o observador confirmar as duas entregas para o mesmo pagamento.

Na planilha, `service_commit` registra a revisão do Playground fixada na suíte. O teste
de saúde usa um servidor local. O [receptor original de P27](../../acceptance/diagnostics_test.go)
sempre devolve 401 e não permite demonstrar uma correção. Para o exercício de correção,
use uma cópia privada de P01 contra o Playground isolado. Insira a tabela de headers
de P27 antes do POST e defina `INVALID_TOKEN` com um valor sintético diferente do token
de teste. Forneça aos dois grupos a observação sem dados sensíveis “esperado 201,
recebido 401”. A CLI v0.5.0 identifica apenas o step que falhou. Remover a substituição
restaura a autorização configurada. Preserve o P27 da tag.

<a id="record"></a>
## Registre e compare as sessões

1. Copie as doze linhas `session` para cada participante anônimo. Use um código local
   aleatório, nível de experiência, ordem, revisão exata da variante e SHA do serviço.
   Alterne a versão inicial. Mantenha iguais a máquina, o tempo disponível, o estado
   inicial, a ajuda permitida e os defeitos de controle. Entregue ao grupo de referência
   os guias da tag. Prepare as dependências antes de cronometrar.
2. Comece quando a pessoa receber a tarefa. Registre em `first_pass_s` os segundos até
   a primeira execução correta sem defeito. Em `repair_s`, conte da primeira falha à
   primeira correção verificada. Em P27 comece pela divergência. Conte cada consulta
   deliberada à documentação e cada edição seguida de nova execução após um erro.
   Registre o fim do tempo ou o abandono em `outcome`. Deixe em branco o que não observou.
3. Conte steps e IDs distintos como acima. Para P01 e P16, combine os cenários e faça
   a união dos IDs. Conte separadamente as linhas não vazias das features e fixtures,
   incluindo tabelas. Conte cada arquivo compartilhado uma vez. Preserve as seis linhas
   `corpus`.
4. Registre 1 ou 0 para sucesso sem defeito, detecção do defeito pelo motivo esperado e
   `false_pass` (1 quando um defeito conhecido passa). Outra falha torna o resultado
   inconclusivo. Informe tentativas e conclusões por tarefa, variante e experiência,
   medianas de tempos e consultas e aprovações indevidas sobre tentativas válidas com
   defeito. Mostre também falhas e dados ausentes. Compare o esforço junto com a cobertura.
   Guarde os registros localmente e omita identidades, requisições brutas e credenciais.
