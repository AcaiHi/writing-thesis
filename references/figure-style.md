# 圖與圖表的設計規則

來源：`國際頂刊視覺設計參考基準`（HHO FGCS 2019 圖表、Springer Nature 組合收斂圖、Thepphakorn 2014 方法圖、傳統論文範本圖表的量測與 `excel-chart-upgrade.md` 實機規範）。

## 配色與可選主題色系（概念圖 vs. 數據統計圖表分工）

1. **方法概念示意圖與演算法流程圖（`.svg` 轉 Visio）**：
   - 預設採用**低飽和莫蘭迪藍綠灰冷色系**（核心流程／主軸鋼青藍：填底 `#E8EEF2`、框線 `#4E6E81`；引導／記憶／勝出路徑抹茶綠：填底 `#E9F2E8`、框線 `#4F7956`；基準／淘汰／背景結構灰藍：填底 `#F1F3F5`、框線 `#4A5258` 或 `#8A969E`），避開刺眼亮紅與高飽和霓虹色（若使用者另有指定色票則以使用者指示為準）。
   - **概念圖設計鐵律**：不用說明字卡或集合公式堆砌畫面，凡表達「選擇、篩選、引導、比較」必同時繪出多條候選走廊（淡化淘汰對照 vs. 高亮勝出路徑）；同章連續步驟配圖須沿用同一組算例數值，使下一步輸入嚴格承接上一步產出。
2. **實驗數據統計圖表（`!chart` / `!charts` 九大色盤）**：
   - 預設主題 `classic`（本研究數據系列深紅 `#B2182B`，對照組為藏青 `#1F3A5F`、青綠 `#2A9D8F`、琥珀金 `#D99B26`、鋼藍 `#2C6FAC`、紫檀 `#6D4C7D`，搭配預混白底淡色填底與深色細框；結構框線 `#1A1A1A`、格線 `#D9DFE4`、基準線 `#595959`）。此外支援八組一鍵切換之主題：

- **`bw`（`mono`／`grayscale`，黑白印刷款）**：純炭黑 `#111111` 與階梯深淺灰，S1 長條採濃黑實心凸顯，對照組採白／淺灰底疊加純向量 45° 幾何斜紋（`///`、`\\\`、`xxx`、`---`、`...`），熱力圖切換為 `Greys`，影印與黑白紙本印刷仍零失真辨識。
- **`nature`（`npg`）**：`#E64B35, #4DBBD5, #00A087, #3C5488, #F39B7F, #8491B4`，預設開放 L 型雙軸外框（`frame=l`）＋朝外刻度＋`YlGnBu` 色階。
- **`science`（`aaas`）**：`#3B4992, #EE0000, #008B45, #631879, #008280, #BB0021`，四邊封閉黑框＋`Blues`。
- **`ieee`**：`#0072BD, #D95319, #EDB120, #7E2F8E, #77AC30, #A2142F`，高對比雙向格線＋`viridis`。
- **`okabe`**：Okabe-Ito 色盲友善通用科學色盤 `#D55E00, #0072B2, #009E73, #CC79A7, #E69F00, #56B4E9`。
- **`nord`**：北歐極簡冷調 `#BF616A, #5E81AC, #88B06B, #D08770, #5AA9BC, #A47EAD`，預設開放 L 型外框（`frame=l`）。
- **`ocean`（`modern`／`slate`／`teal`）**：現代深青與皇家藍冷調色盤 `#0F766E, #2563EB, #64748B, #EA580C, #7C3AED, #0284C7`，預設開放 L 框與僅水平淡灰格線。
- **`editorial`（`clean`）**：高對比編採清爽配色 `#1D4ED8, #0D9488, #64748B, #D97706, #7C3AED, #E11D48`，預設實線比較與淡灰水平格線。
- 折線同時以顏色＋線型（`solid`/`dash`/`lgDash`/`sysDash`/`dashDot`/`lgDashDot`）＋幾何標記區分，單色灰階或色覺差異讀者皆能明確區別。

## 字型與線寬

- 中文標楷體、西文與數字 Times New Roman、數學變數斜體。以實際版心尺寸繪製（單圖預設寬 15 cm），不在 Word 內縮放。
- 字級：軸標題 10 pt（多面板子圖 9.5 pt），刻度、圖例與數值標籤 9 pt（多面板子圖 8.5 pt），SVG 下標 7 pt。
- 線寬：四邊繪圖區封閉黑框與座標軸 0.75 pt（`cap="sq"` 直角銳利閉合）、X/Y 雙向虛線主格線 0.5 pt、SVG 內格線 0.35–0.5 pt、長條／箱體外框與誤差棒 0.75 pt（本研究深紅柱框 0.5 pt）、對照組曲線 1.25 pt（空心標記框 0.9 pt）、本研究曲線 1.75 pt、SVG 強調箭頭 1.1 pt。

## SVG（轉 VSD）

- 只用表現屬性；不用 CSS、漸層、pattern、clipPath、mask、filter、skew 或 matrix。
- 斜投影的格子直接算成 polygon 座標；箭頭畫成實心三角形。
- 一個標籤一個 `<text>`；上下標用 tspan 加 baseline-shift 與 font-size 7。
- 格子用一個外框加一條內格線 path。第一個元素放整張白底 rect；寬度用 mm 標成最終大小（150mm 版心寬）。
- 多面板圖畫在同一張 SVG，面板下方標「(a) 名稱」；整張只有一個「圖 X.Y  圖名」。
- 工具透過 `PATH` 呼叫 `using-visio` 的 `visio-cli`（`visio-cli convert`）轉無邊界 `.vsd`，再由 Visio 匯出 EMF 預覽；顯示寬度超過版心時等比縮小。

