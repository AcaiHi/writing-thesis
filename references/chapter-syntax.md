# 原始檔與章節 Markdown 語法

## 目錄
- thesis.meta 欄位
- 章節區塊與行內語法總表
- 步驟與規則巢狀語法
- 原生 Excel 圖表與多面板組合圖語法
- 自動排版與標點規則

## thesis.meta 欄位

每行 `key: value`（`#` 開頭為註解）：

- 封面與題名頁（中文）：`school_zh`、`institute_zh`、`degree_zh`、`title_zh`、`student_zh`、`advisor_zh`、`date_zh`
- 題名頁（英文）：`title_en`、`student_en`、`advisor_en`、`advisor_title_en`、`date_en`、`place_en`、`school_en`、`institute_en`、`degree_en`、`field_en`
- 摘要與誌謝：`keywords_zh`（以全形分號 `；` 分隔）、`keywords_en`、`ack_sign`（以 `|` 分行）
- 引用與書目：`cite`（預設 `apa`，可設 `ieee`；亦可由 CLI `--cite` 覆寫）、`etal`（`true` 啟用 APA et al. 規則）、`bib`（預設 `refs.bib`）
- 圖表與其他：`chart_engine`（預設 `emf` 純向量繪圖引擎，設為 `excel` 則預設改產可雙擊編輯之 `Excel.Chart.8`）、`chart_theme`（全域預設圖表色系，預設 `classic`，共 9 套：`classic`、`bw`/`mono`、`nature`、`science`、`ieee`、`okabe`、`nord`、`ocean`/`modern`、`editorial`/`clean`）、`table_onepage`（設 `1` 或 `true` 時，預設讓可容納於單頁高度內的三線表在跨頁時整張移至下一頁，不拆出 `(續)` 表）、`step_label`（覆寫頂層預設「步驟」前綴，選用）、`watermark`（校徽圖檔相對路徑，每頁置中自動套印褪色浮水印，選用）

## 章節區塊與行內語法總表

章節檔放在 `chapters/NN-章名.md`（依檔名排序組成各章，首行必須為 `# 章名`）；`abstract-zh.md`、`abstract-en.md`、`acknowledgement.md` 共用同一套語法：

