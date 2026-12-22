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
