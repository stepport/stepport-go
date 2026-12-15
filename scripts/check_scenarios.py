"""Check the built-in and opt-in step forms against concrete Gherkin examples."""

import json
import re
import sys
from pathlib import Path


def expression(pattern):
    """Only the two documented slots have special meaning."""
    slots = {"{string}": r'"(?:[^"\\\r\n]|\\["\\])+"', "{int}": r"[0-9]+"}
    parts = re.split(r"(\{string\}|\{int\})", pattern)
    return re.compile("".join(slots.get(part, re.escape(part)) for part in parts))


def classify(text, patterns):
    matches = [name for name, regex in patterns.items() if regex.fullmatch(text)]
    if len(matches) == 1:
        return matches[0]
    return "ambiguous" if matches else "undefined"


def check_argument(form, argument):
    kind = form.get("argument")
    if kind == "table":
        rows = argument.get("dataTable", {}).get("rows", [])
        if len(rows) < 2 or [cell["value"] for cell in rows[0]["cells"]] != form["columns"]:
            raise ValueError(f"expected table with columns {form['columns']} and data")
    elif kind == "doc":
        if "docString" not in argument:
            raise ValueError("expected a Doc String")
    elif kind is not None or argument:
        raise ValueError(f"unexpected argument for {form['id']}")


def scenarios(path):
    from gherkin.errors import ParserError
    from gherkin.parser import Parser
    from gherkin.pickles.compiler import Compiler

    try:
        document = Parser().parse(path.read_text(encoding="utf-8"))
    except ParserError as error:
        raise ValueError(f"{path}: {error}") from error
    # Compile first so inherited tags and Background steps are included.
    result = Compiler().compile(dict(document, uri=str(path)))
    if not result or document["feature"]["language"] != "en":
        raise ValueError(f"{path}: expected an English feature with scenarios")
    return result


def check(paths, forms, cases, diagnostics=()):
    catalogue = {form["id"]: form for form in forms}
    if len(forms) != len(catalogue) or catalogue.keys() & {"undefined", "ambiguous", "custom"}:
        raise ValueError("expected unique, non-reserved step IDs")
    patterns = {key: expression(form["pattern"]) for key, form in catalogue.items()}
    for case in cases:
        extra = {"custom": expression(case["custom"])} if "custom" in case else {}
        actual = classify(case["text"], patterns | extra)
        if actual != case["expected"]:
            raise ValueError(f"{case['text']!r}: expected {case['expected']}, got {actual}")

    failures = {item["scenario"]: item["step"] for item in diagnostics}
    if len(failures) != len(diagnostics):
        raise ValueError("duplicate diagnostic scenario")
    names, ids, covered = set(), set(), set()
    for path in paths:
        for scenario in scenarios(path):
            name = scenario["name"]
            source = f"{path}:{scenario['location']['line']} ({name})"
            if not name or name in names or not scenario["steps"]:
                raise ValueError(f"{source}: expected a unique name and at least one step")
            names.add(name)
            tags = [tag["name"] for tag in scenario["tags"]]
            keys = [t for t in tags if re.fullmatch(r"@P[0-9]{2}", t)]
            if len(keys) != 1 or keys[0] in ids:
                raise ValueError(f"{source}: expected one unique @Pnn tag")
            ids.add(keys[0])
            if len([t for t in tags if re.fullmatch(r"@needs-.+", t)]) != 1:
                raise ValueError(f"{source}: expected one @needs-... tag")
            for step in scenario["steps"]:
                text = step["text"]
                key = classify(text, patterns)
                if key not in catalogue:
                    raise ValueError(f"{source}: {key} step {text!r}")
                try:
                    check_argument(catalogue[key], step.get("argument", {}))
                except ValueError as error:
                    raise ValueError(f"{source}: {text!r}: {error}") from error
                covered.add(key)
            if "@expected-failure" in tags:
                expected = failures.pop(keys[0][1:], None)
                if expected != key:
                    raise ValueError(f"{source}: expected diagnostic for final step {key}")
    if failures:
        raise ValueError(f"diagnostics without expected failures: {sorted(failures)}")
    if not names:
        raise ValueError("no scenarios found")
    if missing := catalogue.keys() - covered:
        raise ValueError(f"step forms without scenarios: {sorted(missing)}")
    return len(names)


def check_corpus(http, forms, cases, diagnostics, extensions):
    # Keep HTTP self-contained. Each optional suite can use only the HTTP
    # catalogue and its own step. Also check global IDs and ambiguities.
    check(http, forms, cases, diagnostics)
    paths, all_forms, all_cases = list(http), list(forms), list(cases)
    for features, spec in extensions:
        check([*http, *features], [*forms, spec["step"]], [*cases, *spec["stepCases"]], diagnostics)
        paths.extend(features)
        all_forms.append(spec["step"])
        all_cases.extend(spec["stepCases"])
    return check(paths, all_forms, all_cases, diagnostics)


if __name__ == "__main__":
    try:
        forms = json.loads(Path("spec/steps.json").read_text(encoding="utf-8"))
        cases = json.loads(Path("spec/step-cases.json").read_text(encoding="utf-8"))
        diagnostics = json.loads(Path("spec/diagnostics.json").read_text(encoding="utf-8"))
        http = sorted(Path("acceptance/features").glob("*.feature"))
        extensions = []
        for name in ("postgresql", "redis"):
            features = sorted(Path("acceptance", name, "features").glob("*.feature"))
            spec = json.loads(Path("spec", name + ".json").read_text(encoding="utf-8"))
            extensions.append((features, spec))
        count = check_corpus(http, forms, cases, diagnostics, extensions)
    except (OSError, ValueError) as error:
        sys.exit(str(error))
    matching = len(cases) + sum(len(spec["stepCases"]) for _, spec in extensions)
    print(f"Checked {count} scenarios, {len(forms) + len(extensions)} step forms "
          f"({len(extensions)} opt-in) and {matching} matching cases.")
