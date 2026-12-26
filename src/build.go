package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type buildOpts struct {
	src, out           string
	noWord, noMathType bool
	cite               string // 覆寫 thesis.meta 的 cite（apa 或 ieee）
}

type probe struct {
	key, text string
}

type tocItem struct {
	level      int
	num, title string
	key        string
}

type tblTrack struct {
	key      string
	capText  string
	headRows int
	onePage  bool
}

// builder 把原始檔轉成 document.xml；每次 render 都從頭計數，結果只取決於原始檔與頁碼表。
type builder struct {
	src        *Source
	pkg        *Pkg
	pages      map[string]string
	tblBreaks  map[string][]int // key (如 "t1.2") -> 分頁位置清單：0 表示在表標題前換頁；r>=headRows 表示在原始列 r 前切開續表
	tblTracks  []tblTrack
	probes     []probe
	errs       []string
	labels     map[string]string
	usedLabels map[string]bool
	toc        []tocItem
	lof, lot   []tocItem
	eqAssets   map[string]*OleAsset
	figAssets  map[string]*OleAsset
	emfCharts  map[string]*OleAsset
	noMT       bool
	dry        bool // 只檢查原始檔，不放入圖與物件
	where      string
	chap       int
}

// chartEngine 決定單張圖表使用純向量 Matplotlib->EMF (emf) 或原生可編輯 Excel 圖表 (excel)。
func (b *builder) chartEngine(opts map[string]string) string {
	if e := strings.ToLower(strings.TrimSpace(opts["engine"])); e != "" {
		return e
	}
	return strings.ToLower(strings.TrimSpace(b.src.Meta.get("chart_engine", "emf")))
}

// chartTheme 決定圖表配色主題（classic、bw、nature、science、ieee、okabe、nord、ocean、editorial），優先序為單圖屬性 > 組合圖屬性 > thesis.meta 的 chart_theme。
func (b *builder) chartTheme(opts map[string]string) string {
	if t := strings.ToLower(strings.TrimSpace(opts["theme"])); t != "" {
		return t
	}
	return strings.ToLower(strings.TrimSpace(b.src.Meta.get("chart_theme", "classic")))
}

func (b *builder) resolvedChartOpts(opts map[string]string) map[string]string {
	out := make(map[string]string, len(opts)+1)
	for k, v := range opts {
		out[k] = v
	}
	out["theme"] = b.chartTheme(opts)
	return out
}

// panelChartOpts 合併 !charts 區塊預設屬性、網格預設寬高與個別面板屬性。
func panelChartOpts(k Block, p Panel) map[string]string {
	defW, defH := "7.3", "5.6"
	switch k.Opts["cols"] {
	case "3":
		defW, defH = "4.8", "4.3"
	case "1":
		defW, defH = "15", "8.5"
	}
	po := map[string]string{"panel": "1"}
	for ok, ov := range k.Opts {
		switch ok {
		case "cols", "layout", "w", "h", "tag":
			continue
		}
		po[ok] = ov
	}
	for pk, pv := range p.Opts {
		po[pk] = pv
	}
	if po["w"] == "" {
		po["w"] = defW
	}
	if po["h"] == "" {
		po["h"] = defH
	}
	return po
}

func (b *builder) compositeChartReq(k Block) (emfChartReq, error) {
	cOpts := b.resolvedChartOpts(k.Opts)
	panels := make([]emfPanelReq, 0, len(k.Panels))
	for _, p := range k.Panels {
		csvPath := filepath.Join(b.src.Dir, p.Path)
		if err := validateChartCSV(csvPath); err != nil {
			return emfChartReq{}, fmt.Errorf("%s:%d: %v", k.File, p.Line, err)
		}
		po := b.resolvedChartOpts(panelChartOpts(k, p))
		panels = append(panels, emfPanelReq{
			Subcap:  strings.TrimSpace(p.Text),
			CSVPath: csvPath,
			Opts:    po,
		})
	}
	wcm, hcm := compositeTargetSizeCm(cOpts, panels)
	key, err := emfCompositeHash(cOpts, panels, wcm, hcm)
	if err != nil {
		return emfChartReq{}, fmt.Errorf("%s:%d: %v", k.File, k.Line, err)
	}
	return emfChartReq{
		Key:    key,
		Opts:   cOpts,
		Panels: panels,
		Wcm:    wcm,
		Hcm:    hcm,
	}, nil
}

func (b *builder) compositeChartRun(k Block) string {
	if b.dry {
		for _, p := range k.Panels {
			csvPath := filepath.Join(b.src.Dir, p.Path)
			if err := validateChartCSV(csvPath); err != nil {
				b.errs = append(b.errs, fmt.Sprintf("%s:%d: %v", filepath.Base(k.File), p.Line, err))
			}
		}
		return ""
	}
	req, err := b.compositeChartReq(k)
	if err != nil {
		b.errs = append(b.errs, b.where+": "+err.Error())
		return ""
	}
	if a, ok := b.emfCharts[req.Key]; ok {
		return b.pkg.emfRun(a.Img, a.W, a.H)
	}
	b.errs = append(b.errs, b.where+": composite chart EMF not prepared")
	return ""
}

// chartRunFromCSV 依引擎選擇輸出純向量 EMF 或 Excel.Chart.8；dry 檢查模式只驗證 CSV。
func (b *builder) chartRunFromCSV(relPath string, opts map[string]string) string {
	csvPath := filepath.Join(b.src.Dir, relPath)
	ropts := b.resolvedChartOpts(opts)
	if b.chartEngine(ropts) != "excel" {
		if b.dry {
			if err := validateChartCSV(csvPath); err != nil {
				b.errs = append(b.errs, b.where+": "+err.Error())
			}
			return ""
		}
		wcm, hcm := chartTargetSizeCm(ropts)
		key, err := emfChartHash(csvPath, ropts, wcm, hcm)
		if err != nil {
			b.errs = append(b.errs, b.where+": "+err.Error())
			return ""
		}
		if a, ok := b.emfCharts[key]; ok {
			return b.pkg.emfRun(a.Img, a.W, a.H)
		}
		b.errs = append(b.errs, b.where+": chart EMF not prepared: "+relPath)
		return ""
	}
	cx, xl, w, h, err := chartFromCSV(csvPath, ropts)
	if err != nil {
		b.errs = append(b.errs, b.where+": "+err.Error())
		return ""
	}
	return b.pkg.chartRun(cx, xl, w, h)
}

// Cite 實作 Resolver。
func (b *builder) Cite(keys []string, narrative bool) (string, error) {
	return b.src.Bib.Cite(keys, narrative)
}

// HasKey 實作 Resolver。
func (b *builder) HasKey(k string) bool { return b.src.Bib.HasKey(k) }

// Ref 實作 Resolver：把 fig:、tbl:、eq:、sec: 標籤換成「圖 2.1」「表 2.1」「(2.1)」「2.1 節」。
func (b *builder) Ref(label string) (string, error) {
	if v, ok := b.labels[label]; ok {
		if b.usedLabels != nil {
			b.usedLabels[label] = true
		}
		return v, nil
	}
	return "??", fmt.Errorf("undefined label %s", label)
}

