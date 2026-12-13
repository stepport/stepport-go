<a id="overview"></a>
# StepPort Go

O StepPort Go executa testes de componentes em Gherkin com Godog.
Experimente o [guia do Core](core.md) com Go 1.26. O exemplo inclui
uma extensão com configuração tipada e uma suíte Godog existente.
Dispensa Docker.

<a id="design"></a>
## Revise o design HTTP

Os [cenários de pagamento](payments.md) e a [proposta HTTP](design.md)
descrevem as extensões planejadas. Os steps de cliente e mock HTTP ainda
estão em elaboração. Os testes Go verificam sua gramática com extensões simuladas.

<a id="checks"></a>
## Verifique uma contribuição

Use Go 1.26, Git e Python 3.12. Na raiz do repositório em Linux ou macOS,
atualize `origin/main`, adicione os arquivos novos à área de preparação
do Git e execute os comandos abaixo. O ambiente Python é necessário apenas para as verificações de design.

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
e verifica a correspondência dos steps. A execução HTTP e a validação das
falhas em tempo de execução ainda estão pendentes.
Siga o [guia de contribuição](../../CONTRIBUTING.md) e confira se as traduções
têm o mesmo sentido antes de enviar um pull request.
