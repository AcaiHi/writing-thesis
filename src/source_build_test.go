package main

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func createSampleThesisDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "thesis-src")
	if err := initSource(dir); err != nil {
		t.Fatalf("initSource failed: %v", err)
	}
	// Enrich chapter 1 with equations, nested steps, three-line table, section labels, and inline syntax
	ch1 := `# 緒論 {#sec:ch1}

## 研究背景 {#sec:bg}

### 問題動機 {#sec:mot}

@sec:ch1 為緒論，於 @sec:bg 與 @sec:mot 說明本研究之核心問題與設計流程 [@key2020]。如 @tbl:perf 所示，本方法在標準測試案例中維持穩定表現，且式 @eq:obj 定義主要最佳化目標。

$$ f(x) = a_1 x + b_2 $$ {#eq:obj}

其中，$x$ 為決策變數，$a_1$ 與 $b_2$ 為輸入參數。

步驟一：讀取輸入資料並初始化搜尋狀態。
步驟二：依序評估候選解並套用更新規則：
   規則一：若新目標值優於目前最佳值，立即更新全域解。
   規則二：若未改善，則保留既有解並進入下一輪。

Table: 方法效能比較 {#tbl:perf font=10}
| 方法 | 指標 < | < |
| ^ | 成本 | 時間 (s) |
|---|---|---|
| 本研究 | ==120.5*== | 2.1 |
| 基準方法 | 138.4 | 3.5 |
`
	if err := os.WriteFile(filepath.Join(dir, "chapters", "01-緒論.md"), []byte(ch1), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestEndToEndPureOOXMLBuildAndCheckDoc(t *testing.T) {
	dir := createSampleThesisDir(t)

	// 1. Source static check must pass with 0 problems
	n, err := checkSourceWithOpts(dir, checkSourceOpts{strictProse: true})
	if err != nil {
		t.Fatalf("checkSourceWithOpts error: %v", err)
	}
	if n != 0 {
		t.Fatalf("expected 0 source problems, got %d", n)
	}

	// 2. Pure-OOXML build (--no-word --no-mathtype, works cross-platform)
	outBase := filepath.Join(dir, "build", "demo")
	if err := build(buildOpts{src: dir, out: outBase, noWord: true, noMathType: true}); err != nil {
		t.Fatalf("pure OOXML build failed: %v", err)
	}
	docxPath := outBase + ".docx"
	if _, err := os.Stat(docxPath); err != nil {
		t.Fatalf("expected docx output at %s: %v", docxPath, err)
	}

	// 3. Inspect OOXML internals: Normal-only, docGrid=360, eqColSide=720, zero cell margins
	zr, err := zip.OpenReader(docxPath)
	if err != nil {
		t.Fatalf("open docx zip: %v", err)
	}
	defer zr.Close()
	docXML := readZipEntry(t, zr, "word/document.xml")
	if !strings.Contains(docXML, `w:linePitch="360"`) {
		t.Errorf("missing 18pt docGrid (linePitch=360)")
	}
	if !strings.Contains(docXML, `w:gridCol w:w="720"`) {
		t.Errorf("missing widened equation number column width (eqColSide=720)")
	}
	if !strings.Contains(docXML, `w:val="1D4ED8"`) {
		t.Errorf("missing best highlight color #1D4ED8")
	}
	if !strings.Contains(docXML, "1.1 節") || !strings.Contains(docXML, "1.1.1 節") || !strings.Contains(docXML, "第一章") {
		t.Errorf("expected @sec:* cross-references to expand to '第一章', '1.1 節', '1.1.1 節' in document.xml")
	}
	if strings.Contains(docXML, "#sec:") {
		t.Errorf("heading {#sec:...} attribute leaked into rendered heading text")
	}

	// 4. Positive checkDoc on built .docx must report 0 violations
	v, err := checkDoc(docxPath)
	if err != nil {
		t.Fatalf("checkDoc error: %v", err)
	}
	if v != 0 {
		t.Fatalf("expected 0 checkDoc violations on freshly built .docx, got %d", v)
	}

	// 5. Destructive negative test: inject Calibri font + illegal body font size sz=26 -> checkDoc must catch both
	tampered := filepath.Join(t.TempDir(), "tampered.docx")
	tamperDocxXML(t, docxPath, tampered, func(xml string) string {
		if !strings.Contains(xml, `w:ascii="Times New Roman"`) {
			t.Fatalf("tamper setup failed: Times New Roman font attribute not found")
		}
		xml = strings.Replace(xml, `w:ascii="Times New Roman"`, `w:ascii="Calibri"`, 1)
		const target = `<w:sz w:val="24"/><w:szCs w:val="24"/></w:rPr><w:t xml:space="preserve"> 為緒論`
		if !strings.Contains(xml, target) {
			t.Fatalf("tamper setup failed: target run %q not found", target)
		}
		xml = strings.Replace(xml, target, `<w:sz w:val="26"/><w:szCs w:val="26"/></w:rPr><w:t xml:space="preserve"> 為緒論`, 1)
		return xml
	})
	vBad, err := checkDoc(tampered)
	if err != nil {
		t.Fatalf("checkDoc tampered error: %v", err)
	}
	if vBad < 2 {
		t.Fatalf("expected checkDoc to detect both Calibri font and sz=26 violations, got %d", vBad)
	}
}

func TestCheckSourceStrictProseAndFalsePositiveGuards(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "prose-src")
	if err := initSource(dir); err != nil {
		t.Fatal(err)
	}
	// Body contains valid phrases "問題上表現" / "類型下表現" (must NOT trigger relative-ref error)
	// plus an em-dash prose warning (warn by default, error under --strict-prose, suppressed under --no-prose).
	ch := `# 緒論

本模型於複雜問題上表現穩定，且在各類型下表現一致 [@key2020]——此處刻意加入破折號測試警訊。
`
	if err := os.WriteFile(filepath.Join(dir, "chapters", "01-緒論.md"), []byte(ch), 0o644); err != nil {
		t.Fatal(err)
	}

	// Default mode: 0 problems (em-dash is warning only; 問題上表現 must NOT false-positive)
	if n, err := checkSourceWithOpts(dir, checkSourceOpts{}); err != nil || n != 0 {
		t.Fatalf("default checkSource = (%d, %v), want (0, nil)", n, err)
	}
	// --strict-prose: promotes prose warning into problem
	if n, err := checkSourceWithOpts(dir, checkSourceOpts{strictProse: true}); err != nil || n == 0 {
		t.Fatalf("--strict-prose checkSource = (%d, %v), want (>0, nil)", n, err)
	}
	// --no-prose: suppresses prose warnings completely
	if n, err := checkSourceWithOpts(dir, checkSourceOpts{noProse: true, strictProse: true}); err != nil || n != 0 {
		t.Fatalf("--no-prose checkSource = (%d, %v), want (0, nil)", n, err)
	}
}

