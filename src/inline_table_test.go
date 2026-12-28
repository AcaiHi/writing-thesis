package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type stubResolver struct {
	refs map[string]string
}

func (s stubResolver) HasKey(k string) bool { return k == "k1" }
func (s stubResolver) Cite(keys []string, narrative bool) (string, error) {
	if narrative {
		return "王小明 (2025)", nil
	}
	return "(王小明, 2025)", nil
}
func (s stubResolver) Ref(label string) (string, error) {
	if v, ok := s.refs[label]; ok {
		return v, nil
	}
	return "圖 1.1", nil
}

func TestParseInlineHighlightAndEscapes(t *testing.T) {
	res := stubResolver{refs: map[string]string{"fig:arch": "圖 2.1", "eq:obj": "(2.1)"}}

	// Highlight syntax ==best== produces bold+italic+#1D4ED8 and preserves * inside highlight
	runs, errs := parseInline(`結果為 ==285.0*== 且公式為 a \= b`, res, Run{})
	if len(errs) != 0 {
		t.Fatalf("unexpected inline errors: %v", errs)
	}
	foundBest := false
	for _, r := range runs {
		if r.Text == "285.0*" {
			foundBest = true
			if !r.B || !r.I || r.Color != bestHighlightHex {
				t.Errorf("highlight run style = {B:%v I:%v Color:%q}, want bold+italic+%s", r.B, r.I, r.Color, bestHighlightHex)
			}
		}
	}
	if !foundBest {
		t.Fatalf("highlight run '285.0*' not found in %+v", runs)
	}
	joined := runsText(cjkSpace(runs))
	if !strings.Contains(joined, "a = b") {
		t.Errorf("escaped equals not restored: %q", joined)
	}

	// CJK directly before @fig: must not insert extra space ("如圖 2.1 所示")
	runs2, errs2 := parseInline(`如 @fig:arch 所示，式 @eq:obj 成立。`, res, Run{})
	if len(errs2) != 0 {
		t.Fatalf("unexpected errors: %v", errs2)
	}
	txt2 := runsText(cjkSpace(runs2))
	if !strings.Contains(txt2, "如圖 2.1 所示") {
		t.Errorf("expected tight CJK+fig ref '如圖 2.1 所示', got %q", txt2)
	}
}

func TestParseInlineMathValidation(t *testing.T) {
	res := stubResolver{}
	// Valid simple inline math
	runs, errs := parseInline(`變數 $x_{i,j}^{2}$ 與 $\alpha_k$`, res, Run{})
	if len(errs) != 0 || len(runs) == 0 {
		t.Fatalf("simple inline math failed: runs=%+v errs=%v", runs, errs)
	}
	// Complex LaTeX commands and Chinese text in math must be rejected inline
	for _, bad := range []string{`$\frac{1}{2}$`, `$\sum_{i=1}^n x_i$`, `$\tilde{x}$`, `$\hat{y}$`, `$x_{\text{中文}}$`} {
		if !mathIsComplex(strings.Trim(bad, "$")) {
			t.Errorf("mathIsComplex(%q) = false, want true", bad)
		}
		_, errs := parseInline("測試 "+bad, res, Run{})
		if len(errs) == 0 {
			t.Errorf("expected inline error for complex math %q, got none", bad)
		}
	}
	if _, err := mathRuns(`x_{\text{中文}}`, false); err == nil || !strings.Contains(err.Error(), "forbidden inside math expression") {
		t.Errorf("mathRuns CJK error = %v, want message containing %q", err, "forbidden inside math expression")
	}
}

