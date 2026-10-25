# Spec template (Phase 1) — spec/<ID>.md

Copy this whole file, fill it, keep the headings. Verbatim is a MUST: the
Requirement section carries the user's unedited words — no paraphrase, no
link. Anything not copied verbatim here is not the requirement.

## Requirement (verbatim — copy the user's wording, do not edit)
> <original requirement text>

## In scope
- <one item per line, each phrased as an outcome>

## Explicit non-goals (what we are NOT doing)
- <anything adjacent that could drift into scope>

## Modules touched
- <path/component> — <why it changes>

## Evidence (facts only; every fact needs one row)
Format: `file:line` for code facts, or `command + cwd + result` for
environment facts. Anything without a row below is an assumption.

| ID | Fact | Evidence |
|---|---|---|
| F1 | <claim> | `src/report_cli.py:42` or `pip list @ ./ ==> click 8.1.7` |

## Assumptions (each states risk + how it gets resolved)
| ID | Assumption | Risk if wrong | Resolution path |
|---|---|---|---|
| A1 | <assumption> | <what breaks> | <test / user confirm / spike> |

## Open questions (ONLY genuinely new decisions; each with a recommendation)
| # | Question | Recommended option | Asked → answered when |
|---|---|---|---|
| Q1 | <one real decision> | <the option you would pick by default> | <user reply placeholder> |

## Acceptance criteria (each testable, each with its command)
| AC | Criterion | Verify command | Expected |
|---|---|---|---|
| AC-1 | dry-run prints the plan and writes nothing | `python -m report_cli --dry-run` | plan text; no files changed |

## Status (approved ≠ implemented ≠ verified ≠ merged ≠ deployed)
NEVER merge two states; a state change MUST cite the evidence line.

| State | Set? | Evidence |
|---|---|---|
| approved | - | <user accepted spec v1: chat ref / date> |
| implemented | - | <tasks.md: all tasks complete with transcripts> |
| verified | - | <verification transcript location> |
| merged | - | <PR id> |
| deployed | - | <release / version> |

## Decision log
| # | Decision | Reason | Evidence |
|---|---|---|---|
| D1 | <decision> | <why> | <ev id or user reply> |

## Complex-lane add-ons
- Constitution check: one line per section saying which constitution rule
  applies (or that the constitution must first be written).
- ADR: `docs/adr/NNNN-<slug>.md` for each architecture decision, linked
  from the Decision log.
