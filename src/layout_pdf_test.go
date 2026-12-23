package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAnalyzeLayoutWarnings(t *testing.T) {
	sampleXHTML := `<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml"><body><doc>
  <page width="595.32" height="841.92">
    <flow><block xMin="153" yMin="122" xMax="441" yMax="158">
      <line xMin="153" yMin="122" xMax="441" yMax="158"><word xMin="153" yMin="122" xMax="441" yMax="158">目錄</word></line>
    </block></flow>
  </page>
  <page width="595.32" height="841.92">
    <flow>
      <block xMin="220" yMin="116" xMax="375" yMax="138">
        <line xMin="220" yMin="116" xMax="375" yMax="138"><word xMin="220" yMin="116" xMax="375" yMax="138">第一章　實驗結果與分析</word></line>
      </block>
      <block xMin="85.1" yMin="170" xMax="510.3" yMax="206">
        <line xMin="109.1" yMin="170" xMax="510.3" yMax="182"><word xMin="109.1" yMin="170" xMax="510.3" yMax="182">本章於標準基準題庫上執行完整實證測試以檢驗演算法之排班品質</word></line>
        <line xMin="85.1" yMin="188" xMax="121.1" yMax="200"><word xMin="85.1" yMin="188" xMax="121.1" yMax="200">之值。</word></line>
      </block>
      <block xMin="295" yMin="746" xMax="302" yMax="757">
        <line xMin="295" yMin="746" xMax="302" yMax="757"><word xMin="295" yMin="746" xMax="302" yMax="757">1</word></line>
      </block>
    </flow>
  </page>
  <page width="595.32" height="841.92">
    <flow>
      <block xMin="89.2" yMin="116" xMax="506.3" yMax="146">
        <line xMin="89.2" yMin="116" xMax="506.3" yMax="128">
          <word xMin="89.2" yMin="116" xMax="122.2" yMax="128">表 1.1</word>
          <word xMin="134.2" yMin="116" xMax="506.3" yMax="128">整體資料下本方法與三款通用精確求解器於短時限與完整時限之彙總比</word>
        </line>
        <line xMin="291.7" yMin="134" xMax="303.7" yMax="146">
          <word xMin="291.7" yMin="134" xMax="303.7" yMax="146">較</word>
        </line>
      </block>
      <block xMin="89.7" yMin="216" xMax="505.8" yMax="260">
        <line xMin="89.7" yMin="216.4" xMax="505.8" yMax="228.6">
          <word xMin="89.7" yMin="216.4" xMax="505.8" yMax="228.6">表 1.2  單行表標題不應誤判下方10pt群組表頭</word>
        </line>
        <line xMin="276.1" yMin="234.8" xMax="305.9" yMax="244.8">
          <word xMin="276.1" yMin="234.8" xMax="305.9" yMax="244.8">本方法</word>
        </line>
      </block>
      <block xMin="85.1" yMin="700" xMax="510.2" yMax="715">
        <line xMin="85.1" yMin="700" xMax="510.2" yMax="715"><word xMin="85.1" yMin="700" xMax="510.2" yMax="715">滿頁結尾行。</word></line>
      </block>
      <block xMin="295" yMin="746" xMax="302" yMax="757">
        <line xMin="295" yMin="746" xMax="302" yMax="757"><word xMin="295" yMin="746" xMax="302" yMax="757">2</word></line>
      </block>
    </flow>
  </page>
</doc></body></html>`

	pages, err := parsePdftotextBBox([]byte(sampleXHTML))
	if err != nil {
		t.Fatalf("parsePdftotextBBox: %v", err)
	}
	if len(pages) != 3 {
		t.Fatalf("got %d pages, want 3", len(pages))
	}
	warns := analyzeLayoutWarnings(pages)
	joined := strings.Join(warns, "\n")
	for _, want := range []string{
		"sparse page",
		"short paragraph tail \"之值。\"",
		"short caption tail \"較\"",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing expected warning %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, `"本方法"`) {
		t.Errorf("unexpected false positive on 10pt table group header:\n%s", joined)
	}
}

