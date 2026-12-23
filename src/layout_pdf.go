package main

import (
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const (
	pdfPageCenterPt     = 297.66
	pdfBodyTopPt        = 113.39 // 4 cm
	pdfBodyBottomPt     = 728.51 // A4 841.9 - 4 cm
	pdfBodyHeightPt     = pdfBodyBottomPt - pdfBodyTopPt
	pdfFooterCutPt      = 738.0
	maxSparseBlankPct   = 20.0 // 正文非章末頁底部留白超過 20% 發出重要版面警訊
	minCaptionTailWidth = 96.0 // 圖表標題折行次行寬度低於 8 個 12 pt 全形字（96 pt）發出孤字尾行警訊
	minParaTailWidth    = 60.0 // 正文段落或步驟／清單項目末行寬度低於 5 個 12 pt 全形字（60 pt）發出孤字尾行警訊
)

type pdfLine struct {
	x0, y0, x1, y1 float64
	text           string
}

func (l pdfLine) width() float64 { return l.x1 - l.x0 }

// findPdftotext 尋找 Poppler pdftotext，供毫秒級抽取 PDF 版面行座標進行短尾行與留白率檢測。
func findPdftotext() (string, error) {
	if p, err := exec.LookPath("pdftotext"); err == nil {
		return p, nil
	}
	if p2c, err := findPdftocairo(); err == nil {
		for _, name := range []string{"pdftotext.exe", "pdftotext"} {
			cand := filepath.Join(filepath.Dir(p2c), name)
			if _, err := os.Stat(cand); err == nil {
				return cand, nil
			}
		}
	}
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		matches, _ := filepath.Glob(filepath.Join(localApp, `Microsoft\WinGet\Packages\oschwartz10612.Poppler*\poppler-*\Library\bin\pdftotext.exe`))
		if len(matches) > 0 {
			return matches[len(matches)-1], nil
		}
	}
	return "", fmt.Errorf("pdftotext not found")
}

func parsePdftotextBBox(xmlData []byte) ([][]pdfLine, error) {
	raw := string(xmlData)
	if idx := strings.Index(raw, "<html"); idx >= 0 {
		raw = raw[idx:]
	}
	dec := xml.NewDecoder(strings.NewReader(raw))
	var pages [][]pdfLine
	var curPage []pdfLine
	var curLine *pdfLine
	var words []string
	inWord := false
	var wordBuf strings.Builder

	attrFloat := func(attrs []xml.Attr, name string) float64 {
		for _, a := range attrs {
			if a.Name.Local == name {
				var v float64
				fmt.Sscanf(a.Value, "%f", &v)
				return v
			}
		}
		return 0
	}

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "page":
				curPage = nil
			case "line":
				curLine = &pdfLine{
					x0: attrFloat(t.Attr, "xMin"),
					y0: attrFloat(t.Attr, "yMin"),
					x1: attrFloat(t.Attr, "xMax"),
					y1: attrFloat(t.Attr, "yMax"),
				}
				words = words[:0]
			case "word":
				inWord = true
				wordBuf.Reset()
			}
		case xml.CharData:
			if inWord {
				wordBuf.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "word":
				inWord = false
				if w := strings.TrimSpace(wordBuf.String()); w != "" {
					words = append(words, w)
				}
			case "line":
				if curLine != nil {
					curLine.text = strings.TrimSpace(strings.Join(words, " "))
					if curLine.text != "" {
						curPage = append(curPage, *curLine)
					}
					curLine = nil
				}
			case "page":
				pages = append(pages, curPage)
			}
		}
	}
	return pages, nil
}