| 寫法 | 產出 |
|---|---|
| `# 緒論 {#sec:intro}` / `## 研究背景 {#sec:bg}` / `### 子題 {#sec:sub}` | 第一章　緒論 / 1.1 研究背景 / 1.1.1 子題（編號由工具自動計算；可選填 `{#sec:鍵}` 供內文或表格以 `@sec:鍵` 交叉參照） |
| 空行分隔的文字 | 內文段落：首行縮排 2 字、左右對齊、段落間一個空行 |
| 同段接續文字（不取消分段，只取消首行縮排 2 字） | (1) 緊接在公式、清單、圖或表下方**不空行**直接寫文字，自動取消首行縮排；(2) 公式後以「其中」「式中」「上式中」開頭自動取消縮排；(3) 行首加 `: ` 或 `\noindent ` 可在保留原始檔空行時顯式取消首行縮排 |
| `**粗體**` `*斜體*` `==最佳值==` `$x_{nds}$` | 粗體、斜體、強調最佳值（粗斜體＋皇家寶石藍 `#1D4ED8`，若需字面等號請用 `\=` 跳脫）、行內打字公式（Times New Roman 斜體變數與上下標）；行內只能打字，`\sum`、`\frac`、`\sqrt`、`\tilde`、`\hat` 等需 MathType 的寫法會報錯，請改寫成文字或改用陳列公式 |
| `$$ LaTeX $$ {#eq:鍵}` | 陳列公式：一列三欄無框線表，編號 `(章.序)`；簡單式打字，含分式、加總、根號等自動改用 MathType；支援 `aligned`/`align`/`align*`/`split`（每列至多一個 `&`）、`gathered`/`gather`/`gather*` 與 `cases`/`array`（嚴禁含 `\text{...}` 夾雜中文字，分段條件請用純數學符號或英文 `\text{if }`、`\text{otherwise}`，中文說明移至公式下方「其中，…」） |
| `步驟一：文字`（並支援縮排 `規則一：文字`） | 範本版 `(D+1)` 欄扁平無框線步驟表（詳見下節） |
| `1. 文字` / `- 文字` | `(1)` 編號清單 / `•` 凸排清單（項目下可縮排接步驟表或公式） |
| `![圖名](figures/x.svg){#fig:鍵}` | 嵌入向量圖（`.svg`/`.vsd` 轉無邊界 `Visio.Drawing.11`，SVG 中 Visio 不支援的 marker `orient="auto-start-reverse"` 與根節點百分比寬高會在轉檔前自動改寫；`.emf`/`.pdf` 轉純向量 EMF 嵌入，可用 `w=`/`h=` 設公分寬高），圖名置於圖下「`圖 章.序  圖名`」 |
| `!chart[圖名](charts/x.csv){#fig:鍵 type=line ...}` | 單張統計圖表（預設 `engine=emf` 頂刊純向量繪圖，設 `engine=excel` 可切換為雙擊可編輯之 `Excel.Chart.8`；支援 13 大圖表類型與 9 大色系） |
| `!charts[總圖名]{#fig:鍵 layout=2x2}` 接 `- 子標號 \| charts/x.csv \| ...` | 真多面板異質組合圖（`engine=emf` 採 `GridSpec` 單張純向量複合畫布，支援 `1+2`/`2+1`/`2x2`/`legend=shared`；`engine=excel` 維持無框線網格表） |
| `Table: 表名 {#tbl:鍵}`（或 `表：表名 {#tbl:鍵 font=10 onepage=1}`；中英文前綴同等支援）接 Markdown 表 | 三線表，表名置於表上「`表 章.序  表名`」，支援 `font=10`（10 pt 緊密排表，預設 12 pt）與 `onepage=1`（接受 `1`/`true`/`yes`；亦可設全域 `table_onepage: 1`，並於單表設 `onepage=0` 覆寫關閉），跨頁時優先於表前換頁嘗試單頁完整，若移至新頁頂端後仍跨頁（例如超過單頁容量或含 `<br>` 多行格），下一輪量測自動退回 `(續)` 續表切割；跨頁切割時由 Word 量測自動於續頁補上「`表 章.序  表名 (續)`」（初表與續表鎖定一致自然欄寬，跨切點 `^` 垂直合併格自動還原上格文字）；表頭首列 `<` 併入左格成群組（下加短線）；表身資料組與組之間可再插入 `\|---\|---\|` 分隔列（支援對齊冒號如 `\|:---:\|`；緊接表頭下或表尾的多餘分隔列自動忽略／保留粗黑底線），自動於上一組末列下方繪製不佔額外列高之 `0.5 pt` 石板淡灰通欄細橫線（`#CBD5E1`，若含群組表頭間隔欄亦連續橫跨，跨頁切點恰好落在組界時自動改由 `1.5 pt` 黑色底線覆蓋）；表頭與表身的 `<` 併入左格、`^` 與上格垂直合併（不跨越表頭線或表身分組淡灰線；若組界後誤寫 `^` 則保留字面 `^`，續表切割亦不會跨組回溯還原）；儲存格內 `<br>` 為格內換行 |
| `[@鍵]` `[@a; @b]` `@鍵` | 括號引用 / 多筆引用 / 敘述引用；文末參考文獻表自動產生（僅列實際被引用者）；bib 寫法見下節 |
| `@fig:鍵` `@tbl:鍵` `@eq:鍵` `@sec:鍵` | 內文交叉參照：`圖 2.1` / `表 2.1` / `(2.1)` / `第二章`、`2.1 節`、`2.1.1 節`（`thesisgen check` 會將正文、清單與表格儲存格內手寫死之 `1.2 節`、`3.3.2 節` 等硬編碼節號，以及 `$...$`／`$$...$$` 內含 `\text{...}` 之任何中文字直接報錯） |

## refs.bib 寫法