func TestLayoutWarningsEdgeCases(t *testing.T) {
	// Empty document produces no warnings and no error.
	emptyPages, err := parsePdftotextBBox([]byte(`<html><body><doc></doc></body></html>`))
	if err != nil {
		t.Fatalf("empty parsePdftotextBBox: %v", err)
	}
	if warns := analyzeLayoutWarnings(emptyPages); len(warns) != 0 {
		t.Fatalf("expected 0 warnings for empty doc, got %v", warns)
	}

	// Malformed XML returns an error.
	if _, err := parsePdftotextBBox([]byte(`<html><page><line>unclosed`)); err == nil {
		t.Fatalf("expected error for malformed XML")
	}

	// Chapter-end sparse page before 參考文獻 and left-margin text with a right sibling must NOT warn.
	edgeXHTML := `<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml"><body><doc>
  <page width="595.32" height="841.92">
    <flow>
      <block xMin="220" yMin="116" xMax="375" yMax="138">
        <line xMin="220" yMin="116" xMax="375" yMax="138"><word xMin="220" yMin="116" xMax="375" yMax="138">第一章　緒論</word></line>
      </block>
      <block xMin="85.1" yMin="170" xMax="510.3" yMax="206">
        <line xMin="109.1" yMin="170" xMax="510.3" yMax="182"><word xMin="109.1" yMin="170" xMax="510.3" yMax="182">滿版第一行文字內容</word></line>
        <line xMin="85.1" yMin="188" xMax="110.0" yMax="200"><word xMin="85.1" yMin="188" xMax="110.0" yMax="200">左欄</word></line>
        <line xMin="240.0" yMin="188" xMax="320.0" yMax="200"><word xMin="240.0" yMin="188" xMax="320.0" yMax="200">右欄內容</word></line>
      </block>
    </flow>
  </page>
  <page width="595.32" height="841.92">
    <flow>
      <block xMin="220" yMin="116" xMax="375" yMax="138">
        <line xMin="220" yMin="116" xMax="375" yMax="138"><word xMin="220" yMin="116" xMax="375" yMax="138">參考文獻</word></line>
      </block>
    </flow>
  </page>
</doc></body></html>`
	pages, err := parsePdftotextBBox([]byte(edgeXHTML))
	if err != nil {
		t.Fatalf("edge parsePdftotextBBox: %v", err)
	}
	if warns := analyzeLayoutWarnings(pages); len(warns) != 0 {
		t.Fatalf("expected 0 warnings for chapter-end page before 參考文獻 and right-sibling row, got %v", warns)
	}
}

