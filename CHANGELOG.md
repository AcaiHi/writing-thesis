# Changelog

本檔案記錄 `writing-thesis`（`thesisgen`）從純 OOXML 碩士論文編譯器誕生、歷經多章真實論文撰寫與圖表渲染實戰打磨，到去敏開源化、分級診斷與完整回歸測試覆蓋的演進歷程與架構取捨。

---

## [1.4.0] - 2026-12-29

新增三線表表身資料群組石板淡灰細分隔線（`0.5 pt`、`#CBD5E1`），零額外列高消耗並自動隔離垂直合併與處理跨頁切點底線（#16）。

### Added
- **表身資料群組分隔線（`src/source.go`、`src/format.go`、`src/table.go`）**：在 `Block` 新增 `RowSep map[int]bool`，於表頭首條 `|---|---|` 之後再度出現之分隔列（含對齊標記寫法）僅標記前一資料列不產生空白列；新增 `ruleBodyGroup = 4`（`0.5 pt`）與 `ruleBodyGroupHex = "CBD5E1"`，對標記列（含群組表頭間隔欄 `spacerW`）輸出淡灰底線，並於 `sameZone` 阻止垂直合併 `^` 跨組誤合併。
- **跨頁續表協調與文件同步（`src/table.go`、`references/chapter-syntax.md`、`references/format-spec.md`、`README.md`、`README.en.md`）**：若續表切點恰好落在群組邊界上，分段末列自動維持標準 `1.5 pt` 黑色底線，續表內部群組線索引同步重映射；並於雙語 README 與語法／版面規格檔補齊用法說明。
- **回歸與邊界測試（`src/inline_table_test.go`）**：新增 `TestBodyGroupSeparatorLightGrayRuleAndCrossSplitSuppression` 與 `TestBodyGroupSeparatorEdgeGuards`，涵蓋單頁淡灰線、跨頁切點黑底線、群組表頭間隔欄連續線、連續表頭分隔列忽略、末列分隔列維持粗黑底線、跨組 `^` 隔離及續表內部索引重映射。

### Fixed
- **續表跨分隔線誤還原 `^` 文字（`src/table.go`）**：於 `emitTable` 向上回溯還原續表首列 `^` 的迴圈補入 `if k.RowSep[up] { break }` 守門，避免跨頁切點恰好落在群組分隔線時將上一群組標籤誤帶入下一群組，行為與單頁 `sameZone` 隔離一致。

---

## [1.3.0] - 2026-12-27

新增標題 `{#sec:鍵}`／`@sec:鍵` 動態節次交叉參照，並於靜態檢查攔截硬編碼節號與數學公式內中文字（#15）。

### Added
- **標題 `{#sec:鍵}` 標籤與 `@sec:鍵` 交叉參照（`src/source.go`、`src/build.go`、`references/chapter-syntax.md`）**：支援在 `#`、`##`、`###` 標題尾端選填 `{#sec:鍵}`（自標題顯示文字與目錄條目剝離），`numberLabels()` 依層級展開為 `第X章`、`c.s 節`、`c.s.sub 節`，兼顧單章獨立預覽與全書合編零編號漂移；未引用之標題標籤不觸發孤兒標籤錯誤。
- **硬編碼節號與公式內中文字靜態檢查（`src/check.go`、`src/inline.go`）**：抽出 `findHardSecRef` / `checkHardSecRef` 於內文、清單項目與表格儲存格攔截硬編碼節號（如 `1.2 節`、`3.3.2 節`，排除 `v1.2 節` 與 `1.2.3.4 節` 等非節次字串，並修正同行含相對指稱時略過硬編碼節號檢查的漏報）；於 `mathRuns` 與 `checkEqMathType` 禁止行內與陳列數學式夾雜 CJK 中文字元。
- **回歸與邊界測試（`src/check_test.go`、`src/inline_table_test.go`、`src/source_build_test.go`）**：新增 `TestCheckHardSecRefAndEdgeGuards` 與 `TestCheckSourceSectionLabelsAndRejectsViolations` 驗證跨章 `@sec:` 參照、未引用標題標籤、表格／正文硬編碼節號與行內／陳列公式中文攔截；同步修復 `TestEndToEndPureOOXMLBuildAndCheckDoc` 內 `@sec:ch1` 改變 run 邊界後破壞性 `sz=26` 注入改為斷言必定命中。

