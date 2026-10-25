# Review checklists (Phase 4)

## Order rule
Stage A runs first and passes → only then Stage B. Reversing the order is a
process violation. Stage A fail → back to Phase 3 with the defect list;
Stage B fail → back to Phase 3 with the findings. Findings are written as
`file:line` + severity (blocking / note).

## Stage A — spec compliance (judge ONLY spec + tasks + diff)
- [ ] Re-read the verbatim requirement; list anything the diff does not
      serve — MUST be empty to pass.
- [ ] Every In-scope item maps to at least one diff hunk (record item →
      `file:line`).
- [ ] NOTHING in the Explicit non-goals was touched; a hit here is an
      automatic Stage A failure.
- [ ] Every acceptance criterion's verify command was actually re-run in
      this review, and the recorded output matches "Expected".
- [ ] Every task card ends with `**Result:** ... transcript` — no task is
      complete on a summary alone.
- [ ] Decisions taken during the build are recorded in the spec Decision
      log; undocumented decisions → blocking.
- [ ] Status fields were updated honestly (implemented at most; never
      verified/merged prematurely).

## Stage B — code quality (only after Stage A passes)
- [ ] Boundary conditions: empty, zero, negative, huge, unicode, concurrent
      callers covered by tests.
- [ ] Error handling: no swallowed exceptions; messages actionable; no bare
      `except:`.
- [ ] Security: no injection paths, no hard-coded secrets, untrusted input
      validated, authorization checked (secret scan still runs in Phase 5).
- [ ] Performance: no obvious O(n²) on the hot path, no N+1 queries, no
      unbounded caches.
- [ ] Maintainability: naming reads without the diff context; no duplicated
      logic; tests assert behavior, not implementation details.
- [ ] Style: only flag what the linter cannot fix; NEVER block on formatting
      handled by tooling.
- [ ] Regression scope: did the change silently alter documented behavior
      the spec did not ask to change? → blocking, back to Phase 3.

## Recording template
Append to the PR/review notes:

```text
Stage A: PASS|FAIL — findings: <list or 'none'>
Stage B: PASS|FAIL — blocking: <file:line ...> ; notes: <file:line ...>
Routing: <'proceed to Phase 5' | 'back to Phase 3 for T-1xx (reason)'>
```
