---
name: vibe-coding-pipeline
description: >
  Orchestrate a complete vibe-coding delivery pipeline from a vague
  requirement to release, with complexity routing, spec-before-code gating,
  fresh-subagent execution, TDD enforcement, two-stage review, and CI
  verification. Use when the user says "run the full pipeline", "run the
  full delivery pipeline for this feature", "take this from requirement to
  release", or "standardize this delivery"; when starting a new feature; or
  when a vague requirement must be carried through spec, plan, build,
  review, and ship. Do not run the full pipeline for tiny fixes such as a
  typo or a rename, one-off scripts, or one-off queries.
license: MIT
compatibility: >
  Requires git and a POSIX shell. Works best with agents that support
  subagents and file reading.
metadata:
  version: "1.0.0"
  paradigm: "Spec Kit × Superpowers double-trunk"
---

# Vibe Coding Pipeline

A gated orchestrator that turns a vague requirement into a released, verified
change. Spec Kit-style spec governance owns WHAT gets built; Superpowers-style
TDD owns HOW it is built. Every phase below declares its **inputs**, **actions**,
**outputs**, and **gate**. A failed gate always sends work back to the named
phase — never forward. Artifacts and command outputs are the only proof; an
agent's verbal "it passed" is not.

## When to trigger
- The user asks, in English or Chinese, for the whole flow: "run the full
  pipeline", "take this from requirement to release", "standardize this
  delivery, it's getting messy", "walk this through spec, plan, build,
  review, ship", "帮我从模糊需求跑到发布".
- You are handed a vague ask that has no spec, no acceptance criteria, and
  no release plan, and the user wants it delivered.
- You are starting a new feature and want gated delivery discipline instead
  of a one-shot code dump. A trivial one-line fix or a one-off script does
  NOT run this pipeline; it enters Phase 0 and exits through the Simple lane.

## Context discipline
- Load `references/*.md` on demand, one file per phase; NEVER load all
  references into context in one turn:
  - Phase 0 → `references/complexity-routing.md`
  - Phase 1 → `references/spec-template.md`
  - Phase 2 + 3 → `references/task-template.md`
  - Phase 4 → `references/review-checklists.md`
- Keep one running status line visible to the user:
  `lane=simple|medium|complex · phase=N · gate=pass|fail`.

## Global invariants
1. MUST copy the user's requirement verbatim into artifacts. NEVER paraphrase
   it and NEVER reduce it to a link.
2. MUST attach evidence to every technical fact: `file:line`, or a
   reproducible `command + cwd + result`. Everything else MUST be flagged as
   an assumption.
3. MUST keep delivery state explicit and layered:
   approved ≠ implemented ≠ verified ≠ merged ≠ deployed. NEVER merge or skip
   states.
4. MUST ask only about genuinely new decisions, each with a recommended
   option. NEVER re-ask what the repo, spec, or task-card already answers.
5. NEVER let a build subagent widen scope; uncovered decisions return to you
   (the orchestrator), and to the user when consequential.
6. A failed gate is a redirect, not an opinion: MUST NOT enter the next phase
   while the current gate is failing.

## Phase 0: Intake & complexity routing
**Input:** the user's raw requirement; repo state (read-only at this point).

**Action:**
1. Route into exactly one lane by `references/complexity-routing.md`:
   - **Simple** (≤2 weeks / solo): skip Phases 1, 3-subagent, and 4 as formal
     gates; brainstorm inline, then build with TDD. MUST still produce
     `task-card.md` carrying the verbatim requirement, explicit non-goals,
     and acceptance criteria; MUST still pass Phase 5 verification.
   - **Medium** (1–3 months / small team): run Phases 1–7 as written.
   - **Complex** (3+ months / multiple teams): run Phases 1–7, plus MUST
     keep a project constitution, run a clarify round, write ADRs under
     `docs/adr/`, and MUST split the spec per module.
2. Write `task-card.md`: goal; what is explicitly NOT being done; modules
   touched; risks; acceptance criteria; stop conditions (the concrete
   situations where you MUST stop and ask a human instead of proceeding).

