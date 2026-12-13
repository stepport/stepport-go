<a id="overview"></a>
# StepPort Go

O StepPort pretende permitir que equipes descrevam testes de componentes
com Gherkin, YAML e fixtures. Uma suíte em Go executará os cenários com
Godog. O serviço testado poderá usar qualquer linguagem.

<a id="design"></a>
## Revise o design

Comece pelos [cenários de pagamento](https://github.com/stepport/stepport-go/issues/2).
Por exemplo, quando um banco recusa um pagamento, é útil verificar tanto
o resultado devolvido ao solicitante quanto o número de vezes que o serviço
contatou o banco. As extensões propostas `httpclient` e `httpmock` separam
essas responsabilidades.

O [Playground](https://github.com/stepport/stepport-playground) fornecerá
o serviço. Os testes de aceitação ficarão aqui e usarão uma revisão fixa.
Os exemplos e schemas portáveis ficarão em `spec/`. A gramática e a API
Go ainda são propostas.

<a id="checks"></a>
## Verifique uma contribuição

Ainda não há pacote Go para compilar. Com Git e Python 3.12, execute estas
verificações na raiz do repositório após adicionar os novos arquivos à área
de preparação do Git. Atualize `origin/main` antes de começar.

```sh
python3 -B -m unittest discover -s scripts -p 'test_*.py'
python3 scripts/check_docs.py --base origin/main
```

Siga o [guia de contribuição](../../CONTRIBUTING.md) e confira se as duas
traduções têm o mesmo sentido antes de enviar um pull request.
