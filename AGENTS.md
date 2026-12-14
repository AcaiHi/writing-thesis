# AGENTS.md — writing-thesis

## Mission & Scope
- Single responsibility: build plain-text-look thesis `.docx`, `.doc`, and vector PDFs from Markdown/BibTeX sources via `thesisgen`.
- Core deliverables: `thesisgen` Go CLI (`src/`), `SKILL.md`, `references/`, bilingual docs, and `actflow` diagrams.
- Source of truth: modify OOXML/chart/Word COM/lint logic in `src/` and thesis format rules in `SKILL.md`; keep `evals/eval-record.json` current.

## Non-Goals (Out of Scope)
- Do not author general software manuals (use `writing-manuals`) or standalone Visio/MathType assets (`using-visio`, `using-mathtype`).
- Do not absorb EndNote PDF downloading (`using-endnote`) or prose-style rules (`academic-writing`) into core CLI formatting.
- Move detailed formatting specs and chart gallery docs to `references/` instead of bloating `SKILL.md`.

## Engineering & Hygiene Red Lines
- Run `go vet ./...` and `go test -race -count=1 ./...` in `src/` before pushing.
- Run `skill-lint check . --profile oss-skill --git-log --strict` (zero Emoji, zero PII, zero `Co-Authored-By`).
- Never push binaries or machine-local paths; keep `SKILL.md` concise and `PATH`-based.
