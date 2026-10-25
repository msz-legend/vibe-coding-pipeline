#!/usr/bin/env python3
"""Artifact gate checker for the vibe-coding-pipeline skill (stdlib only).

Validates that the pipeline's required artifacts exist and are well-formed.

Complete layout expected at the project root (--lane full, the default):

    task-card.md        Phase 0 card: verbatim requirement, explicit
                        non-goals, acceptance criteria, stop conditions.
    spec/               Phase 1: >= 1 *.md spec; every spec must contain
                          - a "## Requirement" heading (verbatim copy),
                          - the five layer words: approved, implemented,
                            verified, merged, deployed (status layering),
                          - >= 1 evidence marker: "path/file.ext:123" style
                            file:line reference, or an "evidence:" note.
    tasks.md  OR  tasks/  Phase 2 plan. tasks.md: task sections under
                        "## Task ..." / "### T-xxx" headings (or, if no
                        headings exist, the whole file counts as one task).
                        tasks/: one *.md task card per section. Every task
                        section must state acceptance criteria (contains
                        the word "acceptance") and a verify command
                        (inline code in backticks or a "verify:" line).

--lane simple: checks only task-card.md (Simple lane skips spec/tasks).

Path handling for --spec-dir (no --project-root):
  - PATH itself contains a spec/ subdirectory -> PATH is the project root.
  - PATH is a *.md file                      -> it is treated as one spec
                                               file; project root = parent.
  - otherwise                                -> PATH is the spec directory
                                               and PATH.parent the root.

Exit codes: 0 pass, 1 validation failures, 2 usage error.
"""
from __future__ import annotations

import argparse
import re
import sys
from pathlib import Path

STATE_WORDS = ("approved", "implemented", "verified", "merged", "deployed")
EVIDENCE_RE = re.compile(r"[A-Za-z0-9_.\-/\\]+\.[A-Za-z0-9]{1,6}:[0-9]+")
EVIDENCE_NOTE_RE = re.compile(r"evidence\s*:", re.IGNORECASE)
HEAD_RE = re.compile(r"^#{1,3}\s+Requirement", re.IGNORECASE | re.MULTILINE)
MD_SUFFIXES = (".md", ".markdown")
TASK_HEAD_RE = re.compile(r"^#{1,4}\s+\S")

CARD_CHECKS = (
    ("acceptance criteria", ("acceptance",)),
    ("stop conditions", ("stop condition", "stop-condition", "stop condition:".lower(), "停手")),
    ("explicit non-goals", ("not in scope", "non-goal", "non goal", "explicitly not", "won't do", "will not do", "不做")),
)


def read(path: Path) -> str:
    return path.read_text(encoding="utf-8", errors="replace")


def check_card(root: Path) -> list[str]:
    card = root / "task-card.md"
    if not card.is_file():
        return [f"missing artifact: {card} (Phase 0 task card)"]
    low = read(card).lower()
    errs = []
    for label, options in CARD_CHECKS:
        if not any(o in low for o in options):
            errs.append(f"{card.name}: no {label} (Phase 0 gate)")
    return errs


def check_spec_file(path: Path) -> list[str]:
    text = read(path)
    errs = []
    if not HEAD_RE.search(text):
        errs.append(
            f"{path.name}: no 'Requirement' heading — the verbatim user "
            "requirement section is missing (never paraphrase)"
        )
    missing = [w for w in STATE_WORDS if not re.search(rf"\b{w}\b", text, re.IGNORECASE)]
    if missing:
        errs.append(
            f"{path.name}: status layering incomplete, missing states: "
            f"{', '.join(missing)} (all of {', '.join(STATE_WORDS)} must appear)"
        )
    if not EVIDENCE_RE.search(text) and not EVIDENCE_NOTE_RE.search(text):
        errs.append(
            f"{path.name}: no evidence marker (need file:line like "
            "report_cli.py:12, or an 'evidence:' note)"
        )
    return errs


def check_tasks_file(path: Path) -> list[str]:
    text = read(path)
    if not text.strip():
        return [f"{path.name}: file is empty"]
    blocks = split_task_blocks(text)
    if not blocks:
        return [f"{path.name}: no task sections found"]
    errs = []
    for i, block in enumerate(blocks, 1):
        errs += check_task_block(f"{path.name} task #{i}", block)
    return errs