func (b *builder) inl(s string, base Run) []Run {
	runs, errs := parseInline(s, b, base)
	for _, e := range errs {
		b.errs = append(b.errs, b.where+": "+e)
	}
	return runs
}

func runsText(rs []Run) string {
	var s strings.Builder
	for _, r := range rs {
		if r.Tab {
			s.WriteString("\t")
		} else {
			s.WriteString(r.Text)
		}
	}
	return s.String()
}

var zhDigits = []string{"〇", "一", "二", "三", "四", "五", "六", "七", "八", "九"}

func zhNum(n int) string {
	switch {
	case n < 10:
		return zhDigits[n]
	case n == 10:
		return "十"
	case n < 20:
		return "十" + zhDigits[n%10]
	case n%10 == 0:
		return zhDigits[n/10] + "十"
	}
	return zhDigits[n/10] + "十" + zhDigits[n%10]
}

func roman(n int) string {
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"m", "cm", "d", "cd", "c", "xc", "l", "xl", "x", "ix", "v", "iv", "i"}
	var s strings.Builder
	for i, v := range vals {
		for n >= v {
			s.WriteString(syms[i])
			n -= v
		}
	}
	return s.String()
}

// spaced 在中文姓名的每個字之間加一個半形空白（封面「研 究 生：王 小 明」的寫法）。
func spaced(s string) string {
	if !hasCJK(s) {
		return s
	}
	return strings.Join(strings.Split(s, ""), " ")
}

// ---------- 編號預掃 ----------

func (b *builder) numberLabels() {
	b.labels = map[string]string{}
	for c, ch := range b.src.Chapters {
		cn := c + 1
		sec, sub, fig, tbl, eq := 0, 0, 0, 0, 0
		var walk func(bl []Block)
		walk = func(bl []Block) {
			for _, k := range bl {
				switch k.Kind {
				case "heading":
					switch k.Level {
					case 1:
						if k.Label != "" {
							b.labels[k.Label] = "第" + zhNum(cn) + "章"
						}
					case 2:
						sec++
						sub = 0
						if k.Label != "" {
							b.labels[k.Label] = fmt.Sprintf("%d.%d 節", cn, sec)
						}
					case 3:
						sub++
						if k.Label != "" {
							b.labels[k.Label] = fmt.Sprintf("%d.%d.%d 節", cn, sec, sub)
						}
					}
				case "fig", "chart", "charts":
					fig++
					if k.Label != "" {
						b.labels[k.Label] = fmt.Sprintf("圖 %d.%d", cn, fig)
					}
				case "table":
					tbl++
					if k.Label != "" {
						b.labels[k.Label] = fmt.Sprintf("表 %d.%d", cn, tbl)
					}
				case "eq":
					eq++
					if k.Label != "" {
						b.labels[k.Label] = fmt.Sprintf("(%d.%d)", cn, eq)
					}
				case "steps", "numbered", "bullets":
					for _, it := range k.Items {
						walk(it.Children)
					}
				}
			}
		}
		walk(ch)
	}
}

// ---------- 區塊輸出 ----------

// out 累積段落 XML；brk 為真時，下一個段落以分頁字元開頭，新頁第一行即為該段落。
type out struct {
	strings.Builder
	brk bool
}

func (o *out) p(p Para) {
	if p.newPage {
		o.brk = true
		return
	}
	if o.brk {
		p.Runs = append([]Run{{PageBreak: true}}, p.Runs...)
		o.brk = false
	}
	o.WriteString(p.xml())
}
func (o *out) raw(s string) { o.WriteString(s) }
func (o *out) blank() {
	for i := 0; i < blankLines; i++ {
		o.p(sepBlank())
	}
}

func (b *builder) heading(o *out, txt string, size int, jc, key string, bold bool) {
	rs := []Run{{Text: txt, B: bold}}
	o.p(Para{Runs: rs, Jc: jc, Size: size, SnapOff: true, SingleSpace: true})
	if key != "" {
		b.probes = append(b.probes, probe{key, txt})
	}
}

func cellMar0() string {
	return `<w:tblCellMar><w:top w:w="0" w:type="dxa"/><w:left w:w="0" w:type="dxa"/><w:bottom w:w="0" w:type="dxa"/><w:right w:w="0" w:type="dxa"/></w:tblCellMar>`
}

func bordersNone() string {
	var s strings.Builder
	s.WriteString(`<w:tblBorders>`)
	for _, e := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		fmt.Fprintf(&s, `<w:%s w:val="none" w:sz="0" w:space="0" w:color="auto"/>`, e)
	}
	s.WriteString(`</w:tblBorders>`)
	return s.String()
}

// eqTable 產生一列三欄的無框線公式表：公式在中欄置中，編號在右欄靠右，
// 各欄垂直置中、儲存格邊界全為 0。indent > 0 時表格整體右移（步驟內的公式）。
func eqTable(content, num string, indent int) string {
	w := textW - indent
	mid := w - 2*eqColSide
	pos := `<w:jc w:val="center"/>`
	if indent > 0 {
		pos = fmt.Sprintf(`<w:tblInd w:w="%d" w:type="dxa"/>`, indent)
	}
	cell := func(width int, jc, inner string) string {
		return fmt.Sprintf(`<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:snapToGrid w:val="0"/><w:jc w:val="%s"/>%s</w:pPr>%s</w:p></w:tc>`,
			width, jc, rPr(Run{}, 0), inner)
	}
	numRun := ""
	if num != "" {
		numRun = runXML(Run{Text: num}, 0)
	}
	return fmt.Sprintf(`<w:tbl><w:tblPr><w:tblW w:w="%d" w:type="dxa"/>%s%s<w:tblLayout w:type="fixed"/>%s<w:tblLook w:val="0000"/></w:tblPr><w:tblGrid><w:gridCol w:w="%d"/><w:gridCol w:w="%d"/><w:gridCol w:w="%d"/></w:tblGrid><w:tr><w:trPr><w:cantSplit/></w:trPr>%s%s%s</w:tr></w:tbl>`,
		w, pos, bordersNone(), cellMar0(), eqColSide, mid, eqColSide,
		cell(eqColSide, "center", ""), cell(mid, "center", content), cell(eqColSide, "right", numRun))
}

func (b *builder) eqContent(tex string) string {
	if mathIsComplex(tex) {
		if a, ok := b.eqAssets[tex]; ok {
			return b.pkg.oleRun(a)
		}
		if !b.noMT {
			b.errs = append(b.errs, b.where+": no MathType object for "+tex)
		}
		return runXML(Run{Text: tex}, 0)
	}
	rs, _ := mathRuns(tex, true)
	var s strings.Builder
	for _, r := range rs {
		s.WriteString(runXML(r, 0))
	}
	return s.String()
}

