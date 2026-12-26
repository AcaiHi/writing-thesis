package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckEqMathType(t *testing.T) {
	cases := []struct {
		name    string
		tex     string
		wantErr string
	}{
		{
			name: "aligned_single_amp_each_row",
			tex:  `\begin{aligned} L(\sigma) &\le \sum_{d} a_d \\ &= \sum_{d} b_d \end{aligned}`,
		},
		{
			name: "align_star_with_escaped_amp_and_spacing",
			tex:  `\begin{align*}[t] A \& B &= 1 \\[4pt] C &= 2 \\ \end{align*}`,
		},
		{
			name: "split_nested_cases_and_pmatrix",
			tex:  `\begin{split} w_{nds} &= \begin{cases} p_{nds} - \lambda, & s \in W \\ p_{nds}, & \text{otherwise} \end{cases} \\ A &= \begin{pmatrix} 1 & 2 \\ 3 & 4 \end{pmatrix} \end{split}`,
		},
		{
			name: "aligned_zero_amp",
			tex:  `\begin{aligned} x + y = 1 \\ d = 2 \end{aligned}`,
		},
		{
			name: "gathered_valid",
			tex:  `\begin{gathered} x + y = 1 \\ d = 2 \end{gathered}`,
		},
		{
			name: "gather_star_with_nested_aligned",
			tex:  `\begin{gather*} \begin{aligned} a &= 1 \\ b &= 2 \end{aligned} \\ c = 3 \end{gather*}`,
		},
		{
			name:    "aligned_multi_amp_rejected",
			tex:     `\begin{aligned} x + y &= 1 & a &= 2 \\ d &= 3 & b &= 4 \end{aligned}`,
			wantErr: "at most one '&' per row",
		},
		{
			name:    "align_multi_amp_rejected",
			tex:     `\begin{align} x &= 1 & y &= 2 \end{align}`,
			wantErr: "at most one '&' per row",
		},
		{
			name:    "gathered_amp_rejected",
			tex:     `\begin{gathered} x &= 1 \\ y &= 2 \end{gathered}`,
			wantErr: "does not support '&'",
		},
		{
			name:    "gather_amp_rejected",
			tex:     `\begin{gather} x &= 1 \\ y &= 2 \end{gather}`,
			wantErr: "does not support '&'",
		},
		{
			name:    "multline_unsupported",
			tex:     `\begin{multline*} a + b \\ + c = d \end{multline*}`,
			wantErr: "does not support",
		},
		{
			name:    "eqnarray_unsupported",
			tex:     `\begin{eqnarray} a &=& b \end{eqnarray}`,
			wantErr: "does not support",
		},
		{
			name:    "chinese_in_equation_rejected",
			tex:     `j = \begin{cases} 1, & \text{if } q \le q_0 \\ \text{依機率抽樣}, & \text{otherwise} \end{cases}`,
			wantErr: "equation contains Chinese character",
		},
		{
			name:    "unclosed_aligned",
			tex:     `\begin{aligned} a &= b`,
			wantErr: "unclosed",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var probs []string
			checkEqMathType(&probs, "chapters/01-test.md", 10, tc.tex)
			if tc.wantErr == "" {
				if len(probs) > 0 {
					t.Fatalf("expected no error, got %v", probs)
				}
				return
			}
			if len(probs) == 0 {
				t.Fatalf("expected error containing %q, got none", tc.wantErr)
			}
			if !strings.Contains(probs[0], tc.wantErr) {
				t.Fatalf("expected error containing %q, got %q", tc.wantErr, probs[0])
			}
		})
	}
}

func TestCheckHardSecRefAndEdgeGuards(t *testing.T) {
	hits := []struct {
		text string
		want string
	}{
		{"詳見 1.2 節說明。", "1.2 節"},
		{"如3.3.2節所示。", "3.3.2節"},
		{"2.1 節定義主要參數。", "2.1 節"},
		{"第 12.10 節補充實驗結果。", "12.10 節"},
	}
	for _, tc := range hits {
		var probs []string
		checkRelRefText(&probs, "chapters/01-test.md", 5, tc.text)
		if len(probs) != 1 || !strings.Contains(probs[0], "hardcoded section reference") || !strings.Contains(probs[0], tc.want) {
			t.Errorf("checkRelRefText(%q) = %v, want hardcoded section ref %q", tc.text, probs, tc.want)
		}
	}

	// Both relative ref and hardcoded section ref in the same paragraph must both be reported
	var both []string
	checkRelRefText(&both, "chapters/01-test.md", 8, "見上表及 1.2 節說明。")
	if len(both) != 2 {
		t.Fatalf("expected both relative and hardcoded section ref errors, got %v", both)
	}

	// Negative guards: versions, 4-level dotted strings, figures, normal phrases, and @sec: labels
	for _, ok := range []string{
		"請參考 v1.2 節點格式。",
		"編號 1.2.3.4 節點屬於子樹。",
		"詳見圖 1.2 與表 2.3。",
		"本問題 1.2 條件成立。",
		"詳見 @sec:ch1 與 @sec:bg。",
	} {
		var probs []string
		checkRelRefText(&probs, "chapters/01-test.md", 9, ok)
		if len(probs) != 0 {
			t.Errorf("checkRelRefText(%q) unexpected error: %v", ok, probs)
		}
	}
}