func TestEmitTableCrossPageSplitAndVerticalMergeRestore(t *testing.T) {
	src := &Source{Meta: Meta{}, Bib: &Bib{entries: nil, byKey: map[string]*Entry{}, cited: map[string]bool{}}}
	src.Bib.prepare("apa", false)
	b := &builder{
		src:        src,
		noMT:       true,
		dry:        true,
		pages:      map[string]string{},
		labels:     map[string]string{"tbl:res": "表 1.1"},
		usedLabels: map[string]bool{},
		tblBreaks:  map[string][]int{"tbl:res": {3}}, // split before row index 3 (2nd data row of Group A)
	}

	blk := Block{
		Kind:     "table",
		Label:    "tbl:res",
		Text:     "各演算法測試結果比較",
		HeadRows: 1,
		Opts:     map[string]string{"font": "10"},
		Rows: [][]string{
			{"群組", "指標", "方法 A", "方法 B"},
			{"大型案例", "平均成本", "==120.5*==", "135.2"},
			{"^", "標準差", "1.2", "3.4"},
			{"^", "求解時間 (s)", "4.5", "8.9"}, // row 3: crosses split point, "^" must restore to "大型案例"
			{"中型案例", "平均成本", "==80.0*==", "84.1"},
		},
	}

	var o out
	capTxt := "表 1.1  各演算法測試結果比較"
	capRuns := []Run{{Text: capTxt}}
	b.emitTable(&o, "tbl:res", "表 1.1", "各演算法測試結果比較", capTxt, capRuns, blk)
	xml := o.String()

	if !strings.Contains(xml, "表 1.1  ") || !strings.Contains(xml, "各演算法測試結果比較 (續)") {
		t.Fatalf("expected continuation caption '表 1.1  各演算法測試結果比較 (續)' in output XML")
	}
	if !strings.Contains(xml, `<w:br w:type="page"/>`) {
		t.Fatalf("expected explicit page break before continuation table")
	}
	if !strings.Contains(xml, `w:val="20"`) {
		t.Errorf("expected 10pt (sz=20) cell font size in output XML")
	}
	if !strings.Contains(xml, `w:val="`+bestHighlightHex+`"`) {
		t.Errorf("expected highlight color %s in table cell", bestHighlightHex)
	}
	// Verify two separate <w:tbl> blocks with identical <w:tblGrid> column widths
	parts := strings.Split(xml, "<w:tblGrid>")
	if len(parts) != 3 {
		t.Fatalf("expected 2 tables (initial + continuation), got %d tblGrid segments", len(parts)-1)
	}
	grid1 := strings.SplitN(parts[1], "</w:tblGrid>", 2)[0]
	grid2 := strings.SplitN(parts[2], "</w:tblGrid>", 2)[0]
	if grid1 != grid2 {
		t.Errorf("continuation table column widths diverged:\n  grid1=%s\n  grid2=%s", grid1, grid2)
	}
	// Verify the restored group label "大型案例" appears inside the second (continuation) table
	secondTable := parts[2]
	if !strings.Contains(secondTable, "大型案例") {
		t.Errorf("expected vertical-merge '^' on first row of continuation table to restore '大型案例'")
	}
}

func TestApplyTableHits(t *testing.T) {
	tracks := []tblTrack{{key: "tbl:t1", capText: "表 1.1  測試", headRows: 1}}
	// Caption on page 2, header row on page 2, data rows 1..2 on page 2, data row 3 on page 3 -> split at row index 3
	hits := []TableHit{{Key: "tbl:t1", CapPage: 2, RowPages: []int{2, 2, 2, 3, 3}}}
	brks, changed := applyTableHits(nil, tracks, hits)
	if !changed {
		t.Fatalf("expected break change on cross-page table")
	}
	if len(brks["tbl:t1"]) != 1 || brks["tbl:t1"][0] != 3 {
		t.Fatalf("expected split at row 3, got %v", brks["tbl:t1"])
	}

	// Caption orphaned on page 2 while first data row starts on page 3 -> lead break (0)
	hitsOrphan := []TableHit{{Key: "tbl:t2", CapPage: 2, RowPages: []int{2, 3, 3}}}
	tracks2 := []tblTrack{{key: "tbl:t2", capText: "表 1.2  孤立標題", headRows: 1}}
	brks2, changed2 := applyTableHits(nil, tracks2, hitsOrphan)
	if !changed2 || len(brks2["tbl:t2"]) != 1 || brks2["tbl:t2"][0] != 0 {
		t.Fatalf("expected lead page break [0] for orphaned caption, got %v (changed=%v)", brks2["tbl:t2"], changed2)
	}
}

