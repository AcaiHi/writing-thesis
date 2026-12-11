package main

import (
	"crypto/sha1"
	_ "embed"
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const emfPlotterVersion = "v21"

// findSoffice 尋找本機 LibreOffice 執行檔，供純向量 SVG 批次轉檔為 EMF。
func findSoffice() (string, error) {
	if p, err := exec.LookPath("soffice"); err == nil {
		return p, nil
	}
	for _, c := range []string{
		`C:\Program Files\LibreOffice\program\soffice.exe`,
		`C:\Program Files (x86)\LibreOffice\program\soffice.exe`,
	} {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("LibreOffice soffice.exe not found (needed for SVG -> EMF vector conversion)")
}

// findPdftocairo 尋找 pdftocairo（通常與 pdftoppm 同位於 MiKTeX / Poppler），供外部 PDF 圖檔轉向量 SVG。
func findPdftocairo() (string, error) {
	if p, err := exec.LookPath("pdftocairo"); err == nil {
		return p, nil
	}
	if p, err := exec.LookPath("pdftoppm"); err == nil {
		cand := filepath.Join(filepath.Dir(p), "pdftocairo.exe")
		if _, err := os.Stat(cand); err == nil {
			return cand, nil
		}
	}
	if localApp := os.Getenv("LOCALAPPDATA"); localApp != "" {
		matches, _ := filepath.Glob(filepath.Join(localApp, `Microsoft\WinGet\Packages\oschwartz10612.Poppler*\poppler-*\Library\bin\pdftocairo.exe`))
		if len(matches) > 0 {
			return matches[len(matches)-1], nil
		}
	}
	return "", fmt.Errorf("pdftocairo not found (needed to embed external .pdf figures as vector EMF)")
}

// emfDimensionsPt 解析 EMF 標頭中的 rclFrame（單位 0.01 mm），回傳真實物理寬高（pt）。
func emfDimensionsPt(emf []byte) (float64, float64, error) {
	if len(emf) < 40 {
		return 0, 0, fmt.Errorf("invalid EMF data (too short: %d bytes)", len(emf))
	}
	l := int32(binary.LittleEndian.Uint32(emf[24:]))
	t := int32(binary.LittleEndian.Uint32(emf[28:]))
	r := int32(binary.LittleEndian.Uint32(emf[32:]))
	b := int32(binary.LittleEndian.Uint32(emf[36:]))
	w := float64(r-l) / 2540.0 * 72.0
	h := float64(b-t) / 2540.0 * 72.0
	if w <= 0 || h <= 0 {
		return 0, 0, fmt.Errorf("invalid EMF frame dimensions: %.2fx%.2f pt", w, h)
	}
	return w, h, nil
}

// fileURL 將 Windows 或 POSIX 路徑轉為 LibreOffice -env:UserInstallation 使用的 file:/// URI。
func fileURL(dir string) string {
	ap := absPath(dir)
	slashed := filepath.ToSlash(ap)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	u := url.URL{Scheme: "file", Path: slashed}
	return u.String()
}

// svgToEMF 透過 LibreOffice headless（帶獨立暫存 UserInstallation 防衝突鎖死）將一批 SVG 一次轉成純向量 EMF。
func svgToEMF(soffice string, svgs []string, outDir string) error {
	if len(svgs) == 0 {
		return nil
	}
	os.MkdirAll(outDir, 0o755)
	profDir, err := os.MkdirTemp("", "thesisgen-lo")
	if err != nil {
		return err
	}
	defer os.RemoveAll(profDir)

	args := []string{
		"--headless",
		"--norestore",
		"--nolockcheck",
		"-env:UserInstallation=" + fileURL(profDir),
		"--convert-to", "emf",
		"--outdir", absPath(outDir),
	}
	for _, s := range svgs {
		args = append(args, absPath(s))
	}
	cmd := exec.Command(soffice, args...)
	msg, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("LibreOffice SVG->EMF failed: %v\n%s", err, msg)
	}
	return nil
}

var (
	reSVGRootBox  = regexp.MustCompile(`width="([\d.]+)(?:pt)?" height="([\d.]+)(?:pt)?" viewBox="0 0 ([\d.]+) ([\d.]+)"`)
	reSVGTag      = regexp.MustCompile(`<[^>]+>`)
	reRGBPct      = regexp.MustCompile(`^rgb\(\s*([\d.]+)%\s*,\s*([\d.]+)%\s*,\s*([\d.]+)%\s*\)$`)
	reRGBByte     = regexp.MustCompile(`^rgb\(\s*(\d+)\s*,\s*(\d+)\s*,\s*(\d+)\s*\)$`)
	reHex6        = regexp.MustCompile(`^#([0-9a-fA-F]{6})$`)
	reFillAttr    = regexp.MustCompile(`\bfill="([^"]+)"`)
	reFillOpAttr  = regexp.MustCompile(`\bfill-opacity="([^"]+)"`)
	reStrokeAttr  = regexp.MustCompile(`\bstroke="([^"]+)"`)
	reStrokeOpAtr = regexp.MustCompile(`\bstroke-opacity="([^"]+)"`)
)

func parseSVGColor(c string) (r, g, b float64, ok bool) {
	c = strings.TrimSpace(c)
	if m := reRGBPct.FindStringSubmatch(c); m != nil {
		r, _ = strconv.ParseFloat(m[1], 64)
		g, _ = strconv.ParseFloat(m[2], 64)
		b, _ = strconv.ParseFloat(m[3], 64)
		return r * 2.55, g * 2.55, b * 2.55, true
	}
	if m := reRGBByte.FindStringSubmatch(c); m != nil {
		rv, _ := strconv.Atoi(m[1])
		gv, _ := strconv.Atoi(m[2])
		bv, _ := strconv.Atoi(m[3])
		return float64(rv), float64(gv), float64(bv), true
	}
	if m := reHex6.FindStringSubmatch(c); m != nil {
		v, err := strconv.ParseUint(m[1], 16, 32)
		if err == nil {
			return float64((v >> 16) & 0xFF), float64((v >> 8) & 0xFF), float64(v & 0xFF), true
		}
	}
	return 0, 0, 0, false
}

func blendTagAttr(tag string, attrRe, opRe *regexp.Regexp, attrName, opName string) string {
	om := opRe.FindStringSubmatch(tag)
	if om == nil {
		return tag
	}
	op, err := strconv.ParseFloat(om[1], 64)
	if err != nil || op <= 0.001 || op >= 0.999 {
		return tag
	}
	am := attrRe.FindStringSubmatch(tag)
	if am == nil || am[1] == "none" {
		return tag
	}
	r, g, b, ok := parseSVGColor(am[1])
	if !ok {
		return tag
	}
	// LibreOffice EMF 匯出對 opacity < 1 會產生 (+10pt, +10pt) 位移誤差；預與白底混色為不透明色彩。
	br := 255.0*(1.0-op) + r*op
	bg := 255.0*(1.0-op) + g*op
	bb := 255.0*(1.0-op) + b*op
	hexCol := fmt.Sprintf("#%02X%02X%02X", int(br+0.5), int(bg+0.5), int(bb+0.5))
	tag = attrRe.ReplaceAllString(tag, fmt.Sprintf(`%s="%s"`, attrName, hexCol))
	tag = opRe.ReplaceAllString(tag, fmt.Sprintf(`%s="1"`, opName))
	return tag
}

// flattenSVGOpacity 將 SVG 內所有 0 < opacity < 1 的 fill/stroke 預先混白轉成不透明，徹底杜絕 LibreOffice EMF 平移錯位 bug。
func flattenSVGOpacity(s string) string {
	return reSVGTag.ReplaceAllStringFunc(s, func(tag string) string {
		if strings.Contains(tag, "fill-opacity=") {
			tag = blendTagAttr(tag, reFillAttr, reFillOpAttr, "fill", "fill-opacity")
		}
		if strings.Contains(tag, "stroke-opacity=") {
			tag = blendTagAttr(tag, reStrokeAttr, reStrokeOpAtr, "stroke", "stroke-opacity")
		}
		return tag
	})
}

// sanitizeSVGForLibreOffice 清除會觸發 LibreOffice EMF 偏移的半透明屬性，改用正原點 viewBox + translate 擴充安全邊界與四角微錨點。
func sanitizeSVGForLibreOffice(svgPath string, padPt float64) error {
	raw, err := os.ReadFile(svgPath)
	if err != nil {
		return err
	}
	s := flattenSVGOpacity(string(raw))
	m := reSVGRootBox.FindStringSubmatch(s)
	if m == nil {
		return os.WriteFile(svgPath, []byte(s), 0o644)
	}
	vw, err1 := strconv.ParseFloat(m[3], 64)
	vh, err2 := strconv.ParseFloat(m[4], 64)
	if err1 != nil || err2 != nil || vw <= 0 || vh <= 0 {
		return os.WriteFile(svgPath, []byte(s), 0o644)
	}
	newW := vw + 2*padPt
	newH := vh + 2*padPt
	repl := fmt.Sprintf(`width="%.3fpt" height="%.3fpt" viewBox="0 0 %.3f %.3f"`, newW, newH, newW, newH)
	s = strings.Replace(s, m[0], repl, 1)

	if idx := strings.Index(s, "</defs>"); idx >= 0 {
		insertAt := idx + len("</defs>")
		s = s[:insertAt] + fmt.Sprintf("\n<g transform=\"translate(%.2f, %.2f)\">", padPt, padPt) + s[insertAt:]
	} else if idx := strings.Index(s, ">"); idx >= 0 {
		if svgIdx := strings.Index(s, "<svg"); svgIdx >= 0 {
			endSvgOpen := strings.Index(s[svgIdx:], ">")
			if endSvgOpen >= 0 {
				insertAt := svgIdx + endSvgOpen + 1
				s = s[:insertAt] + fmt.Sprintf("\n<g transform=\"translate(%.2f, %.2f)\">", padPt, padPt) + s[insertAt:]
			}
		}
	}
	corners := fmt.Sprintf(
		"\n</g>\n"+`<path d="M 0.50 0.50 h 2.0 M %.2f 0.50 h 2.0 M 0.50 %.2f h 2.0 M %.2f %.2f h 2.0" fill="none" stroke="#F4F4F4" stroke-width="0.6" stroke-opacity="1"/>`+"\n</svg>",
		newW-2.5, newH-0.5, newW-2.5, newH-0.5,
	)
	s = strings.Replace(s, "</svg>", corners, 1)
	return os.WriteFile(svgPath, []byte(s), 0o644)
}

// pureEmfAsset 載入外部 .emf 或 .pdf 向量圖檔並包裝為 PureEMF 資源（若為 .pdf 則轉為純向量 EMF 並快取）。
func pureEmfAsset(src, cache string, opts map[string]string) (*OleAsset, error) {
	ext := strings.ToLower(filepath.Ext(src))
	data, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}
	var emfBytes []byte
	switch ext {
	case ".emf":
		emfBytes = data
	case ".pdf":
		dir := filepath.Join(cache, "emf")
		os.MkdirAll(dir, 0o755)
		base := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src)) + "-" + emfPlotterVersion + "-" + hashOf(string(data))
		emfPath := filepath.Join(dir, base+".emf")
		if b, err := os.ReadFile(emfPath); err == nil {
			emfBytes = b
		} else {
			p2c, err := findPdftocairo()
			if err != nil {
				return nil, err
			}
			soffice, err := findSoffice()
			if err != nil {
				return nil, err
			}
			tmpDir, err := os.MkdirTemp("", "thesisgen-pdf2emf")
			if err != nil {
				return nil, err
			}
			defer os.RemoveAll(tmpDir)
			svgPath := filepath.Join(tmpDir, base+".svg")
			cmd := exec.Command(p2c, "-svg", absPath(src), absPath(svgPath))
			if msg, err := cmd.CombinedOutput(); err != nil {
				return nil, fmt.Errorf("pdftocairo -svg failed for %s: %v\n%s", src, err, msg)
			}
			if err := sanitizeSVGForLibreOffice(svgPath, 17.5); err != nil {
				return nil, err
			}
			if err := svgToEMF(soffice, []string{svgPath}, tmpDir); err != nil {
				return nil, err
			}
			genEmf := filepath.Join(tmpDir, base+".emf")
			b, err := os.ReadFile(genEmf)
			if err != nil {
				return nil, fmt.Errorf("converted EMF missing for %s: %v", src, err)
			}
			os.WriteFile(emfPath, b, 0o644)
			emfBytes = b
		}
	default:
		return nil, fmt.Errorf("unsupported vector figure format: %s", ext)
	}

	w, h, err := emfDimensionsPt(emfBytes)
	if err != nil {
		return nil, err
	}
	if wcm, err := strconv.ParseFloat(opts["w"], 64); err == nil && wcm > 0 {
		targetW := wcm * 72.0 / 2.54
		h = h * targetW / w
		w = targetW
	}
	if hcm, err := strconv.ParseFloat(opts["h"], 64); err == nil && hcm > 0 {
		h = hcm * 72.0 / 2.54
	}
	if maxW := float64(textW) / 20.0; w > maxW {
		h = h * maxW / w
		w = maxW
	}
	return &OleAsset{
		Img:     emfBytes,
		ImgExt:  "emf",
		W:       w,
		H:       h,
		PureEMF: true,
	}, nil
}

