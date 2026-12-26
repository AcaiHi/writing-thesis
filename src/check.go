package main

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Node 是簡化的 XML 節點，名稱只保留 local name。
type Node struct {
	Name string
	Attr map[string]string
	Kids []*Node
	Text string
}

func parseXML(data []byte) (*Node, error) {
	d := xml.NewDecoder(strings.NewReader(string(data)))
	root := &Node{Name: "#root"}
	stack := []*Node{root}
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch v := t.(type) {
		case xml.StartElement:
			n := &Node{Name: v.Name.Local, Attr: map[string]string{}}
			for _, a := range v.Attr {
				n.Attr[a.Name.Local] = a.Value
			}
			top := stack[len(stack)-1]
			top.Kids = append(top.Kids, n)
			stack = append(stack, n)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			top := stack[len(stack)-1]
			if top.Name == "t" || top.Name == "instrText" {
				top.Text += string(v)
			}
		}
	}
	return root, nil
}

func (n *Node) kid(name string) *Node {
	for _, k := range n.Kids {
		if k.Name == name {
			return k
		}
	}
	return nil
}

func (n *Node) walk(f func(*Node)) {
	f(n)
	for _, k := range n.Kids {
		k.walk(f)
	}
}

func (n *Node) has(name string) bool {
	found := false
	n.walk(func(x *Node) {
		if x.Name == name {
			found = true
		}
	})
	return found
}

func (n *Node) text() string {
	var s strings.Builder
	n.walk(func(x *Node) {
		switch x.Name {
		case "t":
			s.WriteString(x.Text)
		case "tab":
			if x.Attr["val"] == "" {
				s.WriteString("\t")
			}
		}
	})
	return s.String()
}

func atoi(s string) int { v, _ := strconv.Atoi(s); return v }

func readZipPart(zr *zip.ReadCloser, name string) []byte {
	for _, f := range zr.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				return nil
			}
			b, _ := io.ReadAll(rc)
			rc.Close()
			return b
		}
	}
	return nil
}

