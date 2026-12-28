---
name: writing-thesis
description: >
  用原生 Go 工具 thesisgen 把碩士論文原始檔（Markdown 子集章節、thesis.meta、refs.bib）組成零樣式純文字外觀的 Word 論文：
  以純 OOXML 組出 .docx，於 Windows 經 Word COM 量測目錄與跨頁表格後另存 .doc 與純向量 PDF，內容只用 Normal 段落與直接格式，
  並以 check 指令驗證原始檔與成品。涵蓋封面、題名頁、摘要、目錄、圖表目錄、章節與圖表公式編號、三線表與自動 (續) 跨頁切表、
  「步驟／規則」扁平多欄步驟表、MathType 公式、SVG 轉無邊界 Visio 與純向量 PDF/EMF 圖檔、13 類頂刊純向量與 Excel
  雙引擎統計圖表（含局部放大鏡、顯著性檢定雨雲圖、柏拉圖前緣、雷達圖、排班甘特圖、熱力圖、臨界差異圖、
  九大風格主題色系與 GridSpec 真多面板組合圖）、APA6 或 IEEE 內建書目引用。當使用者說
  「寫論文」「論文排版」「論文 doc」「碩士論文格式」「論文目錄頁碼」「三線表」「論文引用格式」「檢查論文格式」
  或操作 thesisgen、thesis.meta、refs.bib 時使用。純中文學術段落與公式引出語文體規範用 academic-writing；
  一般系統使用手冊用 writing-manuals；單獨產生公式或 Visio 檔用 using-mathtype、using-visio；
  批次抓取學術全文 PDF 用 using-endnote。
---

# writing-thesis（`thesisgen`）

作者專注撰寫內容，格式規則全部寫在原生 Go 編譯器 `thesisgen` 與靜態／成品檢查器裡。原始碼位於 `src/`（零外部 Go module 依賴），直接呼叫已編譯的執行檔即可，無須讀取原始碼。

## 執行環境與指令前置

直接透過 `PATH` 呼叫 `thesisgen`（請勿假設特定本機資料夾或相對路徑 `bin/thesisgen`）。可從 GitHub Releases 下載對應平台執行檔並放進系統 `PATH`，或於本技能 `src/` 目錄執行 `go build -ldflags "-s -w" -o thesisgen .`（Windows 為 `thesisgen.exe`）後加入 `PATH`。

## 原始檔目錄結構

```text
<src>/
├─ thesis.meta               書名、作者、指導教授、學校系所、日期、關鍵字、引用制（apa|ieee）與圖表預設設定
├─ abstract-zh.md            中文摘要（選用）
├─ abstract-en.md            英文摘要（選用）
├─ acknowledgement.md        誌謝（選用）
├─ chapters/NN-章名.md       每章一檔，依檔名排序，首行必為「# 章名」（含步驟／規則、公式、三線表與圖表）
├─ figures/*                 向量圖檔（.svg/.vsd 轉 Visio 嵌入，或 .emf/.pdf 純向量嵌入）
├─ charts/*.csv              產生統計圖表（預設純向量 EMF 引擎，可切 engine=excel 原生圖表）的資料檔
└─ refs.bib                  BibTeX 書目
```

## 指令

```text
thesisgen init    <src>                                      建立起手原始檔（不覆寫既有檔）
thesisgen check   <src> [--strict-prose] [--no-prose]        靜態檢查原始檔（引用、標籤與 @sec: 交叉參照、孤兒圖表、相對指稱、硬編碼節號、行內公式、公式內中文字、MathType 環境與可選散文警訊）
thesisgen build   <src> [-o 輸出主檔名] [--cite apa|ieee] [--no-word] [--no-mathtype]
thesisgen check   <檔.doc|檔.docx|檔.pdf>                     成品格式檢查（Normal 樣式、字型與分區字級、無段距、跨頁續表、編號連續，並對同目錄或指定 .pdf 檢測短尾行與頁面留白版面警訊）
thesisgen render  <檔.pdf> [-r dpi]                          每頁轉 PNG（pdftoppm）
thesisgen doctor  [--json]                                   分級檢查本機環境就緒狀態（Tier 0/1/2）
thesisgen version                                            列印二進位檔版本（亦支援 --version / -v）
```

`build` 完整管線：純 Go 組裝 OOXML `.docx` → Word COM 量測目錄、圖表目錄與跨頁表格列頁碼（預設對跨頁三線表切割並補上 `(續)` 標題；設 `table_onepage: 1` 或 `onepage=1` 時優先整表移至次頁、仍溢頁則退回 `(續)`，最多 8 輪收斂）→ 由 `.docx` 匯出 PDF、另存 `.doc`、背景喚醒 `Excel.Chart.8` 升級純向量預覽、由 `.doc` 匯出 PDF（若具備 `pdftotext` 則自動對 `.pdf` 輸出非阻斷版面警訊）→ 比對 `.docx` 與 `.doc` 的頁數與每個標題頁碼。
輸出 `<主檔名>.docx/.doc/.pdf/.docx.pdf/.pages.json`（預設輸出 `<src>/build/thesis`；引用預設 `apa`，可由 `thesis.meta` 或 `--cite ieee` 切換）。圖與 MathType 物件快取於 `<src>/.cache/`。