// emfPanelReq 描述真多面板組合圖中的單一子面板。
type emfPanelReq struct {
	Subcap  string            `json:"subcap"`
	CSVPath string            `json:"csv"`
	Opts    map[string]string `json:"opts"`
}

// emfChartReq 描述單張或複合圖需以頂刊純向量管線（Matplotlib -> PDF -> SVG -> EMF）繪製的工作項目。
type emfChartReq struct {
	Key     string            `json:"key"`
	CSVPath string            `json:"csv,omitempty"`
	Opts    map[string]string `json:"opts"`
	Panels  []emfPanelReq     `json:"panels,omitempty"`
	Wcm     float64           `json:"w_cm"`
	Hcm     float64           `json:"h_cm"`
}

func chartTargetSizeCm(opts map[string]string) (float64, float64) {
	wcm, hcm := 15.0, 8.5
	if opts["panel"] == "1" {
		wcm, hcm = 7.3, 5.6
	} else {
		switch strings.ToLower(strings.TrimSpace(opts["type"])) {
		case "cd":
			hcm = 4.9
		case "hbar":
			hcm = 7.2
		case "stacked":
			hcm = 7.4
		case "radar":
			hcm = 8.8
		case "gantt", "schedule":
			hcm = 7.8
		}
	}
	if v, e := strconv.ParseFloat(opts["w"], 64); e == nil && v > 0 {
		wcm = v
	}
	if v, e := strconv.ParseFloat(opts["h"], 64); e == nil && v > 0 {
		hcm = v
	}
	return wcm, hcm
}