var (
	reChap  = regexp.MustCompile(`^第([一二三四五六七八九十〇]+)章`)
	reSec   = regexp.MustCompile(`^(\d+)\.(\d+) \S`)
	reSub   = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+) \S`)
	reCapt  = regexp.MustCompile(`^(圖|表) (\d+)\.(\d+)( +)\S`)
	reEqNum = regexp.MustCompile(`^\((\d+)\.(\d+)\)$`)
)

func zhToInt(s string) int {
	m := map[rune]int{'〇': 0, '一': 1, '二': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}
	r := []rune(s)
	switch {
	case len(r) == 1 && r[0] == '十':
		return 10
	case len(r) == 1:
		return m[r[0]]
	case r[0] == '十':
		return 10 + m[r[1]]
	case len(r) == 2 && r[1] == '十':
		return m[r[0]] * 10
	case len(r) == 3:
		return m[r[0]]*10 + m[r[2]]
	}
	return -1
}

type rProps struct {
	ascii, hAnsi, eastAsia string
	sz                     int
}

type secZone int

const (
	zoneCover secZone = iota // 第一節：外封面、題名頁、審定書佔位頁
	zoneFront                // 前置內容節：摘要、誌謝、目錄、圖表目錄
	zoneBody                 // 正文與參考文獻節
	zoneTable                // 表格儲存格
	zoneFoot                 // 頁尾頁碼
)

type checker struct {
	normal   map[string]bool  // Normal 段落樣式與預設表格樣式的 styleId
	styles   map[string]*Node // styles.xml 內各 styleId 節點，供解析字型與字級繼承
	defStyle string           // 預設段落樣式（Normal）的 styleId
	docDef   rProps           // docDefaults 的預設字型與字級
	defMar   map[string]int   // 預設表格樣式的儲存格邊界；樣式未寫的邊用 Word 內建值
	defVert  bool             // 預設表格樣式含直線
	probs    []string
}

func applyRPr(base rProps, rpr *Node) rProps {
	if rpr == nil {
		return base
	}
	if rf := rpr.kid("rFonts"); rf != nil {
		if v := rf.Attr["asciiTheme"]; v != "" {
			base.ascii = "theme:" + v
		} else if v := rf.Attr["ascii"]; v != "" {
			base.ascii = v
		}
		if v := rf.Attr["hAnsiTheme"]; v != "" {
			base.hAnsi = "theme:" + v
		} else if v := rf.Attr["hAnsi"]; v != "" {
			base.hAnsi = v
		}
		if v := rf.Attr["eastAsiaTheme"]; v != "" {
			base.eastAsia = "theme:" + v
		} else if v := rf.Attr["eastAsia"]; v != "" {
			base.eastAsia = v
		}
	}
	if sz := rpr.kid("sz"); sz != nil && sz.Attr["val"] != "" {
		base.sz = atoi(sz.Attr["val"])
	}
	return base
}

func (c *checker) styleRPr(styleID string) rProps {
	if styleID == "" {
		styleID = c.defStyle
	}
	var chain []*Node
	seen := map[string]bool{}
	for cur := styleID; cur != "" && !seen[cur]; {
		seen[cur] = true
		st := c.styles[cur]
		if st == nil {
			break
		}
		chain = append(chain, st)
		if bo := st.kid("basedOn"); bo != nil {
			cur = bo.Attr["val"]
		} else {
			cur = ""
		}
	}
	rp := c.docDef
	for i := len(chain) - 1; i >= 0; i-- {
		rp = applyRPr(rp, chain[i].kid("rPr"))
	}
	return rp
}

func (c *checker) runRPr(paraBase rProps, rpr *Node) rProps {
	if rpr != nil {
		if rs := rpr.kid("rStyle"); rs != nil {
			if st := c.styles[rs.Attr["val"]]; st != nil {
				paraBase = applyRPr(paraBase, st.kid("rPr"))
			}
		}
	}
	return applyRPr(paraBase, rpr)
}

func paraRuns(p *Node) []*Node {
	var runs []*Node
	var collect func(*Node)
	collect = func(n *Node) {
		for _, k := range n.Kids {
			switch k.Name {
			case "pPr", "tbl", "object", "drawing", "pict":
				continue
			case "r":
				runs = append(runs, k)
			default:
				collect(k)
			}
		}
	}
	collect(p)
	return runs
}

func (c *checker) checkFonts(where string, rp rProps) {
	if rp.ascii != fontLatin && rp.hAnsi != fontLatin && rp.ascii == rp.hAnsi {
		c.add(where, fmt.Sprintf("western font %q (expected %q)", rp.ascii, fontLatin))
	} else {
		if rp.ascii != fontLatin {
			c.add(where, fmt.Sprintf("font ascii=%q (expected %q)", rp.ascii, fontLatin))
		}
		if rp.hAnsi != fontLatin {
			c.add(where, fmt.Sprintf("font hAnsi=%q (expected %q)", rp.hAnsi, fontLatin))
		}
	}
	if rp.eastAsia != fontCJK {
		c.add(where, fmt.Sprintf("font eastAsia=%q (expected %q)", rp.eastAsia, fontCJK))
	}
}

func (c *checker) checkSize(where string, sz int, zone secZone, emptySep, hasSectPr bool) {
	var ok bool
	var desc string
	switch zone {
	case zoneCover:
		ok = sz == 12 || sz == 24 || sz == 28 || sz == 32 || sz == 36 || sz == 52 || sz == 72
		desc = "cover section (allowed: 12, 24, 28, 32, 36, 52, 72)"
	case zoneFront, zoneBody:
		secName := "body section"
		if zone == zoneFront {
			secName = "front-matter section"
		}
		if emptySep {
			if hasSectPr {
				ok = sz == szBlank || sz == szBody
				desc = secName + " section-break paragraph (allowed: 12, 24)"
			} else {
				ok = sz == szBlank
				desc = secName + " empty separator line (expected: 12 = 6pt)"
			}
		} else {
			ok = sz == 24 || sz == 28 || sz == 32 || sz == 36
			desc = secName + " (allowed: 24, 28, 32, 36)"
		}
	case zoneTable:
		ok = sz == 20 || sz == szBody
		desc = "table cell (allowed: 20, 24)"
	case zoneFoot:
		ok = sz == szFooter
		desc = "footer (allowed: 20)"
	}
	if !ok {
		c.add(where, fmt.Sprintf("font size sz=%d (%.4gpt) not allowed in %s", sz, float64(sz)/2, desc))
	}
}

// checkParaFontSize 檢查段落標記與各文字 run 的字型（Times New Roman / 標楷體）與對應區段允許字級；
// 不含文字的物件 run（w:object / w:drawing / w:pict）未顯式覆寫時繼承預設樣式視為合法。
func (c *checker) checkParaFontSize(p *Node, where string, zone secZone) {
	pp := p.kid("pPr")
	pStyle := ""
	var pRPr *Node
	hasSectPr := false
	if pp != nil {
		if ps := pp.kid("pStyle"); ps != nil {
			pStyle = ps.Attr["val"]
		}
		pRPr = pp.kid("rPr")
		hasSectPr = pp.kid("sectPr") != nil
	}
	emptySep := (zone == zoneFront || zone == zoneBody) && isEmptyPara(p)
	base := c.styleRPr(pStyle)
	runs := paraRuns(p)
	if pRPr != nil || len(runs) == 0 {
		prp := c.runRPr(base, pRPr)
		loc := where + " (paragraph rPr)"
		c.checkFonts(loc, prp)
		c.checkSize(loc, prp.sz, zone, emptySep, hasSectPr)
	}
	for i, r := range runs {
		rpr := r.kid("rPr")
		isObj := (r.kid("object") != nil || r.kid("drawing") != nil || r.kid("pict") != nil) && r.kid("t") == nil && r.kid("instrText") == nil
		rrp := c.runRPr(base, rpr)
		loc := fmt.Sprintf("%s run %d", where, i+1)
		if rt := strings.TrimSpace(r.text()); rt != "" {
			loc += " [" + snippet(rt) + "]"
		}
		c.checkFonts(loc, rrp)
		if isObj && (rpr == nil || rpr.kid("sz") == nil) {
			continue
		}
		c.checkSize(loc, rrp.sz, zone, false, false)
	}
}

func zoneOfSect(idx int, sects []*Node) secZone {
	if len(sects) > 1 && idx == 0 {
		return zoneCover
	}
	if idx < len(sects) && sects[idx] != nil {
		if pg := sects[idx].kid("pgNumType"); pg != nil && pg.Attr["fmt"] == "lowerRoman" {
			return zoneFront
		}
	}
	return zoneBody
}

func (c *checker) checkFooters(zr *zip.ReadCloser) {
	var names []string
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "word/footer") && strings.HasSuffix(f.Name, ".xml") {
			names = append(names, f.Name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		ft, err := parseXML(readZipPart(zr, name))
		if err != nil {
			continue
		}
		pi := 0
		ft.walk(func(p *Node) {
			if p.Name != "p" {
				return
			}
			pi++
			pp := p.kid("pPr")
			var pRPr *Node
			if pp != nil {
				pRPr = pp.kid("rPr")
			}
			if len(paraRuns(p)) == 0 && pRPr == nil {
				return
			}
			c.checkParaFontSize(p, fmt.Sprintf("%s paragraph %d", name, pi), zoneFoot)
		})
	}
}

func (c *checker) add(where, msg string) { c.probs = append(c.probs, where+": "+msg) }

func snippet(s string) string {
	r := []rune(strings.ReplaceAll(s, "\t", " "))
	if len(r) > 24 {
		r = append(r[:24], '…')
	}
	return string(r)
}

func isEmptyPara(n *Node) bool {
	return n.Name == "p" && strings.TrimSpace(n.text()) == "" && !n.has("object") && !n.has("drawing") && !n.has("pict") && !n.has("br")
}

// isPageBreakPara 判斷段落是否含分頁字元；換頁處不需要空行。
func isPageBreakPara(n *Node) bool {
	found := false
	n.walk(func(x *Node) {
		if x.Name == "br" && x.Attr["type"] == "page" {
			found = true
		}
	})
	return n.Name == "p" && found
}

func hasDotTab(p *Node) bool {
	pp := p.kid("pPr")
	if pp == nil || pp.kid("tabs") == nil {
		return false
	}
	for _, t := range pp.kid("tabs").Kids {
		if t.Attr["leader"] == "dot" {
			return true
		}
	}
	return false
}

func firstLine(p *Node) int {
	if pp := p.kid("pPr"); pp != nil {
		if ind := pp.kid("ind"); ind != nil {
			return atoi(ind.Attr["firstLine"]) + atoi(ind.Attr["firstLineChars"])
		}
	}
	return 0
}

// checkPara 檢查段落屬性只用到允許的項目：對齊、縮排（首行、凸排、左縮排）、目錄的點線定位點，
// 以及標題（>12pt）、6pt 空行與含物件段落的「不對齊格線」；段落前後距必須為 0、行距僅允許預設或單行間距，並檢查字型與字級。
// textSz 回傳段落中文字 run 的最大有效字級（半點），用來以格式（而非字首文字）判定標題。
func (c *checker) textSz(p *Node) int {
	pStyle := ""
	if pp := p.kid("pPr"); pp != nil {
		if ps := pp.kid("pStyle"); ps != nil {
			pStyle = ps.Attr["val"]
		}
	}
	sz := 0
	for _, r := range paraRuns(p) {
		if rsz := c.runRPr(c.styleRPr(pStyle), r.kid("rPr")).sz; rsz > sz {
			sz = rsz
		}
	}
	return sz
}

func (c *checker) checkPara(p *Node, where string, inTable bool, zone secZone) {
	pp := p.kid("pPr")
	objPara := p.has("object") || p.has("drawing") || p.has("pict")
	emptySep := !inTable && (zone == zoneFront || zone == zoneBody) && isEmptyPara(p)
	hasSectPr := pp != nil && pp.kid("sectPr") != nil
	pStyle := ""
	var pRPr *Node
	if pp != nil {
		if ps := pp.kid("pStyle"); ps != nil {
			pStyle = ps.Attr["val"]
		}
		pRPr = pp.kid("rPr")
	}
	effSz := c.runRPr(c.styleRPr(pStyle), pRPr).sz
	for _, r := range paraRuns(p) {
		if rsz := c.runRPr(c.styleRPr(pStyle), r.kid("rPr")).sz; rsz > effSz {
			effSz = rsz
		}
	}
	headingPara := !inTable && (zone == zoneFront || zone == zoneBody) && !emptySep && effSz > szBody
	snapOff := false
	if pp != nil {
		for _, k := range pp.Kids {
			switch k.Name {
			case "ind":
				if hasDotTab(p) {
					for _, a := range []string{"left", "start", "hanging", "firstLine", "leftChars", "startChars", "hangingChars", "firstLineChars"} {
						if atoi(k.Attr[a]) != 0 {
							c.add(where, "table-of-contents entry uses indentation "+a+"="+k.Attr[a]+" (use tab stops only)")
							break
						}
					}
				}
			case "jc", "rPr", "sectPr", "widowControl":
			case "pStyle":
				if !c.normal[k.Attr["val"]] {
					c.add(where, "paragraph style "+k.Attr["val"]+" (only Normal is allowed)")
				}
			case "tabs":
				if !hasDotTab(p) {
					c.add(where, "tab stops outside the table of contents")
				} else if n := len(k.Kids); n != 1 {
					c.add(where, fmt.Sprintf("table-of-contents entry has %d tab stops (only the right dot-leader stop is allowed)", n))
				}
			case "snapToGrid":
				v := k.Attr["val"]
				if v == "0" || v == "false" {
					snapOff = true
					if !objPara && !inTable && !emptySep && !headingPara && zone != zoneCover {
						c.add(where, "snap-to-grid switched off on a 12pt body paragraph")
					}
				}
			case "spacing":
				for _, a := range []string{"before", "after", "beforeLines", "afterLines"} {
					if atoi(k.Attr[a]) != 0 {
						c.add(where, "paragraph spacing "+a+"="+k.Attr[a])
					}
				}
				if k.Attr["beforeAutospacing"] == "1" || k.Attr["afterAutospacing"] == "1" {
					c.add(where, "automatic paragraph spacing")
				}
				if l := k.Attr["line"]; l != "" && !(l == "240" && (k.Attr["lineRule"] == "" || k.Attr["lineRule"] == "auto")) {
					c.add(where, "line spacing line="+l+" "+k.Attr["lineRule"]+" (only single spacing 240 auto is allowed)")
				}
			default:
				c.add(where, "paragraph feature <w:"+k.Name+">")
			}
		}
	}
	if emptySep && !hasSectPr && !snapOff {
		c.add(where, "empty separator line must switch off snap-to-grid")
	}
	if headingPara && !snapOff {
		c.add(where, "heading paragraph (>12pt) must switch off snap-to-grid")
	}
	p.walk(func(x *Node) {
		switch x.Name {
		case "rStyle":
			c.add(where, "character style "+x.Attr["val"])
		case "fldChar", "fldSimple", "instrText":
			if x.Name != "fldChar" || x.Attr["fldCharType"] == "begin" {
				c.add(where, "Word field")
			}
		case "numPr":
			c.add(where, "Word list numbering")
		case "oMath":
			c.add(where, "Office Math equation (becomes a picture in .doc)")
		case "hyperlink":
			c.add(where, "hyperlink")
		}
	})
	c.checkParaFontSize(p, where, zone)
}

// checkTable 檢查表格：不得套用表格樣式，四邊儲存格邊界都要明確設為 0，不得有直線，列屬性僅允許指定白名單。
func (c *checker) checkTable(t *Node, where string) {
	tp := t.kid("tblPr")
	if tp == nil {
		c.add(where, "table without tblPr")
		return
	}
	if s := tp.kid("tblStyle"); s != nil && !c.normal[s.Attr["val"]] {
		c.add(where, "table style "+s.Attr["val"])
	}
	mar := tp.kid("tblCellMar")
	for _, side := range []string{"top", "left", "bottom", "right"} {
		var e *Node
		if mar != nil {
			e = mar.kid(side)
			if e == nil {
				alt := map[string]string{"left": "start", "right": "end"}[side]
				if alt != "" {
					e = mar.kid(alt)
				}
			}
		}
		w := -1
		if e != nil {
			w = atoi(e.Attr["w"])
		} else {
			w = c.defMar[side]
		}
		if w != 0 {
			c.add(where, "table cell margin "+side+" is not 0")
		}
	}
	vert := map[string]bool{"left": true, "right": true, "start": true, "end": true, "insideV": true}
	ok := func(v string) bool { return v == "" || v == "nil" || v == "none" }
	if b := tp.kid("tblBorders"); b != nil {
		for _, e := range b.Kids {
			if vert[e.Name] && !ok(e.Attr["val"]) {
				c.add(where, "vertical table border "+e.Name)
			}
		}
	} else if c.defVert {
		c.add(where, "vertical borders inherited from the default table style")
	}
	t.walk(func(x *Node) {
		switch x.Name {
		case "trPr":
			for _, e := range x.Kids {
				switch e.Name {
				case "cantSplit", "trHeight", "tblHeader", "jc":
				default:
					c.add(where, "table row feature <w:"+e.Name+">")
				}
			}
		case "tcBorders":
			for _, e := range x.Kids {
				if vert[e.Name] && !ok(e.Attr["val"]) {
					c.add(where, "vertical cell border "+e.Name)
				}
			}
		case "tcMar":
			for _, e := range x.Kids {
				if atoi(e.Attr["w"]) != 0 {
					c.add(where, "cell margin "+e.Name+" is not 0")
				}
			}
		}
	})
	n := 0
	t.walk(func(x *Node) {
		if x.Name == "p" {
			n++
			c.checkPara(x, fmt.Sprintf("%s cell paragraph %d", where, n), true, zoneTable)
		}
	})
}

// checkDoc 檢查 .doc、.docx 或 .pdf 成品；.doc 先經 Word 另存成暫存 docx，.pdf（或同目錄同名 .pdf）執行非阻斷版面警訊檢測。
func checkDoc(path string) (int, error) {
	if strings.EqualFold(filepath.Ext(path), ".pdf") {
		layoutWarns, err := checkCompanionPDFLayout(path)
		if err != nil {
			return 0, err
		}
		for _, w := range layoutWarns {
			fmt.Fprintln(os.Stderr, "warning:", w)
		}
		if len(layoutWarns) > 0 {
			fmt.Printf("check: 0 violation(s), %d layout warning(s) in %s\n", len(layoutWarns), path)
		} else {
			fmt.Printf("check: 0 violation(s) in %s\n", path)
		}
		return 0, nil
	}
	origPath := path
	var pageSplits []string
	if strings.EqualFold(filepath.Ext(path), ".doc") {
		dir, err := os.MkdirTemp("", "thesisgen-chk")
		if err != nil {
			return 0, err
		}
		defer os.RemoveAll(dir)
		tmp := filepath.Join(dir, "x.docx")
		splits, err := wordToDocx(path, tmp)
		if err != nil {
			return 0, err
		}
		pageSplits = splits
		path = tmp
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return 0, err
	}
	defer zr.Close()
	c := &checker{
		normal: map[string]bool{},
		styles: map[string]*Node{},
		docDef: rProps{sz: 20},
		defMar: map[string]int{"top": 0, "bottom": 0, "left": 108, "right": 108},
	}
	if st, err := parseXML(readZipPart(zr, "word/styles.xml")); err == nil {
		st.walk(func(x *Node) {
			if x.Name == "rPrDefault" {
				c.docDef = applyRPr(c.docDef, x.kid("rPr"))
			}
			if x.Name == "style" && x.Attr["type"] == "table" && (x.Attr["default"] == "1" || x.Attr["default"] == "true") {
				if tp := x.kid("tblPr"); tp != nil {
					if m := tp.kid("tblCellMar"); m != nil {
						for _, e := range m.Kids {
							side := map[string]string{"start": "left", "end": "right"}[e.Name]
							if side == "" {
								side = e.Name
							}
							c.defMar[side] = atoi(e.Attr["w"])
						}
					}
					if b := tp.kid("tblBorders"); b != nil {
						for _, e := range b.Kids {
							if (e.Name == "left" || e.Name == "right" || e.Name == "insideV") && e.Attr["val"] != "none" && e.Attr["val"] != "nil" {
								c.defVert = true
							}
						}
					}
				}
			}
			if x.Name == "style" {
				c.styles[x.Attr["styleId"]] = x
				if x.Attr["type"] == "paragraph" && (x.Attr["default"] == "1" || x.Attr["default"] == "true") {
					c.defStyle = x.Attr["styleId"]
				}
				if nm := x.kid("name"); nm != nil && (nm.Attr["val"] == "Normal" || nm.Attr["val"] == "Normal Table") {
					c.normal[x.Attr["styleId"]] = true
				}
			}
		})
		defRP := c.styleRPr("")
		c.checkFonts("styles.xml (default style)", defRP)
		c.checkSize("styles.xml (default style)", defRP.sz, zoneBody, false, false)
	}
	doc, err := parseXML(readZipPart(zr, "word/document.xml"))
	if err != nil {
		return 0, fmt.Errorf("document.xml: %v", err)
	}
	body := doc.kid("document")
	if body != nil {
		body = body.kid("body")
	}
	if body == nil {
		return 0, fmt.Errorf("no w:body")
	}
	var kids []*Node
	var sects []*Node
	for _, k := range body.Kids {
		if k.Name == "p" || k.Name == "tbl" {
			kids = append(kids, k)
		}
		if k.Name == "p" {
			if pp := k.kid("pPr"); pp != nil {
				if sp := pp.kid("sectPr"); sp != nil {
					sects = append(sects, sp)
				}
			}
		}
	}
	if sp := body.kid("sectPr"); sp != nil || len(sects) == 0 {
		sects = append(sects, sp)
	}
	sectIdx := 0
	chap, sec, sub := 0, 0, 0
	fig, tbl, eq := 0, 0, 0
	for i, k := range kids {
		where := fmt.Sprintf("block %d", i+1)
		if k.Name == "tbl" {
			c.checkTable(k, where+" (table)")
			if i+1 < len(kids) && !isEmptyPara(kids[i+1]) && !isPageBreakPara(kids[i+1]) {
				c.add(where+" (table)", "no empty line after the table")
			}
			if rows := k.Kids; len(rows) > 0 {
				k.walk(func(x *Node) {
					if x.Name == "tc" {
						t := strings.TrimSpace(x.text())
						if m := reEqNum.FindStringSubmatch(t); m != nil {
							eq++
							if atoi(m[1]) != chap || atoi(m[2]) != eq {
								c.add(where, fmt.Sprintf("equation number %s out of sequence (expected (%d.%d))", t, chap, eq))
							}
						}
					}
				})
			}
			continue
		}
		t := k.text()
		where += " [" + snippet(t) + "]"
		c.checkPara(k, where, false, zoneOfSect(sectIdx, sects))
		if pp := k.kid("pPr"); pp != nil && pp.kid("sectPr") != nil && sectIdx+1 < len(sects) {
			sectIdx++
		}
		if strings.TrimSpace(t) == "" || hasDotTab(k) || strings.Contains(t, "\t") {
			continue
		}
		body := firstLine(k) > 0
		big := c.textSz(k) > szBody // 章節標題以字級判定，避免內文「第一章為緒論…」或「1.2 版…」被誤認
		heading := false
		switch {
		case reChap.MatchString(t) && big:
			n := zhToInt(reChap.FindStringSubmatch(t)[1])
			chap++
			sec, sub, fig, tbl, eq = 0, 0, 0, 0, 0
			if n != chap {
				c.add(where, fmt.Sprintf("chapter number out of sequence (expected %d)", chap))
			}
		case reSub.MatchString(t) && !body && big:
			m := reSub.FindStringSubmatch(t)
			sub++
			heading = true
			if atoi(m[1]) != chap || atoi(m[2]) != sec || atoi(m[3]) != sub {
				c.add(where, fmt.Sprintf("subsection number out of sequence (expected %d.%d.%d)", chap, sec, sub))
			}
		case reSec.MatchString(t) && !body && big:
			m := reSec.FindStringSubmatch(t)
			sec++
			sub = 0
			heading = true
			if atoi(m[1]) != chap || atoi(m[2]) != sec {
				c.add(where, fmt.Sprintf("section number out of sequence (expected %d.%d)", chap, sec))
			}
		case reCapt.MatchString(t) && !body:
			m := reCapt.FindStringSubmatch(t)
			if m[4] != "  " {
				c.add(where, "caption must have two spaces after number")
			}
			exp := 0
			isCont := strings.HasSuffix(strings.TrimSpace(t), " (續)") || strings.HasSuffix(strings.TrimSpace(t), "(續)")
			if m[1] == "圖" {
				fig++
				exp = fig
			} else {
				if !isCont {
					tbl++
				}
				exp = tbl
				if i+1 >= len(kids) || kids[i+1].Name != "tbl" {
					c.add(where, "table caption not directly above its table")
				}
			}
			if atoi(m[2]) != chap || atoi(m[3]) != exp {
				c.add(where, fmt.Sprintf("caption number out of sequence (expected %s %d.%d)", m[1], chap, exp))
			}
		}
		if body || heading {
			if i > 0 && !isEmptyPara(kids[i-1]) && !isPageBreakPara(k) {
				c.add(where, "no empty line before this paragraph")
			}
			if i+1 < len(kids) && !isEmptyPara(kids[i+1]) && !isPageBreakPara(kids[i+1]) {
				tTrim := strings.TrimSpace(t)
				colonList := body && (strings.HasSuffix(tTrim, "：") || strings.HasSuffix(tTrim, ":")) &&
					(kids[i+1].Name == "tbl" || strings.HasPrefix(strings.TrimSpace(kids[i+1].text()), "•"))
				if !colonList {
					c.add(where, "no empty line after this paragraph")
				}
			}
		}
	}
	c.checkFooters(zr)
	for _, sp := range pageSplits {
		c.add("pagination", "table crosses page boundary without (續) split: "+sp)
	}
	for _, p := range c.probs {
		fmt.Println("violation:", p)
	}
	layoutWarns, _ := checkCompanionPDFLayout(origPath)
	for _, w := range layoutWarns {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}
	if len(layoutWarns) > 0 {
		fmt.Printf("check: %d violation(s), %d layout warning(s) in %s\n", len(c.probs), len(layoutWarns), origPath)
	} else {
		fmt.Printf("check: %d violation(s) in %s\n", len(c.probs), origPath)
	}
	return len(c.probs), nil
}

var (
	reFullParen          = regexp.MustCompile(`[（）]`)
	reRelRef             = regexp.MustCompile("(上表|下表|上圖|下圖|如下表|如下圖|如上表|如上圖|見上表|見下表|見上圖|見下圖)")
	reUnsupportedMathEnv = regexp.MustCompile(`\\begin\{(multline\*?|eqnarray\*?|flalign\*?|alignat\*?)\}`)
	reHardSecRef         = regexp.MustCompile(`(?:^|[^0-9A-Za-z_.])(\d+\.\d+(?:\.\d+)?\s*節)`)
)

func parseEnvCmd(s string, i int, cmd string) (string, int, bool) {
	prefix := `\` + cmd + `{`
	if !strings.HasPrefix(s[i:], prefix) {
		return "", i, false
	}
	rest := s[i+len(prefix):]
	end := strings.IndexByte(rest, '}')
	if end < 0 {
		return "", i, false
	}
	return strings.TrimSpace(rest[:end]), i + len(prefix) + end + 1, true
}

func isAlignPileEnv(name string) bool {
	return name == "aligned" || name == "align" || name == "align*" || name == "split"
}

func isGatherPileEnv(name string) bool {
	return name == "gathered" || name == "gather" || name == "gather*"
}

func findMatchingEnd(s string, start int, env string) (int, int, error) {
	stack := []string{env}
	i, n := start, len(s)
	for i < n {
		if s[i] == '\\' {
			if strings.HasPrefix(s[i:], `\\`) {
				i += 2
				continue
			}
			if name, next, ok := parseEnvCmd(s, i, "begin"); ok {
				stack = append(stack, name)
				i = next
				continue
			}
			if name, next, ok := parseEnvCmd(s, i, "end"); ok {
				top := stack[len(stack)-1]
				if top != name {
					return 0, 0, fmt.Errorf("mismatched \\begin{%s} and \\end{%s}", top, name)
				}
				stack = stack[:len(stack)-1]
				if len(stack) == 0 {
					return i, next, nil
				}
				i = next
				continue
			}
			if i+1 < n && !((s[i+1] >= 'a' && s[i+1] <= 'z') || (s[i+1] >= 'A' && s[i+1] <= 'Z')) {
				i += 2
				continue
			}
		}
		i++
	}
	return 0, 0, fmt.Errorf("unclosed \\begin{%s}", env)
}

func splitPileRows(body string) []string {
	var rows []string
	start, i, brace, env := 0, 0, 0, 0
	n := len(body)
	for i < n {
		c := body[i]
		if c == '\\' {
			if strings.HasPrefix(body[i:], `\\`) {
				if brace == 0 && env == 0 {
					rows = append(rows, body[start:i])
					i += 2
					for i < n && (body[i] == ' ' || body[i] == '\t' || body[i] == '\r' || body[i] == '\n') {
						i++
					}
					if i < n && body[i] == '*' {
						i++
						for i < n && (body[i] == ' ' || body[i] == '\t' || body[i] == '\r' || body[i] == '\n') {
							i++
						}
					}
					if i < n && body[i] == '[' {
						if endB := strings.IndexByte(body[i+1:], ']'); endB >= 0 {
							i += endB + 2
						}
					}
					start = i
					continue
				}
				i += 2
				continue
			}
			if _, next, ok := parseEnvCmd(body, i, "begin"); ok {
				env++
				i = next
				continue
			}
			if _, next, ok := parseEnvCmd(body, i, "end"); ok {
				if env > 0 {
					env--
				}
				i = next
				continue
			}
			if i+1 < n && !((body[i+1] >= 'a' && body[i+1] <= 'z') || (body[i+1] >= 'A' && body[i+1] <= 'Z')) {
				i += 2
				continue
			}
		} else if c == '{' {
			brace++
		} else if c == '}' {
			if brace > 0 {
				brace--
			}
		}
		i++
	}
	rows = append(rows, body[start:])
	for k := range rows {
		rows[k] = strings.TrimSpace(rows[k])
	}
	if len(rows) > 1 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	return rows
}

func countTopLevelAmps(row string) int {
	cnt, i, brace, env := 0, 0, 0, 0
	n := len(row)
	for i < n {
		c := row[i]
		if c == '\\' {
			if strings.HasPrefix(row[i:], `\\`) {
				i += 2
				continue
			}
			if _, next, ok := parseEnvCmd(row, i, "begin"); ok {
				env++
				i = next
				continue
			}
			if _, next, ok := parseEnvCmd(row, i, "end"); ok {
				if env > 0 {
					env--
				}
				i = next
				continue
			}
			if i+1 < n && !((row[i+1] >= 'a' && row[i+1] <= 'z') || (row[i+1] >= 'A' && row[i+1] <= 'Z')) {
				i += 2
				continue
			}
		} else if c == '{' {
			brace++
		} else if c == '}' {
			if brace > 0 {
				brace--
			}
		} else if c == '&' && brace == 0 && env == 0 {
			cnt++
		}
		i++
	}
	return cnt
}

func checkEqMathType(probs *[]string, file string, line int, tex string) {
	base := filepath.Base(file)
	for _, r := range tex {
		if isCJK(r) {
			*probs = append(*probs, fmt.Sprintf("%s:%d: equation contains Chinese character %q; use pure math symbols and English condition keywords (\\text{if }, \\text{otherwise})", base, line, string(r)))
			break
		}
	}
	if hit := reUnsupportedMathEnv.FindString(tex); hit != "" {
		*probs = append(*probs, fmt.Sprintf("%s:%d: MathType TeX does not support %s; use aligned/gathered or array/cases instead", base, line, hit))
		return
	}
	var walk func(s string)
	walk = func(s string) {
		i, n := 0, len(s)
		for i < n {
			if s[i] == '\\' {
				if strings.HasPrefix(s[i:], `\\`) {
					i += 2
					continue
				}
				if name, next, ok := parseEnvCmd(s, i, "begin"); ok && (isAlignPileEnv(name) || isGatherPileEnv(name)) {
					bodyEnd, afterEnd, err := findMatchingEnd(s, next, name)
					if err != nil {
						*probs = append(*probs, fmt.Sprintf("%s:%d: %v", base, line, err))
						return
					}
					body := s[next:bodyEnd]
					walk(body)
					for _, row := range splitPileRows(body) {
						amps := countTopLevelAmps(row)
						if isGatherPileEnv(name) && amps > 0 {
							*probs = append(*probs, fmt.Sprintf("%s:%d: %s does not support '&' alignment marks; use aligned or align instead", base, line, name))
							return
						}
						if isAlignPileEnv(name) && amps > 1 {
							*probs = append(*probs, fmt.Sprintf("%s:%d: MathType %s supports at most one '&' per row (found %d); split into multiple rows or use array", base, line, name, amps))
							return
						}
					}
					i = afterEnd
					continue
				}
				if i+1 < n && !((s[i+1] >= 'a' && s[i+1] <= 'z') || (s[i+1] >= 'A' && s[i+1] <= 'Z')) {
					i += 2
					continue
				}
			}
			i++
		}
	}
	walk(tex)
}

func findHardSecRef(txt string) string {
	if m := reHardSecRef.FindStringSubmatch(txt); m != nil {
		return m[1]
	}
	return ""
}

func checkHardSecRef(probs *[]string, file string, line int, txt string) {
	if hit := findHardSecRef(txt); hit != "" {
		*probs = append(*probs, fmt.Sprintf("%s:%d: hardcoded section reference %q; attach {#sec:...} to target heading and cite with @sec:...", filepath.Base(file), line, hit))
	}
}

func checkRelRefText(probs *[]string, file string, line int, txt string) {
	for _, loc := range reRelRef.FindAllStringIndex(txt, -1) {
		// 「表現」「表示」「表達」「表演」是詞的一部分（如「問題上表現」「類型下表現」），不是相對指稱。
		if next := []rune(txt[loc[1]:]); len(next) > 0 && strings.ContainsRune("現示達演", next[0]) {
			continue
		}
		*probs = append(*probs, fmt.Sprintf("%s:%d: relative reference %q; use explicit @fig: or @tbl: label", filepath.Base(file), line, txt[loc[0]:loc[1]]))
		break
	}
	checkHardSecRef(probs, file, line, txt)
}

// reHanGap 抓兩個中文字之間的半形空白，多半是從 PDF 或網頁複製貼上留下的斷行殘留（如「進一 步」）。
var reHanGap = regexp.MustCompile(`\p{Han} +\p{Han}`)

func checkHanGap(probs *[]string, file string, line int, txt string) {
	if hit := reHanGap.FindString(txt); hit != "" {
		*probs = append(*probs, fmt.Sprintf("%s:%d: stray space between Chinese characters %q (copy-paste line-break residue?)", filepath.Base(file), line, hit))
	}
}

func checkCaptionPeriod(probs *[]string, file string, line int, txt string) {
	t := strings.TrimSpace(txt)
	if strings.HasSuffix(t, "。") || strings.HasSuffix(t, ".") {
		*probs = append(*probs, fmt.Sprintf("%s:%d: caption ends with a period; remove trailing period", filepath.Base(file), line))
	}
}

var (
	reCornerQuote = regexp.MustCompile(`「([^」]+)」`)
	reEmDash      = regexp.MustCompile(`——`)
	reLongZhParen = regexp.MustCompile(`\(([^()@$]+)\)`)
	reInlineFirst = regexp.MustCompile(`第一[，、]`)
	reInlineSec   = regexp.MustCompile(`第二[，、]`)
	reProseCliche = regexp.MustCompile(`環環相扣|核心骨架|統一架構|十分直觀|顯見|一舉|完美|卓越|抽離獨立|就緒|精簡與時效|自然讓給|無額外超參數|突破[^，。；]{0,12}瓶頸`)
)

func countHan(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x4E00 && r <= 0x9FFF {
			n++
		}
	}
	return n
}

// checkProseWarnings 偵測常見「模型偷懶」寫作警訊（長引號造詞、段內第一第二並排、破折號、長中文括號、AI 空話腔）。
// 僅輸出 warning 不阻斷既有的格式錯誤退出碼，供作者與審核員快速避雷。
func checkProseWarnings(warns *[]string, file string, line int, txt string) (quotes int, hans int) {
	base := filepath.Base(file)
	hans = countHan(txt)
	if reEmDash.MatchString(txt) {
		*warns = append(*warns, fmt.Sprintf("%s:%d: em-dash \"——\"; rewrite with comma, colon, or full clause", base, line))
	}
	for _, m := range reCornerQuote.FindAllStringSubmatch(txt, -1) {
		quotes++
		inner := m[1]
		if len([]rune(inner)) >= 10 || strings.ContainsAny(inner, "→$") {
			*warns = append(*warns, fmt.Sprintf("%s:%d: long/formula quote 「%s」; explain directly in prose", base, line, inner))
		}
	}
	if reInlineFirst.MatchString(txt) && reInlineSec.MatchString(txt) {
		*warns = append(*warns, fmt.Sprintf("%s:%d: inline 「第一，…第二，…」 list; weave causally or split into structured items", base, line))
	}
	for _, m := range reLongZhParen.FindAllStringSubmatch(txt, -1) {
		if countHan(m[1]) >= 10 {
			*warns = append(*warns, fmt.Sprintf("%s:%d: long Chinese parenthetical (%s); integrate into main sentence", base, line, m[1]))
		}
	}
	for _, hit := range reProseCliche.FindAllString(txt, -1) {
		*warns = append(*warns, fmt.Sprintf("%s:%d: AI-cliche/jargon %q; state mechanism plainly", base, line, hit))
	}
	return quotes, hans
}

func checkSpacerCols(probs *[]string, k Block) {
	ncol := 0
	for _, r := range k.Rows {
		if len(r) > ncol {
			ncol = len(r)
		}
	}
	if ncol < 4 {
		return
	}
	for col := 1; col <= ncol-2; col++ {
		allEmpty := true
		for _, r := range k.Rows {
			if col < len(r) && strings.TrimSpace(r[col]) != "" {
				allEmpty = false
				break
			}
		}
		if allEmpty {
			*probs = append(*probs, fmt.Sprintf("%s:%d: table column %d is empty across all rows (do not use spacer columns for side-by-side two-column tables)", filepath.Base(k.File), k.Line, col+1))
		}
	}
}

type checkSourceOpts struct {
	strictProse bool
	noProse     bool
}

// checkSource 檢查原始檔（預設顯示中文散文警訊但不計入錯誤碼）。
func checkSource(dir string) (int, error) {
	return checkSourceWithOpts(dir, checkSourceOpts{})
}

// checkSourceWithOpts 檢查原始檔：引用鍵不在 refs.bib、refs.bib 中從未被引用的文獻、未定義的交互參照、
// 無法排版的行內公式、公式內中文字、全形括號、相對指稱（上表／下圖）、硬編碼節號（正文、清單與表格儲存格）、
// 圖表標題句尾句號、假雙欄空白分隔欄與孤兒圖表。
// 設定 strictProse 時，散文警訊亦會升格計入錯誤數並回傳非零結束碼；設定 noProse 時略過散文警訊。
func checkSourceWithOpts(dir string, opts checkSourceOpts) (int, error) {
	src, err := loadSource(dir)
	if err != nil {
		return 0, err
	}
	b := &builder{src: src, noMT: true, dry: true, pages: map[string]string{}}
	b.render()
	probs := append([]string{}, b.errs...)
	var unc []string
	for _, e := range src.Bib.entries {
		if !src.Bib.cited[e.Key] {
			unc = append(unc, e.Key)
		}
	}
	sort.Strings(unc)
	for _, k := range unc {
		probs = append(probs, "bib entry never cited: "+k)
	}
	var warns []string
	var chapQuotes, chapHans int
	var chapFile string
	var walk func(bl []Block, inChapter bool)
	walk = func(bl []Block, inChapter bool) {
		for _, k := range bl {
			if reFullParen.MatchString(k.Text) {
				probs = append(probs, fmt.Sprintf("%s:%d: full-width parenthesis; use half-width ( )", filepath.Base(k.File), k.Line))
			}
			switch k.Kind {
			case "para":
				checkRelRefText(&probs, k.File, k.Line, k.Text)
				checkHanGap(&probs, k.File, k.Line, k.Text)
				if inChapter && !opts.noProse {
					if chapFile == "" {
						chapFile = filepath.Base(k.File)
					}
					q, h := checkProseWarnings(&warns, k.File, k.Line, k.Text)
					chapQuotes += q
					chapHans += h
				}
			case "eq":
				checkEqMathType(&probs, k.File, k.Line, k.Text)
			case "fig", "chart", "charts", "table":
				checkCaptionPeriod(&probs, k.File, k.Line, k.Text)
				if k.Kind == "charts" {
					for _, p := range k.Panels {
						ln := p.Line
						if ln == 0 {
							ln = k.Line
						}
						checkCaptionPeriod(&probs, k.File, ln, p.Text)
					}
				}
				if k.Kind == "table" {
					checkSpacerCols(&probs, k)
					for _, row := range k.Rows {
						for _, cell := range row {
							checkHardSecRef(&probs, k.File, k.Line, cell)
						}
					}
				}
				if inChapter {
					if k.Label == "" {
						probs = append(probs, fmt.Sprintf("%s:%d: figure/table missing {#fig:...} or {#tbl:...} label (must be cited in text)", filepath.Base(k.File), k.Line))
					} else if !b.usedLabels[k.Label] {
						probs = append(probs, fmt.Sprintf("%s:%d: figure/table #%s is never cited in text", filepath.Base(k.File), k.Line, k.Label))
					}
				}
			}
			for _, it := range k.Items {
				ln := it.Line
				if ln == 0 {
					ln = k.Line
				}
				if reFullParen.MatchString(it.Text) {
					probs = append(probs, fmt.Sprintf("%s:%d: full-width parenthesis; use half-width ( )", filepath.Base(k.File), ln))
				}
				checkRelRefText(&probs, k.File, ln, it.Text)
				checkHanGap(&probs, k.File, ln, it.Text)
				if inChapter && !opts.noProse {
					q, h := checkProseWarnings(&warns, k.File, ln, it.Text)
					chapQuotes += q
					chapHans += h
				}
				walk(it.Children, inChapter)
			}
		}
	}
	for _, bl := range [][]Block{src.AbsZh, src.AbsEn, src.Ack} {
		walk(bl, false)
	}
	for _, bl := range src.Chapters {
		chapQuotes, chapHans, chapFile = 0, 0, ""
		walk(bl, true)
		if !opts.noProse && chapHans >= 500 {
			density := float64(chapQuotes) * 1000.0 / float64(chapHans)
			if density > 3.5 {
				warns = append(warns, fmt.Sprintf("%s: quote density %.1f/1k chars (%d quotes); avoid overusing 「…」", chapFile, density, chapQuotes))
			}
		}
	}
	if opts.strictProse && len(warns) > 0 {
		for _, w := range warns {
			probs = append(probs, "prose: "+w)
		}
		warns = nil
	}
	for _, p := range probs {
		fmt.Println("problem:", p)
	}
	for _, w := range warns {
		fmt.Println("warning:", w)
	}
	if len(warns) > 0 {
		fmt.Printf("check: %d problem(s), %d warning(s) in %s (%d references cited, style %s)\n", len(probs), len(warns), dir, len(src.Bib.cited), src.Bib.style)
	} else {
		fmt.Printf("check: %d problem(s) in %s (%d references cited, style %s)\n", len(probs), dir, len(src.Bib.cited), src.Bib.style)
	}
	return len(probs), nil
}