func (b *builder) chapter(o *out, c int, bl []Block) {
	b.chap = c
	if c > 1 {
		o.p(pageBreakPara())
	}
	title := bl[0].Text
	num := "第" + zhNum(c) + "章"
	key := fmt.Sprintf("ch%d", c)
	b.heading(o, num+"　"+title, szChapter, "center", key, true)
	b.toc = append(b.toc, tocItem{level: 1, num: num, title: title, key: key})
	sec, sub, fig, tbl, eq := 0, 0, 0, 0, 0
	prev := "heading"
	prevColon := false
	for _, k := range bl[1:] {
		b.where = fmt.Sprintf("%s:%d", filepath.Base(k.File), k.Line)
		isList := k.Kind == "steps" || k.Kind == "numbered" || k.Kind == "bullets"
		if !(prev == "para" && prevColon && isList) {
			o.blank()
		}
		switch k.Kind {
		case "heading":
			if k.Level == 2 {
				sec++
				sub = 0
				t := fmt.Sprintf("%d.%d %s", c, sec, k.Text)
				key := fmt.Sprintf("s%d.%d", c, sec)
				b.heading(o, t, szSection, "", key, true)
				b.toc = append(b.toc, tocItem{level: 2, title: t, key: key})
			} else {
				sub++
				b.heading(o, fmt.Sprintf("%d.%d.%d %s", c, sec, sub, k.Text), szSubsection, "", "", true)
			}
		case "para":
			p := Para{Runs: b.inl(k.Text, Run{}), Jc: "both", FirstLine: indFirst}
			if k.NoIndent || (prev == "eq" && (strings.HasPrefix(k.Text, "其中") || strings.HasPrefix(k.Text, "式中") || strings.HasPrefix(k.Text, "上式中"))) {
				p.FirstLine = 0
			}
			o.p(p)
		case "eq":
			eq++
			o.raw(eqTable(b.eqContent(k.Text), fmt.Sprintf("(%d.%d)", c, eq), 0))
		case "fig", "chart":
			fig++
			var obj string
			if k.Kind == "chart" {
				obj = b.chartRunFromCSV(k.Path, k.Opts)
			} else if a, ok := b.figAssets[k.Path]; ok {
				if a.PureEMF {
					obj = b.pkg.emfRun(a.Img, a.W, a.H)
				} else {
					obj = b.pkg.oleRun(a)
				}
			} else if !b.dry {
				b.errs = append(b.errs, b.where+": figure not prepared: "+k.Path)
			}
			o.p(Para{Runs: []Run{{Raw: obj}}, Jc: "center", SnapOff: true})
			cap := fmt.Sprintf("圖 %d.%d", c, fig)
			title := strings.TrimSpace(k.Text)
			rs := append([]Run{{Text: cap + "  "}}, b.inl(title, Run{})...)
			key := fmt.Sprintf("f%d.%d", c, fig)
			o.p(Para{Runs: rs, Jc: "center"})
			b.probes = append(b.probes, probe{key, runsText(rs)})
			b.lof = append(b.lof, tocItem{num: cap, title: title, key: key})
		case "charts":
			fig++
			if b.chartEngine(k.Opts) != "excel" {
				obj := b.compositeChartRun(k)
				o.p(Para{Runs: []Run{{Raw: obj}}, Jc: "center", SnapOff: true})
			} else {
				o.raw(b.chartsGrid(k))
				o.blank()
			}
			cap := fmt.Sprintf("圖 %d.%d", c, fig)
			title := strings.TrimSpace(k.Text)
			rs := append([]Run{{Text: cap + "  "}}, b.inl(title, Run{})...)
			key := fmt.Sprintf("f%d.%d", c, fig)
			o.p(Para{Runs: rs, Jc: "center"})
			b.probes = append(b.probes, probe{key, runsText(rs)})
			b.lof = append(b.lof, tocItem{num: cap, title: title, key: key})
		case "table":
			tbl++
			cap := fmt.Sprintf("表 %d.%d", c, tbl)
			title := strings.TrimSpace(k.Text)
			rs := append([]Run{{Text: cap + "  "}}, b.inl(title, Run{})...)
			capTxt := runsText(rs)
			key := fmt.Sprintf("t%d.%d", c, tbl)
			b.lot = append(b.lot, tocItem{num: cap, title: title, key: key})
			b.emitTable(o, key, cap, title, capTxt, rs, k)
		case "steps", "numbered":
			b.steps(o, c, &eq, k)
		case "bullets":
			for idx, it := range k.Items {
				if idx > 0 && len(k.Items[idx-1].Children) > 0 {
					lastCh := k.Items[idx-1].Children[len(k.Items[idx-1].Children)-1]
					if lastCh.Kind == "steps" || lastCh.Kind == "numbered" || lastCh.Kind == "eq" {
						o.blank()
					}
				}
				if it.Line > 0 {
					b.where = fmt.Sprintf("%s:%d", filepath.Base(k.File), it.Line)
				}
				lead := []Run{{Text: "•"}, {Tab: true}}
				o.p(Para{Runs: append(lead, b.inl(it.Text, Run{})...), Jc: "both", Left: indBulletHang, Hanging: indBulletHang})
				for ci, ch := range it.Children {
					b.where = fmt.Sprintf("%s:%d", filepath.Base(ch.File), ch.Line)
					switch ch.Kind {
					case "steps", "numbered":
						itTrim := strings.TrimSpace(it.Text)
						if !(ci == 0 && (strings.HasSuffix(itTrim, "：") || strings.HasSuffix(itTrim, ":"))) {
							o.blank()
						}
						b.stepsAt(o, c, &eq, ch, indBulletHang)
						if ci+1 < len(it.Children) {
							o.blank()
						}
					case "eq":
						eq++
						o.blank()
						o.raw(eqTable(b.eqContent(ch.Text), fmt.Sprintf("(%d.%d)", c, eq), indBulletHang))
						if ci+1 < len(it.Children) {
							o.blank()
						}
					default:
						o.p(Para{Runs: b.inl(ch.Text, Run{}), Jc: "both", Left: indBulletHang})
					}
				}
			}
		}
		prev = k.Kind
		tTrim := strings.TrimSpace(k.Text)
		prevColon = strings.HasSuffix(tTrim, "：") || strings.HasSuffix(tTrim, ":")
	}
}

