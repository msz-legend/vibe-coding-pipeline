# Complexity routing (Phase 0)

Pick exactly one lane. When torn between two, route UP to the heavier lane
unless the user explicitly downsizes after seeing the recommendation.

## Signals
| Signal | Simple | Medium | Complex |
|---|---|---|---|
| Duration | ≤ 2 weeks | 1–3 months | 3+ months |
| Team | solo | small team | multiple teams |
| Files touched | < 10 | tens | hundreds / several repos |
| Data or contract changes | none | minor, localized | schema / public API |
| Irreversibility (deploys, migrations, payments) | none | low | high |
| Compliance / security surface | none | internal | regulated or auth |

Two or more signals landing in the heavier column → classify heavier. A
boundary case (one signal says simple, one says medium) → ask the user ONE
question with a recommended default before continuing.

## What each lane produces
| Artifact | Simple | Medium | Complex |
|---|---|---|---|
| task-card.md | required | required | required |
| spec/<ID>.md | skipped (card carries acceptance) | required | required, split per module |
| tasks.md / subagents | optional (inline TDD) | required | required + module owners |
| ADR docs/adr/ | no | optional | required for architecture decisions |
| constitution | no | optional | required |
| Review gate | 1 self-review against card | Stage A + B | Stage A + B per module |

## Examples
1. "Add a --dry-run flag to our CLI with tests and docs" → **Simple**:
   short, solo, no contract change. Brainstorm + TDD inline; keep the
   task-card with acceptance criteria; still run the verification command.
2. "Build usage analytics with a dashboard for the beta customers" →
   **Medium**: new pages plus a tracking pipeline; run the full pipeline
   exactly as written in SKILL.md.
3. "Migrate payments to a new processor across three services" →
   **Complex**: money, irreversible, multiple teams; constitution + clarify
   round + ADRs + per-module specs, plus a rollback rehearsal before Phase 6.

## Stop conditions to copy into task-card.md
Write stop conditions as concrete triggers, e.g.:
- any change would alter default behavior, exit codes, or public contracts
  that the requirement says MUST NOT change;
- an assumption proves false (evidence contradicts a spec fact);
- blocked on a missing credential, paid API, or environment permission;
- the same gate fails twice in a row on the same phase;
- the user asks to skip a gate — redirect them to this file's lane rules;
  the work stays `un-verified` unless the user knowingly accepts the risk
  and the spec decision log records it.
