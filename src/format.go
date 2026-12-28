package main

// 版面數值集中於此檔。長度單位為 twip（1/20 pt），字級單位為半點（w:sz）。

import (
	"fmt"
	"strings"
)

const (
	pageW, pageH        = 11906, 16838               // A4
	marTop, marBottom   = 2268, 2268                 // 4 cm
	marLeft, marRight   = 1701, 1701                 // 3 cm
	marHeader, marFoot  = 0, 1701                    // 頁首距 0，頁尾距 3 cm
	textW               = pageW - marLeft - marRight // 8504 = 15.0 cm
	gridPitch           = 360                        // 文件格線 18 pt；段落不設行距，靠格線對齊得到行高
	fontLatin           = "Times New Roman"
	fontCJK             = "標楷體"
	szBody              = 24    // 12 pt
	szBlank             = 12    // 段落間空行 6 pt（取消格線對齊＋單行間距）
	szFooter            = 20    // 頁碼 10 pt
	szChapter           = 36    // 章標題 18 pt
	szSection           = 32    // 節標題 16 pt
	szSubsection        = 28    // 第三層標題 14 pt
	szFrontTitle        = 36    // 目錄、誌謝、參考文獻等標題 18 pt
	szAbstractTitle     = 32    // 摘要與 ABSTRACT 標題 16 pt
	indFirst            = 480   // 內文首行縮排兩個中文字
	indRefHang          = 360   // 參考文獻凸排 1.5 字
	stepLabelW          = 988   // 步驟表標籤欄寬，容納 12 pt 四全形字「步驟一：」
	numLabelW           = 480   // 編號清單標籤欄寬，容納「(10)」
	indBulletHang       = 480   // 項目符號凸排
	tocChapterW         = 1200  // 目錄「第X章」連同其後補上的全形空白共 5 字寬，章名由此起排
	tabTOCRight         = 8494  // 目錄頁碼的靠右點線定位點（目錄每段唯一的定位停駐點）
	tocPageReserve      = 600   // 目錄最後一行標題右側保留給點線與頁碼的寬度
	blankLines          = 1     // 段落之間的空行數
	eqColSide           = 720   // 公式表左右欄寬（容納 x.xx 雙位數編號如 (4.15)），中欄為其餘寬度
	tblRowMin           = 400   // 三線表列高下限 20 pt
	tblSpacer           = 113   // 群組表頭短線之間的間隔欄 0.2 cm
	ruleThick, ruleMid  = 12, 6 // 頂底線 1.5 pt、表頭線 0.75 pt（單位 1/8 pt）
	ruleGroup           = 4        // 群組表頭下的短線 0.5 pt
	ruleBodyGroup       = 4        // 表身資料群組間的淡灰細分隔線 0.5 pt
	ruleBodyGroupHex    = "CBD5E1" // 表身資料群組淡灰線色票（石板淺灰）
	chapterLabelDefault = "步驟"
	bestHighlightHex    = "1D4ED8" // 表格最佳值強調色（皇家寶石藍）
)

// ---------- 文字段（run） ----------

// Run 是一段同格式的文字或預先組好的物件。
type Run struct {
	Text      string
	B, I      bool
	Color     string // 六碼 RGB（如 "1D4ED8"），空字串為預設黑色
	Sub, Sup  bool
	Size      int    // 半點，0 表示內文字級
	Tab       bool   // 一個定位字元
	PageBreak bool   // <w:br w:type="page"/>
	Raw       string // 已組好的 run XML（物件、欄位）
	Math      bool   // 由公式產生；中英間距判斷時視為西文
}

func esc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}