---

## [1.2.1] - 2026-12-24

擴充 PDF 版面短尾行檢測以涵蓋縮排步驟／規則／清單項目與跨頁頁首孤字，並排除 `參考文獻` 區段 DOI 尾行與常見誤報（#14）。

### Fixed
- **縮排步驟表與跨頁孤字短尾行檢測（`src/layout_pdf.go`、`references/format-spec.md`）**：抽出 `isWrappedParaTail` 將單欄左緣範圍放寬至 `82–260 pt`（涵蓋一般段落、同縮排層延續行與標籤欄寬 `<= 68 pt` 之次行內文），並支援跨頁頁首孤字檢測；同步排除行高 `> 13.8 pt` 標題、前一行以 `。：！？` 結束、同列具左右鄰居與 `參考文獻` 區段 DOI 尾行（進入 `附錄` 或新章後恢復檢測）。
- **回歸與邊界測試（`src/layout_pdf_test.go`）**：新增 `TestStepTableAndCrossPageShortTails` 與 `TestStepTableAndCrossPageEdgeGuards`，驗證多層步驟／規則孤字、跨頁頁首孤字、句尾標點排除、`參考文獻` 略過與 `附錄` 恢復、跨頁距離守門、標題行高與左欄鄰居排除。

---

## [1.2.0] - 2026-12-23

新增單頁完整表格換頁保護與毫秒級非阻斷式 PDF 版面警訊（短尾行與頁面留白率檢測），並補齊對應單元測試與邊界覆蓋（#13）。

### Added
- **單頁完整表格換頁模式（`src/table.go`、`src/build.go`）**：支援全域 `table_onepage: 1`（`thesis.meta`）與單表 `onepage=1` / `onepage=0` 覆寫。當表格跨頁且尚未插入表前分頁時，優先於表標題前插入分頁嘗試整表留在同一頁；若移至新頁頂端仍跨頁，下一輪 Word 量測（上限調整為 8 輪）自動退回 `(續)` 續表切分。
- **非阻斷式 PDF 版面警訊（`src/layout_pdf.go`、`src/check.go`、`src/doctor.go`）**：透過 Poppler `pdftotext -bbox-layout` 掃描匯出 PDF 或 `thesisgen check <檔.doc|.docx|.pdf>` 正文區（自動跳過目錄頁），回報圖表題注折行短尾行（`< 96 pt`）、段落孤字短尾行（`< 60 pt`）與非章末頁底部留白過高（`> 20%`）之 `warning: layout page ...`（結束碼維持 `0`），並於 `thesisgen doctor` Tier 1 補齊 `Poppler:pdftotext` 探測。
- **回歸與邊界測試（`src/inline_table_test.go`、`src/layout_pdf_test.go`）**：補齊 `onepage` 全域／單表覆寫與溢頁退回 `(續)` 切分測試、空／損毀 XML、章末前頁（`參考文獻`）與同行右欄排除測試，以及 stub `pdftotext` 非阻斷 CLI 檢測。

### Fixed
- 同步更新 `src/main.go` usage 與 `references/format-spec.md` 說明，消除 `<file.pdf>` 旗標說明與 Word 實測退回 `(續)` 機制的文碼落差。

---

## [1.1.1] - 2026-12-14

徹底解除外部技能資料夾與舊 Python 腳本耦合，全面升級為純 `PATH` 原生 CLI 契約並接入 `AcaiHi/skill-ci` Hygiene Gate（#9）。