func TestSVGAndChartPureGoHelpers(t *testing.T) {
	// 1. visioSafeSVG rewrites orient="auto-start-reverse" and percentage root width/height
	rawSVG := `<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0 0 600 400">
  <defs><marker id="arr" viewBox="0 0 10 10" refX="5" refY="5" orient="auto-start-reverse"><path d="M 0 0 L 10 5 L 0 10 z"/></marker></defs>
  <line x1="10" y1="10" x2="100" y2="10" marker-end="url(#arr)"/>
</svg>`
	fixed, changed := visioSafeSVG(rawSVG)
	if !changed {
		t.Fatalf("expected visioSafeSVG to rewrite auto-start-reverse and percentage dimensions")
	}
	if strings.Contains(fixed, "auto-start-reverse") || strings.Contains(fixed, `width="100%"`) {
		t.Errorf("visioSafeSVG left unsafe attributes:\n%s", fixed)
	}

	// 2. flattenSVGOpacity blends translucent fills onto white to eliminate LibreOffice +10pt shift
	translucent := `<path fill="#B2182B" fill-opacity="0.5" d="M0 0 L10 10"/>`
	flat := flattenSVGOpacity(translucent)
	if !strings.Contains(flat, `fill="#D98C95"`) || !strings.Contains(flat, `fill-opacity="1"`) {
		t.Errorf("expected blended solid color #D98C95 with fill-opacity=1, got %q", flat)
	}

	// 3. All 9 theme palettes return valid 6-color sets
	for _, th := range []string{"classic", "bw", "nature", "science", "ieee", "okabe", "nord", "ocean", "editorial"} {
		pal := themePalette(th)
		if len(pal.color) != 6 || len(pal.tint) != 6 || len(pal.border) != 6 {
			t.Errorf("theme %q incomplete palette: %+v", th, pal)
		}
	}

	// 4. Pure Go Excel chart DrawingML + xlsx generation across chart types
	csvDir := t.TempDir()
	lineCSV := filepath.Join(csvDir, "conv.csv")
	if err := os.WriteFile(lineCSV, []byte("迭代次數,本研究,±,基準方法,±\n0,500,20,520,25\n100,320,12,380,15\n200,285,8,330,10\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateChartCSV(lineCSV); err != nil {
		t.Fatalf("validateChartCSV failed: %v", err)
	}
	for _, tc := range []struct {
		typ  string
		opts map[string]string
		want string
	}{
		{"line", map[string]string{"type": "line", "theme": "ocean", "xlabel": "迭代次數", "ylabel": "目標值"}, "0F766E"},
		{"band", map[string]string{"type": "band", "theme": "editorial", "xlabel": "迭代次數", "ylabel": "目標值"}, "1D4ED8"},
		{"bar", map[string]string{"type": "bar", "theme": "bw", "values": "1"}, `<c:auto val="0"/>`},
		{"hbar", map[string]string{"type": "hbar", "theme": "nature"}, `<c:barDir val="bar"/>`},
		{"combo", map[string]string{"type": "combo", "theme": "ieee", "y2label": "時間 (s)"}, `<c:crosses val="max"/>`},
	} {
		chartXML, xlsxBytes, cx, cy, err := chartFromCSV(lineCSV, tc.opts)
		if err != nil {
			t.Fatalf("chartFromCSV(%s) failed: %v", tc.typ, err)
		}
		if cx <= 0 || cy <= 0 || len(xlsxBytes) < 100 {
			t.Fatalf("unexpected %s chart outputs: cx=%d cy=%d xlsx=%dB", tc.typ, cx, cy, len(xlsxBytes))
		}
		if !bytes.Contains(chartXML, []byte(tc.want)) {
			t.Errorf("chartFromCSV(%s) missing expected token %q", tc.typ, tc.want)
		}
	}

	// Box plot summary CSV
	boxCSV := filepath.Join(csvDir, "box.csv")
	if err := os.WriteFile(boxCSV, []byte("方法,min,q1,median,q3,max,mean\n本研究,280,285,290,295,305,291\n基準方法,300,310,320,335,350,322\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := chartFromCSV(boxCSV, map[string]string{"type": "box", "theme": "classic"}); err != nil {
		t.Fatalf("chartFromCSV(box) failed: %v", err)
	}

	// 5. Embedded Python plot script integrity
	if len(pyMplScript) < 50000 || !strings.Contains(pyMplScript, `"editorial"`) || !strings.Contains(pyMplScript, `"ocean"`) {
		t.Errorf("embedded pyMplScript looks truncated or missing themes (len=%d)", len(pyMplScript))
	}

	// 6. Long TOC title wrapping respects indentation and trailing space for dot leader
	wrapped := tocWrap([]Run{{Text: "1.1  這是一個非常長的碩士論文節標題用來測試目錄自動換行與續行補齊寬度是否正確處理標點，以及最終頁碼定位點"}}, 0)
	hasBr := false
	for _, r := range wrapped {
		if strings.Contains(r.Raw, "<w:br/>") {
			hasBr = true
		}
	}
	if !hasBr {
		t.Errorf("expected tocWrap to insert line break for long TOC title")
	}
}

func TestDoctorAndEnvOverrides(t *testing.T) {
	exeExt := ""
	if runtime.GOOS == "windows" {
		exeExt = ".exe"
	}

	t.Run("MathTypePrefsEnvOverride", func(t *testing.T) {
		prefsPath := filepath.Join(t.TempDir(), "Times+Symbol 12.eqp")
		t.Setenv("MATHTYPE_PREFS", prefsPath)
		if got := findMathTypePrefs(); got != prefsPath {
			t.Errorf("findMathTypePrefs env override = %q, want %q", got, prefsPath)
		}
	})

	t.Run("CompanionCLIEnvOverride", func(t *testing.T) {
		tmp := t.TempDir()
		mtFake := filepath.Join(tmp, "custom-mathtype"+exeExt)
		vsFake := filepath.Join(tmp, "custom-visio"+exeExt)
		for _, p := range []string{mtFake, vsFake} {
			if err := os.WriteFile(p, []byte("stub"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("THESISGEN_MATHTYPE_BIN", mtFake)
		t.Setenv("THESISGEN_VISIO_BIN", vsFake)

		if got, err := findMathTypeCLI(); err != nil || got != mtFake {
			t.Errorf("findMathTypeCLI() = (%q, %v), want (%q, nil)", got, err, mtFake)
		}
		if got, err := findVisioCLI(); err != nil || got != vsFake {
			t.Errorf("findVisioCLI() = (%q, %v), want (%q, nil)", got, err, vsFake)
		}
		checks := checkCompanionCLIs()
		if len(checks) != 2 {
			t.Fatalf("expected 2 companion CLI checks, got %d", len(checks))
		}
		for _, c := range checks {
			if c.Status != "ok" {
				t.Errorf("check %s status = %q, want ok (detail=%q)", c.Name, c.Status, c.Detail)
			}
		}
	})

	t.Run("CompanionCLIPathDiscovery", func(t *testing.T) {
		binDir := t.TempDir()
		mtPath := filepath.Join(binDir, "mathtype-cli"+exeExt)
		vsPath := filepath.Join(binDir, "visio-cli"+exeExt)
		for _, p := range []string{mtPath, vsPath} {
			if err := os.WriteFile(p, []byte("stub"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("THESISGEN_MATHTYPE_BIN", "")
		t.Setenv("THESISGEN_VISIO_BIN", "")
		t.Setenv("PATH", binDir)

		gotMT, err := findMathTypeCLI()
		if err != nil || !strings.EqualFold(filepath.Clean(gotMT), filepath.Clean(mtPath)) {
			t.Errorf("findMathTypeCLI() via PATH = (%q, %v), want %q", gotMT, err, mtPath)
		}
		gotVS, err := findVisioCLI()
		if err != nil || !strings.EqualFold(filepath.Clean(gotVS), filepath.Clean(vsPath)) {
			t.Errorf("findVisioCLI() via PATH = (%q, %v), want %q", gotVS, err, vsPath)
		}
		for _, c := range checkCompanionCLIs() {
			if c.Status != "ok" {
				t.Errorf("check %s via PATH status = %q, want ok", c.Name, c.Status)
			}
		}
	})

	t.Run("CompanionCLIMissingWarns", func(t *testing.T) {
		emptyDir := t.TempDir()
		t.Setenv("THESISGEN_MATHTYPE_BIN", filepath.Join(emptyDir, "nonexistent-mathtype"))
		t.Setenv("THESISGEN_VISIO_BIN", "")
		t.Setenv("PATH", emptyDir)

		if _, err := findMathTypeCLI(); err == nil {
			t.Errorf("expected error for nonexistent THESISGEN_MATHTYPE_BIN")
		}
		if _, err := findVisioCLI(); err == nil {
			t.Errorf("expected error for missing visio-cli on empty PATH")
		}
		for _, c := range checkCompanionCLIs() {
			if c.Status != "warn" {
				t.Errorf("check %s status = %q, want warn", c.Name, c.Status)
			}
			if !strings.Contains(c.Fix, "PATH") {
				t.Errorf("check %s fix = %q, expected PATH guidance", c.Name, c.Fix)
			}
		}
	})

	// Tier 0 must always be ready on every platform
	rep := runDoctor()
	if !rep.Tier0Ready {
		t.Fatalf("expected Tier0Ready=true on all platforms")
	}
	if len(rep.Checks) == 0 {
		t.Fatalf("expected non-empty doctor checks")
	}
}

func readZipEntry(t *testing.T, zr *zip.ReadCloser, name string) string {
	t.Helper()
	for _, f := range zr.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			b, err := io.ReadAll(rc)
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
	}
	t.Fatalf("zip entry %s not found", name)
	return ""
}

func tamperDocxXML(t *testing.T, srcPath, dstPath string, mutate func(string) string) {
	t.Helper()
	zr, err := zip.OpenReader(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	out, err := os.Create(dstPath)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "word/document.xml" {
			b = []byte(mutate(string(b)))
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}