func rPr(r Run, size int) string {
	var b strings.Builder
	b.WriteString(`<w:rPr><w:rFonts w:ascii="` + fontLatin + `" w:eastAsia="` + fontCJK + `" w:hAnsi="` + fontLatin + `" w:cs="` + fontLatin + `"/>`)
	if r.B {
		b.WriteString(`<w:b/><w:bCs/>`)
	}
	if r.I {
		b.WriteString(`<w:i/><w:iCs/>`)
	}
	if r.Color != "" {
		b.WriteString(`<w:color w:val="` + r.Color + `"/>`)
	}
	if r.Sub {
		b.WriteString(`<w:vertAlign w:val="subscript"/>`)
	} else if r.Sup {
		b.WriteString(`<w:vertAlign w:val="superscript"/>`)
	}
	sz := size
	if r.Size > 0 {
		sz = r.Size
	}
	if sz == 0 {
		sz = szBody
	}
	fmt.Fprintf(&b, `<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, sz, sz)
	b.WriteString(`</w:rPr>`)
	return b.String()
}

func runXML(r Run, size int) string {
	if r.Raw != "" {
		return r.Raw
	}
	switch {
	case r.Tab:
		return `<w:r>` + rPr(r, size) + `<w:tab/></w:r>`
	case r.PageBreak:
		return `<w:r>` + rPr(r, size) + `<w:br w:type="page"/></w:r>`
	}
	return `<w:r>` + rPr(r, size) + `<w:t xml:space="preserve">` + esc(r.Text) + `</w:t></w:r>`
}

// ---------- 段落 ----------

// Tab 是目錄條目使用的定位點。
type Tab struct {
	Pos    int
	Kind   string // left 或 right
	Leader string // 空字串或 dot
}

// Para 是一個只用直接格式的 Normal 段落。
type Para struct {
	Runs        []Run
	Jc          string // both、center、right，空字串為靠左
	FirstLine   int
	Left        int
	Hanging     int
	Tabs        []Tab
	SnapOff     bool   // 取消貼齊格線（用於標題、6 pt 空行與含物件段落）
	SingleSpace bool   // 明確輸出單行間距（搭配 SnapOff 使用）
	Size        int    // 預設字級，也是段落標記字級
	Key         string // 目錄頁碼量測用的識別碼，不寫入檔案
	newPage     bool   // 換頁標記，由 out.p 併入下一個段落
}

func (p Para) xml() string {
	var b strings.Builder
	b.WriteString(`<w:p><w:pPr>`)
	if len(p.Tabs) > 0 {
		b.WriteString(`<w:tabs>`)
		for _, t := range p.Tabs {
			if t.Leader != "" {
				fmt.Fprintf(&b, `<w:tab w:val="%s" w:leader="%s" w:pos="%d"/>`, t.Kind, t.Leader, t.Pos)
			} else {
				fmt.Fprintf(&b, `<w:tab w:val="%s" w:pos="%d"/>`, t.Kind, t.Pos)
			}
		}
		b.WriteString(`</w:tabs>`)
	}
	if p.SnapOff {
		b.WriteString(`<w:snapToGrid w:val="0"/>`)
	}
	if p.SingleSpace {
		b.WriteString(`<w:spacing w:line="240" w:lineRule="auto"/>`)
	}
	switch {
	case p.Hanging > 0:
		fmt.Fprintf(&b, `<w:ind w:left="%d" w:hanging="%d"/>`, p.Left, p.Hanging)
	case p.Left > 0 || p.FirstLine > 0:
		fmt.Fprintf(&b, `<w:ind w:left="%d" w:firstLine="%d"/>`, p.Left, p.FirstLine)
	}
	if p.Jc != "" {
		fmt.Fprintf(&b, `<w:jc w:val="%s"/>`, p.Jc)
	}
	b.WriteString(rPr(Run{}, p.Size))
	b.WriteString(`</w:pPr>`)
	for _, r := range p.Runs {
		b.WriteString(runXML(r, p.Size))
	}
	b.WriteString(`</w:p>`)
	return b.String()
}

func text(s string) []Run { return []Run{{Text: s}} }

func blank(size int) Para { return Para{Size: size} }

func sepBlank() Para { return Para{Size: szBlank, SnapOff: true, SingleSpace: true} }

func pageBreakPara() Para { return Para{newPage: true} }

// ---------- 節屬性 ----------

type sectKind int

const (
	sectCover sectKind = iota // 無頁碼
	sectFront                 // 小寫羅馬數字，自 i 起
	sectBody                  // 阿拉伯數字，自 1 起
)

func sectPr(k sectKind, hasHeader bool) string {
	var b strings.Builder
	b.WriteString(`<w:sectPr>`)
	if hasHeader {
		b.WriteString(`<w:headerReference w:type="default" r:id="rIdHdr1"/>`)
	}
	if k == sectCover {
		b.WriteString(`<w:footerReference w:type="default" r:id="rIdFtr1"/>`)
	} else {
		b.WriteString(`<w:footerReference w:type="default" r:id="rIdFtr2"/>`)
	}
	fmt.Fprintf(&b, `<w:pgSz w:w="%d" w:h="%d" w:code="9"/>`, pageW, pageH)
	fmt.Fprintf(&b, `<w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="%d" w:footer="%d" w:gutter="0"/>`,
		marTop, marRight, marBottom, marLeft, marHeader, marFoot)
	switch k {
	case sectFront:
		b.WriteString(`<w:pgNumType w:fmt="lowerRoman" w:start="1"/>`)
	case sectBody:
		b.WriteString(`<w:pgNumType w:start="1"/>`)
	}
	fmt.Fprintf(&b, `<w:cols w:space="425"/><w:docGrid w:type="lines" w:linePitch="%d"/></w:sectPr>`, gridPitch)
	return b.String()
}

// paraWithSect 產生帶有 sectPr 的空段落，用來結束一節。
func paraWithSect(k sectKind, hasHeader bool) string {
	return `<w:p><w:pPr>` + sectPr(k, hasHeader) + rPr(Run{}, 0) + `</w:pPr></w:p>`
}
