#!/usr/bin/env python3
"""Source and docs guards for the command-line packages (task commands:lint).

Why this exists: the command list was once a JSON config file, and its key
paths (output.pretty, errors.messages, "secrets": "show") outlived it in
comments, messages and docs long after the API became Go types. A literal
list of old keys missed most of them, so the checks below match the shape
of a config key instead.

Checks:
  stale     - no dotted lower-case config key path (output.table.time,
              secrets.when) and no JSON "key": "value" phrasing of a list
              setting, in Go code and comments or in the docs and changelogs
              of the scope; also the --no-input flag that does not exist and
              spec tags (S3) with no document behind them
  code      - no commented-out Go code (a godoc example block, a comment line
              that starts with a tab, is allowed)
  budget    - each page of docs/commands stays under its word budget
  repeat    - no paragraph of 12 words or more appears twice in docs/commands
  layout    - every example lives under examples/: no example* folder at the
              repository root but examples/ itself, and no go.work module
              named like an example outside examples/
  versions  - no doc names a module version that is not released (a heading
              of the module's CHANGELOG): "Before gqlkit-commands v0.1.3"
              in a page is wrong the day the next tag is another number;
              unreleased work is "earlier releases" or "before this change"

Exit code is 1 if any check fails.
"""

from __future__ import annotations

import re
import sys
from pathlib import Path

REPO = Path(__file__).resolve().parent.parent

GO_DIRS = ["gqlkit/pkg/commandspec", "gqlkit/pkg/commandgen", "gqlkit-commands", "examples/commands/acme", "examples/commands/custom", "examples/commands/output", "examples/commands/paging", "examples/commands/shaping", "examples/commands/start", "examples/commands/tryit"]
DOC_FILES = sorted((REPO / "docs/commands").glob("*.md")) + [
    REPO / p
    for p in [
        "gqlkit-commands/README.md",
        "gqlkit-commands/CHANGELOG.md",
        "gqlkit-commands/REGRESSIONS.md",
        "examples/commands/acme/README.md",
        "examples/commands/custom/README.md",
        "examples/commands/output/README.md",
        "examples/commands/paging/README.md",
        "examples/commands/shaping/README.md",
        "examples/commands/start/README.md",
        "examples/commands/tryit/README.md",
        "gqlkit/CHANGELOG.md",
    ]
]

# The sections and settings the old config file had. A lower-case one
# followed by ".field" is a key path; Go code spells them List.Output.Pretty.
SECTIONS = "app|values|arguments|flags|output|secrets|paging|errors|hooks|agents|groups|lists|enums|table|formats|custom|confirm|resolve|fallback|relay|cursor|offset"
NOT_A_KEY = r"(?:md|go|png|txt|json|graphqls?|tmpl|yml|yaml|golden)\b"
STALE_KEY = re.compile(
    rf"\b(?:{SECTIONS})\.(?!{NOT_A_KEY})[a-z][A-Za-z<>]*"  # output.pretty, secrets.when
    r"|no-input|\bS[0-9]+:|\(S[0-9]+\)"
)
# In Go comments a setting is a Go field (Command.Secrets = SecretsShow),
# never JSON. In the docs the same phrasing is describe's real output.
STALE_JSON = re.compile(r'"(?:secrets|kind|style|mode|pretty|default|cache|comma)":\s*"')

# The line above a copy of an example's code names its Go symbol, app.send.
DS_SOURCE = re.compile(r"^\*\*[\w.]+\*\* · \[")

# Go identifiers that look like a key path but are packages of the scope.
GO_PACKAGES = re.compile(r"\b(?:output|errors|flags|table)\.[A-Z]")

COMMENTED_CODE = re.compile(
    r"^\s*//(?!\t) ?("
    r"[A-Za-z_][\w.]*\(.*\)"  # a call on its own
    r"|[A-Za-z_][\w.]*(?:\s*,\s*[A-Za-z_][\w.]*)*\s*:?=(?!.*\b[A-Za-z]+ [A-Za-z]+ [A-Za-z]+\b)\s*\S.*[^.,:;]"  # an assignment, not prose
    r"|(?:if|for|switch)\b.*\{"  # a block opener
    r"|\}"  # a block closer
    r")\s*$"
)

# Words per page of docs/commands (code included): a page that outgrows its
# budget gets cut or split, so each topic keeps one home.
WORD_BUDGET = {
    "README.md": 850,
    "getting-started.md": 2400,
    "generator.md": 2400,
    "flags.md": 650,
    "input.md": 700,
    "hooks.md": 2100,
    "fills.md": 1350,
    "output.md": 1900,
    "runner.md": 2450,
    "paging.md": 1550,
    "agents.md": 1600,
    "example-walkthrough.md": 1150,
    "upgrading.md": 1400,
}
REPEAT_MIN_WORDS = 12


def rel(p: Path) -> str:
    return str(p.relative_to(REPO))


def strip_fences(text: str) -> str:
    return re.sub(r"```.*?```", "", text, flags=re.S)


def check_stale_go() -> list[str]:
    errs = []
    for d in GO_DIRS:
        for f in sorted((REPO / d).rglob("*.go")):
            if f.name.endswith("_gen.go") or "testdata" in f.parts:
                continue
            for i, line in enumerate(f.read_text().splitlines(), 1):
                # Comments are where the old wording lingers; code reads
                # fields such as inv.app.out, which only look like keys.
                comment = re.search(r"(?<!:)//(.*)$", line)
                if not comment:
                    continue
                text = GO_PACKAGES.sub("", comment.group(1))
                m = STALE_KEY.search(text) or STALE_JSON.search(text)
                if m:
                    errs.append(f"{rel(f)}:{i}: stale config wording {m.group(0)!r}")
                if COMMENTED_CODE.match(line):
                    errs.append(f"{rel(f)}:{i}: commented-out code")
    return errs


