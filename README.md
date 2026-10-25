# vibe-coding-pipeline

A gated agent skill for end-to-end vibe-coding delivery: complexity routing,
spec-before-code gating, fresh-subagent TDD build, two-stage review, CI
verification, and debrief. Compatible with any AgentSkills host (Claude Code,
OpenCode, and similar harnesses).

## Install

Copy the folder into your host's skills root, keeping the folder name
identical to the skill name:

- Claude Code: `~/.claude/skills/vibe-coding-pipeline`
- OpenCode: `~/.config/opencode/skills/vibe-coding-pipeline`

```bash
git clone https://github.com/msz-legend/vibe-coding-pipeline
mkdir -p ~/.config/opencode/skills && cp -r vibe-coding-pipeline ~/.config/opencode/skills/
```

## Trigger

Say things like "run the full pipeline", "take this from requirement to
release", "standardize this delivery", or, in Chinese, "帮我从模糊需求跑到发布".

## Layout

- `SKILL.md` — the gated orchestrator: intake/routing → specify → plan →
  subagent build → two-stage review → verification → ship → debrief
- `references/` — lane routing, spec/task templates, review checklists
- `scripts/validate_artifacts.py` — stdlib-only artifact gate checker

## Validate artifacts anytime

```bash
python vibe-coding-pipeline/scripts/validate_artifacts.py --spec-dir <project-root>
```

See `SKILL.md` for the full gate rules, the subagent dispatch patch, and a
Quick Start.