// chartsGrid 產生零邊距無框線固定欄寬的多面板圖表網格：每排面板分上下兩列（圖表列與 12 pt 置中子圖說明列），
// 超過 cols 個面板時自動換排並插入一列空段落列分隔。
func (b *builder) chartsGrid(k Block) string {
	cols := 2
	colW, gutterW := 4139, 226
	switch k.Opts["cols"] {
	case "3":
		cols = 3
		colW, gutterW = 2721, 170
	case "1":
		cols = 1
		colW, gutterW = textW, 0
	}
	var gridCols []int
	totalW := 0
	for j := 0; j < cols; j++ {
		if j > 0 && gutterW > 0 {
			gridCols = append(gridCols, gutterW)
			totalW += gutterW
		}
		gridCols = append(gridCols, colW)
		totalW += colW
	}
	var s strings.Builder
	fmt.Fprintf(&s, `<w:tbl><w:tblPr><w:tblW w:w="%d" w:type="dxa"/><w:jc w:val="center"/>%s<w:tblLayout w:type="fixed"/>%s<w:tblLook w:val="0000"/></w:tblPr><w:tblGrid>`,
		totalW, bordersNone(), cellMar0())
	for _, w := range gridCols {
		fmt.Fprintf(&s, `<w:gridCol w:w="%d"/>`, w)
	}
	s.WriteString(`</w:tblGrid>`)

	emptyCell := func(w int) string {
		return fmt.Sprintf(`<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/></w:tcPr><w:p><w:pPr>%s</w:pPr></w:p></w:tc>`, w, rPr(Run{}, 0))
	}

	for rowStart := 0; rowStart < len(k.Panels); rowStart += cols {
		if rowStart > 0 {
			s.WriteString(`<w:tr><w:trPr><w:cantSplit/></w:trPr>`)
			for _, w := range gridCols {
				s.WriteString(emptyCell(w))
			}
			s.WriteString(`</w:tr>`)
		}
		// 上列：各面板原生 Excel 圖表
		s.WriteString(`<w:tr><w:trPr><w:cantSplit/></w:trPr>`)
		for j := 0; j < cols; j++ {
			if j > 0 && gutterW > 0 {
				s.WriteString(emptyCell(gutterW))
			}
			idx := rowStart + j
			if idx >= len(k.Panels) {
				s.WriteString(emptyCell(colW))
				continue
			}
			p := k.Panels[idx]
			b.where = fmt.Sprintf("%s:%d", filepath.Base(k.File), p.Line)
			po := panelChartOpts(k, p)
			obj := b.chartRunFromCSV(p.Path, po)
			fmt.Fprintf(&s, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:snapToGrid w:val="0"/><w:jc w:val="center"/>%s</w:pPr>%s</w:p></w:tc>`,
				colW, rPr(Run{}, 0), obj)
		}
		s.WriteString(`</w:tr>`)

		// 下列：各面板 12 pt 置中子圖說明
		s.WriteString(`<w:tr><w:trPr><w:cantSplit/></w:trPr>`)
		for j := 0; j < cols; j++ {
			if j > 0 && gutterW > 0 {
				s.WriteString(emptyCell(gutterW))
			}
			idx := rowStart + j
			if idx >= len(k.Panels) || strings.TrimSpace(k.Panels[idx].Text) == "" {
				s.WriteString(emptyCell(colW))
				continue
			}
			p := k.Panels[idx]
			b.where = fmt.Sprintf("%s:%d", filepath.Base(k.File), p.Line)
			runs := b.inl(strings.TrimSpace(p.Text), Run{})
			var r strings.Builder
			for _, x := range runs {
				r.WriteString(runXML(x, 0))
			}
			fmt.Fprintf(&s, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/><w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/>%s</w:pPr>%s</w:p></w:tc>`,
				colW, rPr(Run{}, 0), r.String())
		}
		s.WriteString(`</w:tr>`)
	}
	s.WriteString(`</w:tbl>`)
	return s.String()
}

type stepRow struct {
	depth int
	label []Run
	body  []Run
}

// stepTable 產生 (D+1) 欄扁平無框線步驟表：第 d 層項目左墊 d 個空白縮排格、第 d 格放「步驟一：」或「規則一：」標籤（靠左），
// 最右格以 gridSpan 橫跨剩餘欄放步驟內文（左右對齊）；標籤空白的延續列（「其中，…」）內文格垂直置中。
// 每列不跨頁，儲存格邊界全為 0，表寬等於可用版心寬。
func stepTable(rows []stepRow, labelW []int, baseIndent int) string {
	var s strings.Builder
	totalW := textW - baseIndent
	sumLbl := 0
	for _, w := range labelW {
		sumLbl += w
	}
	bodyW := totalW - sumLbl
	ind := ""
	if baseIndent > 0 {
		ind = fmt.Sprintf(`<w:tblInd w:w="%d" w:type="dxa"/>`, baseIndent)
	}
	fmt.Fprintf(&s, `<w:tbl><w:tblPr><w:tblW w:w="%d" w:type="dxa"/>%s%s<w:tblLayout w:type="fixed"/>%s<w:tblLook w:val="0000"/></w:tblPr><w:tblGrid>`,
		totalW, ind, bordersNone(), cellMar0())
	for _, w := range labelW {
		fmt.Fprintf(&s, `<w:gridCol w:w="%d"/>`, w)
	}
	fmt.Fprintf(&s, `<w:gridCol w:w="%d"/></w:tblGrid>`, bodyW)

	emptyCell := func(w int) string {
		return fmt.Sprintf(`<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/></w:tcPr><w:p><w:pPr>%s</w:pPr></w:p></w:tc>`, w, rPr(Run{}, 0))
	}
	textCell := func(w, span int, rs []Run, jc string, vc bool) string {
		gs := ""
		if span > 1 {
			gs = fmt.Sprintf(`<w:gridSpan w:val="%d"/>`, span)
		}
		v := ""
		if vc {
			v = `<w:vAlign w:val="center"/>`
		}
		j := ""
		if jc != "" {
			j = fmt.Sprintf(`<w:jc w:val="%s"/>`, jc)
		}
		var r strings.Builder
		for _, x := range rs {
			r.WriteString(runXML(x, 0))
		}
		return fmt.Sprintf(`<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>%s%s</w:tcPr><w:p><w:pPr>%s%s</w:pPr>%s</w:p></w:tc>`,
			w, gs, v, j, rPr(Run{}, 0), r.String())
	}

	D := len(labelW)
	for _, r := range rows {
		s.WriteString(`<w:tr><w:trPr><w:cantSplit/></w:trPr>`)
		for k := 0; k < r.depth; k++ {
			s.WriteString(emptyCell(labelW[k]))
		}
		if len(r.label) == 0 {
			s.WriteString(emptyCell(labelW[r.depth]))
		} else {
			s.WriteString(textCell(labelW[r.depth], 1, r.label, "", false))
		}
		w := bodyW
		for k := r.depth + 1; k < D; k++ {
			w += labelW[k]
		}
		span := D - r.depth
		s.WriteString(textCell(w, span, r.body, "both", len(r.label) == 0))
		s.WriteString(`</w:tr>`)
	}
	s.WriteString(`</w:tbl>`)
	return s.String()
}

func (b *builder) itemPrefix(blk Block, depth int) string {
	if blk.Kind != "steps" {
		return ""
	}
	p := blk.Prefix
	if p == "" {
		p = chapterLabelDefault
	}
	if depth == 0 && p == chapterLabelDefault {
		return b.src.Meta.get("step_label", p)
	}
	return p
}

func (b *builder) itemLabelText(blk Block, depth, idx int) string {
	switch blk.Kind {
	case "numbered":
		return fmt.Sprintf("(%d)", idx+1)
	case "bullets":
		return "•"
	default:
		return fmt.Sprintf("%s%s：", b.itemPrefix(blk, depth), zhNum(idx+1))
	}
}

