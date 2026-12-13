<a id="overview"></a>
# StepPort Go

O StepPort pretende permitir que equipes descrevam testes de componentes
com Gherkin, YAML e fixtures. A suíte Go proposta usa Godog. O serviço
testado poderá usar qualquer linguagem.

<a id="design"></a>
## Revise o design

Leia os [cenários de pagamento](payments.md) e a [proposta de gramática dos steps e API Go](design.md).
Os exemplos são propostas. Ainda não há pacote Go para instalar nem serviço para executar.

<a id="checks"></a>
## Verifique uma contribuição

Use Git e Python 3.12. Na raiz do repositório em Linux ou macOS,
atualize `origin/main`, adicione os arquivos novos à área de preparação
do Git e execute os comandos abaixo. Só os dois primeiros preparam o ambiente.

```sh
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