def check_budgets() -> list[str]:
    errs = []
    paragraphs: dict[str, str] = {}
    for f in sorted((REPO / "docs/commands").glob("*.md")):
        text = f.read_text()
        words = len(text.split())
        budget = WORD_BUDGET.get(f.name)
        if budget is None:
            errs.append(f"{rel(f)}: no word budget (add it to WORD_BUDGET)")
        elif words > budget:
            errs.append(f"{rel(f)}: {words} words, over its budget of {budget}")
        for para in re.split(r"\n\s*\n", strip_fences(text)):
            norm = " ".join(re.findall(r"[a-z0-9']+", para.lower()))
            if len(norm.split()) < REPEAT_MIN_WORDS or para.lstrip().startswith(("|", "#")):
                continue
            if norm in paragraphs:
                errs.append(f"{rel(f)}: paragraph repeated from {paragraphs[norm]}: {para.strip()[:60]!r}")
            else:
                paragraphs[norm] = rel(f)
    return errs


def check_docs() -> list[str]:
    errs = []
    for f in DOC_FILES:
        text = f.read_text()
        lines = text.splitlines()
        if f.name == "CHANGELOG.md":
            # Released entries are history; only what is unreleased must
            # describe the API as it is.
            start = next((n for n, l in enumerate(lines) if l.startswith("## [Unreleased]")), 0)
            end = next((n for n, l in enumerate(lines) if n > start and l.startswith("## [")), len(lines))
            lines = [""] * start + lines[start:end]
        for i, line in enumerate(lines, 1):
            if line.startswith("    ") or line.startswith("\t") or DS_SOURCE.match(line):
                continue
            m = STALE_KEY.search(line)
            if m and "```" not in line:
                errs.append(f"{rel(f)}:{i}: stale config wording {m.group(0)!r}")
    return errs


# The one folder that holds every example program. The repository root once
# carried eleven example folders side by side with the modules; they moved
# here, and check_layout keeps a new one from landing at the root again.
EXAMPLES_DIR = "examples"


def check_layout() -> list[str]:
    errs = []
    for p in sorted(REPO.iterdir()):
        if p.is_dir() and p.name.lower().startswith("example") and p.name != EXAMPLES_DIR:
            errs.append(f"{p.name}/: an example folder at the repository root; move it under {EXAMPLES_DIR}/")
    work = (REPO / "go.work").read_text()
    for mod in re.findall(r"^\s*(\./\S+)\s*$", work, flags=re.M):
        path = mod[2:]
        if "example" in path.lower() and not path.startswith(EXAMPLES_DIR + "/"):
            errs.append(f"go.work: example module {mod} lives outside {EXAMPLES_DIR}/")
    return errs


# The modules whose versions a doc may name, by the name docs use.
MODULES = ["gqlkit", "gqlkit-commands", "gqlkit-sdl", "gqlkit-ts"]
# A module and a version: "gqlkit-commands v0.1.3", "gqlkit@v0.14.0",
# "gqlkit/v0.14.0", "`github.com/ubgo/gqlkit/gqlkit` v0.14.2".
MODULE_VERSION = re.compile(r"\b(gqlkit(?:-commands|-sdl|-ts)?)`?[ @/]v?([0-9]+\.[0-9]+\.[0-9]+)\b")
# A bare version in a command-line page means one of the two command-line
# modules.
BARE_VERSION = re.compile(r"(?<![\w.@/-])v([0-9]+\.[0-9]+\.[0-9]+)\b")
COMMAND_PAGES = re.compile(r"^(docs/commands/|docs/choosing/commands-|gqlkit-commands/README|examples/commands/)")


def released(module: str) -> set[str]:
    log = REPO / module / "CHANGELOG.md"
    if not log.exists():
        return set()
    return set(re.findall(r"^## \[([0-9]+\.[0-9]+\.[0-9]+)\]", log.read_text(), flags=re.M))


def check_versions() -> list[str]:
    errs = []
    known = {m: released(m) for m in MODULES}
    for f in sorted(REPO.rglob("*.md")):
        r = rel(f)
        if f.name == "CHANGELOG.md" or "node_modules" in f.parts or r.startswith((".git/", "gqlkit-ts-demo/")):
            continue
        for i, line in enumerate(f.read_text().splitlines(), 1):
            for m in MODULE_VERSION.finditer(line):
                if m.group(2) not in known[m.group(1)]:
                    errs.append(f"{r}:{i}: {m.group(0)!r} is not a released version of {m.group(1)}; say 'earlier releases' or 'before this change'")
            if COMMAND_PAGES.match(r):
                for m in BARE_VERSION.finditer(MODULE_VERSION.sub("", line)):
                    if m.group(1) not in known["gqlkit"] | known["gqlkit-commands"]:
                        errs.append(f"{r}:{i}: {m.group(0)!r} is not a released version; say 'earlier releases' or 'before this change'")
    return errs


def main() -> int:
    errs = check_layout() + check_stale_go() + check_docs() + check_budgets() + check_versions()
    for e in errs:
        print(e)
    return 1 if errs else 0


if __name__ == "__main__":
    sys.exit(main())
