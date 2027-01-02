"""Check the built-in and opt-in step forms against concrete Gherkin examples."""

import json
import re
import sys
from pathlib import Path


SLOT = re.compile(r"(\{string\}|\{int\})")


def expression(pattern):
    """Only the two documented slots have special meaning."""
    slots = {"{string}": r'"(?:[^"\\\r\n]|\\["\\])+"', "{int}": r"[0-9]+"}
    parts = SLOT.split(pattern)
    return re.compile("".join(slots.get(part, re.escape(part)) for part in parts))


def classify(text, patterns):
    matches = [name for name, regex in patterns.items() if regex.fullmatch(text)]
    if len(matches) == 1:
        return matches[0]
    return "ambiguous" if matches else "undefined"


def check_table(columns, rows):
    if (not isinstance(columns, list) or not columns
            or any(not isinstance(c, str) or not c.strip() for c in columns)
            or not isinstance(rows, list) or len(rows) < 2 or rows[0] != columns):
        raise ValueError(f"expected table with columns {columns} and data")
    for row in rows:
        if not isinstance(row, list) or len(row) != len(columns) or not all(isinstance(cell, str) for cell in row):
            raise ValueError("expected one string per column")


def check_argument(form, argument):
    """Validate every use and return the full argument for example comparison."""
    kind = form.get("argument")
    if kind == "table":
        table = argument.get("dataTable", {})
        rows = [[cell["value"] for cell in row["cells"]] for row in table.get("rows", [])]
        check_table(form["columns"], rows)
        return rows
    if kind == "doc":
        if "docString" not in argument:
            raise ValueError("expected a Doc String")
        doc = argument["docString"]
        return {"mediaType": doc.get("mediaType", ""), "content": doc["content"]}
    if kind is not None or argument:
        raise ValueError(f"unexpected argument for {form['id']}")


def check_form(form):
    required = {"id", "pattern", "example"}
    if not isinstance(form, dict) or any(not isinstance(form.get(k), str) or not form[k].strip() for k in required):
        raise ValueError("expected an optional step with id, pattern and example")
    literal = SLOT.sub("", form["pattern"])
    if "{" in literal or "}" in literal:
        raise ValueError(f"{form['id']}: unsupported slot")
    if form.get("argument") == "table":
        required.update(("argument", "columns", "exampleTable"))
        check_table(form.get("columns"), form.get("exampleTable"))
    elif form.get("argument") == "doc":
        required.update(("argument", "exampleDoc"))
        doc = form.get("exampleDoc")
        if (not isinstance(doc, dict) or doc.keys() != {"mediaType", "content"}
                or not all(isinstance(value, str) for value in doc.values())):
            raise ValueError(f"{form['id']}: expected exampleDoc with mediaType and content")
    if form.keys() != required:
        raise ValueError(f"{form['id']}: unsupported argument or fields")


def extension_forms(spec, owner=None):
    """Keep the original step once and append any additional definitions."""
    if not isinstance(spec, dict) or "steps" in spec or not isinstance(spec.get("additionalSteps", []), list):
        raise ValueError("expected step and optional additionalSteps array")
    forms = [spec.get("step"), *spec.get("additionalSteps", [])]
    cases = spec.get("stepCases")
    if not isinstance(cases, list) or not cases:
        raise ValueError("expected stepCases for optional steps")
    examples = set()
    for case in cases:
        if (not isinstance(case, dict) or case.keys() != {"text", "expected"}
                or not all(isinstance(value, str) for value in case.values())):
            raise ValueError("expected stepCases with text and expected ID")
        examples.add((case["text"], case["expected"]))
    for form in forms:
        check_form(form)
        prefix, _, name = form["id"].partition(".")
        if not prefix.strip() or not name.strip() or owner not in (None, prefix):
            raise ValueError("expected qualified step IDs from the same extension")
        owner = prefix
        if (form["example"], form["id"]) not in examples:
            raise ValueError(f"{form['id']}: missing positive matching case for the published example")
    return forms


def load_extensions(root):
    """Load only registered contracts and reject features without an owner."""
    directory = root / "spec"
    owners = json.loads((directory / "optional-catalogues.json").read_text(encoding="utf-8"))
    if (not isinstance(owners, list)
            or any(not isinstance(name, str) or not re.fullmatch(r"[a-z][a-z0-9_-]*", name) for name in owners)
            or len(owners) != len(set(owners))):
        raise ValueError("expected distinct optional catalogue names")
    features = {name: [] for name in sorted(owners)}
    acceptance = root / "acceptance"
    for path in sorted(acceptance.glob("*/features/**/*.feature")):
        name = path.relative_to(acceptance).parts[0]
        if name not in features:
            raise ValueError(f"{path}: unregistered optional catalogue {name}")
        features[name].append(path)
    extensions = []
    for name, paths in features.items():
        spec = json.loads((directory / f"{name}.json").read_text(encoding="utf-8"))
        extension_forms(spec, name)
        extensions.append((paths, spec))
    return extensions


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


