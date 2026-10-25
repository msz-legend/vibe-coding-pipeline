# Task plan template (Phases 2–3) — tasks.md

Header line first (put the dependency picture above the task cards):

```text
Order: T-101 → T-102 → T-104 ; parallel group PG-A = T-102 + T-103 (after T-101)
```

Rules:
- One task = ONE fresh subagent invocation. If it does not fit, split it.
- Every task owns acceptance criteria and a verify command. "I did it" is
  not a completion signal; the command transcript is.
- A subagent sees only its task card plus the anchored spec section; tasks
  never share subagent context.
- Tasks in a dependency chain MUST NOT be dispatched concurrently.

## Task T-101 — <short imperative title>
- **Spec anchor:** spec/SP-001.md — In scope item N
- **Input:** <files/context the subagent may read>
- **Output:** <files created/changed + expected shape>
- **Acceptance criteria:**
  - [ ] AC-1 <testable statement>
  - [ ] AC-2 <testable statement>
- **Verify:** `pytest tests/test_report_cli.py -q` (must print `... passed`)
- **Depends on:** none
- **Parallel group:** — (sequential)
- **Scope guard:** decision not covered by the spec → STOP, reply
  `DECISION NEEDED: <question>`; never guess.
- **Size limit:** ~1 subagent call (~≤5 files, ~≤400 LOC changed)

## Task T-102 — <title>   [P]
(same fields; put `[P]` in every heading whose task may run concurrently
with others in the same parallel group)

Red-Green-Refactor inside the subagent:
1. **Red:** turn the task's Acceptance criteria into a failing test or a
   failing acceptance check BEFORE writing production code.
2. **Green:** add the minimal production change that makes it pass.
3. **Refactor:** clean up without breaking the passing check.

Dispatch preamble (the orchestrator pastes this into every subagent prompt —
some hosts do not propagate skill guidance to fresh subagents; see SKILL.md
Phase 3):

> You are executing exactly one task of the vibe-coding-pipeline. FIRST
> read your task card and the anchored section of spec/<ID>.md in full
> before touching code. Practice Red-Green-Refactor. You MUST NOT modify
> any file outside the task's declared paths. If the task needs a decision
> the spec does not cover, STOP and reply exactly `DECISION NEEDED: <q>`.

On completion, the task card gains one line:
`**Result:** all AC pass; verify transcript: <appended below>`, and the
actual command output is appended under a transcript heading.