func TestStepTableAndCrossPageShortTails(t *testing.T) {
	// Verifies:
	// 1. Multi-line step item ("階段四：") with xMin=139.22 short tail "解。" is detected.
	// 2. Two-line nested rule item ("規則一：") with label at xMin=134.5 and 2nd-line tail at xMin=188.6 is detected.
	// 3. Cross-page widow short tail ("法路。") wrapping from bottom of page 1 to top of page 2 is detected.
	// 4. Full-width sentence ending with "。" on prev line followed by a short heading/item does NOT false-positive.
	stepXHTML := `<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml"><body><doc>
  <page width="595.32" height="841.92">
    <flow>
      <block xMin="220" yMin="116" xMax="375" yMax="138">
        <line xMin="220" yMin="116" xMax="375" yMax="138"><word xMin="220" yMin="116" xMax="375" yMax="138">第一章　設計方法</word></line>
      </block>
      <block xMin="85.1" yMin="565.4" xMax="510.4" yMax="613.4">
        <line xMin="85.1" yMin="565.4" xMax="510.3" yMax="577.4">
          <word xMin="85.1" yMin="565.4" xMax="133.1" yMax="577.4">階段四：</word>
          <word xMin="139.22" yMin="565.4" xMax="510.3" yMax="577.4">蟻群區域搜尋：以階段三產出之候選班表為起點，依序執行單人路徑</word>
        </line>
        <line xMin="139.22" yMin="583.4" xMax="510.4" yMax="595.4">
          <word xMin="139.22" yMin="583.4" xMax="510.4" yMax="595.4">重排與同日多人連鎖換班直至無改善空間，收斂輸出本輪局部最佳</word>
        </line>
        <line xMin="139.22" yMin="601.4" xMax="166.2" yMax="613.4">
          <word xMin="139.22" yMin="601.4" xMax="166.2" yMax="613.4">解。</word>
        </line>
      </block>
      <block xMin="134.5" yMin="637.4" xMax="510.3" yMax="667.4">
        <line xMin="134.5" yMin="637.4" xMax="510.3" yMax="649.4">
          <word xMin="134.5" yMin="637.4" xMax="182.5" yMax="649.4">規則一：</word>
          <word xMin="188.6" yMin="637.4" xMax="510.3" yMax="649.4">若目標函數值嚴格下降則接受換班並執行單人路徑重排直至收</word>
        </line>
        <line xMin="188.6" yMin="655.4" xMax="212.6" yMax="667.4">
          <word xMin="188.6" yMin="655.4" xMax="212.6" yMax="667.4">斂。</word>
        </line>
      </block>
      <block xMin="85.1" yMin="680.0" xMax="510.2" yMax="724.0">
        <line xMin="85.1" yMin="680.0" xMax="510.2" yMax="692.0">
          <word xMin="85.1" yMin="680.0" xMax="510.2" yMax="692.0">此行恰於右邊界句號結束故下一行短句不應誤判為折行孤字。</word>
        </line>
        <line xMin="109.1" yMin="698.0" xMax="145.1" yMax="710.0">
          <word xMin="109.1" yMin="698.0" xMax="145.1" yMax="710.0">短句。</word>
        </line>
        <line xMin="188.6" yMin="712.0" xMax="510.3" yMax="724.0">
          <word xMin="188.6" yMin="712.0" xMax="510.3" yMax="724.0">跨頁前在頁底撐滿版心右邊界但尚未結束之規則最後一行完整合</word>
        </line>
      </block>
      <block xMin="295" yMin="746" xMax="302" yMax="757">
        <line xMin="295" yMin="746" xMax="302" yMax="757"><word xMin="295" yMin="746" xMax="302" yMax="757">1</word></line>
      </block>
    </flow>
  </page>
  <page width="595.32" height="841.92">
    <flow>
      <block xMin="188.6" yMin="116.4" xMax="510.3" yMax="715.0">
        <line xMin="188.6" yMin="116.4" xMax="224.6" yMax="128.4">
          <word xMin="188.6" yMin="116.4" xMax="224.6" yMax="128.4">法路。</word>
        </line>
        <line xMin="240.0" yMin="500.0" xMax="355.0" yMax="518.0">
          <word xMin="240.0" yMin="500.0" xMax="355.0" yMax="518.0">參考文獻</word>
        </line>
        <line xMin="85.1" yMin="540.0" xMax="510.2" yMax="552.0">
          <word xMin="85.1" yMin="540.0" xMax="510.2" yMax="552.0">Blum, C., &amp; Dorigo, M. (2004). The hyper-cube framework for https://doi.org/10.1109/</word>
        </line>
        <line xMin="103.1" yMin="558.0" xMax="127.1" yMax="570.0">
          <word xMin="103.1" yMin="558.0" xMax="127.1" yMax="570.0">0_21</word>
        </line>
        <line xMin="85.1" yMin="700.0" xMax="510.2" yMax="715.0">
          <word xMin="85.1" yMin="700.0" xMax="510.2" yMax="715.0">第二頁頁底填充文字避免觸發留白警訊。</word>
        </line>
      </block>
      <block xMin="295" yMin="746" xMax="302" yMax="757">
        <line xMin="295" yMin="746" xMax="302" yMax="757"><word xMin="295" yMin="746" xMax="302" yMax="757">2</word></line>
      </block>
    </flow>
  </page>
</doc></body></html>`
	pages, err := parsePdftotextBBox([]byte(stepXHTML))
	if err != nil {
		t.Fatalf("parsePdftotextBBox: %v", err)
	}
	warns := analyzeLayoutWarnings(pages)
	joined := strings.Join(warns, "\n")
	for _, want := range []string{
		`short paragraph tail "解。"`,
		`short paragraph tail "斂。"`,
		`short paragraph tail "法路。"`,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing expected step/cross-page short tail warning %q in:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, `"短句。"`) {
		t.Errorf("unexpected false positive after sentence-ending period:\n%s", joined)
	}
	if strings.Contains(joined, `"0_21"`) {
		t.Errorf("unexpected false positive on auto-generated bibliography DOI tail:\n%s", joined)
	}
}

