---
name: writing-thesis
description: >
  用 Go 工具 thesisgen 把碩士論文（Markdown 子集章節、thesis.meta、refs.bib）組成台灣碩士論文純文字版型的 Word 論文：
  以純 OOXML 組出 docx，經 Word 量測目錄頁碼後另存 .doc 與 PDF，內容只用 Normal 段落與直接格式（純文字外觀），
  並以 check 指令檢查原始檔與成品。涵蓋封面、題名頁、摘要、目錄、圖表目錄、章節與圖表公式編號、三線表、
  「步驟／規則」巢狀步驟表、MathType 公式、SVG 轉 VSD 與純向量 PDF/EMF 圖檔、13 類頂刊純向量與 Excel
  雙引擎統計圖表（含局部放大鏡、顯著性檢定雨雲圖、柏拉圖前緣、雷達圖、排班甘特圖、熱力圖、臨界差異圖、
  七大風格主題色系與 GridSpec 真多面板組合圖）、APA6 或 IEEE 引用。當使用者說
  「寫論文」「論文排版」「論文 doc」「標準碩士論文格式」「論文目錄頁碼」「三線表」「論文引用格式」「檢查論文格式」
  或操作 thesisgen、thesis.meta、refs.bib 時使用。純中文學術段落與公式引出語文體規範用 academic-writing；
  一般使用手冊用 writing-manuals；單獨產生公式或 Visio 檔用 using-mathtype、using-visio。
---

# writing-thesis

作者只寫內容，格式規則全部寫在工具裡。工具原始碼在 ``src/`（原始碼）`，
執行檔為 `$HOME/.claude/skills/writing-thesis/bin/thesisgen.exe`（在 `src/` 執行 `go build -ldflags "-s -w" -o ../bin/thesisgen.exe .` 重建）。
需求來源：`本工具實測基準與 `references/`USER-REQUIREMENTS-v2.md`（優先於本檔）。
完整範例：``examples/sample-thesis/``（`src/` 為原始檔，`sample.doc`、`sample-ieee.doc` 為成品）。

```
<src>/
├─ thesis.meta               書名、作者、指導教授、日期、關鍵字、引用制（apa|ieee）等設定
├─ abstract-zh.md            中文摘要（選用）
├─ abstract-en.md            英文摘要（選用）
├─ acknowledgement.md        誌謝（選用）
├─ chapters/NN-章名.md       每章一檔，依檔名排序，首行必為「# 章名」（含步驟／規則、公式、三線表等）
├─ figures/*                 向量圖檔（.svg/.vsd 轉 Visio 嵌入，或 .emf/.pdf 純向量嵌入）
├─ charts/*.csv              產生統計圖表（預設走純向量 EMF 引擎，可切 engine=excel 原生圖表）的資料檔
└─ refs.bib                  BibTeX 書目
```

## 指令

直接執行 `$HOME/.claude/skills/writing-thesis/bin/thesisgen.exe`：

```
thesisgen init   <src>                         建立起手原始檔（不覆寫既有檔）
thesisgen check  <src>                         原始檔：缺漏引用鍵、未被引用的文獻、未定義標籤、孤兒圖表、相對指稱（上表／下圖）、圖表標題句尾句號、假雙欄空白分隔欄、中文字間殘留空白、全形括號、無法排版的行內公式
thesisgen build  <src> [-o 輸出主檔名] [--cite apa|ieee] [--no-word] [--no-mathtype]
thesisgen check  <檔.doc|檔.docx>              成品：只允許 Normal、字型與字級、無段距、允許的段落功能、段落間空行、表格邊界 0、無直線、編號連續
thesisgen render <檔.pdf> [-r dpi]             每頁轉 PNG（pdftoppm）
```

`build` 流程：組 docx → Word 量目錄與圖表目錄頁碼（最多三輪至穩定）→ 由 docx 匯出 PDF、另存 .doc、
背景喚醒 `Excel.Chart.8` 並鎖定寬高將預覽升級為純向量 EMF、由 .doc 匯出 PDF → 比對 docx 與 .doc 的頁數與每個標題頁碼。
輸出 `<主檔名>.docx/.doc/.pdf/.docx.pdf/.pages.json`。預設輸出 `<src>/build/thesis`；引用預設 `apa`（可由 `thesis.meta` 或 `--cite ieee` 切換）。
圖與 MathType 物件快取在 `<src>/.cache/`。

