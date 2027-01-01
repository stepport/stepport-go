<a id="overview"></a>
# Avalie uma verificação pontual no Amazon S3

**A validação na AWS está pendente.** A [issue #191](https://github.com/stepport/stepport-go/issues/191)
não autoriza acesso à AWS nem despesas. A [suíte local](s3.md#run)
verifica requisições assinadas, conteúdo dos relatórios, isolamento e
falhas simuladas. Ela não comprova como a AWS avalia políticas, roteia
conexões TLS regionais, trata sessões expiradas, executa operações
condicionais, cobra pelo uso ou remove objetos persistentes.

O [publicador do Playground](https://github.com/stepport/stepport-playground/blob/b55818ba2bd4fd8704023e6671e9e5bac90f88ea/internal/payments/s3.go)
aceita apenas a simulação local e a identidade sintética. O
[leitor do StepPort](../../internal/s3reader/reader.go) envia bucket e chave
sem indicar o proprietário esperado. Nunca aponte o perfil do Compose para a AWS.
Para uma execução real, os adaptadores da aplicação e da suíte precisam
de revisão separada e devem aplicar os controles abaixo, inclusive a
verificação do proprietário em **cada** chamada ao S3. Até que estejam prontos e
o proprietário aprove a execução, encerre após as verificações locais.

<a id="offline"></a>
## Ensaie localmente

Na raiz do repositório, execute estas verificações sem credenciais da AWS.

```sh
python3 -B scripts/check_s3_plan.py
python3 -B scripts/check_s3_plan.py --rehearse
python3 -B -m unittest discover -s scripts -p 'test_*s3*.py'
go test -count=1 -run '^Test(Registration|ScopedAbsence|ReaderFailureAndCleanup|SDKReaderConfig)$' ./internal/s3reader
```

O [verificador](../../scripts/check_s3_plan.py) começa desativado.
Sua única opção ensaia a contagem de chamadas e a limpeza em memória
com registros sintéticos. Configurações incompatíveis resultam no código
de saída 2. Os testes também cobrem vínculos inválidos, interrupção,
prazos, objetos alterados e ocultação de dados nos erros. O ensaio não
tem cliente AWS. Mesmo com sucesso, todos os resultados na AWS ficam pendentes.

<a id="approval"></a>
## Obtenha aprovação para uma execução

- Registre em um chamado restrito a conta aprovada, o proprietário do bucket,
  o bucket privado de testes, uma região, os ARNs dos papéis, a janela
  de execução, o teto de custo e o responsável pela limpeza. Exija aprovação
  explícita para esses dados exatos, as revisões dos adaptadores e o
  [orçamento](#budget). Mantenha a confirmação e as credenciais fora do Git e da CI.
- Peça ao proprietário que verifique um bucket de uso geral já existente
  e dedicado a testes nessa conta e região. Exija acesso público bloqueado,
  ACLs desativadas, armazenamento Standard com SSE-S3, versionamento nunca
  habilitado, ausência de Object Lock, retenção, preservação legal e replicação.
  Exclua pagamento pelo solicitante, dados de produção, permissões públicas
  e alterações no bucket inteiro. Pare se algo estiver em dúvida ou exigir mudança.
- Reserve um prefixo exclusivo e inédito `runs/<id>/` com 32 dígitos
  hexadecimais aleatórios em minúsculas.
  Impeça escritas de terceiros. Peça ao proprietário que identifique um
  objeto sentinela sintético já existente **fora** desse prefixo e informe
  seu conteúdo esperado em privado. Nunca escreva nele.
- Providencie cinco sessões distintas de curta duração, válidas até o fim
  da limpeza. Use HTTPS regional com certificado verificado e destino explícito.
  Desative a busca de credenciais no ambiente, proxies, redirecionamentos,
  repetições e logs do SDK. Confira a conta e o papel esperado uma vez por
  sessão com `GetCallerIdentity` do STS regional. Exija `ExpectedBucketOwner`
  e a região aprovada em cada requisição ao S3. Pare se houver divergência.

<a id="roles"></a>
## Separe as permissões

| Sessão | Escopo máximo |
|---|---|
| Aplicação | `s3:PutObject` condicional apenas em `reports/` desta execução. |
| Controle | `s3:PutObject` condicional apenas em `control.json` desta execução. |
| Leitor | `s3:GetObject` nos relatórios, no controle e na chave exata da sentinela. Exija permissão `s3:ListBucket` adequada para chaves ausentes nesta execução. |
| Leitor restrito | `s3:GetObject` apenas no controle, sem permissão de listagem nem acesso aos relatórios. |
| Limpeza | `s3:DeleteObject` condicional e `s3:GetObject` se necessário para verificar uma ETag específica, apenas nas chaves que a execução comprovadamente criou. |

Exija `If-None-Match: *` em cada [escrita](https://docs.aws.amazon.com/AmazonS3/latest/userguide/conditional-writes.html). Revise as permissões e negações
efetivas com o proprietário. Nunca enumere objetos. Uma condição de prefixo
na permissão de listagem, por si só, não garante 404 no GET de uma chave
ausente. Se o escopo aprovado não permitir a observação necessária,
registre a limitação e pare sem ampliar o acesso.

<a id="budget"></a>
## Reserve requisições e estime o custo

| Fase | Prazo | STS | PUT | GET | DELETE |
|---|---|---:|---:|---:|---:|
| Verificação | 60 s | 5 | 5 | 9 | 0 |
| Limpeza independente | 30 s | 0 | 0 | 9 | 4 |

Reserve cada tentativa antes do envio, inclusive as falhas esperadas.
Controle o prazo de cada fase com um relógio monotônico. Limite cada
chamada ao S3 a 500 ms com a transferência incluída e respeite prazos anteriores.
Limite cada corpo de requisição e resposta a 64 KiB,
inclusive em erros. Feche os streams mesmo em caso de falha. As 32 tentativas
permitem até 4 MiB de corpos somando os dois sentidos, sem headers nem TLS.
Limite os metadados do usuário a 2 KiB por objeto e o armazenamento a quatro
objetos ou 256 KiB. Não faça operações multipart nem consultas extras ao S3.

Como exemplo, a USD 0,005 por mil PUTs, 0,0004 por mil GETs e zero por
DELETE, as 27 tentativas no S3 custam USD 0,0000322. A USD 0,023 por
GiB-mês, manter 256 KiB por um mês inteiro acrescenta cerca de USD 0,00000562.
Antes da aprovação, substitua essas hipóteses pelos [preços regionais](https://aws.amazon.com/s3/pricing/)
e inclua STS, transferência, logs, impostos e demais cobranças. Rejeite
custos desconhecidos ou estimativas acima do total aprovado. Limitar
requisições não garante o valor da fatura, sobretudo se a limpeza falhar.

<a id="matrix"></a>
## Verifique o escopo aprovado

1. Após as cinco verificações de identidade, leia a sentinela externa uma vez.
   Para a chave de controle ausente, exija 404 `NoSuchKey` para o leitor e
   403 `AccessDenied` para o leitor restrito. Uma negação nunca comprova
   ausência. Habilite `ConfirmMissing` só no escopo verificado. Um 404
   genérico ou `NoSuchBucket` deixa o resultado inconclusivo.
2. Com a sessão de controle, crie o objeto de controle uma vez e tente
   gravar um valor diferente na mesma chave. Espere 200 e depois 412
   `PreconditionFailed`. Leia uma vez e confirme que o conteúdo e os
   metadados originais permanecem intactos.
3. Siga a [matriz de relatórios](s3.md#reports) com pagamentos sintéticos.
   Use o ID original de cada resposta 202 para a chave exata `reports/<id>.json`
   dentro do prefixo aprovado para a execução.
   Antes de liberar o relatório retido, confirme um `NoSuchKey` autorizado.
   Crie o terceiro pagamento durante a retenção e libere uma vez antes
   de seis segundos. Espere uma escrita condicional por relatório e
   contagens 0, 2 e 3 no HTTP.
4. Após cada conclusão, [compare](s3.md#match) um GET completo com os bytes,
   tamanho, SHA-256, `application/json`, `report-version` e `report-id`
   previstos de forma independente. Nunca use ETag como digest.
   Exija 403 para o leitor restrito em um relatório que existe.
   Confira a contagem de requisições separadamente do estado final dos objetos.

<a id="cleanup"></a>
## Pare com segurança e preserve as evidências

Interrompa novas operações em caso de cancelamento, prazo vencido, limite
esgotado, status inesperado, mudança de identidade, limitação de taxa,
alteração de conteúdo ou dúvida sobre a propriedade. Pare os workers e
aguarde o fim das operações. Nunca repita uma escrita sem confirmação.
Mesmo após uma preparação parcial, inicie a janela reservada à limpeza
com prazo independente.

Mantenha em privado a relação de chaves exatas, criações confirmadas e
evidências originais. Para cada criação confirmada, o leitor confere de
novo o conteúdo e os metadados atuais. Exija a mesma ETag opaca antes que
o papel de limpeza envie um único [DeleteObject](https://docs.aws.amazon.com/AmazonS3/latest/API/API_DeleteObject.html)
condicional com `If-Match`.
O leitor deve então confirmar `NoSuchKey`. Por fim, confira se a sentinela
continua intacta. Nunca apague bucket, prefixo, objeto vizinho ou de origem
incerta. Se a limpeza for insegura ou incompleta, pare e informe as chaves
pendentes em privado ao responsável indicado. Exija nova autorização para
chamadas adicionais.

Informe apenas revisões, versões das ferramentas, categorias de sucesso ou
falha, contagens, bytes, tempos, custo estimado e cobrança real quando
conhecida, estado da limpeza e resultado da sentinela. Omita identidades,
chaves, URLs, payloads, headers, tokens e logs brutos. Separe a simulação
dos resultados na AWS na [avaliação de prontidão](https://github.com/stepport/stepport-go/issues/192).
Uma execução pendente ou incompleta deixa as afirmações sobre a AWS sem comprovação.