func (b *builder) stepLabelWidths(root Block) []int {
	var widths []int
	var walk func(blk Block, depth int)
	walk = func(blk Block, depth int) {
		for len(widths) <= depth {
			widths = append(widths, 0)
		}
		minW, pad := stepLabelW, 28
		if blk.Kind == "numbered" || blk.Kind == "bullets" {
			minW, pad = numLabelW, 120
		}
		if minW > widths[depth] {
			widths[depth] = minW
		}
		for idx, it := range blk.Items {
			lbl := b.itemLabelText(blk, depth, idx)
			if w := estWidth(lbl) + pad; w > widths[depth] {
				widths[depth] = w
			}
			for _, ch := range it.Children {
				if ch.Kind == "steps" || ch.Kind == "numbered" || ch.Kind == "bullets" {
					walk(ch, depth+1)
				}
			}
		}
	}
	walk(root, 0)
	return widths
}

// steps 輸出一組步驟（或編號清單）。步驟內的陳列公式把步驟表切開：前段表格、空行、公式表、空行、後段表格。
func (b *builder) steps(o *out, c int, eq *int, k Block) {
	b.stepsAt(o, c, eq, k, 0)
}

func (b *builder) stepsAt(o *out, c int, eq *int, k Block, baseIndent int) {
	labelW := b.stepLabelWidths(k)
	var rows []stepRow
	needBlank := false
	flush := func() {
		if len(rows) > 0 {
			if needBlank {
				o.blank()
				needBlank = false
			}
			o.raw(stepTable(rows, labelW, baseIndent))
			rows = nil
		}
	}
	var emit func(blk Block, depth int)
	emit = func(blk Block, depth int) {
		for n, it := range blk.Items {
			line := blk.Line
			if it.Line > 0 {
				line = it.Line
			}
			b.where = fmt.Sprintf("%s:%d", filepath.Base(blk.File), line)
			lbl := b.itemLabelText(blk, depth, n)
			rows = append(rows, stepRow{depth: depth, label: []Run{{Text: lbl}}, body: b.inl(it.Text, Run{})})
			for _, ch := range it.Children {
				b.where = fmt.Sprintf("%s:%d", filepath.Base(ch.File), ch.Line)
				switch ch.Kind {
				case "eq":
					*eq++
					flush()
					o.blank()
					o.raw(eqTable(b.eqContent(ch.Text), fmt.Sprintf("(%d.%d)", c, *eq), 0))
					needBlank = true
				case "steps", "numbered", "bullets":
					emit(ch, depth+1)
				default:
					rows = append(rows, stepRow{depth: depth, body: b.inl(ch.Text, Run{})})
				}
			}
		}
	}
	emit(k, 0)
	flush()
}

// ---------- 前置頁 ----------

func (b *builder) cover(o *out) {
	m := b.src.Meta
	line := func(t string, sz int) { o.p(Para{Runs: b.inl(t, Run{}), Jc: "center", Size: sz}) }
	bl := func(sz, n int) {
		for i := 0; i < n; i++ {
			o.p(blank(sz))
		}
	}
	// 外封面（書名頁）：36、26、16、18 pt。
	line(m.get("school_zh", "國立示範大學"), 72)
	line(m.get("institute_zh", "某某研究所"), 72)
	bl(52, 1)
	line(m.get("degree_zh", "碩士論文"), 52)
	bl(52, 1)
	line(m.get("title_zh", ""), 52)
	bl(0, 2)
	line(m.get("title_en", ""), 52)
	bl(0, 2)
	line("研 究 生："+spaced(m.get("student_zh", "")), 32)
	line("指導教授："+spaced(m.get("advisor_zh", "")), 32)
	bl(0, 1)
	line(m.get("date_zh", ""), 36)
	o.p(pageBreakPara())
	// 內封面（題名頁）：18、14、18、14、16 pt。
	line(m.get("title_zh", ""), 36)
	bl(0, 1)
	line(m.get("title_en", ""), 28)
	bl(0, 1)
	line("研究生："+m.get("student_zh", "")+" "+m.get("student_en", ""), 36)
	line("指導教授："+m.get("advisor_zh", "")+" "+m.get("advisor_en", ""), 36)
	bl(0, 1)
	line(m.get("school_zh", ""), 36)
	bl(0, 1)
	line(m.get("institute_zh", ""), 36)
	bl(0, 1)
	line(m.get("degree_zh", "碩士論文"), 36)
	for _, t := range []string{"A Thesis Submitted to", m.get("institute_en", ""), m.get("school_en", ""),
		"in Partial Fulfillment of the Requirements", "for the Degree of " + m.get("degree_en", "Master"), "in", m.get("field_en", "")} {
		line(t, 28)
	}
	bl(0, 1)
	line(m.get("date_en", ""), 28)
	line(m.get("place_en", ""), 28)
	bl(0, 1)
	line(m.get("date_zh", ""), 32)
	o.p(pageBreakPara())
	// 口試委員審定書的佔位頁。
	bl(0, 12)
	line("學位論文口試委員會審定書", 36)
	bl(0, 1)
	line("(此頁置換為簽名後的掃描頁)", 24)
}

func (b *builder) frontTitle(o *out, t, key string, size int, first bool) {
	if !first {
		o.p(pageBreakPara())
	}
	b.heading(o, t, size, "center", key, true)
	b.toc = append(b.toc, tocItem{level: 1, title: t, key: key})
	o.blank()
}

func (b *builder) paras(o *out, bl []Block, first int, jc string) {
	for i, k := range bl {
		b.where = fmt.Sprintf("%s:%d", filepath.Base(k.File), k.Line)
		if i > 0 {
			o.blank()
		}
		fl := first
		if k.NoIndent {
			fl = 0
		}
		o.p(Para{Runs: b.inl(k.Text, Run{}), Jc: jc, FirstLine: fl})
	}
}

func (b *builder) keywords(o *out, label, sep, list string) {
	var ks []string
	for _, k := range strings.FieldsFunc(list, func(r rune) bool { return r == ';' || r == '；' || r == '|' }) {
		if t := strings.TrimSpace(k); t != "" {
			ks = append(ks, t)
		}
	}
	if len(ks) == 0 {
		return
	}
	o.blank()
	rs := append([]Run{{Text: label, B: true}}, b.inl(strings.Join(ks, sep), Run{})...)
	hang := 0
	for _, r := range label {
		if isCJK(r) || r == '：' {
			hang += 240
		} else {
			hang += 120
		}
	}
	o.p(Para{Runs: rs, Jc: "both", Left: hang, Hanging: hang})
}

func (b *builder) page(key string) string {
	if v, ok := b.pages[key]; ok {
		return v
	}
	return "0"
}

