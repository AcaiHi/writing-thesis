package main

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	reCellBr     = regexp.MustCompile(`(?i)<br\s*/?>`)
	reLatexCmd   = regexp.MustCompile(`\\[a-zA-Z]+`)
	reStripWidth = regexp.MustCompile(`(\*\*|==|\$|\{|\})`)
)

// estWidthSz 估計一段文字在指定半點字級（sz=24 為 12 pt，sz=20 為 10 pt）下的寬度（twip）。
func estWidthSz(s string, sz int) int {
	if sz <= 0 {
		sz = szBody
	}
	clean := reLatexCmd.ReplaceAllString(s, "α")
	clean = reStripWidth.ReplaceAllString(clean, "")
	w := 0
	for _, r := range clean {
		switch {
		case r > 0x2e80:
			w += sz * 11
		case r >= 'A' && r <= 'Z':
			w += sz * 7
		case r == '*':
			w += sz * 4
		case r == ' ':
			w += sz * 4
		default:
			w += sz * 55 / 10
		}
	}
	return w
}

// estWidth 估計一段文字在 12 pt 下的寬度（twip）：中文與全形字 240，西文與數字 120。
func estWidth(s string) int {
	return estWidthSz(s, szBody)
}

type tcell struct {
	text   string
	span   int
	vMerge string // "", restart, continue
	spacer bool
}

// emitTable 輸出三線表：若 Word 量測發現跨頁，依 b.tblBreaks 自動在表標題前換頁，或切開為「表 X.Y ...」與下一頁「表 X.Y ... (續)」。
// 切割時保留整張表的自然欄寬（由完整 k.Rows 統一計算），使初表與續表各欄寬度 100% 對齊，並將跨切點之垂直合併 "^" 首列還原為上格文字。
func (b *builder) emitTable(o *out, key, cap, title, capTxt string, capRuns []Run, k Block) {
	hr := k.HeadRows
	if hr <= 0 {
		hr = 1
	}
	brks := b.tblBreaks[key]
	leadBreak := false
	var splits []int
	for _, r := range brks {
		if r == 0 {
			leadBreak = true
		} else if r > hr && r < len(k.Rows) {
			splits = append(splits, r)
		}
	}
	if leadBreak {
		o.p(pageBreakPara())
	}
	// 計算整張表共用的固定欄寬，讓續表欄寬與初表完全一致。
	fixedWidths, fixedSpaceBefore := b.threeLineLayout(k)

	bounds := append([]int{hr}, splits...)
	bounds = append(bounds, len(k.Rows))

	onePage := false
	opOpt := strings.ToLower(strings.TrimSpace(k.Opts["onepage"]))
	if opOpt == "" {
		opOpt = strings.ToLower(strings.TrimSpace(b.src.Meta.get("table_onepage", "")))
	}
	if opOpt == "1" || opOpt == "true" || opOpt == "yes" {
		onePage = true
	}

	for seg := 0; seg+1 < len(bounds); seg++ {
		rStart, rEnd := bounds[seg], bounds[seg+1]
		if seg == 0 {
			o.p(Para{Runs: capRuns, Jc: "center"})
			b.probes = append(b.probes, probe{key, capTxt})
			b.tblTracks = append(b.tblTracks, tblTrack{key: key, capText: capTxt, headRows: hr, onePage: onePage})
		} else {
			o.p(pageBreakPara())
			contRuns := append([]Run{{Text: cap + "  "}}, b.inl(title+" (續)", Run{})...)
			contTxt := runsText(contRuns)
			o.p(Para{Runs: contRuns, Jc: "center"})
			b.tblTracks = append(b.tblTracks, tblTrack{key: key, capText: contTxt, headRows: hr, onePage: onePage})
		}
		subRows := make([][]string, 0, hr+(rEnd-rStart))
		for i := 0; i < hr && i < len(k.Rows); i++ {
			cp := make([]string, len(k.Rows[i]))
			copy(cp, k.Rows[i])
			subRows = append(subRows, cp)
		}
		var subSep map[int]bool
		for i := rStart; i < rEnd; i++ {
			cp := make([]string, len(k.Rows[i]))
			copy(cp, k.Rows[i])
			// 若續表第一筆資料列某欄原本是 "^"（與上一頁儲存格垂直合併且未跨越表身分組分隔線），向上找最近非 "^" 文字填入，避免續表首列懸空。
			if i == rStart {
				for j := range cp {
					if cp[j] == "^" {
						for up := i - 1; up >= hr; up-- {
							if k.RowSep[up] {
								break
							}
							if j < len(k.Rows[up]) && k.Rows[up][j] != "^" {
								cp[j] = k.Rows[up][j]
								break
							}
						}
					}
				}
			}
			subRows = append(subRows, cp)
			if i+1 < rEnd && k.RowSep[i] {
				if subSep == nil {
					subSep = map[int]bool{}
				}
				subSep[len(subRows)-1] = true
			}
		}
		sub := k
		sub.Rows = subRows
		sub.RowSep = subSep
		o.raw(b.threeLineWithLayout(sub, fixedWidths, fixedSpaceBefore))
	}
}