func TestStepTableAndCrossPageEdgeGuards(t *testing.T) {
	// Edge probes:
	// 1. Page 1 ends well above pdfBodyBottomPt-36 (yMax=660), so Page 2 top short line "跨遠。" must NOT trigger cross-page warning.
	// 2. 16pt heading "小節" (height > 13.8pt) after unfinished line must NOT warn.
	// 3. Short cell "右。" with a left-side sibling "左欄" at the same y0 must NOT warn.
	// 4. Short line indented 84.9pt (> 68pt max label offset) "遠縮。" must NOT warn.
	// 5. Centered "附錄一" after "參考文獻" must reset inReferences so appendix short tail "驗。" IS detected.
	edgeXHTML := `<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml"><body><doc>
  <page width="595.32" height="841.92">
    <flow>
      <block xMin="220" yMin="116" xMax="375" yMax="138">
        <line xMin="220" yMin="116" xMax="375" yMax="138"><word xMin="220" yMin="116" xMax="375" yMax="138">第一章　附錄與邊界</word></line>
      </block>
      <block xMin="85.1" yMin="648.0" xMax="510.3" yMax="660.0">
        <line xMin="188.6" yMin="648.0" xMax="510.3" yMax="660.0">
          <word xMin="188.6" yMin="648.0" xMax="510.3" yMax="660.0">距離頁底尚遠未滿版之行文字內容不應跨頁連</word>
        </line>
      </block>
      <block xMin="295" yMin="746" xMax="302" yMax="757">
        <line xMin="295" yMin="746" xMax="302" yMax="757"><word xMin="295" yMin="746" xMax="302" yMax="757">1</word></line>
      </block>
    </flow>
  </page>
  <page width="595.32" height="841.92">
    <flow>
      <block xMin="85.1" yMin="116.4" xMax="510.3" yMax="715.0">
        <line xMin="188.6" yMin="116.4" xMax="224.6" yMax="128.4">
          <word xMin="188.6" yMin="116.4" xMax="224.6" yMax="128.4">跨遠。</word>
        </line>
        <line xMin="85.1" yMin="200.0" xMax="510.3" yMax="212.0">
          <word xMin="85.1" yMin="200.0" xMax="510.3" yMax="212.0">前一行撐滿右邊界但緊接十六點標題文字不應</word>
        </line>
        <line xMin="85.1" yMin="218.0" xMax="117.1" yMax="234.0">
          <word xMin="85.1" yMin="218.0" xMax="117.1" yMax="234.0">小節</word>
        </line>
        <line xMin="188.6" yMin="262.0" xMax="510.3" yMax="274.0">
          <word xMin="188.6" yMin="262.0" xMax="510.3" yMax="274.0">此行撐滿右邊界下方為雙欄表格同行鄰居排</word>
        </line>
        <line xMin="85.1" yMin="280.0" xMax="109.1" yMax="292.0">
          <word xMin="85.1" yMin="280.0" xMax="109.1" yMax="292.0">左欄</word>
        </line>
        <line xMin="188.6" yMin="280.0" xMax="212.6" yMax="292.0">
          <word xMin="188.6" yMin="280.0" xMax="212.6" yMax="292.0">右。</word>
        </line>
        <line xMin="85.1" yMin="340.0" xMax="510.3" yMax="352.0">
          <word xMin="85.1" yMin="340.0" xMax="510.3" yMax="352.0">前一行左緣八十五點一但次行縮排超過六十八點</word>
        </line>
        <line xMin="170.0" yMin="358.0" xMax="206.0" yMax="370.0">
          <word xMin="170.0" yMin="358.0" xMax="206.0" yMax="370.0">遠縮。</word>
        </line>
        <line xMin="240.0" yMin="440.0" xMax="355.0" yMax="458.0">
          <word xMin="240.0" yMin="440.0" xMax="355.0" yMax="458.0">參考文獻</word>
        </line>
        <line xMin="85.1" yMin="470.0" xMax="510.2" yMax="482.0">
          <word xMin="85.1" yMin="470.0" xMax="510.2" yMax="482.0">Author, A. (2025). Title. https://doi.org/10.1000/</word>
        </line>
        <line xMin="103.1" yMin="488.0" xMax="127.1" yMax="500.0">
          <word xMin="103.1" yMin="488.0" xMax="127.1" yMax="500.0">abc</word>
        </line>
        <line xMin="240.0" yMin="560.0" xMax="355.0" yMax="578.0">
          <word xMin="240.0" yMin="560.0" xMax="355.0" yMax="578.0">附錄一</word>
        </line>
        <line xMin="85.1" yMin="600.0" xMax="510.3" yMax="612.0">
          <word xMin="85.1" yMin="600.0" xMax="133.1" yMax="612.0">步驟一：</word>
          <word xMin="139.22" yMin="600.0" xMax="510.3" yMax="612.0">附錄中恢復檢測後若步驟內容折行僅餘單字應</word>
        </line>
        <line xMin="139.22" yMin="618.0" xMax="163.22" yMax="630.0">
          <word xMin="139.22" yMin="618.0" xMax="163.22" yMax="630.0">驗。</word>
        </line>
        <line xMin="85.1" yMin="700.0" xMax="510.2" yMax="715.0">
          <word xMin="85.1" yMin="700.0" xMax="510.2" yMax="715.0">頁底文字避免留白。</word>
        </line>
      </block>
      <block xMin="295" yMin="746" xMax="302" yMax="757">
        <line xMin="295" yMin="746" xMax="302" yMax="757"><word xMin="295" yMin="746" xMax="302" yMax="757">2</word></line>
      </block>
    </flow>
  </page>
</doc></body></html>`
	pages, err := parsePdftotextBBox([]byte(edgeXHTML))
	if err != nil {
		t.Fatalf("parsePdftotextBBox: %v", err)
	}
	joined := strings.Join(analyzeLayoutWarnings(pages), "\n")
	if !strings.Contains(joined, `short paragraph tail "驗。"`) {
		t.Errorf("expected appendix short tail warning after resetting inReferences, got:\n%s", joined)
	}
	for _, unwanted := range []string{`"跨遠。"`, `"小節"`, `"右。"`, `"遠縮。"`, `"abc"`} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("unexpected false positive %s in:\n%s", unwanted, joined)
		}
	}
}