// analyzeLayoutWarnings 分析由 pdftotext -bbox-layout 解析出的各頁行座標，回傳兩類非阻斷但重要的版面警訊：
// (1) 一行太少字（圖表標題折行孤字尾行 < 96 pt、正文段落與步驟／規則／清單項目孤字尾行 < 60 pt，含跨頁頁首孤字）；
// (2) 頁面太空（正文非章末／非參考文獻前頁之底部留白超過版心高度 20%）。
func analyzeLayoutWarnings(pages [][]pdfLine) []string {
	type bodyPage struct {
		pdfPage int
		bodyNum string
		lines   []pdfLine
		merged  []pdfLine
	}
	inBody := false
	var bpages []bodyPage
	for i, pg := range pages {
		sort.Slice(pg, func(a, b int) bool {
			if math.Abs(pg[a].y0-pg[b].y0) > 1.5 {
				return pg[a].y0 < pg[b].y0
			}
			return pg[a].x0 < pg[b].x0
		})
		var foot string
		var content []pdfLine
		for _, ln := range pg {
			if ln.y0 >= pdfFooterCutPt {
				if foot == "" {
					foot = ln.text
				}
				continue
			}
			// 僅在置中大標題「第X章　...」（無目錄點線、x0 > 130 pt）處開始進入正文區，排除目錄頁條目。
			if !inBody && reChap.MatchString(ln.text) && ln.x0 > 130.0 && !strings.Contains(ln.text, "...") {
				inBody = true
			}
			content = append(content, ln)
		}
		if !inBody {
			continue
		}
		if foot == "" {
			foot = fmt.Sprint(len(bpages) + 1)
		}
		// 將同一視覺行被拆開的圖表編號前綴與標題（如「表 1.2」與標題本體）或緊鄰文字片段（如步驟標籤與首行內文）合併，保留多欄表格儲存格獨立性。
		var merged []pdfLine
		for _, ln := range content {
			if len(merged) > 0 {
				prev := &merged[len(merged)-1]
				isCapPrefix := strings.HasPrefix(prev.text, "表 ") || strings.HasPrefix(prev.text, "圖 ")
				if math.Abs(ln.y0-prev.y0) < 2.0 && (isCapPrefix || ln.x0-prev.x1 < 20.0) {
					if ln.y0 < prev.y0 {
						prev.y0 = ln.y0
					}
					if ln.y1 > prev.y1 {
						prev.y1 = ln.y1
					}
					if ln.x0 < prev.x0 {
						prev.x0 = ln.x0
					}
					if ln.x1 > prev.x1 {
						prev.x1 = ln.x1
					}
					prev.text = prev.text + "  " + ln.text
					continue
				}
			}
			merged = append(merged, ln)
		}
		bpages = append(bpages, bodyPage{pdfPage: i + 1, bodyNum: foot, lines: content, merged: merged})
	}

	var warns []string
	inReferences := false
	for idx, bp := range bpages {
		isLast := idx == len(bpages)-1
		nextStartsMajor := false
		if !isLast && len(bpages[idx+1].lines) > 0 {
			nt := bpages[idx+1].lines[0].text
			if reChap.MatchString(nt) || strings.HasPrefix(nt, "參考文獻") || strings.HasPrefix(nt, "附錄") {
				nextStartsMajor = true
			}
		}

		merged := bp.merged
		maxY := pdfBodyTopPt
		for _, ln := range merged {
			if ln.y1 > maxY {
				maxY = ln.y1
			}
		}
		blankPct := math.Max(0, (pdfBodyBottomPt-maxY)/pdfBodyHeightPt*100.0)
		if !isLast && !nextStartsMajor && blankPct > maxSparseBlankPct {
			nextHint := ""
			if len(bpages[idx+1].lines) > 0 {
				nextHint = snippet(bpages[idx+1].lines[0].text)
			}
			warns = append(warns, fmt.Sprintf("layout page %s (PDF p.%d): sparse page with %.1f%% bottom whitespace (>%.0f%%); next page starts with [%s]",
				bp.bodyNum, bp.pdfPage, blankPct, maxSparseBlankPct, nextHint))
		}

		for i, ln := range merged {
			tTrim := strings.TrimSpace(ln.text)
			if ln.x0 > 130.0 {
				if tTrim == "參考文獻" {
					inReferences = true
					continue
				}
				if strings.HasPrefix(tTrim, "附錄") || reChap.MatchString(tTrim) {
					inReferences = false
				}
			}
			if inReferences {
				continue
			}

			w := ln.width()
			var prev pdfLine
			hasPrev := false
			crossPage := false
			if i > 0 {
				prev = merged[i-1]
				hasPrev = true
			} else if idx > 0 && len(bpages[idx-1].merged) > 0 {
				prev = bpages[idx-1].merged[len(bpages[idx-1].merged)-1]
				hasPrev = true
				crossPage = true
			}
			if !hasPrev {
				continue
			}

			// (1) 圖表標題折行孤字尾行：前一行以「圖/表 X.Y」起頭且寬度 > 350 pt，本行置中於頁面中央且寬度不足 8 全形字（96 pt）。
			if !crossPage && (strings.HasPrefix(prev.text, "表 ") || strings.HasPrefix(prev.text, "圖 ")) && prev.width() > 350.0 {
				dy := ln.y0 - prev.y0
				hDiff := math.Abs((ln.y1 - ln.y0) - (prev.y1 - prev.y0))
				centerOff := math.Abs((ln.x0+ln.x1)/2.0 - pdfPageCenterPt)
				if dy >= 13.0 && dy < 24.0 && hDiff <= 1.6 && centerOff < 28.0 && w < minCaptionTailWidth {
					warns = append(warns, fmt.Sprintf("layout page %s (PDF p.%d): short caption tail %q (%.0fpt < %.0fpt) under [%s]",
						bp.bodyNum, bp.pdfPage, ln.text, w, minCaptionTailWidth, snippet(prev.text)))
					continue
				}
			}

			// (2) 正文段落與步驟／規則／清單項目孤字尾行：
			//     涵蓋貼齊左邊界之一般正文（x0 ≈ 85 pt）與縮排步驟表／規則列／編號或凸排清單內文欄（x0 <= 260 pt），
			//     前一行須撐滿版心右邊界（x1 >= 500 pt）且未以句尾終止標點結束，本行無同列其他欄鄰居且寬度不足 5 全形字（60 pt）。
			if w < minParaTailWidth && isWrappedParaTail(prev, ln, crossPage) {
				hasRowSibling := false
				for j, other := range merged {
					if j != i && math.Abs(other.y0-ln.y0) < 3.0 {
						hasRowSibling = true
						break
					}
				}
				if !hasRowSibling {
					warns = append(warns, fmt.Sprintf("layout page %s (PDF p.%d): short paragraph tail %q (%.0fpt < %.0fpt) after [...%s]",
						bp.bodyNum, bp.pdfPage, ln.text, w, minParaTailWidth, tailSnippet(prev.text, 14)))
				}
			}
		}
	}
	return warns
}