func (b *builder) threeLineLayout(k Block) ([]int, []bool) {
	cellSz := szBody
	fontOpt := strings.TrimSpace(k.Opts["font"])
	if fontOpt == "" {
		fontOpt = strings.TrimSpace(k.Opts["size"])
	}
	if fontOpt == "" {
		fontOpt = strings.TrimSpace(b.src.Meta.get("table_font", ""))
	}
	if fontOpt == "10" || fontOpt == "10pt" {
		cellSz = 20
	}
	cellPad := 240
	spacerW := tblSpacer
	if cellSz == 20 {
		cellPad = 68
		spacerW = 56
	}
	ncol := 0
	for _, r := range k.Rows {
		if len(r) > ncol {
			ncol = len(r)
		}
	}
	if ncol == 0 {
		return nil, nil
	}
	grid := make([][]tcell, len(k.Rows))
	for i, r := range k.Rows {
		for j := 0; j < ncol; j++ {
			t := ""
			if j < len(r) {
				t = r[j]
			}
			grid[i] = append(grid[i], tcell{text: t, span: 1})
		}
	}
	hr := k.HeadRows
	type grp struct{ start, end int }
	var groups []grp
	if hr >= 2 {
		for j := 0; j < ncol; j++ {
			e := j
			for e+1 < ncol && grid[0][e+1].text == "<" {
				e++
			}
			if e > j {
				groups = append(groups, grp{j, e})
			}
			j = e
		}
	}
	spaceBefore := make([]bool, ncol+1)
	for _, g := range groups {
		if g.start > 0 {
			spaceBefore[g.start] = true
		}
		if g.end+1 < ncol {
			spaceBefore[g.end+1] = true
		}
	}
	nat := make([]int, ncol)
	for i := range grid {
		for j := range grid[i] {
			t := grid[i][j].text
			if t == "<" || t == "^" {
				continue
			}
			if j+1 < ncol && grid[i][j+1].text == "<" {
				continue
			}
			for _, part := range splitBr(t) {
				if w := estWidthSz(part, cellSz) + cellPad; w > nat[j] {
					nat[j] = w
				}
			}
		}
	}
	nSp := 0
	for j := 0; j < ncol; j++ {
		if spaceBefore[j] {
			nSp++
		}
	}
	avail := textW - nSp*spacerW
	sum := 0
	for _, w := range nat {
		sum += w
	}
	if sum <= 0 {
		sum = 1
	}
	widths := make([]int, ncol)
	acc := 0
	for j := range nat {
		widths[j] = nat[j] * avail / sum
		acc += widths[j]
	}
	widths[ncol-1] += avail - acc
	return widths, spaceBefore
}

// threeLine 產生三線表：頂線與底線 1.5 pt、表頭下 0.75 pt、跨欄群組表頭下 0.5 pt 短線，無直線；
// 儲存格邊界全為 0，欄寬依內容估算後撐滿版心寬。「<」併入左格、「^」與上格垂直合併（表頭與表身皆可，但不跨越表頭線），
// 儲存格內的 <br> 為格內換行；
// 表頭列標記 tblHeader 使跨頁時自動重複表頭。有群組表頭時，在群組前後插入窄間隔欄，使群組短線與相鄰欄的線段分開。
func (b *builder) threeLine(k Block) string {
	widths, spaceBefore := b.threeLineLayout(k)
	return b.threeLineWithLayout(k, widths, spaceBefore)
}

