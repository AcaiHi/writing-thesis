package main

import (
	"archive/zip"
	"fmt"
	"os"
	"sort"
	"strings"
)

const (
	nsDoc     = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:v="urn:schemas-microsoft-com:vml" xmlns:o="urn:schemas-microsoft-com:office:office" xmlns:w10="urn:schemas-microsoft-com:office:word" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math"`
	relBase   = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	xmlHead   = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	shapeType = `<v:shapetype id="_x0000_t75" coordsize="21600,21600" o:spt="75" o:preferrelative="t" path="m@4@5l@4@11@9@11@9@5xe" filled="f" stroked="f"><v:stroke joinstyle="miter"/><v:formulas><v:f eqn="if lineDrawn pixelLineWidth 0"/><v:f eqn="sum @0 1 0"/><v:f eqn="sum 0 0 @1"/><v:f eqn="prod @2 1 2"/><v:f eqn="prod @3 21600 pixelWidth"/><v:f eqn="prod @3 21600 pixelHeight"/><v:f eqn="sum @0 0 1"/><v:f eqn="prod @6 1 2"/><v:f eqn="prod @7 21600 pixelWidth"/><v:f eqn="sum @8 21600 0"/><v:f eqn="prod @7 21600 pixelHeight"/><v:f eqn="sum @10 21600 0"/></v:formulas><v:path o:extrusionok="f" gradientshapeok="t" o:connecttype="rect"/><o:lock v:ext="edit" aspectratio="t"/></v:shapetype>`
)

// Pkg 收集 docx 的各個 part、關聯與內容類型。
type Pkg struct {
	parts     map[string][]byte
	docRels   []string
	overrides map[string]string
	nextRel   int
	nextShape int
	shapeDone bool
	nextDocPr int
	nChart    int
	nOle      int
	nImg      int
}

func newPkg() *Pkg {
	return &Pkg{parts: map[string][]byte{}, overrides: map[string]string{}, nextRel: 100, nextShape: 2001, nextDocPr: 10}
}

func (p *Pkg) addRel(typ, target string) string {
	p.nextRel++
	id := fmt.Sprintf("rId%d", p.nextRel)
	p.docRels = append(p.docRels, fmt.Sprintf(`<Relationship Id="%s" Type="%s%s" Target="%s"/>`, id, relBase, typ, target))
	return id
}

// oleRun 把一個 OLE 物件（MathType 或 Visio）連同預覽圖接進文件，回傳 run XML。
func (p *Pkg) oleRun(a *OleAsset) string {
	p.nOle++
	p.nImg++
	binName := fmt.Sprintf("embeddings/ole%d.%s", p.nOle, a.BinExt)
	imgName := fmt.Sprintf("media/img%d.%s", p.nImg, a.ImgExt)
	p.parts["word/"+binName] = a.Bin
	p.parts["word/"+imgName] = a.Img
	oleID := p.addRel("oleObject", binName)
	imgID := p.addRel("image", imgName)
	p.nextShape++
	sid := fmt.Sprintf("_x0000_i%d", p.nextShape)
	st := ""
	if !p.shapeDone {
		st = shapeType
		p.shapeDone = true
	}
	pos := ""
	if a.Position != 0 {
		pos = fmt.Sprintf(`<w:rPr><w:position w:val="%d"/></w:rPr>`, a.Position)
	}
	return fmt.Sprintf(`<w:r>%s<w:object w:dxaOrig="%d" w:dyaOrig="%d">%s<v:shape id="%s" type="#_x0000_t75" style="width:%.2fpt;height:%.2fpt" o:ole=""><v:imagedata r:id="%s" o:title=""/></v:shape><o:OLEObject Type="Embed" ProgID="%s" ShapeID="%s" DrawAspect="Content" ObjectID="_19%08d" r:id="%s"/></w:object></w:r>`,
		pos, a.DxaOrig, a.DyaOrig, st, sid, a.W, a.H, imgID, a.ProgID, sid, p.nextShape, oleID)
}

