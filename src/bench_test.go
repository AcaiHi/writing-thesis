package main

import (
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkParseInline(b *testing.B) {
	res := stubResolver{refs: map[string]string{"fig:arch": "圖 2.1", "tbl:res": "表 2.1", "eq:obj": "(2.1)"}}
	line := "如 @fig:arch 與 @tbl:res 所示，模型在變數 $x_{i,j}^{2}$ 下之最佳目標值為 ==120.5*==，詳見式 @eq:obj [@k1]。"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rs, _ := parseInline(line, res, Run{})
		_ = cjkSpace(rs)
	}
}

func BenchmarkCiteFormatAPA(b *testing.B) {
	bibContent := `
@article{a1, author={Smith, John and Doe, Jane and Lee, Wei}, title={Algorithmic Optimization}, journal={J. Comput.}, year={2024}, volume={12}, pages={1--15}}
@incollection{a2, author={M{\"u}ller, Hans}, editor={Gendreau, Michel and Potvin, Jean-Yves}, title={Hybrid Metaheuristics}, booktitle={Handbook}, edition={3rd}, pages={72--81}, publisher={Springer}, year={2019}}
@misc{a3, author={{World Health Organization}}, title={Guidelines}, year={2025}, month={May}, day={15}}
@misc{a4, author={陳大文}, title={排程演算法研究}, year={2024}, month={6}, day={1}}
`
	p := filepath.Join(b.TempDir(), "refs.bib")
	if err := os.WriteFile(p, []byte(bibContent), 0o644); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bib, err := parseBib(p)
		if err != nil {
			b.Fatal(err)
		}
		bib.prepare("apa", true)
		_, _ = bib.Cite([]string{"a1", "a2", "a3", "a4"}, false)
		_ = bib.References()
	}
}

func BenchmarkCheckSource(b *testing.B) {
	devNull, _ := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	orig := os.Stdout
	os.Stdout = devNull
	defer func() {
		os.Stdout = orig
		devNull.Close()
	}()

	dir := filepath.Join(b.TempDir(), "bench-src")
	if err := initSource(dir); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := checkSourceWithOpts(dir, checkSourceOpts{}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBuildPureOOXML(b *testing.B) {
	devNull, _ := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	orig := os.Stdout
	os.Stdout = devNull
	defer func() {
		os.Stdout = orig
		devNull.Close()
	}()

	dir := filepath.Join(b.TempDir(), "bench-build")
	if err := initSource(dir); err != nil {
		b.Fatal(err)
	}
	outBase := filepath.Join(dir, "build", "thesis")

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := build(buildOpts{src: dir, out: outBase, noWord: true, noMathType: true}); err != nil {
			b.Fatal(err)
		}
	}
}