**Output:** `task-card.md` + lane recorded.

**Gate:** card missing the verbatim requirement, the non-goals, the
acceptance criteria, or at least one stop condition → MUST go back and
complete the card; NEVER open Phase 1 on an incomplete card. Lane ambiguous →
ask exactly one question with a recommended default.

## Phase 1: Specify
**Input:** completed task-card, raw requirement, repo.

**Action:**
1. Create `spec/<ID>.md` from `references/spec-template.md`. The requirement
   section MUST be the user's words, unedited.
2. Every technical fact MUST carry evidence: `file:line` or
   `command + cwd + result`; the rest MUST sit under Assumptions, each with
   the risk if wrong.
3. Ask only genuinely new decisions, each question carrying a recommended
   option; NEVER stretch one decision into a questionnaire.
4. Initialize the status table with all five layer words unset. NEVER mark
   `approved` before the user has accepted the spec.
5. Complex lane: MUST split specs per module (`spec/<ID>-<module>.md`), MUST
   file architecture decisions as ADRs, and MUST run a constitution check
   per section.

**Output:** `spec/<ID>.md` reaching status `approved`.

**Gate:** evidence gap, missing status table, or an unanswered consequential
decision point → MUST fix first; NEVER enter Phase 2 while the spec status is
below `approved`.

## Phase 2: Plan & tasks
**Input:** `spec/<ID>.md` (approved), repo layout.

**Action:**
1. Decompose by `references/task-template.md`. Each task MUST be completable
   inside ONE fresh subagent invocation and MUST own its own acceptance
   criteria and verify command.
2. Mark parallel groups and MUST express dependency order explicitly; tasks
   in a dependency chain MUST NOT be dispatched concurrently.
3. Record per task: spec anchor input, allowed files, deliverable output,
   acceptance criteria, verify command, dependencies.
4. Cross-check: `python <skill>/scripts/validate_artifacts.py --spec-dir .`
   MUST return 0 on medium/complex lanes at this point, or the plan is
   incomplete.

**Output:** `tasks.md` where every task has input / output / acceptance /
verify / depends.

**Gate:** a task without acceptance criteria or a verify command, too large
for one subagent call, or with undeclared ordering → MUST be split or
finished first; spec not approved → fall back to Phase 1.

## Phase 3: Subagent build
**Input:** complete `tasks.md`, `spec/<ID>.md`, the dependency order.

**Action:**
1. For each task, in dependency order (parallel groups may run
   concurrently), dispatch ONE fresh subagent. A subagent sees ONLY its task
   and the anchored spec section; tasks MUST NOT share subagent context.
2. MUST preface every dispatch with this discipline (some hosts do not
   propagate skill guidance to fresh subagents — this is the known patch):

   > You are executing exactly one task of the vibe-coding-pipeline.
   > FIRST read your task card and the anchored section of spec/<ID>.md in
   > full before touching code. Practice Red-Green-Refactor: write the
   > acceptance check as a FAILING test first, add minimal production code
   > to make it pass, then refactor. You MUST NOT modify any file outside
   > the task's declared paths. If the task needs a decision the spec does
   > not cover, STOP and reply exactly `DECISION NEEDED: <question>`.

3. On `DECISION NEEDED`, resolve it against the spec or the user, record it
   in the spec decision log, then re-dispatch. NEVER let a subagent guess a
   missing decision.
4. Record each task's verify command WITH its real output inside tasks.md.
   NEVER accept a summary alone as task completion.

**Output:** per-task code + tests; verify transcripts appended to tasks.md.

**Gate:** verify command failed → MUST re-dispatch that task to a fresh
subagent with the failing output (one retry), then escalate; no failing-test-
first evidence → reject; files touched outside declared paths → reject and
re-run. NEVER mark a task complete without its command transcript.

## Phase 4: Review gates (two-stage)
**Input:** `spec/<ID>.md`, `tasks.md`, the complete diff since build start.