func estimateCompositeRows(opts map[string]string, panels []emfPanelReq) (int, int) {
	lay := strings.ToLower(strings.TrimSpace(opts["layout"]))
	switch lay {
	case "1+2", "2+1":
		return 2, 2
	case "1+3", "3+1":
		return 2, 3
	}
	if parts := strings.Split(lay, "x"); len(parts) == 2 {
		r, er := strconv.Atoi(strings.TrimSpace(parts[0]))
		c, ec := strconv.Atoi(strings.TrimSpace(parts[1]))
		if er == nil && ec == nil && r > 0 && c > 0 {
			return r, c
		}
	}
	cols := 2
	if c, err := strconv.Atoi(strings.TrimSpace(opts["cols"])); err == nil && c >= 1 {
		cols = c
	}
	rows, curCol := 1, 0
	for _, p := range panels {
		span := 1
		if sp, err := strconv.Atoi(strings.TrimSpace(p.Opts["span"])); err == nil && sp > 1 {
			span = sp
		}
		if span > cols {
			span = cols
		}
		if curCol+span > cols {
			rows++
			curCol = 0
		}
		curCol += span
	}
	return rows, cols
}

func compositeTargetSizeCm(opts map[string]string, panels []emfPanelReq) (float64, float64) {
	wcm := 15.0
	if v, e := strconv.ParseFloat(opts["w"], 64); e == nil && v > 0 {
		wcm = v
	}
	nrows, ncols := estimateCompositeRows(opts, panels)
	hcm := 6.4
	switch {
	case nrows <= 1 && ncols >= 3:
		hcm = 5.8
	case nrows <= 1:
		hcm = 6.5
	case nrows == 2 && ncols >= 4:
		hcm = 9.4
	case nrows == 2 && ncols == 3:
		hcm = 10.0
	case nrows == 2:
		hcm = 11.2
	case nrows == 3:
		hcm = 13.6
	case nrows == 4:
		hcm = 15.0
	case nrows == 5:
		hcm = 16.4
	case nrows >= 8:
		hcm = 19.6
	default:
		hcm = 18.2
	}
	if strings.EqualFold(opts["legend"], "shared") {
		hcm += 0.6
	}
	if v, e := strconv.ParseFloat(opts["h"], 64); e == nil && v > 0 {
		hcm = v
	}
	return wcm, hcm
}