// chartRun 把原生圖表（chart part 加內嵌活頁簿）接進文件，回傳 run XML。
func (p *Pkg) chartRun(chartXML, xlsx []byte, cx, cy int64) string {
	p.nChart++
	n := p.nChart
	p.parts[fmt.Sprintf("word/charts/chart%d.xml", n)] = chartXML
	p.parts[fmt.Sprintf("word/embeddings/Microsoft_Excel_Worksheet%d.xlsx", n)] = xlsx
	p.parts[fmt.Sprintf("word/charts/_rels/chart%d.xml.rels", n)] = []byte(xmlHead + fmt.Sprintf(
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="%spackage" Target="../embeddings/Microsoft_Excel_Worksheet%d.xlsx"/></Relationships>`, relBase, n))
	p.overrides[fmt.Sprintf("/word/charts/chart%d.xml", n)] = "application/vnd.openxmlformats-officedocument.drawingml.chart+xml"
	id := p.addRel("chart", fmt.Sprintf("charts/chart%d.xml", n))
	p.nextDocPr++
	return fmt.Sprintf(`<w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="%d" cy="%d"/><wp:effectExtent l="0" t="0" r="0" b="0"/><wp:docPr id="%d" name="Chart %d"/><wp:cNvGraphicFramePr/><a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/chart"><c:chart r:id="%s"/></a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`,
		cx, cy, p.nextDocPr, p.nextDocPr, id)
}

// emfRun 把純向量 EMF 圖檔接進文件，回傳 VML 行內圖片 run XML（Word 97-2003 .doc 原生無損支援）。
func (p *Pkg) emfRun(emf []byte, wPt, hPt float64) string {
	p.nImg++
	imgName := fmt.Sprintf("media/img%d.emf", p.nImg)
	p.parts["word/"+imgName] = emf
	imgID := p.addRel("image", imgName)
	p.nextShape++
	sid := fmt.Sprintf("_x0000_i%d", p.nextShape)
	st := ""
	if !p.shapeDone {
		st = shapeType
		p.shapeDone = true
	}
	return fmt.Sprintf(`<w:r><w:pict>%s<v:shape id="%s" type="#_x0000_t75" style="width:%.2fpt;height:%.2fpt"><v:imagedata r:id="%s" o:title=""/></v:shape></w:pict></w:r>`,
		st, sid, wPt, hPt, imgID)
}

func stylesXML() string {
	return xmlHead + `<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
		`<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="` + fontLatin + `" w:eastAsia="` + fontCJK + `" w:hAnsi="` + fontLatin + `" w:cs="` + fontLatin + `"/><w:kern w:val="2"/><w:sz w:val="24"/><w:szCs w:val="24"/><w:lang w:val="en-US" w:eastAsia="zh-TW" w:bidi="ar-SA"/></w:rPr></w:rPrDefault><w:pPrDefault/></w:docDefaults>` +
		`<w:style w:type="paragraph" w:default="1" w:styleId="a"><w:name w:val="Normal"/><w:qFormat/><w:pPr><w:widowControl w:val="0"/></w:pPr><w:rPr><w:rFonts w:eastAsia="` + fontCJK + `"/><w:sz w:val="24"/><w:szCs w:val="24"/></w:rPr></w:style>` +
		`<w:style w:type="character" w:default="1" w:styleId="a0"><w:name w:val="Default Paragraph Font"/><w:uiPriority w:val="1"/><w:semiHidden/><w:unhideWhenUsed/></w:style>` +
		`<w:style w:type="table" w:default="1" w:styleId="a1"><w:name w:val="Normal Table"/><w:uiPriority w:val="99"/><w:semiHidden/><w:unhideWhenUsed/><w:tblPr><w:tblInd w:w="0" w:type="dxa"/><w:tblCellMar><w:top w:w="0" w:type="dxa"/><w:left w:w="0" w:type="dxa"/><w:bottom w:w="0" w:type="dxa"/><w:right w:w="0" w:type="dxa"/></w:tblCellMar></w:tblPr></w:style>` +
		`<w:style w:type="numbering" w:default="1" w:styleId="a2"><w:name w:val="No List"/><w:uiPriority w:val="99"/><w:semiHidden/><w:unhideWhenUsed/></w:style>` +
		`</w:styles>`
}

func settingsXML() string {
	return xmlHead + `<w:settings xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:m="http://schemas.openxmlformats.org/officeDocument/2006/math">` +
		`<w:zoom w:percent="100"/><w:bordersDoNotSurroundHeader/><w:bordersDoNotSurroundFooter/>` +
		`<w:defaultTabStop w:val="480"/><w:drawingGridVerticalSpacing w:val="180"/><w:displayHorizontalDrawingGridEvery w:val="0"/><w:displayVerticalDrawingGridEvery w:val="2"/>` +
		`<w:characterSpacingControl w:val="doNotCompress"/>` +
		`<w:compat><w:spaceForUL/><w:balanceSingleByteDoubleByteWidth/><w:doNotLeaveBackslashAlone/><w:ulTrailSpace/><w:doNotExpandShiftReturn/><w:adjustLineHeightInTable/><w:useFELayout/><w:useNormalStyleForList/><w:doNotUseIndentAsNumberingTabStop/><w:useAltKinsokuLineBreakRules/><w:allowSpaceOfSameStyleInTable/><w:doNotSuppressIndentation/><w:doNotAutofitConstrainedTables/><w:autofitToFirstFixedWidthCell/><w:displayHangulFixedWidth/><w:splitPgBreakAndParaMark/><w:doNotVertAlignCellWithSp/><w:doNotBreakConstrainedForcedTable/><w:doNotVertAlignInTxbx/><w:useAnsiKerningPairs/><w:cachedColBalance/>` +
		`<w:compatSetting w:name="compatibilityMode" w:uri="http://schemas.microsoft.com/office/word" w:val="11"/></w:compat>` +
		`<w:themeFontLang w:val="en-US" w:eastAsia="zh-TW"/></w:settings>`
}

func footerXML(page bool) string {
	inner := `<w:p><w:pPr><w:jc w:val="center"/></w:pPr></w:p>`
	if page {
		rp := rPr(Run{}, szFooter)
		inner = `<w:p><w:pPr><w:jc w:val="center"/>` + rp + `</w:pPr><w:r>` + rp + `<w:fldChar w:fldCharType="begin"/></w:r><w:r>` + rp + `<w:instrText xml:space="preserve"> PAGE </w:instrText></w:r><w:r>` + rp + `<w:fldChar w:fldCharType="separate"/></w:r><w:r>` + rp + `<w:t>1</w:t></w:r><w:r>` + rp + `<w:fldChar w:fldCharType="end"/></w:r></w:p>`
	}
	return xmlHead + `<w:ftr ` + nsDoc + `>` + inner + `</w:ftr>`
}

// headerXML 產生只含浮水印的頁首：校徽 143×124 pt，置於頁面正中，套用褪色效果。
func headerXML() string {
	return xmlHead + `<w:hdr ` + nsDoc + `><w:p><w:pPr><w:jc w:val="center"/></w:pPr><w:r><w:pict>` + shapeType +
		`<v:shape id="WaterMark1" o:spid="_x0000_s2049" type="#_x0000_t75" style="position:absolute;margin-left:0;margin-top:0;width:143pt;height:124pt;z-index:-251658752;mso-position-horizontal:center;mso-position-horizontal-relative:margin;mso-position-vertical:center;mso-position-vertical-relative:page"><v:imagedata r:id="rId1" o:title="浮水印" gain="19661f" blacklevel="22938f"/><w10:wrap anchory="page"/></v:shape></w:pict></w:r></w:p></w:hdr>`
}

// write 把所有 part 寫成 docx。
func (p *Pkg) write(path, body string, watermark []byte, watermarkExt string) error {
	p.parts["word/document.xml"] = []byte(xmlHead + `<w:document ` + nsDoc + `><w:body>` + body + `</w:body></w:document>`)
	p.parts["word/styles.xml"] = []byte(stylesXML())
	p.parts["word/settings.xml"] = []byte(settingsXML())
	p.parts["word/footer1.xml"] = []byte(footerXML(false))
	p.parts["word/footer2.xml"] = []byte(footerXML(true))
	rels := []string{
		`<Relationship Id="rIdSty" Type="` + relBase + `styles" Target="styles.xml"/>`,
		`<Relationship Id="rIdSet" Type="` + relBase + `settings" Target="settings.xml"/>`,
		`<Relationship Id="rIdFtr1" Type="` + relBase + `footer" Target="footer1.xml"/>`,
		`<Relationship Id="rIdFtr2" Type="` + relBase + `footer" Target="footer2.xml"/>`,
	}
	ov := map[string]string{
		"/word/document.xml": "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml",
		"/word/styles.xml":   "application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml",
		"/word/settings.xml": "application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml",
		"/word/footer1.xml":  "application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml",
		"/word/footer2.xml":  "application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml",
	}
	if watermark != nil {
		p.parts["word/header1.xml"] = []byte(headerXML())
		p.parts["word/media/watermark."+watermarkExt] = watermark
		p.parts["word/_rels/header1.xml.rels"] = []byte(xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + relBase + `image" Target="media/watermark.` + watermarkExt + `"/></Relationships>`)
		rels = append(rels, `<Relationship Id="rIdHdr1" Type="`+relBase+`header" Target="header1.xml"/>`)
		ov["/word/header1.xml"] = "application/vnd.openxmlformats-officedocument.wordprocessingml.header+xml"
	}
	for k, v := range p.overrides {
		ov[k] = v
	}
	rels = append(rels, p.docRels...)
	p.parts["word/_rels/document.xml.rels"] = []byte(xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + strings.Join(rels, "") + `</Relationships>`)
	p.parts["_rels/.rels"] = []byte(xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + relBase + `officeDocument" Target="word/document.xml"/></Relationships>`)
	var ct strings.Builder
	ct.WriteString(xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`)
	for ext, typ := range map[string]string{
		"rels": "application/vnd.openxmlformats-package.relationships+xml", "xml": "application/xml",
		"bin": "application/vnd.openxmlformats-officedocument.oleObject", "vsd": "application/vnd.visio",
		"wmf": "image/x-wmf", "emf": "image/x-emf", "png": "image/png", "jpeg": "image/jpeg", "jpg": "image/jpeg",
		"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	} {
		fmt.Fprintf(&ct, `<Default Extension="%s" ContentType="%s"/>`, ext, typ)
	}
	keys := make([]string, 0, len(ov))
	for k := range ov {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&ct, `<Override PartName="%s" ContentType="%s"/>`, k, ov[k])
	}
	ct.WriteString(`</Types>`)
	p.parts["[Content_Types].xml"] = []byte(ct.String())

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	names := make([]string, 0, len(p.parts))
	for k := range p.parts {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		if names[i] == "[Content_Types].xml" {
			return true
		}
		if names[j] == "[Content_Types].xml" {
			return false
		}
		return names[i] < names[j]
	})
	for _, n := range names {
		w, err := zw.Create(n)
		if err != nil {
			return err
		}
		if _, err := w.Write(p.parts[n]); err != nil {
			return err
		}
	}
	return zw.Close()
}
