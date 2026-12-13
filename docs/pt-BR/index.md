<a id="overview"></a>
# StepPort Go

O StepPort Go executa testes de componentes em Gherkin com Godog.
Experimente o [guia do Core](core.md) com Go 1.26. O exemplo inclui
uma extensão com configuração tipada e uma suíte Godog existente.
Dispensa Docker.

<a id="design"></a>
## Execute um pagamento via HTTP

Siga o [guia de pagamentos](payments.md#run) para autorizar um pagamento com
`httpclient` e duas instâncias do WireMock controladas pelos [mocks HTTP](http-mock.md).
Veja o [guia de fixtures e templates](resources.md) para corpos de requisição
e headers. Configure o [cliente HTTP](http-client.md) e use [asserções](assertions.md)
para comparar respostas e salvar campos. Consulte a [gramática](design.md) e
os [exemplos de notificações](http-mock.md#waiting) para verificações assíncronas.

<a id="checks"></a>
## Verifique uma contribuição

Use Go 1.26, Git e Python 3.12. Na raiz do repositório em Linux ou macOS,
atualize `origin/main`, adicione os arquivos novos à área de preparação
do Git e execute os comandos abaixo. O ambiente virtual Python é necessário apenas para as verificações de design.

```sh
go vet ./...
go test -race -cover ./...
python3 -m venv .venv
.venv/bin/python -m pip install --only-binary=:all: --require-hashes -r scripts/requirements.txt
.venv/bin/python -B -m unittest discover -s scripts -p 'test_*.py'
.venv/bin/python -B scripts/check_scenarios.py
python3 scripts/check_docs.py --base origin/main
```

A verificação dos cenários analisa o Gherkin, expande os passos de preparação
e verifica a correspondência dos steps. Os testes Go executam P25 e P27
localmente. O job de aceitação cobre os 29 cenários, incluindo as falhas esperadas.
Siga o [guia de contribuição](../../CONTRIBUTING.md) e confira se as traduções
têm o mesmo sentido antes de enviar um pull request.