func TestApplyTableHitsOnePageAndOverride(t *testing.T) {
	// 1. onePage=true with mid-table split and no lead break -> insert lead break [0] first.
	tracks := []tblTrack{{key: "tbl:op", capText: "表 1.3  單頁表", headRows: 1, onePage: true}}
	hits := []TableHit{{Key: "tbl:op", CapPage: 2, RowPages: []int{2, 2, 2, 3, 3}}}
	brks, changed := applyTableHits(nil, tracks, hits)
	if !changed || len(brks["tbl:op"]) != 1 || brks["tbl:op"][0] != 0 {
		t.Fatalf("onePage first pass: got %v (changed=%v), want [0] (true)", brks["tbl:op"], changed)
	}

	// 2. onePage=true that STILL overflows after lead break [0] -> fall back to (續) split [0, 3].
	hitsNext := []TableHit{{Key: "tbl:op", CapPage: 3, RowPages: []int{3, 3, 3, 4, 4}}}
	brks2, changed2 := applyTableHits(brks, tracks, hitsNext)
	if !changed2 || len(brks2["tbl:op"]) != 2 || brks2["tbl:op"][0] != 0 || brks2["tbl:op"][1] != 3 {
		t.Fatalf("onePage fallback pass: got %v (changed=%v), want [0 3] (true)", brks2["tbl:op"], changed2)
	}

	// 3. emitTable precedence: global table_onepage=1 enables onePage; per-table onepage=0 overrides to false;
	//    per-table onepage=yes enables when global is unset.
	cases := []struct {
		name   string
		global string
		local  string
		want   bool
	}{
		{"global on default", "1", "", true},
		{"global on overridden off", "1", "0", false},
		{"global off local yes", "", "yes", true},
		{"both unset", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			meta := Meta{}
			if tc.global != "" {
				meta["table_onepage"] = tc.global
			}
			src := &Source{Meta: meta, Bib: &Bib{byKey: map[string]*Entry{}, cited: map[string]bool{}}}
			src.Bib.prepare("apa", false)
			b := &builder{
				src:        src,
				noMT:       true,
				dry:        true,
				pages:      map[string]string{},
				labels:     map[string]string{"tbl:x": "表 1.1"},
				usedLabels: map[string]bool{},
				tblBreaks:  map[string][]int{},
			}
			opts := map[string]string{}
			if tc.local != "" {
				opts["onepage"] = tc.local
			}
			blk := Block{
				Kind:     "table",
				Label:    "tbl:x",
				Text:     "測試",
				HeadRows: 1,
				Opts:     opts,
				Rows:     [][]string{{"A", "B"}, {"1", "2"}},
			}
			var o out
			b.emitTable(&o, "tbl:x", "表 1.1", "測試", "表 1.1  測試", []Run{{Text: "表 1.1  測試"}}, blk)
			if len(b.tblTracks) != 1 || b.tblTracks[0].onePage != tc.want {
				t.Fatalf("tblTracks=%+v, want onePage=%v", b.tblTracks, tc.want)
			}
		})
	}
}

func TestBodyGroupSeparatorLightGrayRuleAndCrossSplitSuppression(t *testing.T) {
	md := "# 第一章\n\nTable: 分組測試表 {#tbl:grp}\n| 分組 | 指標 | 數值 |\n|---|---|---:|\n| 甲組 | A | 10 |\n| ^ | B | 20 |\n|---|---|---|\n| 乙組 | A | 30 |\n| ^ | B | 40 |\n"
	tmpFile := filepath.Join(t.TempDir(), "01-test.md")
	if err := os.WriteFile(tmpFile, []byte(md), 0644); err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	blocks, err := parseMarkdown(tmpFile)
	if err != nil {
		t.Fatalf("parseMarkdown error: %v", err)
	}
	var tbl Block
	for _, k := range blocks {
		if k.Kind == "table" {
			tbl = k
		}
	}
	if tbl.HeadRows != 1 || len(tbl.Rows) != 5 {
		t.Fatalf("HeadRows=%d len(Rows)=%d, want 1 and 5", tbl.HeadRows, len(tbl.Rows))
	}
	if !tbl.RowSep[2] || len(tbl.RowSep) != 1 {
		t.Fatalf("RowSep=%v, want only row 2 marked", tbl.RowSep)
	}

	src := &Source{Meta: Meta{}, Bib: &Bib{byKey: map[string]*Entry{}, cited: map[string]bool{}}}
	src.Bib.prepare("apa", false)
	b := &builder{
		src:        src,
		noMT:       true,
		dry:        true,
		pages:      map[string]string{},
		labels:     map[string]string{"tbl:grp": "表 1.1"},
		usedLabels: map[string]bool{},
		tblBreaks:  map[string][]int{},
	}
	var o out
	b.emitTable(&o, "tbl:grp", "表 1.1", "分組測試表", "表 1.1  分組測試表", []Run{{Text: "表 1.1  分組測試表"}}, tbl)
	xml := o.String()
	wantRule := `<w:bottom w:val="single" w:sz="4" w:space="0" w:color="` + ruleBodyGroupHex + `"/>`
	if !strings.Contains(xml, wantRule) {
		t.Fatalf("expected light-gray body group rule %s in single-page table XML", wantRule)
	}

	// If the table happens to split across pages right at the group boundary (before row 3),
	// row 2 becomes the last row of segment 0 and must retain the thick black bottom rule (sz=12, color=000000) instead of gray.
	b.tblBreaks["tbl:grp"] = []int{3}
	var oSplit out
	b.emitTable(&oSplit, "tbl:grp", "表 1.1", "分組測試表", "表 1.1  分組測試表", []Run{{Text: "表 1.1  分組測試表"}}, tbl)
	splitXML := oSplit.String()
	if strings.Contains(splitXML, wantRule) {
		t.Fatalf("expected gray rule to be suppressed when group boundary coincides with page split")
	}
	wantThick := `<w:bottom w:val="single" w:sz="12" w:space="0" w:color="000000"/>`
	if !strings.Contains(splitXML, wantThick) {
		t.Fatalf("expected thick black bottom rule %s on segment boundary row", wantThick)
	}
}