- 姓名用 BibTeX 標準「`Last, First and Last, First`」；機構作者用雙層大括號 `author = {{World Health Organization}}`，參考文獻表輸出「World Health Organization. (2025).」。
- 只有 `editor` 沒有 `author` 時視為編輯成書，輸出「Rossi, F., van Beek, P., & Walsh, T. (Eds.). (2006).」；中文加「（主編）」。
- `incollection`／`inproceedings` 的 `editor` 輸出「In M. Gendreau & J.-Y. Potvin (Eds.),」，並把 `edition`、`series`、`volume`、`pages` 合成「(3rd ed., Lecture Notes in Computer Science: Vol. 2279, pp. 72-81)」；`book` 支援 `edition`、`volume` 與 `doi`。
- `misc`／`online` 有 `month`（數字或英文縮寫）與 `day` 時印完整日期：中文「(2024 年 1 月 26 日)」、英文「(2026, May 15)」；內文引用仍只用年份。
- `article` 沒有 `volume` 也沒有 `pages` 時視為線上優先，加印「Advance online publication.」。
- 作者 8 位以上列前 6 位、「. . .」、最後一位（APA6）。
- 欄位值可直接寫 UTF-8；常見 LaTeX 跳脫（`\&`、`\%`、`\_`、`{\"u}`、`{\'e}` 等）會自動還原，其他 LaTeX 指令不處理。

## 步驟與規則巢狀語法

- **支援前綴與自動編號**：行首（或縮排後）使用 `步驟`、`規則`、`條件`、`性質`、`特色`、`階段` 任一前綴加中文或阿拉伯數字與冒號／句點（向下相容舊寫法 `步驟1.`），工具皆依該層順序自動重排為標準中文數字加全形冒號（如 `步驟一：`、`步驟二：`、`規則一：`、`規則二：`）。
- **縮排階層（每層縮排 ≥ 3 格空白）**：
  - 縮排 `規則一：...`（或 `1. ...`）：成為該步驟下的巢狀子項（左緣對齊母步驟內文）。
  - 縮排 `$$ LaTeX $$ {#eq:鍵}`：將步驟表切開，插入全版心置中公式表（前後自動留空行，切表前後欄寬保持一致）。
  - 縮排一般文字（如 `其中，$T_{\min}$ 為最低溫度…`）：成為標籤格留空的延續列，文字左緣對齊該層內文。
  - 在 `- 項目文字` 下方縮排 ≥ 3 格寫 `步驟一：...`：產出整張右縮對齊項目內文的步驟表。

```markdown
步驟三：依餘弦函數逐步調整當前溫度，定義如下：

   $$ T = T_{\min} + \frac{1}{2}(T_{\max} - T_{\min})\left(1 + \cos\frac{i\pi}{L}\right) $$ {#eq:cooling}

   其中，$T_{\min}$ 為預設之最低溫度，$L$ 為週期長度。
步驟四：計算交換後高負荷組與低負荷組各自之新使用時間，取較大者為峰值，並依峰值決定後續動作：
   規則一：若峰值低於目前高負荷組原本之使用時間，立即執行交換並結束本次擾動。
   規則二：若不滿足前述條件，則依序嘗試下一組任務與低負荷組之組合。
```

## 統計圖表、主題色系與多面板組合圖語法

單張圖表語法：`!chart[圖名](charts/x.csv){#fig:鍵 type=line theme=classic xlabel=".." ylabel=".." ...}`。

支援兩套繪圖引擎切換（預設 `emf`）：
- `engine=emf`（預設，可於 `thesis.meta` 設 `chart_engine: excel` 變更全域預設）：由 `Matplotlib + SciPy` 繪製頂刊級圖表並轉為 100% 純向量 EMF 嵌入 `.doc`，支援全部 13 大圖表類型、9 大主題色系、幾何預裁切局部放大鏡與真 `GridSpec` 多面板異質組合圖，惟在 Word 內為純向量圖不可雙擊開啟 Excel。
- `engine=excel`：由 Go 直接組裝 DrawingML 並轉為 `Excel.Chart.8`（`.doc` 中雙擊可於 Excel 編輯數據，支援 `line`、`band`、`bar`、`hbar`、`box`、`combo`、9 套 `theme=`、`pattern=1` 與 `!charts` 網格）。