// 目錄、表目錄與圖目錄每段只設一個定位停駐點：頁碼位置的靠右點線定位點（tabTOCRight）。
// 其餘對齊全靠打字：章名前補全形空白到 tocChapterW、第二層行首一個全形空白、圖表編號後兩個半形空白；
// 標題過長時由工具依估計寬度插入換行，續行以全形與半形空白補到標題起點。
func (b *builder) tocEntries(o *out) {
	dot := []Tab{{tabTOCRight, "right", "dot"}}
	for _, t := range b.toc {
		pg := b.page(t.key)
		var rs []Run
		switch {
		case t.num != "":
			pre := t.num + strings.Repeat("　", max(1, (tocChapterW-tocTextW(t.num))/240))
			rs = append([]Run{{Text: pre}}, tocWrap([]Run{{Text: t.title}}, tocTextW(pre))...)
		case t.level == 2:
			rs = append([]Run{{Text: "　"}}, tocWrap(b.inl(t.title, Run{}), 240)...)
		default:
			rs = tocWrap([]Run{{Text: t.title}}, 0)
		}
		o.p(Para{Runs: append(rs, Run{Tab: true}, Run{Text: pg}), Tabs: dot})
	}
}

func (b *builder) figEntries(o *out, list []tocItem) {
	for _, t := range list {
		pre := t.num + "  "
		rs := append([]Run{{Text: pre}}, tocWrap(b.inl(t.title, Run{}), tocTextW(pre))...)
		rs = append(rs, Run{Tab: true}, Run{Text: b.page(t.key)})
		o.p(Para{Runs: rs, Tabs: []Tab{{tabTOCRight, "right", "dot"}}})
	}
}

// tocTextW 計算編號前綴的寬度（twip）：中文與全形 240，數字與半形空白 120（實測：中文旁的半形空白以 6 pt 排出），句點 60。
func tocTextW(s string) int {
	w := 0
	for _, r := range s {
		switch {
		case r >= 0x2e80:
			w += 240
		case r >= '0' && r <= '9', r == ' ':
			w += 120
		default:
			w += 60
		}
	}
	return w
}

// tocPad 以全形空白（240）、半形空白（120）與不換行空白（60）組出指定寬度，用於續行對齊標題起點。
func tocPad(w int) string {
	return strings.Repeat("　", w/240) + strings.Repeat(" ", (w%240)/120) + strings.Repeat(" ", (w%120)/60)
}

// tocRuneW 估計 12 pt 字元寬度（twip），寧可高估：高估只會讓工具提早換行，低估則會被 Word 自行折回左邊界。
func tocRuneW(r rune) int {
	switch {
	case r >= 0x2e80:
		return 240
	case r == ' ':
		return 60
	case r >= '0' && r <= '9':
		return 120
	case r >= 'A' && r <= 'Z':
		return 175
	case r >= 'a' && r <= 'z':
		return 125
	case r < 128:
		return 90
	}
	return 150
}

// tocWrap 讓目錄標題在 start 起排，超過可用寬度時插入換行，續行以空白補到 start 對齊標題起點。
// 中文逐字可斷，西文只在空白處斷；最後一行右側保留 tocPageReserve 給點線與頁碼。
func tocWrap(rs []Run, start int) []Run {
	limit := tabTOCRight - tocPageReserve
	var out []Run
	x := start
	lineHasText := false
	for _, r := range rs {
		if r.Raw != "" || r.Tab || r.PageBreak {
			out = append(out, r)
			x += 240
			lineHasText = true
			continue
		}
		// 切成不可再分的單位：一個中文字、一串連續西文字元、或一個空白。
		var toks []string
		rr := []rune(r.Text)
		for i := 0; i < len(rr); {
			j := i + 1
			if rr[i] < 0x2e80 && rr[i] != ' ' {
				for j < len(rr) && rr[j] < 0x2e80 && rr[j] != ' ' {
					j++
				}
			}
			toks = append(toks, string(rr[i:j]))
			i = j
		}
		var buf strings.Builder
		flush := func() {
			if buf.Len() > 0 {
				nr := r
				nr.Text = buf.String()
				out = append(out, nr)
				buf.Reset()
			}
		}
		for _, tk := range toks {
			w := 0
			for _, c := range tk {
				w += tocRuneW(c)
			}
			if tk == " " {
				if !lineHasText {
					continue // 續行開頭不留空白
				}
				buf.WriteString(tk)
				x += w
				continue
			}
			// 句讀與右括號不放在續行開頭（避頭），寧可讓它佔用保留區。
			if lineHasText && x+w > limit && !strings.ContainsRune("，。、；：？！）」』】》〉,.;:?!)]%", []rune(tk)[0]) {
				s := strings.TrimRight(buf.String(), " ")
				buf.Reset()
				buf.WriteString(s)
				flush()
				out = append(out, Run{Raw: `<w:r><w:br/></w:r>`})
				if start > 0 {
					out = append(out, Run{Text: tocPad(start)})
				}
				x = start
			}
			buf.WriteString(tk)
			x += w
			lineHasText = true
		}
		flush()
	}
	return out
}

// render 產生整份 document.xml 的 body。
func (b *builder) render() string {
	b.pkg = newPkg()
	b.probes, b.tblTracks, b.errs, b.toc, b.lof, b.lot = nil, nil, nil, nil, nil, nil
	m := b.src.Meta
	b.src.Bib.prepare(strings.ToLower(m.get("cite", "apa")), m.get("etal", "false") == "true")
	b.numberLabels()
	b.usedLabels = map[string]bool{}
	hasHdr := m.get("watermark", "") != ""

	var front out
	b.frontTitleOnly(&front)

	// 章節先排，目錄與圖表目錄才知道條目。
	var body out
	for c, ch := range b.src.Chapters {
		b.chapter(&body, c+1, ch)
	}
	refs := b.src.Bib.References()
	if len(refs) > 0 {
		body.p(pageBreakPara())
		b.heading(&body, "參考文獻", szFrontTitle, "center", "refs", true)
		b.toc = append(b.toc, tocItem{level: 1, title: "參考文獻", key: "refs"})
		ieee := b.src.Bib.style == "ieee"
		for _, r := range refs {
			body.blank()
			if ieee {
				body.p(Para{Runs: append([]Run{{Text: r.Label}, {Tab: true}}, r.Runs...), Jc: "both", Left: indBulletHang, Hanging: indBulletHang})
			} else {
				body.p(Para{Runs: cjkSpace(r.Runs), Jc: "both", Left: indRefHang, Hanging: indRefHang})
			}
		}
	}
	for k := range b.src.Bib.missing {
		b.errs = append(b.errs, "citation key not in bib: "+k)
	}

	var cov out
	b.cover(&cov)
	bodyProbes := b.probes
	b.probes = nil
	frontToc := b.toc
	b.toc = nil
	b.frontTitleOnly(&front)
	_ = front
	var fr out
	b.frontMatter(&fr, frontToc)

	var doc strings.Builder
	doc.WriteString(cov.String())
	doc.WriteString(paraWithSect(sectCover, hasHdr))
	doc.WriteString(fr.String())
	doc.WriteString(paraWithSect(sectFront, hasHdr))
	doc.WriteString(body.String())
	doc.WriteString(sectPr(sectBody, hasHdr))
	b.probes = append(b.probes, bodyProbes...)
	return doc.String()
}

// frontTitleOnly 保留給前置頁計數；前置頁內容在 frontMatter 中輸出。
func (b *builder) frontTitleOnly(o *out) {}