def split_task_blocks(text: str) -> list[str]:
    lines = text.splitlines()
    heads = [
        i
        for i, line in enumerate(lines)
        if TASK_HEAD_RE.match(line)
        and (re.search(r"\btask\b", line, re.IGNORECASE) or re.search(r"\bT-\d+", line))
    ]
    if not heads:
        return [text] if text.strip() else []
    blocks = []
    for n, start in enumerate(heads):
        end = heads[n + 1] if n + 1 < len(heads) else len(lines)
        blocks.append("\n".join(lines[start:end]))
    return blocks


def check_task_block(label: str, block: str) -> list[str]:
    errs = []
    low = block.lower()
    if "acceptance" not in low:
        errs.append(f"{label}: no acceptance criteria (must state testable acceptance bullets)")
    if "verify" not in low and "`" not in block:
        errs.append(
            f"{label}: no verify command (a backticked command or a 'verify:' line is required)"
        )
    return errs


def validate(spec_dir_arg: str, project_root_arg: str | None, tasks_file_arg: str | None,
             lane: str) -> tuple[list[str], list[str]]:
    root, spec_dir = resolve(spec_dir_arg, project_root_arg)
    errors: list[str] = []
    passes: list[str] = []

    if lane == "simple":
        card_errs = check_card(root)
        if card_errs:
            errors += card_errs
        else:
            passes.append(f"[PASS] {root / 'task-card.md'} (simple lane)")
        return errors, passes

    card_errs = check_card(root)
    if card_errs:
        errors += card_errs
    else:
        passes.append(f"[PASS] {root / 'task-card.md'}")

    if not spec_dir.is_dir():
        errors.append(f"spec directory not found: {spec_dir} (run Phase 1 first)")
    else:
        specs = sorted(
            p for p in spec_dir.iterdir()
            if p.is_file() and p.suffix.lower() in MD_SUFFIXES
        )
        if not specs:
            errors.append(f"{spec_dir}: no spec files (*.md) found")
        for f in specs:
            before = len(errors)
            errors += check_spec_file(f)
            if len(errors) == before:
                passes.append(f"[PASS] {f}")

    tasks_path = Path(tasks_file_arg) if tasks_file_arg else None
    if tasks_path is None:
        tasks_path = root / "tasks.md"
    if tasks_path.is_file():
        errs = check_tasks_file(tasks_path)
        if errs:
            errors += errs
        else:
            passes.append(f"[PASS] {tasks_path}")
    else:
        tasks_dir = root / "tasks"
        if tasks_path != tasks_dir and tasks_dir.is_dir():
            cards = sorted(
                p for p in tasks_dir.iterdir()
                if p.is_file() and p.suffix.lower() in MD_SUFFIXES
            )
            if cards:
                all_ok = True
                for f in cards:
                    before = len(errors)
                    errors += check_task_block(f"{f.name}", read(f))
                    if len(errors) != before:
                        all_ok = False
                if all_ok:
                    passes.append(f"[PASS] {tasks_dir}/ ({len(cards)} task cards)")
            else:
                errors.append(f"{tasks_dir}: tasks/ directory contains no *.md task cards")
        elif tasks_file_arg:
            errors.append(f"tasks plan not found: {tasks_path} (--tasks-file)")
        else:
            errors.append(
                f"tasks plan not found: {tasks_path} (or {tasks_dir}/) — run Phase 2 first"
            )
    return errors, passes


def resolve(spec_dir_arg: str, project_root_arg: str | None) -> tuple[Path, Path]:
    p = Path(spec_dir_arg)
    if project_root_arg:
        root = Path(project_root_arg)
        return root, p if p.is_absolute() or p.exists() else root / p
    if (p / "spec").is_dir():
        return p, p / "spec"
    if p.is_file():
        return p.parent, p
    if p.is_dir():
        return p.parent, p
    return p.parent, p


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter
    )
    parser.add_argument(
        "--spec-dir", default=".", help="spec directory, or project root that contains spec/ (default: .)"
    )
    parser.add_argument("--project-root", default=None, help="explicit project root")
    parser.add_argument("--tasks-file", default=None, help="explicit tasks.md path")
    parser.add_argument("--lane", choices=("full", "simple"), default="full")
    args = parser.parse_args(argv)

    errors, passes = validate(args.spec_dir, args.project_root, args.tasks_file, args.lane)
    for line in passes:
        print(line)
    for e in errors:
        print(f"[FAIL] {e}")
    if errors:
        print(f"RESULT: FAIL — {len(errors)} problem(s)")
        return 1
    print("RESULT: PASS — all artifact gates satisfied")
    return 0


if __name__ == "__main__":
    sys.exit(main())
