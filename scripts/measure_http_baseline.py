"""Measure the original StepPort Go HTTP examples offline, without checking out the tag."""

from collections import Counter
from io import BytesIO
import json
import os
from pathlib import Path
import re
from statistics import median
import subprocess
import sys
import tarfile

from gherkin.parser import Parser
from gherkin.pickles.compiler import Compiler

from check_scenarios import check_argument, classify, expression


ROOT = Path(__file__).resolve().parents[1]
TAG = "v0.5.0"
COMMIT = "a35756e48c8e501871bedfdd561464ed7b9501c3"


def release_files():
    paths = ["acceptance/features", "examples/http/features", "spec/steps.json", "scripts/run_payment.py"]
    for name in ("postgresql", "redis"):
        paths.extend([f"acceptance/{name}/features", f"spec/{name}.json"])
    archive = subprocess.run(
        ["git", "archive", "--format=tar", f"refs/tags/{TAG}^{{commit}}", *paths],
        cwd=ROOT, env=dict(os.environ, GIT_NO_LAZY_FETCH="1", GIT_NO_REPLACE_OBJECTS="1"),
        capture_output=True,
    )
    if archive.returncode:
        raise ValueError(f"Git could not read the local {TAG} tag and its files. Use a clone with that release.")
    # A Git commit archive identifies its source in the global tar header.
    with tarfile.open(fileobj=BytesIO(archive.stdout)) as tar:
        if tar.pax_headers.get("comment") != COMMIT:
            raise ValueError(f"expected {TAG} at {COMMIT}")
        return {m.name: tar.extractfile(m).read().decode("utf-8") for m in tar if m.isfile()}


def feature_rows(path, text, forms):
    patterns = {key: expression(form["pattern"]) for key, form in forms.items()}
    document = dict(Parser().parse(text), uri=path)
    for scenario in Compiler().compile(document):
        tags = [tag["name"] for tag in scenario["tags"]]
        labels = [t[1:] for t in tags if re.fullmatch(r"@P[0-9]{2}", t)]
        if path.startswith("examples/http/"):
            labels = ["health"]
        if len(labels) != 1:
            raise ValueError(f"{path} needs one scenario ID")
        ids = []
        for step in scenario["steps"]:
            key = classify(step["text"], patterns)
            if key not in forms:
                raise ValueError(f"{path} {labels[0]} has an {key} step")
            check_argument(forms[key], step.get("argument", {}))
            ids.append(key)
        yield labels[0], "@expected-failure" in tags, ids


def summary(label, rows):
    counts = Counter(key for ids in rows.values() for key in ids)
    return f"{label}: {len(rows)} scenarios, {counts.total()} steps, {len(counts)} distinct IDs"


def distribution(rows):
    counts = Counter(key for ids in rows.values() for key in ids)
    # Alphabetic tie breaking keeps the ranking independent of traversal order.
    top = sorted(counts, key=lambda key: (-counts[key], key))[:10]
    covered = sorted(name for name, ids in rows.items() if set(ids).issubset(top))
    return [
        f"Median per scenario: {median(map(len, rows.values())):g} steps, "
        f"{median(len(set(ids)) for ids in rows.values()):g} distinct IDs",
        f"Top 10: {sum(counts[key] for key in top)}/{counts.total()} steps, "
        f"{len(covered)}/{len(rows)} complete scenarios ({', '.join(covered)})",
        ", ".join(f"{key} {counts[key]}" for key in top),
    ]


def report(files):
    forms = {form["id"]: form for form in json.loads(files["spec/steps.json"])}
    pin = re.search(r'^REVISION = "([0-9a-f]{40})"', files["scripts/run_payment.py"], re.M)
    if not pin:
        raise ValueError("missing Playground revision")
    rows, http, failures = {}, {}, {}
    for path, text in files.items():
        if not path.endswith(".feature"):
            continue
        allowed = forms
        for name in ("postgresql", "redis"):
            if path.startswith(f"acceptance/{name}/"):
                extra = json.loads(files[f"spec/{name}.json"])["step"]
                allowed = forms | {extra["id"]: extra}
        for label, failed, ids in feature_rows(path, text, allowed):
            if label in rows:
                raise ValueError(f"duplicate scenario {label}")
            rows[label] = ids
            if path.startswith("acceptance/features/"):
                (failures if failed else http)[label] = ids
    kinds = Counter(form.get("argument") for form in forms.values())
    lines = [
        f"StepPort Go {TAG} ({COMMIT})", f"Playground {pin[1]}",
        "Static coverage only. Expand each Background per scenario. Count each step once, including its argument.",
        "Match exact text with quoted strings and unsigned integers. Count distinct IDs regardless of values.",
        f"Built-ins: {len(forms)} ({kinds[None]} plain, {kinds['table']} tables, {kinds['doc']} Doc Strings)",
        summary("HTTP excluding intentional failures", http), *distribution(http),
        summary("Intentional failures " + ", ".join(sorted(failures)), failures),
        summary("All HTTP", http | failures),
        summary("Optional storage", {name: rows[name] for name in ("P30", "P31")}),
        "Reference examples (steps / distinct IDs)",
    ]
    rows["P01+P16"] = rows["P01"] + rows["P16"]
    for name in ("health", "P01", "P16", "P01+P16", "P27", "P10", "P14", "P49", "P25", "P26", "P30", "P31"):
        lines.append(f"{name}: {len(rows[name])} / {len(set(rows[name]))}")
    return "\n".join(lines)


if __name__ == "__main__":
    try:
        print(report(release_files()))
    except (OSError, ValueError, tarfile.TarError) as error:
        sys.exit(str(error))