## 頂刊純向量繪圖引擎（預設 `engine=emf`，`plot_emf.go`）

- **100% 無損零裁切、零偏移純向量管線**：由 `Matplotlib + SciPy`（透過 `stdin` 執行，不在磁碟落盤任何 `.py` 檔）輸出 `pdf.fonttype=42` 向量 PDF，經 `pdftocairo -svg` 轉向量路徑後由 Go `sanitizeSVGForLibreOffice` 執行兩項關鍵淨化：(1) `flattenSVGOpacity` 將所有 `opacity < 1` 屬性預與白底混色轉為實心不透明（杜絕 LibreOffice Draw 匯出 EMF 對半透明元素固定位移 `+10 pt` 之偏移缺陷）；(2) 以正原點 `viewBox`＋`translate(17.5, 17.5)`＋四角 `#F4F4F4` 定錨點抵消 LibreOffice 四邊 `14.6 pt` 固定內裁邊，保留四周 `~2.9 pt` 乾淨呼吸邊距。
- **零 `<clipPath>` 幾何預裁切與真純向量網紋**：因 LibreOffice Draw 會忽略 SVG `<clipPath>`，局部放大鏡 (`inset=1`) 之折線採 Liang-Barsky 線段裁切、包絡帶採 Sutherland-Hodgman 多邊形裁切，再搭配自繪矩形框與平行連接虛線；黑白印刷網紋（`theme=bw` 或 `hatches=1`）則於最終畫布尺寸確定後以視覺正 45° 計算端點並藉 `LineCollection` 直接繪出，全篇 PDF 與 `.doc` 零點陣圖 (`images=0`) 且無 SVG `<pattern>` 失真。
- **中英數與數學混排安全正規化**：`clean_label` 自動檢測含中文字串內的 `$...$` 並轉為對應 Unicode 數學符號搭配 `Times New Roman + 標楷體 (DFKai-SB)`（且將短下標 `$q_0$` 簡潔轉為 `q0`，避開 Windows 字型缺少 `U+2080..2089` 導致的缺字）；純英文／數學標籤則交由 STIX `mathtext`。
- **十三類圖表與 `GridSpec` 真組合圖**：涵蓋 `line`、`band`、`raincloud`/`violin`（支援 `sig=1` Mann-Whitney U 顯著性檢定橫槓）、`box`、`bar`、`hbar`（含 `delta=1` 與 `lollipop=1`）、`stacked`、`combo`、`pareto`/`scatter`、`radar`（純笛卡兒正多邊形）、`heatmap`（SubGridSpec 純向量階梯色棒＋`best=min|max` 紅框）、`gantt`/`schedule`（排班班表矩陣與時段甘特條）及緊湊 `cd` 排名圖；`!charts` 直接以 `GridSpec` 繪成單張 `15 cm` 異質多面板複合畫布並水平對齊每排 `(a)/(b)` 子圖說明。

## Excel 原生圖表（可選切換 `engine=excel`，`assets.go`）

- **頂刊座標框與刻度格線**：繪圖區四邊封閉 `#1A1A1A` 0.75 pt 實線黑框（Box On），主刻度與次刻度一律朝內（`in`），搭配 X/Y 雙向 `#D9DFE4` 0.5 pt 虛線主格線。
- **緊湊軸界與標題呼吸感**：`niceTightBounds` 自動貼合資料極值計算漂亮主副刻度間距（避免縱軸盲目歸零浪費近半面積，需要時可以 `yzero=1` 覆寫）；以 `manualLayout` 拉開軸標題與刻度數字間距；**純中文縱軸標題自動採用 `vert="wordArtVert"` 直書正立排列**（對齊傳統論文範本），含西文或括號單位（如 `求解時間 (s)`）則自動逆時針轉 90 度。
- **白邊光暈標記與步距抽樣**：本研究方法採實心深紅圓點（`size=6`）外包 0.75 pt `#FFFFFF` 白邊光暈；對照組採白底空心方框、正三角、菱形、叉號、加號；資料點超過 15 點時自動依 `stride` 步距抽樣顯示標記，避免密集糊成粗條。
- **圖例雙軌與防地雷**：`line`/`band` 預設於繪圖區最空曠的角落（通常為右上角）嵌入白底細框圖例（`legend=inset`，不壓縮繪圖區寬度），少數列亦可選線尾 2D 防重疊直接標籤（`legend=direct`）；`bar`/`combo` 預設頂部無框水平圖例（`legend=top`）。類別軸強制 `<c:auto val="0"/>` 且首欄以 `inlineStr` 寫入工作表，根除繁中 Excel 將數字類別誤判為「民國日期」的問題。
- **六大圖表與多面板組合**：支援 `line`（含 `±` 誤差棒與 `hline` 基準線）、`band`（均值＋半透明標準差包絡帶）、`bar`、`hbar`（反轉列序將本研究置頂凸顯並標註 `outEnd` 數值）、`box`（BIFF8 相容堆疊四分位盒＋上下鬚＋均值菱形點）、`combo`（雙 Y 軸長條＋折線），以及 `!charts` 多面板無框線等寬網格。不放圖表內標題（圖名在 Word）。
- **`.doc` 純向量 EMF 預覽升級**：存成 `.doc` 後為 `Excel.Chart.8` 內嵌物件（雙擊可在 Excel 編輯原始數據），建置流程自動背景喚醒 OLE 並鎖定原始寬高，將預覽升級為 100% 純向量 EMF，匯出 PDF 放大不失真且頁數與 `.docx` 完全一致。
