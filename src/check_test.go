package main

import (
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