可選主題色系（`theme=`，共 9 套，亦可於 `thesis.meta` 以 `chart_theme:` 設全域預設）：
- `classic`（預設，別名 `crimson`/`academic`/`default`，經典深紅學術風：`#B2182B`＋藏青／青綠／琥珀金，四邊封閉黑框＋朝內刻度）。
- `bw`（別名 `mono`、`grayscale`、`print`，黑白印刷投稿款：高對比深炭黑／白／淺灰階層次，長條／堆疊／箱體／班表自動搭配 45° 純向量幾何網紋 `///`、`\\\`、`xxx`、`---`、`...` 與 `Greys` 熱力色階）。
- `nature`（別名 `npg`）：Nature 系列配色，預設開放式 L 型雙軸外框（隱藏上／右框線、朝外刻度）。
- `science`（別名 `aaas`）、`ieee`（IEEE 高對比）、`okabe`（Okabe-Ito 色盲友善）、`nord`（北歐極簡冷調，開放 L 框）。
- `ocean`（別名 `modern`、`slate`、`teal`）：現代深青＋皇家藍清爽期刊配色，預設開放 L 框與淡灰水平格線。
- `editorial`（別名 `clean`）：極簡皇家藍＋青綠編採視覺風格，預設實線與水平格線，適合多曲線收斂比較。

十三類圖表類型（`type=`）與 CSV 慣例（第 1 數列固定為本研究方法）：

1. `line`（預設，折線／收斂曲線）：第 1 欄為數值 $x$，後續為各方法 $y$；表頭為 `<前欄>_err` 或 `±` 開頭（如 `迭代次數,本研究,±,基準方法 A,±,基準方法 B`）自動轉為上下誤差棒，亦支援 `_plus`/`_minus` 非對稱誤差欄。
2. `band`（均值折線＋預混實心標準差包絡帶）：CSV 同含 `±` 欄位的 `line`，自動繪製分層包絡帶並疊加均值主線。
3. `raincloud`（別名 `violin`，頂刊雨雲分佈圖，限 `engine=emf`）：同時支援統計摘要與原始多種子 CSV（自動忽略 `Seed`/`ID`/`Case` 等索引首欄）；可設 `sig=1` 自動對本研究與對照組執行雙尾 Mann-Whitney U 檢定並於頂部繪製 `*`/`**`/`***`/`n.s.` 顯著性階梯橫槓（可用 `sig_pairs="0-3,0-4"` 指定配對）。
4. `box`（四分位箱型圖，含上下鬚與均值菱形點）：支援統計摘要 CSV（`方法,min,q1,median,q3,max[,mean]`）或多種子原始數據 CSV，於 `engine=emf` 下支援 `sig=1` 與散點／向量網紋。
5. `bar`（群組比較長條圖）：第 1 欄為類別名稱，後續為各方法數值（可帶 `±` 誤差欄，設 `values=1` 顯示柱頂數值）。
6. `hbar`（水平消融／排行長條圖）：第 1 列為本研究完整版（排在最上方），設 `delta=1` 加畫基準虛線與變化百分比（如 `308.6 (+8.3%)`），設 `lollipop=1` 切換水平棒棒糖樣式。
7. `stacked`（堆疊組成圖，限 `engine=emf`）：支援成本組成或耗時拆解（如 `方法,偏好成本,懲罰,缺額`），支援 `percent=1` 轉 100% 堆疊、`horizontal=1` 轉水平、`totals=1` 顯示總和。
8. `combo`（雙 Y 軸長條＋折線組合圖）：前段數列為左軸群組長條，末欄（或 `y2cols` 指定欄）為綁定右側副軸的折線，搭配 `y2label=".."`。
9. `pareto`（別名 `scatter`，求解時間—品質柏拉圖前緣圖，限 `engine=emf`）：CSV 格式為 `方法,X,Y[,Size]`（如 `方法,平均求解時間 (s),平均目標值 F,可行比例 (%)`），自動抽出左下角非支配解前緣連線（可用 `pareto_dir=minmin|minmax|maxmin|maxmax` 調整）並自動 8 方位避讓標註方法名稱。
10. `radar`（多維度指標雷達圖，限 `engine=emf`）：支援 `指標,方法1,方法2,...` 或 `方法,指標1,指標2,...` 雙向自動辨識，`0..1` 或 `0..100` 直接繪製（異尺度 raw 數據加 `norm=1` 自動正規化），採純笛卡兒正多邊形繪製。
11. `heatmap`（二維矩陣熱力圖，限 `engine=emf`）：含獨立純向量階梯色棒與亮度反差數字；設 `best=min` 或 `best=max` 自動紅框標出最優參數格，可用 `cmap=` 自訂色階。
12. `gantt`（別名 `schedule`，實務排班班表／甘特圖，限 `engine=emf`）：自動區分**排班班表矩陣**（`人員,D1..D7` 填入 `1..4` 或 `早/小夜/大夜/休`，可設 `labels=code|zh`）與**時段區間甘特條**（表頭含 `開始`/`結束` 或 `start`/`end` 欄，或設 `gantt_mode=interval`）。
13. `cd`（Friedman-Nemenyi 臨界差異排名圖，限 `engine=emf`）：支援 `方法,rank` 加 `cd=`／`cliques=`，或直接輸入多列案例矩陣由 `scipy.stats.rankdata` 自動計算平均排名、Nemenyi CD 與無顯著差異粗黑橫槓。

常用屬性鍵：`engine=emf|excel`、`theme=classic|bw|nature|science|ieee|okabe|nord|ocean|editorial`、`frame=box|l`、`hatches=0|1`、`solid=0|1`、`xlabel`、`ylabel`、`y2label`、`y2cols`、`inset=1`（於 `line`/`band` 自動擷取後段 `58%–100%` 區間繪製不遮擋圖例且完全預裁切之局部放大鏡，可用 `inset_x="a,b"` 自訂）、`sig=1`、`best=min|max`、`delta=1`、`lollipop=1`、`percent=1`、`horizontal=1`、`legend=inset|top|shared|tr|tl|br|bl|none`、`ylog=1`、`ymin`/`ymax`、`xmin`/`xmax`、`yzero=1`、`stride=N`、`values=0|1`、`hline=數值`（配 `hlabel`）、`w`/`h`（公分）。

真多面板組合圖語法（`engine=emf` 由 `GridSpec` 繪成單張 `15 cm` 純向量複合畫布，高度依列數自動最佳化）：
- 支援網格 `cols=2|3` 或版面 `layout=2x2|1+2|2+1|1+3|3+1|1x2|1x3`，個別面板亦可設 `span=2` 橫跨兩欄；設 `legend=shared` 自動提取不重複圖例於整張圖頂端共用顯示。

```markdown
!charts[不同規模下之收斂軌跡與綜合效能多面板比較]{#fig:conv layout=2x2}
- (a) 案例組 A 收斂曲線與標準差帶 | charts/conv-band.csv | type=band inset=1 xlabel="迭代次數" ylabel="目標值 $F$"
- (b) 大規模案例組 B 收斂曲線 | charts/conv-n100.csv | type=line inset=1 xlabel="迭代次數" ylabel="目標值 $F$"
- (c) 大規模案例求解時間與品質柏拉圖前緣 | charts/pareto.csv | type=pareto xlabel="平均求解時間 (s)" ylabel="平均目標值 $F$"
- (d) 各方法五維度綜合性能比較 | charts/radar.csv | type=radar
```

## 自動排版與標點規則

- 中文與西文、數字、半形括號之間的半形空白由工具自動補齊；中文緊接 `@fig:`、`@tbl:` 或中文敘述引用時不留多餘空白（寫 `如 @fig:method 所示` 排成 `如圖 2.1 所示`）。
- 同段接續規則：標題下方緊接的第一段仍維持首行縮排 2 字；公式、清單、圖、表下方若不空行接續文字，或以 `: `／`\noindent ` 開頭，則輸出 `FirstLine = 0` 之同段接續段落。
- 單欄表格版面限制：單欄論文中每張表格僅排單一主題，禁止在表格中間塞入全空分隔欄拼湊左右雙欄並排表（群組表頭僅供跨欄大類使用，跨欄請以 `<` 與 `^` 語法自動生成間隔）。
- 內文括號一律使用半形 `()`；`thesisgen check <src>` 會遞迴檢查所有章節與巢狀步驟清單中的全形括號、缺漏引用鍵、未被引用的文獻、未定義標籤、未被內文 `@fig:`／`@tbl:` 引用的孤兒圖表、相對指稱（「上表」「下圖」「如下表」等）、圖表標題句尾句號、假雙欄全空分隔欄、中文字之間的半形空白（複製貼上的斷行殘留，如「進一 步」）與無法排版的行內公式。
