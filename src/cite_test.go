package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadTestBib(t *testing.T, content, style string, etal bool) *Bib {
	t.Helper()
	p := filepath.Join(t.TempDir(), "refs.bib")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := parseBib(p)
	if err != nil {
		t.Fatalf("parseBib failed: %v", err)
	}
	b.prepare(style, etal)
	return b
}

func refRunsText(rs []Run) string {
	var sb strings.Builder
	for _, r := range rs {
		sb.WriteString(r.Text)
	}
	return sb.String()
}

func TestBibAPA6EdgeCases(t *testing.T) {
	bibContent := `
@misc{who2025,
  author = {{World Health Organization}},
  title = {Global Health Workforce Guidelines},
  year = {2025},
  month = {May},
  day = {15},
  url = {https://example.org/who}
}

@book{rossi2006,
  editor = {Rossi, Francesca and van Beek, Peter and Walsh, Toby},
  title = {Handbook of Constraint Programming},
  publisher = {Elsevier},
  year = {2006},
  doi = {10.1016/S1574-6526(06)X8001-2}
}

@incollection{gendreau2019,
  author = {M{\"u}ller, Hans and G{\'e}rard, Ana},
  editor = {Gendreau, Michel and Potvin, Jean-Yves},
  title = {Metaheuristics \& Hybrid Search},
  booktitle = {Handbook of Metaheuristics},
  edition = {3rd},
  series = {International Series in Operations Research},
  volume = {272},
  pages = {72--81},
  publisher = {Springer},
  year = {2019}
}

@article{eight2022,
  author = {A, One and B, Two and C, Three and D, Four and E, Five and F, Six and G, Seven and H, Eight},
  title = {Large Collaborative Study},
  journal = {Journal of Algorithms},
  year = {2022},
  volume = {10},
  pages = {1--20}
}

@article{online2026,
  author = {Smith, Jane},
  title = {Early View Optimization},
  journal = {Operations Research Letters},
  year = {2026},
  doi = {10.1000/early.2026}
}

@article{dup2020a,
  author = {Chen, Wei},
  title = {First Paper},
  journal = {Computing},
  year = {2020},
  volume = {1},
  pages = {1--5}
}

@article{dup2020b,
  author = {Chen, Wei},
  title = {Second Paper},
  journal = {Computing},
  year = {2020},
  volume = {2},
  pages = {6--10}
}

@misc{zh2024,
  author = {衛生福利部},
  title = {智慧醫療推動方案},
  year = {2024},
  month = {1},
  day = {26}
}
`
	b := loadTestBib(t, bibContent, "apa", true)

	// 1. Institutional author & narrative/parenthetical citations
	c1, err := b.Cite([]string{"who2025"}, false)
	if err != nil || c1 != "(World Health Organization, 2025)" {
		t.Fatalf("institutional parenthetical cite = %q, err=%v", c1, err)
	}
	c2, err := b.Cite([]string{"who2025"}, true)
	if err != nil || c2 != "World Health Organization (2025)" {
		t.Fatalf("institutional narrative cite = %q, err=%v", c2, err)
	}

	// 2. Disambiguation 2020a / 2020b & multi-key citation
	cDup, err := b.Cite([]string{"dup2020a", "dup2020b"}, false)
	if err != nil || !strings.Contains(cDup, "2020a") || !strings.Contains(cDup, "2020b") {
		t.Fatalf("expected 2020a & 2020b disambiguation, got %q (err=%v)", cDup, err)
	}

	// Cite remaining entries so References() includes all of them
	for _, k := range []string{"rossi2006", "gendreau2019", "eight2022", "online2026", "zh2024"} {
		if _, err := b.Cite([]string{k}, false); err != nil {
			t.Fatalf("Cite(%s) error: %v", k, err)
		}
	}

	refs := b.References()
	if len(refs) != 8 {
		t.Fatalf("expected 8 references, got %d", len(refs))
	}
	// Chinese entry must appear before English entries in APA reference list
	if !strings.Contains(refRunsText(refs[0].Runs), "衛生福利部") {
		t.Fatalf("expected Chinese reference first, got %q", refRunsText(refs[0].Runs))
	}

	byText := map[string]string{}
	for _, r := range refs {
		txt := refRunsText(r.Runs)
		switch {
		case strings.Contains(txt, "World Health Organization"):
			byText["who2025"] = txt
		case strings.Contains(txt, "Handbook of Constraint Programming"):
			byText["rossi2006"] = txt
		case strings.Contains(txt, "Metaheuristics & Hybrid Search"):
			byText["gendreau2019"] = txt
		case strings.Contains(txt, "Large Collaborative Study"):
			byText["eight2022"] = txt
		case strings.Contains(txt, "Early View Optimization"):
			byText["online2026"] = txt
		case strings.Contains(txt, "智慧醫療推動方案"):
			byText["zh2024"] = txt
		}
	}

	if !strings.Contains(byText["who2025"], "World Health Organization. (2025, May 15).") {
		t.Errorf("who2025 APA format mismatch: %q", byText["who2025"])
	}
	if !strings.Contains(byText["rossi2006"], "(Eds.). (2006).") || !strings.Contains(byText["rossi2006"], "10.1016/") {
		t.Errorf("rossi2006 edited book / DOI mismatch: %q", byText["rossi2006"])
	}
	if !strings.Contains(byText["gendreau2019"], "Müller") || !strings.Contains(byText["gendreau2019"], "Gérard") ||
		!strings.Contains(byText["gendreau2019"], "(Eds.)") || !strings.Contains(byText["gendreau2019"], "3rd ed.") {
		t.Errorf("gendreau2019 LaTeX escape / editor / edition mismatch: %q", byText["gendreau2019"])
	}
	if !strings.Contains(byText["eight2022"], ". . .") || strings.Contains(byText["eight2022"], "G, S") {
		t.Errorf("eight2022 APA6 >=8 authors ellipsis mismatch: %q", byText["eight2022"])
	}
	if !strings.Contains(byText["online2026"], "Advance online publication.") {
		t.Errorf("online2026 advance online mismatch: %q", byText["online2026"])
	}
	if !strings.Contains(byText["zh2024"], "2024 年 1 月 26 日") {
		t.Errorf("zh2024 Chinese full date mismatch: %q", byText["zh2024"])
	}
}

