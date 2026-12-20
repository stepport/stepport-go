"""Compare the six reference tasks offline. Do not interpret source counts as session data."""

import json
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile

from gherkin.parser import Parser

from measure_http_baseline import TAG, feature_rows
from review_http import CANDIDATE, RELEASE, extract


# Audit the dependencies of just these tasks. Include files referenced through
# mock configuration, even though the feature never spells out their paths.
CUSTOMER = "mocks/get-customer.yaml"
BANK = "responses/authorized.json"
REQUEST = "requests/payment.json"
PAYMENT = "responses/payment-created.json"
SAMPLES = {
    "health": ("examples/http/features/health.feature", ["health.json"]),
    "P01": ("acceptance/features/authorization.feature", [CUSTOMER, BANK, REQUEST, PAYMENT]),
    "P16": ("acceptance/features/lifecycle.feature", [CUSTOMER, BANK, REQUEST, PAYMENT]),
    "P27": ("acceptance/features/diagnostics.feature", [REQUEST]),
    "P10": ("acceptance/features/resilience.feature", [BANK, REQUEST, "requests/customer-lookup.yaml",
                                                       "responses/customer.json"]),
    "P14": ("acceptance/features/notifications.feature", [CUSTOMER, BANK, REQUEST]),
    "P49": ("acceptance/features/streams.feature", [CUSTOMER, BANK, REQUEST]),
}
TASKS = ("health", "P01+P16", "P27", "P10", "P14", "P49")
CONFIG = ("examples/http/stepport.yaml", "acceptance/stepport.yaml", "acceptance/notifications.yaml")


def nonblank(lines):
    return sum(bool(line.strip()) for line in lines)


def sample(path, text, forms, label):
    """Count the selected scenario with its original feature preamble and Background."""
    feature = Parser().parse(text)["feature"]
    scenarios = [child["scenario"] for child in feature["children"] if "scenario" in child]
    if any(row["examples"] for row in scenarios) or any("rule" in c for c in feature["children"]):
        raise ValueError(f"{path}: expected plain reference scenarios")
    lines = text.splitlines()
    # The first tag may precede the Scenario line. Multiple tags on a single
    # physical line count once. The last scenario ends at EOF.
    starts = [(row["tags"] or [row])[0]["location"]["line"] - 1 for row in scenarios] + [len(lines)]
    matches = []
    for i, (name, _, ids) in enumerate(feature_rows(path, text, forms)):
        if name == label:
            matches.append((ids, nonblank(lines[:starts[0]]) + nonblank(lines[starts[i]:starts[i + 1]])))
    if len(matches) != 1:
        raise ValueError(f"{path}: expected one {label}")
    return matches[0]


def fixture_paths(task):
    return {("examples/http" if label == "health" else "acceptance") + "/fixtures/" + name
            for label in task.split("+") for name in SAMPLES[label][1]}


def measure(files):
    forms = {form["id"]: form for form in json.loads(files["spec/steps.json"])}
    samples = {label: sample(path, files[path], forms, label) for label, (path, _) in SAMPLES.items()}
    for task in TASKS:
        ids = [key for label in task.split("+") for key in samples[label][0]]
        feature = sum(samples[label][1] for label in task.split("+"))
        fixtures = sum(nonblank(files[path].splitlines()) for path in fixture_paths(task))
        yield task, (len(ids), len(set(ids)), feature, fixtures, feature + fixtures)


SHARED = set(CONFIG).union(*(fixture_paths(task) for task in TASKS))


def checkout(root):
    paths = {"spec/steps.json", *(path for path, _ in SAMPLES.values())}
    return {path: (root / path).read_text(encoding="utf-8") for path in paths | SHARED}


def archived(revision):
    # Use the two verified commits from the live review, even on a later branch.
    with tempfile.TemporaryDirectory(prefix="stepport-author-") as root:
        try:
            extract(root, revision)
        except subprocess.CalledProcessError as error:
            raise ValueError(f"cannot read {revision} locally. Use a full clone with both review commits.") from error
        return checkout(Path(root))


def comparison():
    reference = archived(RELEASE)
    current = archived(CANDIDATE)
    for path in sorted(SHARED):
        if reference[path] != current[path]:
            raise ValueError(f"{path}: changed comparison input")
    return dict(measure(reference)), dict(measure(current))


def table_rows(baseline, candidate):
    for task in TASKS:
        cells = [str(a) if a == b else f"{a} / {b}" for a, b in zip(baseline[task], candidate[task], strict=True)]
        yield "| " + " | ".join([task, *cells]) + " |"


if __name__ == "__main__":
    try:
        baseline, candidate = comparison()
    except (OSError, ValueError, RuntimeError, tarfile.TarError) as error:
        sys.exit(str(error))
    print(f"Static counts only. Changed cells show {TAG} ({RELEASE}) / candidate ({CANDIDATE}).")
    print("| Task | Steps | Distinct IDs | Feature lines | Fixture lines | Total lines |")
    print("|---|---:|---:|---:|---:|---:|")
    print(*table_rows(baseline, candidate), sep="\n")