func (b *builder) frontMatter(o *out, chapterToc []tocItem) {
	m := b.src.Meta
	first := true
	var heads []tocItem
	if len(b.src.AbsZh) > 0 {
		o.p(Para{Runs: b.inl(m.get("title_zh", ""), Run{}), Jc: "center", Size: szFrontTitle, SnapOff: true, SingleSpace: true})
		o.blank()
		b.heading(o, "摘要", szAbstractTitle, "center", "abs-zh", true)
		heads = append(heads, tocItem{level: 1, title: "摘要", key: "abs-zh"})
		o.blank()
		b.paras(o, b.src.AbsZh, indFirst, "both")
		b.keywords(o, "關鍵詞：", "；", m.get("keywords_zh", ""))
		first = false
	}
	if len(b.src.AbsEn) > 0 {
		if !first {
			o.p(pageBreakPara())
		}
		o.p(Para{Runs: b.inl(m.get("title_en", ""), Run{}), Jc: "center", Size: szFrontTitle, SnapOff: true, SingleSpace: true})
		o.blank()
		o.p(Para{Runs: text("Student：" + m.get("student_en", "") + "　　　　　　Advisor：" + m.get("advisor_title_en", "Dr. ") + m.get("advisor_en", "")), Jc: "center"})
		o.p(Para{Runs: text(m.get("institute_en", "")), Jc: "center"})
		o.p(Para{Runs: text(m.get("school_en", "")), Jc: "center"})
		o.blank()
		b.heading(o, "ABSTRACT", szAbstractTitle, "center", "abs-en", true)
		heads = append(heads, tocItem{level: 1, title: "ABSTRACT", key: "abs-en"})
		o.blank()
		b.paras(o, b.src.AbsEn, indFirst, "both")
		b.keywords(o, "Key Words: ", "; ", m.get("keywords_en", ""))
		first = false
	}
	if len(b.src.Ack) > 0 {
		b.frontTitle(o, "誌謝", "ack", szFrontTitle, first)
		heads = append(heads, b.toc[len(b.toc)-1])
		b.paras(o, b.src.Ack, indFirst, "")
		if s := m.get("ack_sign", ""); s != "" {
			o.blank()
			for _, l := range strings.Split(s, "|") {
				o.p(Para{Runs: b.inl(strings.TrimSpace(l), Run{}), Jc: "right"})
			}
		}
		first = false
	}
	hasLOT, hasLOF := len(b.lot) > 0, len(b.lof) > 0
	var tail []tocItem
	if hasLOT {
		tail = append(tail, tocItem{level: 1, title: "表目錄", key: "lot"})
	}
	if hasLOF {
		tail = append(tail, tocItem{level: 1, title: "圖目錄", key: "lof"})
	}
	b.toc = append(append(append([]tocItem{}, heads...), tail...), chapterToc...)
	if !first {
		o.p(pageBreakPara())
	}
	b.heading(o, "目錄", szFrontTitle, "center", "", true)
	o.blank()
	b.tocEntries(o)
	if hasLOT {
		o.p(pageBreakPara())
		b.heading(o, "表目錄", szFrontTitle, "center", "lot", true)
		o.blank()
		b.figEntries(o, b.lot)
	}
	if hasLOF {
		o.p(pageBreakPara())
		b.heading(o, "圖目錄", szFrontTitle, "center", "lof", true)
		o.blank()
		b.figEntries(o, b.lof)
	}
}

// ---------- 建置流程 ----------