func TestCheckCompanionPDFLayoutMissingAndCLI(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "thesis.docx")
	if err := os.WriteFile(docPath, []byte("placeholder"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Missing companion PDF must silently return nil, nil.
	if warns, err := checkCompanionPDFLayout(docPath); err != nil || len(warns) != 0 {
		t.Fatalf("missing companion pdf: warns=%v err=%v, want nil nil", warns, err)
	}

	if runtime.GOOS == "windows" {
		return
	}
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	stub := `#!/bin/sh
cat <<'EOF'
<html xmlns="http://www.w3.org/1999/xhtml"><body><doc>
  <page width="595.32" height="841.92">
    <flow>
      <block xMin="220" yMin="116" xMax="375" yMax="138">
        <line xMin="220" yMin="116" xMax="375" yMax="138"><word xMin="220" yMin="116" xMax="375" yMax="138">第一章　緒論</word></line>
      </block>
      <block xMin="85.1" yMin="170" xMax="510.3" yMax="200">
        <line xMin="109.1" yMin="170" xMax="510.3" yMax="182"><word xMin="109.1" yMin="170" xMax="510.3" yMax="182">測試長行撐滿版心寬度</word></line>
        <line xMin="85.1" yMin="188" xMax="109.1" yMax="200"><word xMin="85.1" yMin="188" xMax="109.1" yMax="200">尾。</word></line>
      </block>
    </flow>
  </page>
  <page width="595.32" height="841.92">
    <flow>
      <block xMin="85.1" yMin="116" xMax="510.3" yMax="700">
        <line xMin="85.1" yMin="116" xMax="510.3" yMax="128"><word xMin="85.1" yMin="116" xMax="510.3" yMax="128">續頁開頭內容</word></line>
      </block>
    </flow>
  </page>
</doc></body></html>
EOF
`
	if err := os.WriteFile(filepath.Join(binDir, "pdftotext"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	pdfPath := filepath.Join(dir, "thesis.pdf")
	if err := os.WriteFile(pdfPath, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	// checkDoc on .pdf must stay non-blocking (0 violations, nil error).
	if v, err := checkDoc(pdfPath); err != nil || v != 0 {
		t.Fatalf("checkDoc(.pdf): violations=%d err=%v, want 0 nil", v, err)
	}
	// Companion lookup for thesis.docx should find thesis.pdf and report both warnings.
	warns, err := checkCompanionPDFLayout(docPath)
	if err != nil {
		t.Fatalf("checkCompanionPDFLayout(docPath): %v", err)
	}
	joined := strings.Join(warns, "\n")
	if !strings.Contains(joined, "sparse page") || !strings.Contains(joined, "short paragraph tail") {
		t.Fatalf("expected sparse page and short paragraph tail warnings, got:\n%s", joined)
	}
}