func TestBibIEEEOrderAndFormatting(t *testing.T) {
	bibContent := `
@article{first,
  author = {Alpha, Alice and Beta, Bob},
  title = {First Cited Article},
  journal = {IEEE Trans. Evol. Comput.},
  year = {2024},
  volume = {28},
  number = {1},
  pages = {10--20}
}
@book{second,
  author = {Gamma, Carol},
  title = {Second Cited Book},
  publisher = {MIT Press},
  year = {2021}
}
`
	b := loadTestBib(t, bibContent, "ieee", false)
	c1, err := b.Cite([]string{"second"}, false)
	if err != nil || c1 != "[1]" {
		t.Fatalf("first IEEE citation should be [1], got %q (err=%v)", c1, err)
	}
	c2, err := b.Cite([]string{"first", "second"}, false)
	if err != nil || c2 != "[2], [1]" {
		t.Fatalf("multi IEEE citation = %q (err=%v)", c2, err)
	}
	refs := b.References()
	if len(refs) != 2 {
		t.Fatalf("expected 2 IEEE refs, got %d", len(refs))
	}
	if refs[0].Label != "[1]" || !strings.Contains(refRunsText(refs[0].Runs), "Second Cited Book") {
		t.Errorf("IEEE ref #1 order mismatch: label=%q text=%q", refs[0].Label, refRunsText(refs[0].Runs))
	}
	if refs[1].Label != "[2]" || !strings.Contains(refRunsText(refs[1].Runs), "First Cited Article") {
		t.Errorf("IEEE ref #2 order mismatch: label=%q text=%q", refs[1].Label, refRunsText(refs[1].Runs))
	}
}

func TestBibMissingKeyError(t *testing.T) {
	b := loadTestBib(t, `@article{ok2020, author={A, B}, title={T}, journal={J}, year={2020}}`, "apa", false)
	if _, err := b.Cite([]string{"nonexistent"}, false); err == nil {
		t.Fatalf("expected error for missing bib key")
	}
}