func TestBodyGroupSeparatorEdgeGuards(t *testing.T) {
	newBuilder := func(breaks map[string][]int) *builder {
		src := &Source{Meta: Meta{}, Bib: &Bib{byKey: map[string]*Entry{}, cited: map[string]bool{}}}
		src.Bib.prepare("apa", false)
		return &builder{
			src:        src,
			noMT:       true,
			dry:        true,
			pages:      map[string]string{},
			labels:     map[string]string{"tbl:edge": "表 1.1"},
			usedLabels: map[string]bool{},
			tblBreaks:  breaks,
		}
	}
	parseTbl := func(t *testing.T, md string) Block {
		t.Helper()
		tmpFile := filepath.Join(t.TempDir(), "01-test.md")
		if err := os.WriteFile(tmpFile, []byte(md), 0644); err != nil {
			t.Fatalf("WriteFile error: %v", err)
		}
		blocks, err := parseMarkdown(tmpFile)
		if err != nil {
			t.Fatalf("parseMarkdown error: %v", err)
		}
		for _, k := range blocks {
			if k.Kind == "table" {
				return k
			}
		}
		t.Fatal("table block not found")
		return Block{}
	}
	grayRule := `<w:bottom w:val="single" w:sz="4" w:space="0" w:color="` + ruleBodyGroupHex + `"/>`
	blackGroupRule := `<w:bottom w:val="single" w:sz="4" w:space="0" w:color="000000"/>`
	thickRule := `<w:bottom w:val="single" w:sz="12" w:space="0" w:color="000000"/>`

	t.Run("multi-row group header spacer cell receives continuous gray rule", func(t *testing.T) {
		md := "# 第一章\n\nTable: 群組表頭 {#tbl:edge}\n| 組別 | 指標群 | < | 備註 |\n| | A | B | |\n|---|---|---|---| \n| 甲 | 1 | 2 | ok |\n| :--- | :---: | :---: | ---: |\n| 乙 | 3 | 4 | ok |\n"
		tbl := parseTbl(t, md)
		if tbl.HeadRows != 2 || len(tbl.Rows) != 4 || !tbl.RowSep[2] {
			t.Fatalf("unexpected parse result: HeadRows=%d len=%d RowSep=%v", tbl.HeadRows, len(tbl.Rows), tbl.RowSep)
		}
		var o out
		newBuilder(map[string][]int{}).emitTable(&o, "tbl:edge", "表 1.1", "群組表頭", "表 1.1  群組表頭", []Run{{Text: "表 1.1  群組表頭"}}, tbl)
		xml := o.String()
		if !strings.Contains(xml, blackGroupRule) {
			t.Fatalf("expected black group-header rule %s in header row 0", blackGroupRule)
		}
		// 4 data cells + 2 spacer cells around the spanned header group = 6 cells with gray bottom rule on body row 2.
		if got := strings.Count(xml, grayRule); got != 6 {
			t.Fatalf("expected 6 cells (incl. 2 spacer cells) with gray rule, got %d", got)
		}
	})

	t.Run("consecutive header separator ignored and trailing separator stays thick black", func(t *testing.T) {
		md := "# 第一章\n\nTable: 邊界分隔列 {#tbl:edge}\n| A | B |\n|---|---|\n|---|---|\n| 1 | 2 |\n|---|---|\n"
		tbl := parseTbl(t, md)
		if tbl.HeadRows != 1 || len(tbl.Rows) != 2 {
			t.Fatalf("HeadRows=%d len(Rows)=%d, want 1 and 2", tbl.HeadRows, len(tbl.Rows))
		}
		if tbl.RowSep[0] {
			t.Fatalf("consecutive separator right after header must not mark header row: RowSep=%v", tbl.RowSep)
		}
		var o out
		newBuilder(map[string][]int{}).emitTable(&o, "tbl:edge", "表 1.1", "邊界分隔列", "表 1.1  邊界分隔列", []Run{{Text: "表 1.1  邊界分隔列"}}, tbl)
		xml := o.String()
		if strings.Contains(xml, grayRule) {
			t.Fatalf("trailing separator must not render gray rule on final row")
		}
		if got := strings.Count(xml, thickRule); got != 2 {
			t.Fatalf("expected 2 cells on final row with thick black bottom rule, got %d", got)
		}
	})

	t.Run("vertical merge does not cross body group separator on single or split page", func(t *testing.T) {
		md := "# 第一章\n\nTable: 合併隔離 {#tbl:edge}\n| 組 | 項目 |\n|---|---|\n| 甲組 | A |\n|---|---|\n| ^ | B |\n"
		tbl := parseTbl(t, md)
		var o out
		newBuilder(map[string][]int{}).emitTable(&o, "tbl:edge", "表 1.1", "合併隔離", "表 1.1  合併隔離", []Run{{Text: "表 1.1  合併隔離"}}, tbl)
		xml := o.String()
		if strings.Contains(xml, `<w:vMerge`) {
			t.Fatalf("vertical merge must not cross body group separator: %s", xml)
		}
		if !strings.Contains(xml, `>^</w:t>`) {
			t.Fatalf("expected literal '^' cell text when isolated by body group separator")
		}

		// Split exactly at row 2 (immediately after RowSep[1]): must not inherit "甲組" across separator.
		var oSplit out
		newBuilder(map[string][]int{"tbl:edge": {2}}).emitTable(&oSplit, "tbl:edge", "表 1.1", "合併隔離", "表 1.1  合併隔離", []Run{{Text: "表 1.1  合併隔離"}}, tbl)
		parts := strings.Split(oSplit.String(), "<w:tblGrid>")
		if len(parts) != 3 {
			t.Fatalf("expected 2 tables after split, got %d", len(parts)-1)
		}
		if strings.Contains(parts[2], "甲組") || !strings.Contains(parts[2], `>^</w:t>`) {
			t.Fatalf("split continuation must not restore label across body group separator: %s", parts[2])
		}
	})

	t.Run("continuation segment remaps internal body group separator accurately", func(t *testing.T) {
		md := "# 第一章\n\nTable: 續表內分隔 {#tbl:edge}\n| 組 | 值 |\n|---|---|\n| A | 1 |\n| B | 2 |\n|---|---|\n| C | 3 |\n| D | 4 |\n"
		tbl := parseTbl(t, md)
		var o out
		newBuilder(map[string][]int{"tbl:edge": {2}}).emitTable(&o, "tbl:edge", "表 1.1", "續表內分隔", "表 1.1  續表內分隔", []Run{{Text: "表 1.1  續表內分隔"}}, tbl)
		parts := strings.Split(o.String(), "<w:tblGrid>")
		if len(parts) != 3 {
			t.Fatalf("expected 2 tables after split, got %d", len(parts)-1)
		}
		if strings.Contains(parts[1], grayRule) {
			t.Fatalf("segment 0 must not contain gray rule")
		}
		// Segment 1 rows: [header, B, C, D]; RowSep[2] (row B) remaps to continuation row index 1 (rows[2]), so 2 cells get gray rule.
		rows := strings.Split(parts[2], "<w:tr>")
		if len(rows) != 5 { // prefix + 4 rows
			t.Fatalf("expected 4 rows in continuation table, got %d", len(rows)-1)
		}
		if strings.Count(rows[2], grayRule) != 2 {
			t.Fatalf("expected gray rule on continuation data row B (rows[2]), got %d", strings.Count(rows[2], grayRule))
		}
		if strings.Contains(rows[3], grayRule) || strings.Contains(rows[4], grayRule) {
			t.Fatalf("gray rule appeared on wrong continuation row")
		}
	})
}