依賴：Windows、Word、Visio、MathType 7、Excel、LibreOffice（`soffice.exe`）、Poppler（`pdftocairo`、`pdftoppm`）、
Python（含 `matplotlib`、`scipy`、`numpy` 及 `using-mathtype`／`using-visio` 腳本）。
Word 檔被開著時另存會失敗，只回報並請使用者關閉，不要強制結束程式。

## 工作流程（寫審合一標準工作流）

複製這份清單並逐項勾選：

```
論文進度：
- [ ] 1. 前置鎖定（動筆前）：讀取專案寫作規範（若專案另備寫作準則檔）及 academic-writing（writing-format.md、equation-format.md、視需要 citation-format.md）；先擬定章節邊界、段落骨架、唯一符號與主定名表、圖表清單並獲使用者確認（文獻與實驗數據須先核實原始來源）
- [ ] 2. 起手：若尚未建置專案目錄，執行 thesisgen init <src> 並填妥 thesis.meta
- [ ] 3. 撰寫與繪圖：依 references/chapter-syntax.md、references/figure-style.md 與 academic-writing（含規則八文圖雙向對照與跨圖接力、規則十概念優先與反磨平、規則十一微觀構詞與朗讀節奏）分節起草與繪製圖表；概念圖完稿後於主流程先渲染 PNG 完成遮文盲測與算術形式驗證（未過即返工）
- [ ] 4. 靜態前置檢查（第一、二層防線）：執行 thesisgen check <src> 修至 0 problem(s)；檢視章節大綱與符號一致性
- [ ] 5. 獨立三軌審稿（第三層防線）：嚴禁於寫作原對話自我順讀了事；載入 reviewing-thesis 技能以空白上下文平行派發結構、符號、語言三位唯讀審稿員，彙整 Blocker > Major > Minor 清單經使用者裁決後回主流程定點修正
- [ ] 6. 建置與成品檢查：執行 thesisgen build <src>（確認 docx 與 .doc 頁數與標題頁碼 0 差異），再執行 thesisgen check <輸出>.doc 修至 0 violation(s)
- [ ] 7. 視覺驗收與發布：執行 thesisgen render <輸出>.pdf（或 300 DPI 轉圖）抽看封面、目錄、圖表、公式與步驟頁，確認無壓線、無溢框、無跨頁孤立圖說；有瑕疵回步驟 3–6 重跑，獲使用者確認後再同步發布
```

## 工具內建的格式規則（摘要）

標準碩士論文純文字版型：A4、上下 4 cm、左右 3 cm、頁尾距 3 cm、文件格線 18 pt 且 12 pt 內文段落對齊格線；
標題（> 12 pt）與 6 pt 空白分隔行取消格線對齊並設單行間距；中文標楷體、西文 Times New Roman、內文 12 pt；
章 18 pt、節 16 pt、第三層 14 pt、粗體；前置頁羅馬頁碼、正文阿拉伯頁碼、10 pt 置中。
純文字原則：不用任何樣式（全部 Normal 加直接格式）、無段前段後距、無清單編號與欄位（頁碼 PAGE 欄位除外）、
目錄為打字條目加單一靠右點線定位點（不用縮排，其餘對齊靠打字空白）、換頁用分頁字元。三線表與 `(D+1)` 欄扁平巢狀步驟表之儲存格邊界四邊為 0、無直線。

- 原始檔欄位、巢狀步驟與圖表 Markdown 語法：[references/chapter-syntax.md](references/chapter-syntax.md)
- 版面規格、量測依據與 `check` 規則：[references/format-spec.md](references/format-spec.md)
- 圖與 Excel 原生圖表的頂刊視覺設計規則：[references/figure-style.md](references/figure-style.md)

## 未完成（TODO）

- 浮水印：`thesis.meta` 設 `watermark: logo.jpg`（校徽可由範本 docx 的 `word/media/image1.jpeg` 取得）即每頁置中套印褪色校徽；已實測 .doc 匯出 PDF 的位置大小與定稿範本一致（143×124 pt）。口試審定書頁最後以簽名掃描頁替換。
- 參考文獻中文格式只做期刊、學位論文、會議、書籍四類；其他類型落到通用格式。
- 封面行距依範本 PDF 目測對齊，未逐行量測；英文題名頁一頁放得下，題目超長時可能溢頁。
