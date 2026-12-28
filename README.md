# writing-thesis：專心寫論文內容，Word 排版、引用與頂刊圖表全交給 Go 編譯器

[![CI](https://github.com/AcaiHi/writing-thesis/actions/workflows/ci.yml/badge.svg)](https://github.com/AcaiHi/writing-thesis/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/AcaiHi/writing-thesis)](https://github.com/AcaiHi/writing-thesis/releases)
[![Go](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go&logoColor=white)](src/go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

**繁體中文** | [English](README.en.md)

寫台灣碩士論文最大的惡夢往往不是演算法或實驗，而是 **Word 格式**：系所要求交 `.doc`／`.docx`（寫 LaTeX 指導教授沒辦法開追蹤修訂），偏偏 Word 樣式一改就整本亂掉，自動目錄頁碼每次跑位，三線表跨頁就斷得難看，Office 內建公式存成 `.doc` 直接退化成模糊圖片，Excel 圖表轉存 `.doc` 還可能把數字座標誤判成「民國日期」。

這個專案同時是一個**零外部 Go 依賴的原生 Go CLI 編譯器（`thesisgen`）**與 **Agent Skill**。你只管用乾淨的 Markdown 子集、一份 `thesis.meta` 與一份 `refs.bib` 寫內容；所有格式規則（A4 18 pt 文件格線、零樣式純文字外觀、跨頁自動 `(續)` 切表、扁平無框線步驟表、APA6／IEEE 雙制書目與中文筆畫排序、MathType 多行對齊公式、13 類頂刊純向量統計圖表與 9 套色系）全部寫死在編譯器與 `check` 檢查器裡，交出 `.docx`、`.doc` 與純向量 `.pdf`。

**目錄**：[它能幫你做什麼](#它能幫你做什麼) · [它怎麼運作](#它怎麼運作) · [分級環境需求](#分級環境需求) · [實戰演化與效能實測](#實戰演化與效能實測) · [原始檔長什麼樣](#原始檔長什麼樣) · [進階：直接跑 CLI](#進階直接跑-cli) · [安裝](#安裝) · [常見問題](#常見問題) · [版本演進](CHANGELOG.md)

---

## 它能幫你做什麼

| 你想做的事 | 直接這樣跟 Agent 說 |
|---|---|
| 開一份符合規範的碩論原始檔 | 「幫我用 `writing-thesis` 建一份碩士論文起手目錄，填好封面與章節骨架」 |
| 讓 Word 看起來像乾淨純文字 | 「不要用 Word 標題樣式跟段距，全部 Normal 加直接格式，18 pt 格線、標楷體配 Times New Roman」 |
| 一鍵切換 APA6 與 IEEE 引用 | 「內文先用 APA6 編譯成 `.doc`，另外再輸出一份 IEEE 編號版」 |
| 處理跨頁長表與最佳值強調 | 「這張實驗比較表用 10 pt 排緊一點，跨頁自動切開補 `(續)`，最佳值用 `==...==` 標皇家藍粗斜體」 |
| 畫出頂刊等級的統計圖表 | 「把 `charts/*.csv` 畫成 `ocean` 主題的 2x2 多面板純向量圖，或切換 `engine=excel` 讓教授雙擊改數據」 |
| 撰寫複雜演算法步驟與多行公式 | 「把演算法流程排成無框線『步驟／規則』巢狀步驟表，多行對齊公式用 MathType 嵌入並檢查兩位數編號」 |
| 送審前把格式抓到零違規 | 「跑 `thesisgen check` 檢查原始檔與 `.doc` 成品，確認目錄頁碼與 `.docx` 零差異後轉圖驗收」 |

---

## 它怎麼運作

`thesisgen` 的核心全部由純 Go 標準庫寫成（零第三方 Go module），將「跨平台可獨立執行的純 OOXML 編譯與靜態稽核」和「Windows 桌面軟體自動化」清楚切開：

![writing-thesis 端對端論文編譯與格式稽核架構](docs/diagrams/architecture-zh.png)

> 本架構流程圖由原生 Go 繪圖工具 `actflow` v1.1.0 依宣告式 YAML 編譯產生（[查看純向量 SVG](docs/diagrams/architecture-zh.svg) · [YAML 流程定義](docs/diagrams/architecture-zh.yaml)）。

### 核心設計特色

1. **零樣式純文字外觀**：整份文件只用 `Normal` 樣式與直接格式，沒有 `Heading 1`、沒有段前段後距、沒有自動清單編號、沒有自動目錄欄位；指導教授直接在 Word 裡改字加評註也不會觸發連鎖走版。
2. **Word 量測驅動之跨頁 `(續)` 切表**：建置時透過 Word COM 實測每張三線表的表頭與每一列所在頁碼，跨頁時自動切分為「`表 X.Y  名稱`」與下一頁「`表 X.Y  名稱 (續)`」，初表與續表鎖定完全一致的自然欄寬，並把跨切點原本的垂直合併 `^` 首列自動還原為上格文字。
3. **`(D+1)` 欄扁平無框線步驟表**：取代內嵌子表格，徹底避開 ECMA-376 規定儲存格結尾必含 `<w:p/>` 在 18 pt 格線下撐出幽靈空行的問題；步驟內夾陳列公式會自動切表並保持前後欄寬一致。
4. **頂刊純向量與原生 Excel 雙繪圖引擎**：
   - 預設 `engine=emf`（內嵌 2,225 行 `Matplotlib + SciPy` 腳本，透過 `//go:embed` 編進單一執行檔、執行期走 stdin 零暫態 `.py` 落盤）：支援 **13 類圖表**（`line`、`band`、`raincloud`/`violin` 含 Mann-Whitney U 顯著性檢定、`box`、`bar`、`hbar`、`stacked`、`combo`、`pareto`、`radar`、`heatmap`、`gantt`、`cd` 臨界差異圖）、**9 大主題色系**（`classic`、`bw` 黑白純向量斜紋、`nature`、`science`、`ieee`、`okabe`、`nord`、`ocean`、`editorial`）、幾何預裁切局部放大鏡（`inset=1`）與真 `GridSpec` 多面板組合圖。
   - 可選 `engine=excel`：純 Go 直接組裝 DrawingML 與 BIFF8 相容工作表（自動設 `<c:auto val="0"/>` + `inlineStr` 根治繁中 Excel「民國日期」地雷），轉存 `.doc` 後於背景喚醒 `Excel.Chart.8` 將 150 DPI 模糊預覽升級為 100% 純向量 EMF，且在 Word 裡雙擊仍可開啟 Excel 改數據。
5. **內建雙制書目引擎（APA6 / IEEE）**：無須安裝 EndNote 或 Zotero 外掛即可直接解析 `refs.bib`，完整支援機構作者（`{{...}}`）、單／多位編者 `(Ed.)`/`(Eds.)`、8 位作者截斷（`. . .`）、`Advance online publication.`、中英文完整日期 `misc`、同年作者 `a/b` 消歧與 Windows 中文筆畫排序。

---

## 分級環境需求

不用一次裝齊所有軟體才能開始寫論文，`thesisgen doctor` 會依三層依賴告訴你目前就緒到哪一層：

| 等級 | 可用功能 | 環境需求 | 支援平台 |
|---|---|---|---|
| **Tier 0** | `init`、`check <src>`、`build --no-word --no-mathtype`（產出純 OOXML `.docx`） | **零依賴**（僅單一 `thesisgen` 執行檔） | Windows / macOS / Linux / CI |
| **Tier 1** | 13 類純向量統計圖表（`engine=emf`）、外部 `.pdf` 向量嵌圖、`render` 轉圖驗收與 PDF 短尾行（含縮排步驟表與跨頁頁首孤字）／頁面留白版面警訊 | Python 3.9+（`matplotlib`、`scipy`、`numpy`）、Poppler（`pdftocairo`、`pdftoppm`、`pdftotext`）、LibreOffice（`soffice`） | Windows / macOS / Linux |
| **Tier 2** | 真實頁碼目錄收斂、跨頁 `(續)` 自動切表、`.doc` 另存與純向量 PDF、MathType 7 公式、無邊界 Visio `.vsd`、原生 `Excel.Chart.8` | Microsoft Word（必選）、Excel / MathType 7 / Visio（按需選配）及 `PATH` 上的 `mathtype-cli` / `visio-cli`（可用 `MATHTYPE_PREFS`、`THESISGEN_MATHTYPE_BIN`、`THESISGEN_VISIO_BIN` 覆寫） | Windows |

---

## 實戰演化與效能實測

本引擎歷經多份真實碩士論文全章撰寫、跨頁實驗大表、多行數學推導與數十張圖表的實戰打磨，每一次演化皆對應真實踩過的坑（完整脈絡見 [CHANGELOG.md](CHANGELOG.md)）：

| 現場踩過的坑 | 問題根因 | `thesisgen` 正式解法 |
|---|---|---|
| 公式 `(4.10)` 以上編號斷成兩行 | 舊版公式三欄表右欄僅 `553 twips` | 擴寬為 `eqColSide = 720 twips`（`720 / 7064 / 720`）並納入回歸斷言 |
| 原生 Excel 圖表轉 `.doc` 變 150 DPI 鋸齒且橫軸變「民國日期」 | Word `SaveAs2(.doc)` 只存點陣預覽；繁中 Excel 把數字類別軸誤判日期 | 強制 `catAx <c:auto val="0"/>` + `inlineStr`，另存後背景喚醒 `Excel.Chart.8` 升級純向量 EMF |
| LibreOffice SVG 轉 EMF 三大偏移／裁切／溢框缺陷 | 忽略 `<clipPath>`、`alpha < 1` 偏移 `+10 pt`、四邊固定內裁 `14.6 pt` | Go 端 `flattenSVGOpacity` 預混白底、Liang-Barsky 幾何預裁切與 `17.5 pt` 四角定錨緩衝 |
| 大型實驗表跨頁斷裂或垂直合併首列懸空 | 單純 `tblHeader` 無法輸出「`(續)`」表標題且易留孤立表頭 | Word COM `Measure-Tables` 實測列頁碼，自動拆表鎖定一致欄寬並還原跨切點 `^` 合併文字 |
| 內文「第一章為緒論…」與「問題上表現」被 `check` 誤報 | 純靠字首與子字串比對缺乏語境判斷 | 章標題改看字級（`> 12 pt`），相對指稱排除「表現／表示／表達／表演」並寫入自動化測試 |
| 缺乏前置診斷，缺工具要等到 build 中途才失敗 | 9 項選配依賴分散於不同階段 | 新增純 Go `thesisgen doctor [--json]` 分級預檢與 `WINWORD.EXE` 鎖檔提醒 |

### 效能基準測試（Go Micro-Benchmarks）

實測環境：Intel Core i7-14700F、Go 1.24、`windows/amd64`（`go test -run=NONE -bench=Benchmark -benchmem -count=3 ./...`）：

| 基準測試項目 | 場景說明 | 平均耗時 | 記憶體配置 |
|---|---|---:|---:|
| `BenchmarkParseInline` | 含交互參照、`==最佳值==`、行內公式、BibTeX 引用與中西文間距排版 | **6.29 us/op** | 10.5 KB / 84 allocs |
| `BenchmarkCiteFormatAPA` | 中英文混合 `refs.bib` 解析、APA6 排序與參考文獻表組裝 | **160.3 us/op** | 259.1 KB / 705 allocs |
| `BenchmarkCheckSource` | 完整原始檔靜態檢查（引用、標籤含 `{#sec:...}`／`@sec:...`、括號、相對指稱／硬編碼節號、公式零中文與散文警訊） | **820.4 us/op**（0.82 ms） | 1.27 MB / 2,957 allocs |
| `BenchmarkBuildPureOOXML` | 完整碩論起手專案純 Go OOXML 組裝與 `.docx` ZIP 封裝 | **5.63 ms/op** | 1.73 MB / 3,146 allocs |

全套件通過 Ubuntu + Windows 雙平台 `go test -race -cover ./...` CI 綠燈，涵蓋 11 組核心回歸測試與破壞性 `.docx` 違規注入驗證，整體語句覆蓋率 **60.8%**（不含 Windows 專屬 COM 路徑之純 Go 核心覆蓋率超過 80%）。

---

## 原始檔長什麼樣

執行 `thesisgen init my-thesis` 就會產出乾淨可編譯的起手專案：

```text
my-thesis/
├─ thesis.meta               學校、系所、題目、作者、指導教授、日期、cite (apa|ieee)、chart_theme
├─ abstract-zh.md            中文摘要
├─ abstract-en.md            英文摘要
├─ acknowledgement.md        誌謝
├─ chapters/01-緒論.md       各章 Markdown（含三線表、巢狀步驟表、公式、圖表與引用）
├─ figures/                  向量圖檔（.svg / .vsd / .emf / .pdf）
├─ charts/                   統計圖表資料檔（.csv）
└─ refs.bib                  BibTeX 書目
```

章節語法直覺好讀（完整規格見 [references/chapter-syntax.md](references/chapter-syntax.md)）：

```markdown
# 緒論 {#sec:intro}

## 研究背景 {#sec:bg}

如 @sec:bg 與 @tbl:perf 所示，本方法在測試案例中表現穩定 [@key2020]，主要目標如式 @eq:obj 所示。

$$ f(x) = \sum_{i=1}^{n} w_i x_i $$ {#eq:obj}

步驟一：讀取測試資料並初始化候選解。
步驟二：依序評估鄰域移動並套用更新規則：
   規則一：若目標值改善，立即更新全域最佳解。
   規則二：若未改善，保留原解並進入下一輪。

Table: 方法效能比較 {#tbl:perf font=10}
| 方法 | 成本 | 時間 (s) |
|---|---|---|
| 本研究 | ==120.5*== | 2.1 |
|---|---|---|
| 基準方法 | 138.4 | 3.5 |
```
> 於三線表表身插入額外 `|---|---|---|` 分隔列，會在上一組末列下方繪製不佔額外列高之 `0.5 pt` 石板淡灰細橫線（`#CBD5E1`），跨頁切點恰好落在群組邊界時自動恢復 `1.5 pt` 黑底線。

---

## 進階：直接跑 CLI

```powershell
# 1. 檢查本機 Tier 0 / 1 / 2 環境就緒狀態
thesisgen doctor

# 2. 建立起手論文原始檔
thesisgen init ./my-thesis

# 3. 靜態檢查原始檔（--strict-prose 可將中文散文警訊升格為錯誤）
thesisgen check ./my-thesis
thesisgen check ./my-thesis --strict-prose

# 4. 跨平台純 OOXML 建置（不需 Word 或 MathType）
thesisgen build ./my-thesis --no-word --no-mathtype

# 5. Windows 完整建置（量頁碼、自動切 (續) 表、輸出 .docx / .doc / .pdf）
thesisgen build ./my-thesis -o ./my-thesis/build/thesis
thesisgen build ./my-thesis --cite ieee -o ./my-thesis/build/thesis-ieee

# 6. 稽核成品格式（確認 0 violation）並轉圖抽檢
thesisgen check ./my-thesis/build/thesis.doc
thesisgen render ./my-thesis/build/thesis.pdf -r 150

# 7. 查看版本
thesisgen --version
```

---

## 安裝

### 方式一：直接下載預編譯執行檔（推薦）

到 [GitHub Releases](https://github.com/AcaiHi/writing-thesis/releases) 下載對應平台的單一執行檔（`windows-amd64.exe`、`darwin-arm64`、`darwin-amd64`、`linux-amd64`）並核對 `checksums.txt`。

### 方式二：從原始碼編譯（需要 Go 1.24+）

```bash
git clone https://github.com/AcaiHi/writing-thesis.git
cd writing-thesis/src
go build -ldflags "-s -w" -o ../bin/thesisgen .
# Windows: go build -ldflags "-s -w" -o ../bin/thesisgen.exe .
```

### 作為 Agent Skill 安裝（Claude Code / Antigravity / Codex）

將本專案放進你的 Agent 技能目錄（例如 `~/.claude/skills/writing-thesis`），並將下載或編譯的 `thesisgen`（Windows 為 `thesisgen.exe`）加入系統 `PATH` 即可；若需 MathType 公式或 SVG 轉無邊界 Visio，一併將 `mathtype-cli` 與 `visio-cli` 加入 `PATH`。

---

## 常見問題

**可以在 macOS 或 Linux 上使用嗎？**
可以。`init`、`check <src>`、`build --no-word --no-mathtype` 與純向量圖表（Tier 0 + Tier 1）皆可跨平台執行；只有在需要 Microsoft Word 實測目錄頁碼、另存 Word 97-2003 `.doc` 或呼叫 MathType 7／Visio COM 時才需要 Windows（Tier 2）。

**為什麼不直接用 Pandoc 或 LaTeX？**
LaTeX 難以與習慣用 Word 追蹤修訂的指導教授協作；Pandoc 產出的 `.docx` 高度依賴樣式表與欄位，存成 `.doc` 後常出現格線錯位、OMML 公式變點陣圖與三線表邊界跑掉。`thesisgen` 直接以純 Go 輸出零樣式純文字外觀 OOXML，兼顧純文字版控的乾淨與 Word 開啟即用的穩定。

**執行 `build` 時 Word 顯示另存失敗怎麼辦？**
通常是目標 `.doc` 或 `.docx` 正被 Microsoft Word 開啟鎖定。先關閉該檔案（`thesisgen doctor` 也會提示目前執行中的 `WINWORD.EXE` PID）再重跑即可；工具絕不會強制結束你正在編輯的 Word 視窗。

---

## 授權條款

本專案採 [MIT License](LICENSE) 釋出。
