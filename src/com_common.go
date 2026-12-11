package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

type TableHit struct {
	Key      string `json:"key"`
	CapPage  int    `json:"capPage"`
	RowPages []int  `json:"rowPages"`
}

// Hits 是一次量測的結果：每個目標的（調整後頁碼、節編號），找不到時為 -1，以及各三線表跨頁狀態。
type Hits struct {
	Pages  int        `json:"pages"`
	Hits   [][]int    `json:"hits"`
	Tables []TableHit `json:"tables"`
}

type tblSpecJSON struct {
	Key     string `json:"key"`
	CapText string `json:"capText"`
}

func writeTargets(dir string, targets []string) (string, error) {
	p := filepath.Join(dir, "targets.json")
	if targets == nil {
		targets = []string{}
	}
	b, _ := json.Marshal(targets)
	return p, os.WriteFile(p, b, 0o644)
}

func writeTblSpecs(dir string, tracks []tblTrack) (string, error) {
	p := filepath.Join(dir, "tables.json")
	specs := make([]tblSpecJSON, 0, len(tracks))
	for _, tr := range tracks {
		specs = append(specs, tblSpecJSON{Key: tr.key, CapText: tr.capText})
	}
	b, _ := json.Marshal(specs)
	return p, os.WriteFile(p, b, 0o644)
}


type Finish struct {
	DocxPages int     `json:"docxPages"`
	DocxHits  [][]int `json:"docxHits"`
	DocPages  int     `json:"docPages"`
	DocHits   [][]int `json:"docHits"`
}

// wordFinish 由 docx 匯出 PDF、另存 .doc，再由 .doc 匯出 PDF，並回傳兩邊的分頁量測。

// findPdftoppm 尋找 pdftoppm，依序檢查 PATH 與 pdftocairo 同層目錄（涵蓋 WinGet Poppler 套件路徑）。
func findPdftoppm() (string, error) {
	if p, err := exec.LookPath("pdftoppm"); err == nil {
		return p, nil
	}
	if p2c, err := findPdftocairo(); err == nil {
		for _, name := range []string{"pdftoppm.exe", "pdftoppm"} {
			cand := filepath.Join(filepath.Dir(p2c), name)
			if _, err := os.Stat(cand); err == nil {
				return cand, nil
			}
		}
	}
	return "", fmt.Errorf("pdftoppm not found")
}

// renderPNG 以 pdftoppm 把 PDF 每頁轉成 PNG，檔名為 <pdf 主檔名>-p-<頁>.png。
func renderPNG(pdf string, dpi int) error {
	ppm, err := findPdftoppm()
	if err != nil {
		return err
	}
	base := pdf[:len(pdf)-len(filepath.Ext(pdf))]
	cmd := exec.Command(ppm, "-r", fmt.Sprint(dpi), "-png", pdf, base+"-p")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("pdftoppm: %v %s", err, out)
	}
	fmt.Println("png:", base+"-p-*.png")
	return nil
}