func TestCheckSourceSectionLabelsAndRejectsViolations(t *testing.T) {
	// 1. Cross-chapter @sec: labels succeed, unused heading label does not orphan-fail, and TOC strips {#sec:...}
	dir := filepath.Join(t.TempDir(), "sec-ok")
	if err := initSource(dir); err != nil {
		t.Fatal(err)
	}
	ch1 := `# 緒論 {#sec:ch1}

## 研究背景 {#sec:bg}

本節銜接 @sec:method 與 @sec:detail 之設計 [@key2020]，並於 @tbl:map 彙整。

Table: 跨章對照 {#tbl:map}
| 章節 | 說明 |
|---|---|
| @sec:method | 演算法流程 |

## 未引用小節 {#sec:unused}

此小節刻意不被引用，不應觸發孤兒標籤錯誤。
`
	ch2 := `# 研究方法 {#sec:ch2}

## 核心演算法 {#sec:method}

### 鄰域搜尋 {#sec:detail}

承接 @sec:ch1 與 @sec:bg 之問題定義。
`
	if err := os.WriteFile(filepath.Join(dir, "chapters", "01-緒論.md"), []byte(ch1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "chapters", "02-方法.md"), []byte(ch2), 0o644); err != nil {
		t.Fatal(err)
	}
	if n, err := checkSourceWithOpts(dir, checkSourceOpts{noProse: true}); err != nil || n != 0 {
		t.Fatalf("checkSourceWithOpts valid cross-chapter @sec = (%d, %v), want (0, nil)", n, err)
	}
	outBase := filepath.Join(dir, "build", "sec")
	if err := build(buildOpts{src: dir, out: outBase, noWord: true, noMathType: true}); err != nil {
		t.Fatalf("build failed: %v", err)
	}
	zr, err := zip.OpenReader(outBase + ".docx")
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	docXML := readZipEntry(t, zr, "word/document.xml")
	for _, want := range []string{"1.1 節", "2.1 節", "2.1.1 節"} {
		if !strings.Contains(docXML, want) {
			t.Errorf("expected cross-chapter reference %q in document.xml", want)
		}
	}
	if strings.Contains(docXML, "#sec:") {
		t.Errorf("heading {#sec:...} leaked into document.xml or TOC")
	}

	// 2. Hardcoded section ref in prose/table cell and Chinese inside inline/display math must all be caught
	badDir := filepath.Join(t.TempDir(), "sec-bad")
	if err := initSource(badDir); err != nil {
		t.Fatal(err)
	}
	badCh := `# 緒論

如 2.3 節所述 [@key2020]，並見 @tbl:tbad，其行內變數為 $x_{\text{條件}}$。

$$ f(x) = \begin{cases} 1, & \text{if } x > 0 \\ \text{否則為零}, & \text{otherwise} \end{cases} $$ {#eq:bad}

Table: 錯誤範例 {#tbl:tbad}
| 來源 | 內容 |
|---|---|
| 詳見 1.2 節 | 測試 |
`
	if err := os.WriteFile(filepath.Join(badDir, "chapters", "01-緒論.md"), []byte(badCh), 0o644); err != nil {
		t.Fatal(err)
	}
	nBad, err := checkSourceWithOpts(badDir, checkSourceOpts{noProse: true})
	if err != nil {
		t.Fatalf("checkSourceWithOpts unexpected err: %v", err)
	}
	if nBad < 4 {
		t.Fatalf("expected at least 4 problems (prose sec ref, table sec ref, inline CJK math, display CJK math), got %d", nBad)
	}
}

func TestCheckProseWarnings(t *testing.T) {
	var warns []string
	q, _ := checkProseWarnings(&warns, "chapters/01-test.md", 12,
		"本方法採「初始化加上三階段直線主迴圈」之統一架構——第一，這很棒；第二，這也很好 (這裡塞了一大串超過十個中文字的偷懶解釋)。")
	if q != 1 {
		t.Fatalf("expected 1 quote, got %d", q)
	}
	wantSub := []string{"em-dash", "long/formula quote", "inline 「第一", "long Chinese parenthetical", "AI-cliche"}
	joined := strings.Join(warns, "\n")
	for _, sub := range wantSub {
		if !strings.Contains(joined, sub) {
			t.Fatalf("expected warning containing %q, got:\n%s", sub, joined)
		}
	}

	var clean []string
	checkProseWarnings(&clean, "chapters/01-test.md", 20,
		"演算法先於初始化階段建立搜尋空間索引，再於每輪主迴圈依序產生候選解、執行區域最佳化並更新權重矩陣。")
	if len(clean) != 0 {
		t.Fatalf("expected 0 warnings on clean prose, got %v", clean)
	}
}