func isWrappedParaTail(prev, ln pdfLine, crossPage bool) bool {
	if ln.x0 < 82.0 || ln.x0 > 260.0 || prev.x1 < 500.0 {
		return false
	}
	// 排除大於 12 pt 正文行高之章節標題（14/16/18 pt），以及前一行已由句號／冒號等終止標點收束之新起段落。
	if (ln.y1 - ln.y0) > 13.8 {
		return false
	}
	pt := strings.TrimSpace(prev.text)
	for _, endPunct := range []string{"。", "：", "！", "？"} {
		if strings.HasSuffix(pt, endPunct) {
			return false
		}
	}
	if crossPage {
		if ln.y0 > pdfBodyTopPt+18.0 || prev.y1 < pdfBodyBottomPt-36.0 {
			return false
		}
	} else {
		dy := ln.y0 - prev.y0
		if dy < 12.0 || dy > 24.0 {
			return false
		}
	}
	// 左緣對齊關係：(a) 一般首行縮排或貼邊正文；(b) 同欄垂直對齊延續行（3+ 行步驟／規則／清單）；
	// (c) 首行含步驟／規則／清單標籤、次行退至內文欄左緣（標籤欄寬 24..68 pt）。
	if ln.x0 <= 89.0 && prev.x0 >= 82.0 && prev.x0 <= 114.0 {
		return true
	}
	if math.Abs(ln.x0-prev.x0) <= 3.5 {
		return true
	}
	if prev.x0 >= 82.0 && ln.x0 > prev.x0 && (ln.x0-prev.x0) <= 68.0 {
		return true
	}
	return false
}

func tailSnippet(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > maxRunes {
		return string(r[len(r)-maxRunes:])
	}
	return string(r)
}

// checkCompanionPDFLayout 對 .doc / .docx 同目錄的同名 .pdf（或直接傳入之 .pdf）執行版面行寬與留白率檢測，輸出非阻斷之 warning。
func checkCompanionPDFLayout(docOrPdfPath string) ([]string, error) {
	pdfPath := docOrPdfPath
	ext := strings.ToLower(filepath.Ext(docOrPdfPath))
	if ext != ".pdf" {
		base := docOrPdfPath[:len(docOrPdfPath)-len(ext)]
		if _, err := os.Stat(base + ".pdf"); err == nil {
			pdfPath = base + ".pdf"
		} else if _, err := os.Stat(base + ".docx.pdf"); err == nil {
			pdfPath = base + ".docx.pdf"
		} else {
			return nil, nil
		}
	}
	p2t, err := findPdftotext()
	if err != nil {
		return nil, nil
	}
	out, err := exec.Command(p2t, "-bbox-layout", pdfPath, "-").Output()
	if err != nil {
		return nil, fmt.Errorf("pdftotext -bbox-layout %s: %w", pdfPath, err)
	}
	pages, err := parsePdftotextBBox(out)
	if err != nil {
		return nil, fmt.Errorf("parse pdftotext bbox %s: %w", pdfPath, err)
	}
	return analyzeLayoutWarnings(pages), nil
}