**Action:**
1. **Stage A — spec compliance**, per `references/review-checklists.md`:
   judge ONLY against the spec + tasks. Every in-scope item must map to diff
   hunks, nothing under explicit non-goals may be touched, and every
   acceptance command must have actually been re-run.
2. **Stage B — code quality**, same reference: boundary conditions,
   security, performance, maintainability. It MUST NOT start until Stage A
   has passed; the order itself is part of the process.
3. Record every finding with `file:line` and severity (blocking vs note).
   Blocking findings MUST be re-dispatched through Phase 3.

**Output:** recorded review findings; statuses updated (implemented, then
`verified pending CI` only after both stages pass).

**Gate:** Stage A fail → back to Phase 3 with the defect list; Stage B fail →
back to Phase 3 with the findings; running Stage B before Stage A passes is
itself a process violation. NEVER skip Stage A because the diff "looks
right".

## Phase 5: Verification
**Input:** code + tests (+ CI config when present).

**Action:**
1. The hard CI gates MUST all run and pass: unit tests, integration tests,
   type checking, lint, secret scan.
2. `verified` MUST be backed by reproducible commands and their real
   outputs, recorded next to the runs. NEVER count an agent's prose as
   verification.
3. Human diff review here targets only what machines cannot judge: intent
   and systemic risk. Keep it short; write down the verdict.

**Output:** verification transcript (per command: exit code + output
digest); status: verified.

**Gate:** any failing gate → route the fix through Phase 3 by re-dispatching
a fresh subagent with the failing output; NEVER advance to Phase 6 without
the full green transcript.

## Phase 6: Ship
**Input:** verified code; signed-off reviews.

**Action:**
1. Feature branch + PR. Commits MUST follow conventional commits
   (feat/fix/docs/test/chore).
2. Before release, confirm: CI fully green on the target branch; human diff
   review recorded; a rollback plan exists (revert path or down-migration).
3. Release keeps a human confirmation point by default; it is skippable only
   with a proven one-command rollback. NEVER mark `deployed` without release
   evidence (release id, version, or deploy log).
4. Update the status table: `merged`, then `deployed`, each with evidence.

**Output:** merged PR, release; statuses merged/deployed with evidence.

**Gate:** no rollback plan, red CI on the release branch, or a destructive
change without human confirmation → MUST NOT release; a failing release →
back to Phase 5.

## Phase 7: Debrief
**Input:** this run's artifacts, gate history, lane decision, rework count.

**Action:**
1. Distill what is reusable — vague-request patterns, gate catches, router
   corrections — into `AGENTS.md`, `docs/`, or a new sub-skill. The closer a
   recorded rule sits to production code, the more it MUST cite evidence
   over chat.
2. Complexity routing was wrong → MUST fix the examples in
   `references/complexity-routing.md`.
3. Apply the honesty clock: a sub-skill that has not reduced rework within
   a month MUST be deleted or rewritten.

**Output:** updated durable doc(s) and a debrief note with gate-hit counts.

**Gate:** no durable artifact updated → debrief incomplete; continue until at
least one rule got sharper or was explicitly retired.

## Quick Start
```bash
# 1) Install the skill where your agent loads it (Claude Code example):
mkdir -p ~/.claude/skills
cp -r /path/to/vibe-coding-pipeline ~/.claude/skills/

# 2) Open a brand-new repo and tell the agent one sentence:
#    "Run the full delivery pipeline on: <your requirement in one line>.
#     Take this from requirement to release, standardize the delivery."
#    Expected first reply: a lane decision + draft task-card.md — code only
#    appears after the spec is approved.

# 3) Audit artifact gates anytime (validator is stdlib-only):
python ~/.claude/skills/vibe-coding-pipeline/scripts/validate_artifacts.py \
  --spec-dir .            # pass the project root; it auto-detects spec/
```

Minimum layout the validator accepts for `--lane full`:

```text
task-card.md
spec/SP-001.md      # >=1 spec file: verbatim Requirement section,
                    # 5-state layering words, >=1 evidence marker
tasks.md            # or tasks/ — every task: acceptance + verify command
```