### Changed
- **解耦跨技能外部工具呼叫（`src/assets.go`、`src/doctor.go`、`src/doctor_windows.go`）**：移除掃描本機 Agent 目錄呼叫跨技能 Python 腳本的 `skillScript()`；MathType 公式批次轉檔改透過 `PATH` 呼叫 `mathtype-cli build <out> --file <list>`（支援 `THESISGEN_MATHTYPE_BIN` 覆寫），SVG 轉無邊界 `.vsd` 改透過 `PATH` 呼叫 `visio-cli convert <in> <out>`（支援 `THESISGEN_VISIO_BIN` 覆寫）。
- **環境診斷升級與單元測試補齊**：`thesisgen doctor` 的 Tier 2 檢查改為驗證 `CLI:mathtype-cli` 與 `CLI:visio-cli` 於 `PATH` 或覆寫環境變數之可用性，並於 `src/source_build_test.go` 補齊 `t.TempDir()` 隔離之環境變數覆寫、`PATH` 探測與缺檔降級測試。
- **文件純 `PATH` 契約與 CI 衛生閘門**：更新 `SKILL.md`、`README.md`、`README.en.md`、`references/figure-style.md`、`evals/evals.json` 移除任何特定技能中樞路徑假設與舊腳本引用，並於 `.github/workflows/ci.yml` 接入 `AcaiHi/skill-ci/.github/workflows/skill-hygiene.yml@v1`。

---

## [1.1.0] - 2026-12-11

完成全面去敏獨立開源化、修正 6 處文件與程式碼漂移、新增分級環境診斷與 `//go:embed` 繪圖模組拆分、補齊純 Go 核心回歸測試與效能微基準，並補全雙語文件與 `actflow` 純向量架構圖（#1、#2、#3、#4、#5、#6、#7、#8）。

### 架構取捨：純 Go 核心與外部橋接邊界
- **為什麼主編譯器與稽核器採 100% 純 Go 標準庫**：OOXML ZIP 封裝、Markdown 子集解析、BibTeX APA6/IEEE 書目引擎、三線表跨頁切割運算與成品 XML 違規掃描全部零外部依賴，單一執行檔毫秒級啟動，讓 macOS / Linux / CI 不需安裝 Word 或 Python 即可執行 `init`、`check <src>` 與 `build --no-word --no-mathtype`（Tier 0）。
- **為什麼保留 Windows PowerShell COM 橋接（`com_windows.go`）與非 Windows 優雅降級（`com_other.go`）**：Microsoft Word 的中英文斷行與 18 pt 格線分頁引擎無法由 LibreOffice 或純 Go 精準重現，且 Word COM 具大量動態命名參數；透過 build tag 將 COM 隔離至 `com_windows.go` 並在非 Windows 回傳清楚降級訊息，兼顧 4 平台交叉編譯綠燈與 Windows 零頁碼漂移。
- **為什麼以 `//go:embed` 拆分 Python 統計繪圖引擎（`src/embed/plot_emf.py`）而非硬用 Go 重寫**：KDE 雨雲圖、Mann-Whitney U 檢定、Friedman-Nemenyi 臨界差異圖與 `GridSpec` 多面板在 Go 生態欠缺等效頂刊品質替代；改以 `//go:embed` 內嵌並透過 stdin 執行，既維持單一二進位檔與零暫態 `.py` 落盤，又能讓繪圖引擎獨立接受 Python AST／語法檢驗。