func (b *builder) prepareAssets() error {
	var texs []string
	var chartReqs []emfChartReq
	b.figAssets = map[string]*OleAsset{}
	b.emfCharts = map[string]*OleAsset{}
	cache := filepath.Join(b.src.Dir, ".cache")
	addChartReq := func(file string, line int, relPath string, opts map[string]string) error {
		ropts := b.resolvedChartOpts(opts)
		if b.chartEngine(ropts) != "emf" {
			return nil
		}
		csvPath := filepath.Join(b.src.Dir, relPath)
		if err := validateChartCSV(csvPath); err != nil {
			return fmt.Errorf("%s:%d: %v", file, line, err)
		}
		wcm, hcm := chartTargetSizeCm(ropts)
		key, err := emfChartHash(csvPath, ropts, wcm, hcm)
		if err != nil {
			return fmt.Errorf("%s:%d: %v", file, line, err)
		}
		chartReqs = append(chartReqs, emfChartReq{
			Key:     key,
			CSVPath: csvPath,
			Opts:    ropts,
			Wcm:     wcm,
			Hcm:     hcm,
		})
		return nil
	}
	var walk func(bl []Block) error
	walk = func(bl []Block) error {
		for _, k := range bl {
			switch k.Kind {
			case "eq":
				if mathIsComplex(k.Text) {
					texs = append(texs, k.Text)
				}
			case "fig":
				if _, ok := b.figAssets[k.Path]; ok {
					continue
				}
				ext := strings.ToLower(filepath.Ext(k.Path))
				var a *OleAsset
				var err error
				switch ext {
				case ".svg", ".vsd":
					a, err = visioAsset(filepath.Join(b.src.Dir, k.Path), cache)
				case ".emf", ".pdf":
					a, err = pureEmfAsset(filepath.Join(b.src.Dir, k.Path), cache, k.Opts)
				default:
					return fmt.Errorf("%s:%d: figure must be .svg, .vsd, .emf, or .pdf: %s", k.File, k.Line, k.Path)
				}
				if err != nil {
					return fmt.Errorf("%s:%d: %v", k.File, k.Line, err)
				}
				b.figAssets[k.Path] = a
			case "chart":
				if err := addChartReq(k.File, k.Line, k.Path, k.Opts); err != nil {
					return err
				}
			case "charts":
				if b.chartEngine(k.Opts) != "excel" {
					req, err := b.compositeChartReq(k)
					if err != nil {
						return err
					}
					chartReqs = append(chartReqs, req)
				} else {
					for _, p := range k.Panels {
						if err := addChartReq(k.File, p.Line, p.Path, panelChartOpts(k, p)); err != nil {
							return err
						}
					}
				}
			case "steps", "numbered", "bullets":
				for _, it := range k.Items {
					if err := walk(it.Children); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	for _, ch := range b.src.Chapters {
		if err := walk(ch); err != nil {
			return err
		}
	}
	var err error
	if b.emfCharts, err = emfChartAssets(chartReqs, cache); err != nil {
		return err
	}
	b.eqAssets = map[string]*OleAsset{}
	if b.noMT {
		return nil
	}
	b.eqAssets, err = mathTypeAssets(texs, cache)
	return err
}

func readWatermark(src *Source) ([]byte, string, error) {
	p := src.Meta.get("watermark", "")
	if p == "" {
		return nil, "", nil
	}
	data, err := os.ReadFile(filepath.Join(src.Dir, p))
	if err != nil {
		return nil, "", err
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")
	if ext == "jpg" {
		ext = "jpeg"
	}
	return data, ext, nil
}

func (b *builder) probeTexts() []string {
	var t []string
	for _, p := range b.probes {
		t = append(t, p.text)
	}
	return t
}

// pagesFrom 把量測到的（頁碼、節）轉成目錄文字：第 2 節（前置頁）用小寫羅馬數字。
func (b *builder) pagesFrom(hits [][]int) (map[string]string, []string) {
	m := map[string]string{}
	var miss []string
	for i, p := range b.probes {
		if i >= len(hits) || hits[i][0] < 0 {
			miss = append(miss, p.text)
			continue
		}
		if hits[i][1] == 2 {
			m[p.key] = roman(hits[i][0])
		} else {
			m[p.key] = fmt.Sprint(hits[i][0])
		}
	}
	return m, miss
}

func sameMap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func sameBreaks(a, b map[string][]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok || len(va) != len(vb) {
			return false
		}
		for i := range va {
			if va[i] != vb[i] {
				return false
			}
		}
	}
	return true
}

func applyTableHits(prev map[string][]int, tracks []tblTrack, tblHits []TableHit) (map[string][]int, bool) {
	next := map[string][]int{}
	for k, v := range prev {
		cp := make([]int, len(v))
		copy(cp, v)
		next[k] = cp
	}
	if len(tblHits) == 0 {
		return next, false
	}
	// 按 key 分組該表目前在文件中的各個分段（初表 + 各續表）。
	byKey := map[string][]TableHit{}
	for _, th := range tblHits {
		byKey[th.Key] = append(byKey[th.Key], th)
	}
	headMap := map[string]int{}
	onePageMap := map[string]bool{}
	for _, tr := range tracks {
		headMap[tr.key] = tr.headRows
		if tr.onePage {
			onePageMap[tr.key] = true
		}
	}
	changed := false
	for key, parts := range byKey {
		hr := headMap[key]
		if hr <= 0 {
			hr = 1
		}
		cur := next[key]
		// 建立目前各分段對應的原始資料列起點（略過開頭的 0 換頁標記）。
		var dataStarts []int
		start := hr
		for _, br := range cur {
			if br == 0 {
				continue
			}
			dataStarts = append(dataStarts, start)
			start = br
		}
		dataStarts = append(dataStarts, start)
		hasLeadBreak := len(cur) > 0 && cur[0] == 0

		for idx, pt := range parts {
			if pt.CapPage <= 0 || len(pt.RowPages) == 0 {
				continue
			}
			// 找出第一個不在 CapPage 的列。
			splitRow := -1
			for rIdx, pg := range pt.RowPages {
				if pg > 0 && pg != pt.CapPage {
					splitRow = rIdx
					break
				}
			}
			if splitRow < 0 {
				continue
			}
			// 若表頭列或第一筆資料列就掉到下一頁，表示該頁底部連「標題＋表頭＋首列」都放不下；
			// 或者該表指定優先單頁完整容納 (onepage=1) 且目前尚未在表前換頁：
			// 先嘗試在表標題前換頁（插 0）；若換到新頁頂端後仍然跨頁，下一輪才會真正切 (續)。
			if splitRow <= hr || (idx == 0 && !hasLeadBreak && onePageMap[key]) {
				if idx == 0 && !hasLeadBreak {
					next[key] = append([]int{0}, cur...)
					changed = true
				}
				break
			}
			// splitRow > hr：在該分段內的第 (splitRow - hr) 筆資料列處跨頁，換算回原始 Block.Rows 列號。
			if idx < len(dataStarts) {
				origRow := dataStarts[idx] + (splitRow - hr)
				already := false
				for _, b0 := range next[key] {
					if b0 == origRow {
						already = true
						break
					}
				}
				if !already {
					var merged []int
					inserted := false
					for _, b0 := range next[key] {
						if !inserted && b0 > origRow {
							merged = append(merged, origRow)
							inserted = true
						}
						merged = append(merged, b0)
					}
					if !inserted {
						merged = append(merged, origRow)
					}
					next[key] = merged
					changed = true
				}
			}
			break
		}
	}
	return next, changed
}

func build(opt buildOpts) error {
	src, err := loadSource(opt.src)
	if err != nil {
		return err
	}
	if opt.cite != "" {
		src.Meta["cite"] = opt.cite
	}
	base := opt.out
	if base == "" {
		base = filepath.Join(opt.src, "build", "thesis")
	}
	os.MkdirAll(filepath.Dir(base), 0o755)
	b := &builder{src: src, noMT: opt.noMathType, pages: map[string]string{}, tblBreaks: map[string][]int{}}
	if data, err := os.ReadFile(base + ".pages.json"); err == nil {
		json.Unmarshal(data, &b.pages)
	}
	if err := b.prepareAssets(); err != nil {
		return err
	}
	wm, wmExt, err := readWatermark(src)
	if err != nil {
		return err
	}
	docx := base + ".docx"
	writeDocx := func() error {
		body := b.render()
		return b.pkg.write(docx, body, wm, wmExt)
	}
	if err := writeDocx(); err != nil {
		return err
	}
	if !opt.noWord {
		for round := 1; round <= 8; round++ {
			h, err := wordMeasure(docx, b.probeTexts(), b.tblTracks)
			if err != nil {
				return err
			}
			pages, miss := b.pagesFrom(h.Hits)
			if len(miss) > 0 {
				return fmt.Errorf("page probe not found in Word: %q", miss)
			}
			nextBreaks, tblChanged := applyTableHits(b.tblBreaks, b.tblTracks, h.Tables)
			fmt.Printf("measure round %d: %d pages (table splits adjusted: %v)\n", round, h.Pages, tblChanged)
			if !tblChanged && sameMap(pages, b.pages) && sameBreaks(nextBreaks, b.tblBreaks) {
				break
			}
			b.pages = pages
			b.tblBreaks = nextBreaks
			if err := writeDocx(); err != nil {
				return err
			}
		}
		pj, _ := json.MarshalIndent(b.pages, "", " ")
		os.WriteFile(base+".pages.json", pj, 0o644)
		if err := os.Remove(base + ".doc"); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("cannot overwrite %s (please close it in Word first): %w", base+".doc", err)
		}
		f, err := wordFinish(docx, base+".doc", base+".pdf", base+".docx.pdf", b.probeTexts())
		if err != nil {
			return err
		}
		diff := 0
		for i := range f.DocxHits {
			if i < len(f.DocHits) && (f.DocxHits[i][0] != f.DocHits[i][0]) {
				diff++
			}
		}
		fmt.Printf("docx %d pages, doc %d pages, headings on a different page in doc: %d\n", f.DocxPages, f.DocPages, diff)
		if f.DocxPages != f.DocPages || diff > 0 {
			b.errs = append(b.errs, "the .doc paginates differently from the .docx")
		}
		fmt.Println("doc:", base+".doc")
		fmt.Println("pdf:", base+".pdf")
		if layoutWarns, lwErr := checkCompanionPDFLayout(base + ".pdf"); lwErr == nil {
			for _, w := range layoutWarns {
				fmt.Fprintln(os.Stderr, "warning:", w)
			}
		}
	}
	fmt.Println("docx:", docx)
	for _, e := range b.errs {
		fmt.Fprintln(os.Stderr, "warning:", e)
	}
	if len(b.errs) > 0 {
		return fmt.Errorf("%d warnings", len(b.errs))
	}
	return nil
}