func writeSortedOptsHash(h interface{ Write([]byte) (int, error) }, opts map[string]string) {
	keys := make([]string, 0, len(opts))
	for k := range opts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(h, "%s=%s|", k, opts[k])
	}
}

// emfChartHash 依 CSV 原始位元組、排序後 opts、目標物理尺寸與繪圖器版本計算單圖快取識別鍵。
func emfChartHash(csvPath string, opts map[string]string, wcm, hcm float64) (string, error) {
	data, err := os.ReadFile(csvPath)
	if err != nil {
		return "", err
	}
	h := sha1.New()
	h.Write([]byte(emfPlotterVersion))
	h.Write([]byte{0})
	h.Write(data)
	h.Write([]byte{0})
	fmt.Fprintf(h, "%.4f:%.4f|", wcm, hcm)
	writeSortedOptsHash(h, opts)
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

// emfCompositeHash 依整體版面設定與各面板 CSV 及屬性計算複合多面板圖之快取識別鍵。
func emfCompositeHash(opts map[string]string, panels []emfPanelReq, wcm, hcm float64) (string, error) {
	h := sha1.New()
	h.Write([]byte(emfPlotterVersion))
	h.Write([]byte("|composite|"))
	fmt.Fprintf(h, "%.4f:%.4f|", wcm, hcm)
	writeSortedOptsHash(h, opts)
	for _, p := range panels {
		data, err := os.ReadFile(p.CSVPath)
		if err != nil {
			return "", err
		}
		h.Write([]byte{0})
		h.Write([]byte(p.Subcap))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
		writeSortedOptsHash(h, p.Opts)
	}
	return "c-" + hex.EncodeToString(h.Sum(nil))[:12], nil
}

// validateChartCSV 快速驗證 CSV 檔案存在且至少含表頭與一筆資料列（供 thesisgen check 使用，不啟動外部程序）。
func validateChartCSV(csvPath string) error {
	f, err := os.Open(csvPath)
	if err != nil {
		return err
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return fmt.Errorf("%s: %v", csvPath, err)
	}
	if len(rows) < 2 || len(rows[0]) < 2 {
		return fmt.Errorf("%s: need a header row and at least two columns", csvPath)
	}
	return nil
}

// emfChartAssets 批次以 Matplotlib 產生純向量 PDF->SVG（透過 stdin 執行，不落盤任何 .py 檔）再經 LibreOffice 轉存 EMF。
func emfChartAssets(reqs []emfChartReq, cache string) (map[string]*OleAsset, error) {
	out := map[string]*OleAsset{}
	if len(reqs) == 0 {
		return out, nil
	}
	dir := filepath.Join(cache, "emf")
	os.MkdirAll(dir, 0o755)

	var todo []emfChartReq
	seen := map[string]emfChartReq{}
	for _, r := range reqs {
		if _, ok := seen[r.Key]; ok {
			continue
		}
		seen[r.Key] = r
		emfPath := filepath.Join(dir, r.Key+".emf")
		if b, err := os.ReadFile(emfPath); err == nil {
			if ew, eh, err := emfDimensionsPt(b); err == nil {
				wPt := r.Wcm * 72.0 / 2.54
				hPt := eh * (wPt / ew)
				if maxW := float64(textW) / 20.0; wPt > maxW {
					hPt = hPt * maxW / wPt
					wPt = maxW
				}
				out[r.Key] = &OleAsset{
					Img:     b,
					ImgExt:  "emf",
					W:       wPt,
					H:       hPt,
					PureEMF: true,
				}
				continue
			}
		}
		todo = append(todo, r)
	}

	if len(todo) > 0 {
		p2c, err := findPdftocairo()
		if err != nil {
			return nil, err
		}
		soffice, err := findSoffice()
		if err != nil {
			return nil, err
		}
		tmpDir, err := os.MkdirTemp("", "thesisgen-mpl")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(tmpDir)

		jobsPath := filepath.Join(tmpDir, "jobs.json")
		jb, err := json.Marshal(todo)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(jobsPath, jb, 0o644); err != nil {
			return nil, err
		}
		pdfDir := filepath.Join(tmpDir, "pdf")
		svgDir := filepath.Join(tmpDir, "svg")
		emfDir := filepath.Join(tmpDir, "emf")
		os.MkdirAll(pdfDir, 0o755)
		os.MkdirAll(svgDir, 0o755)
		os.MkdirAll(emfDir, 0o755)

		cmd := exec.Command("python", "-", jobsPath, pdfDir)
		cmd.Stdin = strings.NewReader(pyMplScript)
		cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8")
		if msg, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("matplotlib PDF rendering failed: %v\n%s", err, msg)
		}

		var svgs []string
		for _, r := range todo {
			pp := filepath.Join(pdfDir, r.Key+".pdf")
			if _, err := os.Stat(pp); err != nil {
				return nil, fmt.Errorf("expected PDF not produced for chart %s", r.Key)
			}
			sp := filepath.Join(svgDir, r.Key+".svg")
			p2cCmd := exec.Command(p2c, "-svg", absPath(pp), absPath(sp))
			if msg, err := p2cCmd.CombinedOutput(); err != nil {
				return nil, fmt.Errorf("pdftocairo -svg failed for %s: %v\n%s", r.Key, err, msg)
			}
			if err := sanitizeSVGForLibreOffice(sp, 17.5); err != nil {
				return nil, fmt.Errorf("sanitize SVG failed for %s: %v", r.Key, err)
			}
			svgs = append(svgs, sp)
		}
		if err := svgToEMF(soffice, svgs, emfDir); err != nil {
			return nil, err
		}
		for _, r := range todo {
			ep := filepath.Join(emfDir, r.Key+".emf")
			b, err := os.ReadFile(ep)
			if err != nil {
				return nil, fmt.Errorf("converted EMF missing for chart %s: %v", r.Key, err)
			}
			ew, eh, err := emfDimensionsPt(b)
			if err != nil {
				return nil, fmt.Errorf("invalid converted EMF for %s: %v", r.Key, err)
			}
			os.WriteFile(filepath.Join(dir, r.Key+".emf"), b, 0o644)
			wPt := r.Wcm * 72.0 / 2.54
			hPt := eh * (wPt / ew)
			if maxW := float64(textW) / 20.0; wPt > maxW {
				hPt = hPt * maxW / wPt
				wPt = maxW
			}
			out[r.Key] = &OleAsset{
				Img:     b,
				ImgExt:  "emf",
				W:       wPt,
				H:       hPt,
				PureEMF: true,
			}
		}
	}
	return out, nil
}

//go:embed embed/plot_emf.py
var pyMplScript string