func (b *builder) threeLineWithLayout(k Block, widths []int, spaceBefore []bool) string {
	cellSz := szBody
	fontOpt := strings.TrimSpace(k.Opts["font"])
	if fontOpt == "" {
		fontOpt = strings.TrimSpace(k.Opts["size"])
	}
	if fontOpt == "" {
		fontOpt = strings.TrimSpace(b.src.Meta.get("table_font", ""))
	}
	if fontOpt == "10" || fontOpt == "10pt" {
		cellSz = 20
	}
	rowMin := tblRowMin
	spacerW := tblSpacer
	cellPPrExtra := ""
	if cellSz == 20 {
		rowMin = 275
		spacerW = 56
		cellPPrExtra = `<w:snapToGrid w:val="0"/><w:spacing w:line="240" w:lineRule="auto"/>`
	}

	ncol := len(widths)
	if ncol == 0 {
		return ""
	}
	grid := make([][]tcell, len(k.Rows))
	for i, r := range k.Rows {
		for j := 0; j < ncol; j++ {
			t := ""
			if j < len(r) {
				t = r[j]
			}
			grid[i] = append(grid[i], tcell{text: t, span: 1})
		}
	}
	hr := k.HeadRows

	var gridCols []int
	for j := 0; j < ncol; j++ {
		if spaceBefore[j] {
			gridCols = append(gridCols, spacerW)
		}
		gridCols = append(gridCols, widths[j])
	}
	var s strings.Builder
	fmt.Fprintf(&s, `<w:tbl><w:tblPr><w:tblW w:w="%d" w:type="dxa"/><w:jc w:val="center"/>%s<w:tblLayout w:type="fixed"/>%s<w:tblLook w:val="0000"/></w:tblPr><w:tblGrid>`,
		textW, bordersNone(), cellMar0())
	for _, w := range gridCols {
		fmt.Fprintf(&s, `<w:gridCol w:w="%d"/>`, w)
	}
	s.WriteString(`</w:tblGrid>`)
	last := len(grid) - 1
	border := func(top, bottom int, botColor string) string {
		if botColor == "" {
			botColor = "000000"
		}
		x := `<w:tcBorders>`
		if top > 0 {
			x += fmt.Sprintf(`<w:top w:val="single" w:sz="%d" w:space="0" w:color="000000"/>`, top)
		}
		x += `<w:left w:val="nil"/>`
		if bottom > 0 {
			x += fmt.Sprintf(`<w:bottom w:val="single" w:sz="%d" w:space="0" w:color="%s"/>`, bottom, botColor)
		}
		return x + `<w:right w:val="nil"/></w:tcBorders>`
	}
	for i, row := range grid {
		hdr := ""
		if i < hr {
			hdr = `<w:tblHeader/>`
		}
		fmt.Fprintf(&s, `<w:tr><w:trPr><w:cantSplit/><w:trHeight w:val="%d" w:hRule="atLeast"/>%s</w:trPr>`, rowMin, hdr)
		rowTop, rowBot, rowBotColor := 0, 0, "000000"
		if i == 0 {
			rowTop = ruleThick
		}
		if i == hr-1 {
			rowBot = ruleMid
		} else if i >= hr && i < last && k.RowSep[i] {
			rowBot = ruleBodyGroup
			rowBotColor = ruleBodyGroupHex
		}
		if i == last {
			rowBot = ruleThick
			rowBotColor = "000000"
		}
		for j := 0; j < ncol; j++ {
			if spaceBefore[j] {
				fmt.Fprintf(&s, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>%s</w:tcPr><w:p><w:pPr>%s%s</w:pPr></w:p></w:tc>`, spacerW, border(rowTop, rowBot, rowBotColor), cellPPrExtra, rPr(Run{}, cellSz))
			}
			c := row[j]
			if c.text == "<" && j > 0 {
				continue
			}
			span, w := 1, widths[j]
			for e := j + 1; e < ncol && row[e].text == "<"; e++ {
				span++
				w += widths[e]
				if spaceBefore[e] {
					span++
					w += spacerW
				}
			}
			bot, botCol := rowBot, rowBotColor
			vm := ""
			if i == 0 && hr >= 2 && span > 1 {
				bot = ruleGroup
				botCol = "000000"
			}
			sameZone := func(a, b int) bool { return (a < hr) == (b < hr) && (a >= b || !k.RowSep[a]) && (b >= a || !k.RowSep[b]) }
			txt := c.text
			if txt != "^" && i+1 < len(grid) && sameZone(i, i+1) && grid[i+1][j].text == "^" {
				vm = `<w:vMerge w:val="restart"/>`
			}
			if txt == "^" && i > 0 && sameZone(i, i-1) {
				vm = `<w:vMerge/>`
				txt = ""
			}
			gs := ""
			if span > 1 {
				gs = fmt.Sprintf(`<w:gridSpan w:val="%d"/>`, span)
			}
			var runs []Run
			for n, part := range splitBr(txt) {
				if n > 0 {
					runs = append(runs, Run{Raw: `<w:r><w:br/></w:r>`})
				}
				runs = append(runs, b.inl(part, Run{Size: cellSz})...)
			}
			var r strings.Builder
			for _, x := range runs {
				r.WriteString(runXML(x, cellSz))
			}
			fmt.Fprintf(&s, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>%s%s%s<w:vAlign w:val="center"/></w:tcPr><w:p><w:pPr><w:jc w:val="center"/>%s%s</w:pPr>%s</w:p></w:tc>`,
				w, gs, vm, border(rowTop, bot, botCol), cellPPrExtra, rPr(Run{}, cellSz), r.String())
		}
		s.WriteString(`</w:tr>`)
	}
	s.WriteString(`</w:tbl>`)
	return s.String()
}

// splitBr 以 <br>、<br/>、<br /> 切開儲存格文字（格內換行）。
func splitBr(t string) []string {
	return reCellBr.Split(t, -1)
}
