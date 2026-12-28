# writing-thesis: Write Content in Markdown, Let a Pure-OOXML Go Compiler Handle Word Formatting, Citations, and Publication Charts

[![CI](https://github.com/AcaiHi/writing-thesis/actions/workflows/ci.yml/badge.svg)](https://github.com/AcaiHi/writing-thesis/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/AcaiHi/writing-thesis)](https://github.com/AcaiHi/writing-thesis/releases)
[![Go](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white)](src/go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

[繁體中文](README.md) | **English**

The hardest part of delivering an academic thesis in Microsoft Word is rarely the research itself—it is fighting Word formatting. Styles drift across chapters, table-of-contents page numbers go stale after every edit, multi-page three-line tables break awkwardly, Office Math equations degrade into blurry bitmaps when saved as `.doc`, and Excel charts can even misinterpret numeric categories as calendar dates on localized Windows installations.

This project provides both a **zero-Go-dependency native Go compiler (`thesisgen`)** and an **Agent Skill**. You write clean Markdown chapters, a `thesis.meta` file, and a `refs.bib` bibliography; every layout rule (A4 18pt document grid, style-free plain-text appearance, Word-measured cross-page `(續)` table splitting, flat borderless step tables, dual APA6/IEEE citations with CJK stroke sorting, MathType multiline aligned equations, and 13 publication-grade vector chart types across 9 themes) is enforced in code and audited by `thesisgen check`.

**Contents**: [What It Does](#what-it-does) · [How It Works](#how-it-works) · [Tiered Requirements](#tiered-requirements) · [Field Evolution & Benchmarks](#field-evolution--benchmarks) · [Source Layout](#source-layout) · [CLI Reference](#cli-reference) · [Installation](#installation) · [FAQ](#faq) · [Changelog](CHANGELOG.md)

---

## What It Does

| What you want | Just ask your Agent |
|---|---|
| Bootstrap a formatted thesis project | "Initialize a thesis workspace with `writing-thesis` and set up `thesis.meta` and chapter files" |
| Enforce plain-text-appearance Word output | "Avoid Word heading styles and paragraph spacing; use Normal + direct formatting on an 18pt grid" |
| Switch between APA6 and IEEE styles | "Compile the thesis to `.doc` in APA6, plus a second IEEE-numbered build" |
| Handle wide cross-page tables & best values | "Use 10pt compact cells, auto-split across pages with continuation captions, and highlight best values via `==...==`" |
| Generate publication-grade charts | "Render `charts/*.csv` as a 2x2 vector multi-panel figure in the `ocean` theme, or switch to `engine=excel` for editable charts" |
| Format nested algorithm steps & equations | "Build flat borderless step/rule tables and embed multiline aligned MathType equations with 2-digit numbers" |
| Audit formatting to zero violations | "Run `thesisgen check` on both source files and the `.doc` deliverable, then render PNG pages for visual QA" |

---

## How It Works

The core of `thesisgen` is written purely with the Go standard library (zero third-party Go modules), cleanly separating cross-platform pure-OOXML assembly and static auditing from optional Windows Office COM automation:

![writing-thesis End-to-End Thesis Build and Format Audit Architecture](docs/diagrams/architecture-en.png)

> Architecture diagram compiled from declarative YAML using the native Go tool `actflow` v1.1.0 ([View Vector SVG](docs/diagrams/architecture-en.svg) · [YAML Source](docs/diagrams/architecture-en.yaml)).

### Key Architectural Highlights

1. **Zero-Style Plain-Text Appearance**: Every paragraph uses `Normal` with explicit direct formatting—no `Heading` styles, no before/after paragraph spacing, no list numbering, and no automatic TOC fields. Advisors can edit or add comments directly in Word without triggering cascading layout corruption.
2. **Word-Measured Cross-Page Table Splitting**: During build, Word COM (`Measure-Tables`) reads the real page number of every table caption and row. Cross-page three-line tables are automatically split with matching continuation captions (`(續)`), locked identical column widths across pages, and restored top-row labels wherever a vertical merge (`^`) crosses the page break.
3. **`(D+1)`-Column Flat Borderless Step Tables**: Replaces nested sub-tables to eliminate the ECMA-376 trailing `<w:p/>` ghost-line bug under an 18pt grid. Display equations inside steps split the table cleanly while preserving uniform column widths.
4. **Dual Publication Chart Engines (`emf` & `excel`)**:
   - Default `engine=emf` (2,225-line `Matplotlib + SciPy` engine bundled via `//go:embed`, piped through stdin with zero temp `.py` files on disk): supports **13 chart types** (`line`, `band`, `raincloud`/`violin` with Mann-Whitney U significance bars, `box`, `bar`, `hbar`, `stacked`, `combo`, `pareto`, `radar`, `heatmap`, `gantt`, `cd`), **9 themes** (`classic`, `bw` vector-hatched print, `nature`, `science`, `ieee`, `okabe`, `nord`, `ocean`, `editorial`), geometry-clipped zoom insets (`inset=1`), and true `GridSpec` multi-panel composites.
   - Optional `engine=excel`: pure Go generates DrawingML + BIFF8-safe `.xlsx` sheets (forcing `<c:auto val="0"/>` and `inlineStr` to prevent localized Excel date corruption), then activates `Excel.Chart.8` in the background after saving `.doc` to upgrade 150 DPI raster previews into 100% vector EMF while remaining double-click editable in Excel.
5. **Built-In APA6 / IEEE BibTeX Engine**: Parses `refs.bib` without EndNote/Zotero plugins, supporting institutional authors (`{{...}}`), single/multiple editors `(Ed.)`/`(Eds.)`, APA6 8+ author ellipsis (`. . .`), `Advance online publication.`, full-date `misc` entries, same-author-year disambiguation (`a/b`), and Windows CJK stroke ordering.

---

## Tiered Requirements

You do not need every external tool installed to start writing. Run `thesisgen doctor` to see your readiness across three tiers:

| Tier | Capabilities | Dependencies | Platforms |
|---|---|---|---|
| **Tier 0** | `init`, `check <src>`, `build --no-word --no-mathtype` (pure OOXML `.docx`) | **None** (single `thesisgen` binary) | Windows / macOS / Linux / CI |
| **Tier 1** | 13 vector chart types (`engine=emf`), external `.pdf` vector embedding, `render` PNG QA, and PDF short-tail (including indented step tables and cross-page widows) / sparse-page layout warnings | Python 3.9+ (`matplotlib`, `scipy`, `numpy`), Poppler (`pdftocairo`, `pdftoppm`, `pdftotext`), LibreOffice (`soffice`) | Windows / macOS / Linux |
| **Tier 2** | Real TOC page convergence, cross-page `(續)` table splitting, `.doc` & vector PDF export, MathType 7 equations, borderless Visio `.vsd`, editable `Excel.Chart.8` | Microsoft Word (required for `.doc`/pages), Excel / MathType 7 / Visio (optional as needed), plus `mathtype-cli` and `visio-cli` on `PATH` (configurable via `MATHTYPE_PREFS`, `THESISGEN_MATHTYPE_BIN`, `THESISGEN_VISIO_BIN`) | Windows |

---

## Field Evolution & Benchmarks

Every safeguard in `thesisgen` came from real full-length thesis production runs (see [CHANGELOG.md](CHANGELOG.md) for the full timeline):

| Production Pain Point | Root Cause | `thesisgen` Fix |
|---|---|---|
| 2-digit equation numbers `(4.10)` wrapped onto 2 lines | Right column was `553 twips` | Widened to `eqColSide = 720 twips` (`720 / 7064 / 720`) with regression check |
| Excel charts in `.doc` degraded to blurry 150 DPI bitmaps & turned numeric axes into dates | Word `SaveAs2(.doc)` writes low-res raster preview; localized Excel auto-parses numeric categories | Forced `catAx <c:auto val="0"/>` + `inlineStr`, plus background `Excel.Chart.8` EMF preview upgrade |
| LibreOffice SVG -> EMF shifted translucent elements `+10pt`, ignored `<clipPath>`, and cropped `14.6pt` | LibreOffice Draw EMF export quirks | Go-side `flattenSVGOpacity`, Liang-Barsky geometry pre-clipping, and `17.5pt` anchored padding |
| Long experimental tables broke poorly across pages and orphaned `^` vertical merges | `tblHeader` alone cannot emit continuation captions or restore merged top cells | Word COM `Measure-Tables` + `emitTable` auto-split with locked widths and `^` label restoration |
| Checker false positives on prose starting with chapter numbers or phrases containing `上表現` | Naive prefix and substring matching | Chapter heading detection checks font size (`> 12pt`); relative-ref check excludes compound words |
| Missing external tools only discovered mid-build | 9 optional tools spread across stages | Added pure-Go `thesisgen doctor [--json]` with active `WINWORD.EXE` lock detection |

### Go Micro-Benchmarks

Measured on Intel Core i7-14700F, Go 1.24, `windows/amd64` (`go test -run=NONE -bench=Benchmark -benchmem -count=3 ./...`):

| Benchmark | Workload | Mean Latency | Memory / Allocs |
|---|---|---:|---:|
| `BenchmarkParseInline` | Cross-refs, `==best==` highlight, inline math, BibTeX cite, and CJK spacing | **6.29 us/op** | 10.5 KB / 84 allocs |
| `BenchmarkCiteFormatAPA` | Mixed CJK/English `refs.bib` parsing, APA6 sorting, and reference list rendering | **160.3 us/op** | 259.1 KB / 705 allocs |
| `BenchmarkCheckSource` | Full source static check (citations, labels incl. `{#sec:...}`/`@sec:...`, parentheses, relative/hardcoded section refs, zero-CJK math, prose) | **820.4 us/op** (0.82 ms) | 1.27 MB / 2,957 allocs |
| `BenchmarkBuildPureOOXML` | End-to-end pure-Go OOXML assembly and `.docx` ZIP packaging | **5.63 ms/op** | 1.73 MB / 3,146 allocs |

All tests pass with `go test -race -cover ./...` on both Ubuntu and Windows CI (60.8% total statement coverage; >80% across pure-Go non-COM core logic), including destructive `.docx` tampering checks.

---

## Source Layout

Running `thesisgen init my-thesis` scaffolds a ready-to-build workspace:

```text
my-thesis/
├─ thesis.meta               School, department, title, author, advisor, date, cite (apa|ieee), chart_theme
├─ abstract-zh.md            Chinese abstract (optional)
├─ abstract-en.md            English abstract (optional)
├─ acknowledgement.md        Acknowledgement (optional)
├─ chapters/01-緒論.md       Chapters in Markdown subset (tables, step tables, equations, charts, cites)
├─ figures/                  Vector diagrams (.svg / .vsd / .emf / .pdf)
├─ charts/                   Chart datasets (.csv)
└─ refs.bib                  BibTeX bibliography
```

See [references/chapter-syntax.md](references/chapter-syntax.md), [references/format-spec.md](references/format-spec.md), and [references/figure-style.md](references/figure-style.md) for complete syntax and visual rules.

```markdown
Table: Method Comparison {#tbl:perf font=10}
| Method | Cost | Time (s) |
|---|---|---|
| Proposed | ==120.5*== | 2.1 |
|---|---|---|
| Baseline | 138.4 | 3.5 |
```
> Inserting an extra `|---|---|---|` row inside a three-line table body draws a zero-extra-height `0.5pt` slate light-gray rule (`#CBD5E1`) beneath the preceding row; vertical merges (`^`) never cross it, and a cross-page split landing on the group boundary automatically restores the thick `1.5pt` black bottom rule.

---

## CLI Reference

```bash
# 1. Inspect Tier 0 / 1 / 2 environment readiness
thesisgen doctor
thesisgen doctor --json

# 2. Scaffold starter thesis directory
thesisgen init ./my-thesis

# 3. Run static source checks (--strict-prose promotes prose warnings to errors)
thesisgen check ./my-thesis
thesisgen check ./my-thesis --strict-prose

# 4. Cross-platform pure-OOXML build (no Word or MathType required)
thesisgen build ./my-thesis --no-word --no-mathtype

# 5. Full Windows build (page convergence, cross-page table split, .docx / .doc / .pdf)
thesisgen build ./my-thesis -o ./my-thesis/build/thesis
thesisgen build ./my-thesis --cite ieee -o ./my-thesis/build/thesis-ieee

# 6. Audit deliverable format and render PNG pages for visual QA
thesisgen check ./my-thesis/build/thesis.doc
thesisgen render ./my-thesis/build/thesis.pdf -r 150

# 7. Print binary version
thesisgen --version
```

---

## Installation

### Option 1: Prebuilt Binaries (Recommended)

Download the single binary for your platform (`windows-amd64.exe`, `darwin-arm64`, `darwin-amd64`, `linux-amd64`) from [GitHub Releases](https://github.com/AcaiHi/writing-thesis/releases) and verify against `checksums.txt`.

### Option 2: Build from Source (Go 1.24+)

```bash
git clone https://github.com/AcaiHi/writing-thesis.git
cd writing-thesis/src
go build -ldflags "-s -w" -o ../bin/thesisgen .
# Windows: go build -ldflags "-s -w" -o ../bin/thesisgen.exe .
```

### Install as an Agent Skill (Claude Code / Antigravity / Codex)

Place or symlink this repository in your Agent skills directory (e.g., `~/.claude/skills/writing-thesis`) and add `thesisgen` (or `thesisgen.exe`) to your system `PATH`. For MathType equations and SVG-to-Visio conversion, also install `mathtype-cli` and `visio-cli` onto `PATH`.

---

## FAQ

**Can I run this on macOS or Linux?**
Yes. Tier 0 (`init`, `check <src>`, `build --no-word --no-mathtype`) and Tier 1 (`engine=emf` vector charts and `render`) work cross-platform. Windows is only required for Tier 2 (Microsoft Word page measurement, `.doc` conversion, and MathType 7 / Visio / Excel COM).

**Why not just use Pandoc or LaTeX?**
LaTeX does not fit advisor workflows that require Word Track Changes, while Pandoc `.docx` outputs rely heavily on Word styles and fields that frequently break when converted to `.doc`. `thesisgen` compiles directly to plain-text-appearance OOXML so you get Git-friendly Markdown authoring with rock-solid Word deliverables.

**What if Word fails to save `.doc` because the file is open?**
Close the open `.doc` / `.docx` in Microsoft Word and re-run `thesisgen build`. `thesisgen doctor` also warns when active `WINWORD.EXE` processes are detected; the tool never force-kills user Word sessions.

---

## License

Released under the [MIT License](LICENSE).