### Added
- **分級環境診斷 `thesisgen doctor [--json]`（#3、#4）**：一次盤點 Tier 0（純 Go OOXML）、Tier 1（Python + Matplotlib/SciPy/NumPy、Poppler `pdftocairo`/`pdftoppm` 含 WinGet 路徑自動探測、LibreOffice）與 Tier 2（Windows Word/Excel/Visio/MathType 7 登錄狀態、`.eqp` 偏好檔、配套腳本與執行中 `WINWORD.EXE` 鎖檔提醒）；非 Windows 自動標示 Tier 2 為 `skipped`。
- **版本與文體稽核旗標（#1、#2）**：新增 `thesisgen version` / `--version` / `-v`（由 `-ldflags "-s -w -X main.version=..."` 注入），並於 `thesisgen check` 新增 `--strict-prose`（將中文散文警訊升格為非零錯誤）與 `--no-prose`。
- **純 Go 核心回歸測試與微基準測試（#5、#6）**：新增 `cite_test.go`、`inline_table_test.go`、`source_build_test.go`、`bench_test.go`，完整覆蓋歷史 BibTeX 邊界、跨頁 `(續)` 切表與 `^` 合併格還原、端對端純 OOXML 建置＋破壞性 `checkDoc` 驗證、9 套色系與 6 類原生 Excel 圖表生成，總語句覆蓋率達 **60.8%**（純 Go 非 COM 核心 >80%），附 4 項真實 Micro-Benchmarks。
- **雙語文件、純向量架構圖與評測套件（#7、#8）**：以 `actflow v1.1.0`（`--theme clean --strict-uml`，0E/0W）繪製 `docs/diagrams/architecture-{zh,en}.{yaml,svg,png}`，補齊對稱雙語 `README.md` / `README.en.md`、`evals/evals.json` 與 `evals/eval-record.json`。

### Fixed & Changed
- **一次修平 6 處 Doc-Code 矛盾（#1、#2）**：同步更新跨頁 `(續)` 自動切表規格、`eqColSide = 720` 公式三欄寬（`720 / 7064 / 720`）、`==最佳值==`（`#1D4ED8` 粗斜體）與 10 pt (`sz=20`) 表格字級、全 9 套主題色系（`assets.go` 同步補齊 `ocean` 與 `editorial`），並移除 `SKILL.md` 已完成的浮水印 TODO。
- **消除硬寫本機路徑（#1、#2）**：支援 `MATHTYPE_PREFS`、`THESISGEN_MATHTYPE_SCRIPT`、`THESISGEN_VISIO_SCRIPT` 環境變數覆寫與多路徑自動探測；`findPdftoppm` 同步支援由 `pdftocairo` 同層 WinGet 套件目錄自動尋找 `pdftoppm`。

---

## [1.0.0] - 2026-11-30（去敏公開基線，還原 2026-11-18 至 11-30 演進成果）

將實戰淬鍊完成的純 OOXML 論文編譯器與檢查器全面去敏（清除所有真實人名、特定學校系所預設與私有儲存庫路徑），拆分跨平台 build tag（`com_windows.go` / `com_other.go`、`strokes_windows.go` / `strokes_other.go`），並配置 MIT `LICENSE`、Ubuntu + Windows 雙平台 CI 與 4 平台自動化 Release。

### 歷史關鍵里程碑（2026-11-18 ~ 2026-12-10）
- **2026-11-18**：確立「零樣式純文字外觀 `.doc`」與「格式規則全進編譯器與 `check`」架構，實作 18 pt 格線、純文字目錄點線定位、三線表與 APA6/IEEE 內建書目。
- **2026-11-19**：導入 `(D+1)` 欄扁平無框線步驟表消除 ECMA-376 幽靈空行；診斷並根治原生 Excel 圖表存 `.doc` 退化為 150 DPI 點陣圖與繁中「民國日期」地雷；誕生純向量 `Matplotlib -> PDF -> SVG -> EMF` 雙繪圖引擎。
- **2026-11-22**：擴寬公式編號欄 `eqColSide = 720` 容納雙位數編號（如 `(4.15)`）；修補 BibTeX 機構作者、多位編者 `(Eds.)`、8 人截斷、`Advance online publication.`、SVG `orient="auto-start-reverse"` 自動改寫與相對指稱／章標題誤判。
- **2026-11-27**：整合多行對齊公式環境（`aligned`/`align`/`split`/`gathered`/`gather`）檢查與首批 Go 單元測試（`check_test.go`）。
- **2026-12-03**：實作 Word 量測驅動之跨頁三線表自動 `(續)` 切分、10 pt 緊密表格、`==最佳值==` 強調語法與現代清爽配色主題（`ocean`、`editorial`）。