## 分級依賴

- **Tier 0（跨平台零依賴：`--no-word --no-mathtype`）**：Windows / macOS / Linux 皆可直接執行 `init`、`check <src>`、`build --no-word --no-mathtype` 產出純 OOXML `.docx`。
- **Tier 1（純向量統計圖與 PDF 驗收）**：Python（`matplotlib`、`scipy`、`numpy`）、Poppler（`pdftocairo`、`pdftoppm`、`pdftotext`）、LibreOffice（`soffice`）。
- **Tier 2（Windows 完整 `.doc`、頁碼收斂與 OLE 物件）**：Microsoft Word、Microsoft Excel（`engine=excel`）、MathType 7（可設 `MATHTYPE_PREFS` 環境變數指定 `.eqp`）、Microsoft Visio（`.svg`/`.vsd` 嵌圖），以及位於 `PATH` 的原生配套 CLI：`mathtype-cli`（`using-mathtype`，可設 `THESISGEN_MATHTYPE_BIN` 覆寫）與 `visio-cli`（`using-visio`，可設 `THESISGEN_VISIO_BIN` 覆寫）。
- Word 檔被開啟佔用時另存會失敗，只回報並請使用者關閉，不要強制結束 Word 進程。

## 工作流程

複製這份清單並逐項勾選：

```text
論文進度：
- [ ] 1. 前置規劃（動筆前）：先擬定章節邊界、段落骨架、唯一符號表與圖表清單並獲使用者確認（若專案另備寫作準則或 academic-writing 規範一併對齊；文獻與數據須核實原始來源）
- [ ] 2. 起手：若尚未建置專案目錄，執行 thesisgen init <src> 並填妥 thesis.meta
- [ ] 3. 撰寫與繪圖：依 references/chapter-syntax.md 與 references/figure-style.md 分節撰寫與製作圖表
- [ ] 4. 靜態前置檢查：執行 thesisgen check <src>（必要時加 --strict-prose）修至 0 problem(s)
- [ ] 5. 獨立審稿（選用）：重要定稿前以空白上下文檢視結構、符號與語言一致性，經使用者裁決後定點修正
- [ ] 6. 建置與成品檢查：執行 thesisgen build <src>（確認 docx 與 .doc 頁數與標題頁碼 0 差異），再執行 thesisgen check <輸出>.doc 修至 0 violation(s)，並依 PDF 版面警訊（短尾行、頁面留白 >20%）重排圖表位置或微調段落文字
- [ ] 7. 視覺驗收與交付：執行 thesisgen render <輸出>.pdf 抽看封面、目錄、圖表、公式與步驟頁，確認無壓線、無溢框、無跨頁孤立圖說後交付
```

## 工具內建的格式規則（摘要）

標準台灣碩士論文純文字版型：A4、上下 4 cm、左右 3 cm、頁尾距 3 cm、文件格線 18 pt 且 12 pt 內文段落對齊格線；標題（> 12 pt）與 6 pt 空白分隔行取消格線對齊並設單行間距；中文標楷體、西文 Times New Roman、內文 12 pt（緊密表格支援 10 pt）；章 18 pt、節 16 pt、第三層 14 pt、粗體；前置頁羅馬頁碼、正文阿拉伯頁碼、10 pt 置中。

純文字原則：不用任何樣式（全部 Normal 加直接格式）、無段前段後距、無清單編號與自動欄位（頁碼 PAGE 欄位除外）、目錄為打字條目加單一靠右點線定位點（不用縮排，其餘對齊靠打字空白）、換頁用分頁字元。三線表（支援表身 `|---|---|` 淡灰群組細線）與 `(D+1)` 欄扁平步驟表之儲存格邊界四邊為 0、無直線，跨頁三線表自動依 Word 實測切割並產生 `(續)` 標題。

- 原始檔欄位、巢狀步驟與圖表 Markdown 語法：[references/chapter-syntax.md](references/chapter-syntax.md)
- 版面規格、量測依據與 `check` 規則：[references/format-spec.md](references/format-spec.md)
- 圖與統計圖表的頂刊視覺設計規則：[references/figure-style.md](references/figure-style.md)

## 已知邊界（Limitations）

- 參考文獻中文格式目前針對期刊、學位論文、會議、書籍四類提供專用規則；其他類型自動落入通用格式。
- 封面行距以標準中文題名長度校準；英文題名頁若題目極長時可能溢頁，建議以 `render` 轉圖抽檢。
- 口試審定書頁為標準佔位頁，定稿前再以簽名掃描頁替換。