def payment_id(tags, source):
    """Keep IDs as text so diagnostics and reports use the exact same spelling."""
    labels = [tag[1:] for tag in tags if re.match(r"@P[0-9]", tag)]
    if len(labels) != 1 or not re.fullmatch(r"P(?:0[1-9]|[1-9][0-9]+)", labels[0]):
        raise ValueError(f"{source}: expected one payment ID (@P01–@P99, then @P100 and above without padding)")
    return labels[0]


def check(paths, forms, cases, diagnostics=(), *, subset=False, owners=None):
    catalogue = {form["id"]: form for form in forms}
    if len(forms) != len(catalogue) or catalogue.keys() & {"undefined", "ambiguous", "custom"}:
        raise ValueError("expected unique, non-reserved step IDs")
    patterns = {key: expression(form["pattern"]) for key, form in catalogue.items()}
    if len({form["pattern"] for form in forms}) != len(forms):
        raise ValueError("duplicate step pattern")
    for case in cases:
        extra = {"custom": expression(case["custom"])} if "custom" in case else {}
        actual = classify(case["text"], patterns | extra)
        if actual != case["expected"]:
            raise ValueError(f"{case['text']!r}: expected {case['expected']}, got {actual}")

    failures = {item["scenario"]: item["step"] for item in diagnostics}
    if len(failures) != len(diagnostics):
        raise ValueError("duplicate diagnostic scenario")
    names, ids, covered = set(), {}, set()
    for path in paths:
        for scenario in scenarios(path):
            name = scenario["name"]
            source = f"{path}:{scenario['location']['line']} ({name})"
            if not name or name in names or not scenario["steps"]:
                raise ValueError(f"{source}: expected a unique name and at least one step")
            names.add(name)
            tags = [tag["name"] for tag in scenario["tags"]]
            label = payment_id(tags, source)
            if label in ids:
                raise ValueError(f"{source}: duplicate payment ID @{label}, first used by {ids[label]}")
            ids[label] = source
            needs = [t for t in tags if t.startswith("@needs-")]
            if len(needs) != 1 or needs[0] == "@needs-":
                raise ValueError(f"{source}: expected one @needs-... tag")
            if owners and path in owners and needs[0] != "@needs-" + owners[path]:
                raise ValueError(f"{source}: scenario requires @needs-{owners[path]}")
            for step in scenario["steps"]:
                text = step["text"]
                key = classify(text, patterns)
                if key not in catalogue:
                    raise ValueError(f"{source}: {key} step {text!r}")
                try:
                    form = catalogue[key]
                    argument = check_argument(form, step.get("argument", {}))
                except ValueError as error:
                    raise ValueError(f"{source}: {text!r}: {error}") from error
                # Built-in examples live in the Go catalogue. Optional forms
                # publish their complete example alongside the pattern.
                if "example" in form:
                    required = "@needs-" + key.partition(".")[0]
                    if required not in tags:
                        raise ValueError(f"{source}: {key} requires {required}")
                    if "@expected-failure" in tags or text != form["example"]:
                        continue
                    if argument != form.get("exampleTable", form.get("exampleDoc")):
                        continue
                covered.add(key)
            if "@expected-failure" in tags:
                expected = failures.pop(label, None)
                if expected != key:
                    raise ValueError(f"{source}: expected diagnostic for final step {key}")
    # A diagnostic may belong to another provider. The combined pass
    # checks that every diagnostic corresponds to an actual failure.
    if failures and not subset:
        raise ValueError(f"diagnostics without expected failures: {sorted(failures)}")
    if not names:
        raise ValueError("no scenarios found")
    if missing := catalogue.keys() - covered:
        raise ValueError(f"step forms without scenarios covering their examples: {sorted(missing)}")
    return len(names)


def check_corpus(http, forms, cases, diagnostics, extensions):
    # Keep HTTP self-contained. Each optional suite can use only the HTTP
    # catalogue and its own steps. Also check global IDs and ambiguities.
    check(http, forms, cases, diagnostics, subset=True)
    paths, all_forms, all_cases = list(http), list(forms), list(cases)
    for features, spec in extensions:
        optional = extension_forms(spec)
        owner = optional[0]["id"].partition(".")[0]
        check([*http, *features], [*forms, *optional], [*cases, *spec["stepCases"]], diagnostics,
              subset=True, owners={path: owner for path in features})
        paths.extend(features)
        all_forms.extend(optional)
        all_cases.extend(spec["stepCases"])
    return check(paths, all_forms, all_cases, diagnostics)


if __name__ == "__main__":
    try:
        forms = json.loads(Path("spec/steps.json").read_text(encoding="utf-8"))
        cases = json.loads(Path("spec/step-cases.json").read_text(encoding="utf-8"))
        diagnostics = json.loads(Path("spec/diagnostics.json").read_text(encoding="utf-8"))
        http = sorted(Path("acceptance/features").glob("*.feature"))
        extensions = load_extensions(Path("."))
        count = check_corpus(http, forms, cases, diagnostics, extensions)
    except (OSError, ValueError) as error:
        sys.exit(str(error))
    matching = len(cases) + sum(len(spec["stepCases"]) for _, spec in extensions)
    optional = sum(1 + len(spec.get("additionalSteps", [])) for _, spec in extensions)
    print(f"Checked {count} scenarios, {len(forms) + optional} step forms "
          f"({optional} opt-in) and {matching} matching cases.")
