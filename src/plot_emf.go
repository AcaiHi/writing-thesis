package main

import (
	"crypto/sha1"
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

const pyMplScript = `
import csv
import json
import math
import os
import re
import sys
import warnings

import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
import matplotlib.font_manager as fm
import matplotlib.ticker as mticker
from matplotlib.collections import LineCollection
from matplotlib.patches import Rectangle, Polygon, Patch
from matplotlib.lines import Line2D
import numpy as np
from scipy import stats

warnings.filterwarnings("ignore", message="Glyph .* missing from font")

# 註冊 Windows 系統字型：西文 Times New Roman、中文標楷體 (DFKai-SB)
for fpath in [
    r"C:\Windows\Fonts\times.ttf",
    r"C:\Windows\Fonts\timesi.ttf",
    r"C:\Windows\Fonts\timesbd.ttf",
    r"C:\Windows\Fonts\timesbi.ttf",
    r"C:\Windows\Fonts\kaiu.ttf",
]:
    if os.path.exists(fpath):
        try:
            fm.fontManager.addfont(fpath)
        except Exception:
            pass

plt.rcParams.update({
    "font.family": ["Times New Roman", "DFKai-SB"],
    "mathtext.fontset": "stix",
    "axes.unicode_minus": False,
    "pdf.fonttype": 42,
    "axes.edgecolor": "#1A1A1A",
    "axes.linewidth": 0.75,
})

# ---------- 色彩預混、主題色系與幾何裁切工具 ----------

def hex_to_rgb01(h):
    h = h.strip().lstrip("#")
    return tuple(int(h[i:i+2], 16) / 255.0 for i in (0, 2, 4))

def rgb01_to_hex(rgb):
    r, g, b = [max(0, min(255, int(round(v * 255)))) for v in rgb]
    return f"#{r:02X}{g:02X}{b:02X}"

def blend_hex(fg, alpha, bg="#FFFFFF"):
    fr, fg_c, fb = hex_to_rgb01(fg)
    br, bg_c, bb = hex_to_rgb01(bg)
    return rgb01_to_hex((
        br * (1.0 - alpha) + fr * alpha,
        bg_c * (1.0 - alpha) + fg_c * alpha,
        bb * (1.0 - alpha) + fb * alpha,
    ))

DASHES = ["-", "--", (0, (5.5, 2.2)), (0, (3.0, 1.5)), "-.", (0, (6.0, 2.0, 1.4, 2.0))]
MARKERS = ["o", "s", "^", "D", "X", "P"]
HATCHES = ["", "///", "\\\\\\", "xxx", "---", "..."]

THEMES = {
    "classic": {
        "colors": ["#B2182B", "#1F3A5F", "#2A9D8F", "#D99B26", "#2C6FAC", "#6D4C7D"],
        "tints": ["#F6DDDF", "#DCE6F2", "#DDF0ED", "#FBF0D9", "#E6F0FA", "#EFEAF2"],
        "borders": ["#7A101D", "#1F3A5F", "#1D6F65", "#9A6F12", "#2C6FAC", "#6D4C7D"],
        "text_colors": ["#B2182B", "#1F3A5F", "#1D6F65", "#9A6F12", "#2C6FAC", "#6D4C7D"],
        "grid_col": "#D9DFE4",
        "spine_col": "#1A1A1A",
        "frame_def": "box",
        "tick_dir": "in",
        "cmap": "YlOrRd",
        "is_bw": False,
    },
    "bw": {
        "colors": ["#111111", "#3D3D3D", "#616161", "#858585", "#242424", "#4F4F4F"],
        "tints": ["#222222", "#FFFFFF", "#E6E6E6", "#FFFFFF", "#D4D4D4", "#FFFFFF"],
        "borders": ["#111111", "#111111", "#1A1A1A", "#1A1A1A", "#222222", "#222222"],
        "text_colors": ["#111111", "#111111", "#222222", "#333333", "#111111", "#444444"],
        "grid_col": "#D8D8D8",
        "spine_col": "#111111",
        "frame_def": "box",
        "tick_dir": "in",
        "cmap": "Greys",
        "is_bw": True,
    },
    "nature": {
        "colors": ["#E64B35", "#4DBBD5", "#00A087", "#3C5488", "#F39B7F", "#8491B4"],
        "tints": ["#F9D7D2", "#D8F0F6", "#C7EAE4", "#D4D9E5", "#FCE9E3", "#E4E7EF"],
        "borders": ["#B53322", "#2C8AA0", "#007360", "#28395C", "#C56D51", "#5A6685"],
        "text_colors": ["#B53322", "#2C8AA0", "#007360", "#28395C", "#B85C3F", "#5A6685"],
        "grid_col": "#E6E9ED",
        "spine_col": "#222222",
        "frame_def": "l",
        "tick_dir": "out",
        "cmap": "YlGnBu",
        "is_bw": False,
    },
    "science": {
        "colors": ["#3B4992", "#EE0000", "#008B45", "#631879", "#008280", "#BB0021"],
        "tints": ["#D6DAF0", "#FCD4D4", "#CBE8D9", "#DFCDE6", "#CCE6E5", "#F3CCD2"],
        "borders": ["#263063", "#B20000", "#006130", "#451054", "#005958", "#880018"],
        "text_colors": ["#263063", "#B20000", "#006130", "#451054", "#005958", "#880018"],
        "grid_col": "#DDE2E7",
        "spine_col": "#1A1A1A",
        "frame_def": "box",
        "tick_dir": "in",
        "cmap": "Blues",
        "is_bw": False,
    },
    "ieee": {
        "colors": ["#0072BD", "#D95319", "#EDB120", "#7E2F8E", "#77AC30", "#A2142F"],
        "tints": ["#CCE3F2", "#F7DDD1", "#FBEFD2", "#E5D5E8", "#E4EED6", "#ECD0D5"],
        "borders": ["#005187", "#A33B0E", "#B5840E", "#5A2066", "#557D20", "#750D20"],
        "text_colors": ["#005187", "#A33B0E", "#9C7108", "#5A2066", "#557D20", "#750D20"],
        "grid_col": "#D6DCE2",
        "spine_col": "#1A1A1A",
        "frame_def": "box",
        "tick_dir": "in",
        "cmap": "viridis",
        "is_bw": False,
    },
    "okabe": {
        "colors": ["#D55E00", "#0072B2", "#009E73", "#CC79A7", "#E69F00", "#56B4E9"],
        "tints": ["#F7DFCC", "#CCE3F0", "#CCECE3", "#F5E4ED", "#FAECCC", "#DDF0FB"],
        "borders": ["#9E4500", "#00507E", "#006E50", "#994D77", "#AD7600", "#2C82B5"],
        "text_colors": ["#9E4500", "#00507E", "#006E50", "#994D77", "#9E6B00", "#2C82B5"],
        "grid_col": "#DCE1E6",
        "spine_col": "#1A1A1A",
        "frame_def": "box",
        "tick_dir": "in",
        "cmap": "cividis",
        "is_bw": False,
    },
    "nord": {
        "colors": ["#BF616A", "#5E81AC", "#88B06B", "#D08770", "#5AA9BC", "#A47EAD"],
        "tints": ["#F2DFE1", "#DFE6EE", "#E7EFE1", "#F6E7E2", "#DEEEF2", "#EDE5EF"],
        "borders": ["#914149", "#425C7D", "#608247", "#A15F4A", "#3B7A8A", "#795682"],
        "text_colors": ["#914149", "#425C7D", "#608247", "#A15F4A", "#3B7A8A", "#795682"],
        "grid_col": "#E5E9F0",
        "spine_col": "#2E3440",
        "frame_def": "l",
        "tick_dir": "out",
        "cmap": "PuBuGn",
        "is_bw": False,
    },
    "ocean": {
        "colors": ["#0F766E", "#2563EB", "#D97706", "#7C3AED", "#475569", "#0891B2"],
        "tints": ["#D5EFEA", "#DBEAFE", "#FEF3C7", "#EDE9FE", "#E2E8F0", "#CFFAFE"],
        "borders": ["#115E59", "#1D4ED8", "#B45309", "#6D28D9", "#334155", "#0E7490"],
        "text_colors": ["#115E59", "#1D4ED8", "#B45309", "#6D28D9", "#334155", "#0E7490"],
        "grid_col": "#EAEEF4",
        "spine_col": "#334155",
        "frame_def": "l",
        "tick_dir": "out",
        "cmap": "YlGnBu",
        "is_bw": False,
    },
    "editorial": {
        "colors": ["#1D4ED8", "#059669", "#7C3AED", "#F59E0B", "#0284C7", "#475569"],
        "tints": ["#DBEAFE", "#D1FAE5", "#EDE9FE", "#FEF3C7", "#E0F2FE", "#E2E8F0"],
        "borders": ["#1E40AF", "#047857", "#6D28D9", "#D97706", "#0369A1", "#334155"],
        "text_colors": ["#1E40AF", "#047857", "#6D28D9", "#B45309", "#0369A1", "#334155"],
        "face_col": "#FFFFFF",
        "grid_col": "#E2E7EE",
        "grid_lw": 0.52,
        "spine_col": "#1A1A1A",
        "tick_text_col": "#111111",
        "frame_def": "box",
        "tick_dir": "in",
        "cmap": "Blues",
        "is_bw": False,
        "solid_lines": True,
        "hgrid_only": False,
    },
}

_THEME_ALIAS = {
    "crimson": "classic", "academic": "classic", "default": "classic",
    "mono": "bw", "grayscale": "bw", "greyscale": "bw", "print": "bw",
    "npg": "nature", "aaas": "science",
    "okabe-ito": "okabe", "okabe_ito": "okabe", "cb": "okabe",
    "minimal": "nord",
    "modern": "ocean", "slate": "ocean", "teal": "ocean",
    "clean": "editorial",
}

def get_theme(opts):
    key = (opts.get("theme") or "classic").strip().lower()
    key = _THEME_ALIAS.get(key, key)
    base = dict(THEMES.get(key, THEMES["classic"]))
    frame_opt = (opts.get("frame") or "").strip().lower()
    if frame_opt in ("box", "l", "open"):
        base["frame"] = "l" if frame_opt == "open" else frame_opt
    else:
        base["frame"] = base["frame_def"]
    if opts.get("hatches") == "1" or opts.get("pattern") == "1":
        base["use_hatches"] = True
    elif opts.get("hatches") == "0":
        base["use_hatches"] = False
    else:
        base["use_hatches"] = bool(base["is_bw"])
    return base

# Liang-Barsky 線段與矩形精準裁切，避免 LibreOffice 忽略 SVG <clipPath>
def clip_segment(x0, y0, x1, y1, xmin, xmax, ymin, ymax):
    if not (math.isfinite(x0) and math.isfinite(y0) and math.isfinite(x1) and math.isfinite(y1)):
        return None
    dx, dy = x1 - x0, y1 - y0
    t0, t1 = 0.0, 1.0
    for p, q in ((-dx, x0 - xmin), (dx, xmax - x0), (-dy, y0 - ymin), (dy, ymax - y0)):
        if abs(p) < 1e-15:
            if q < 0:
                return None
        else:
            r = q / p
            if p < 0:
                if r > t1:
                    return None
                if r > t0:
                    t0 = r
            else:
                if r < t0:
                    return None
                if r < t1:
                    t1 = r
    return (x0 + t0 * dx, y0 + t0 * dy, x0 + t1 * dx, y0 + t1 * dy)

def clip_polyline_rect(xs, ys, xmin, xmax, ymin, ymax):
    ox, oy = [], []
    last_end = None
    for i in range(len(xs) - 1):
        seg = clip_segment(float(xs[i]), float(ys[i]), float(xs[i + 1]), float(ys[i + 1]), xmin, xmax, ymin, ymax)
        if seg is None:
            if last_end is not None:
                ox.append(np.nan)
                oy.append(np.nan)
                last_end = None
            continue
        cx0, cy0, cx1, cy1 = seg
        if last_end is None or abs(cx0 - last_end[0]) > 1e-9 or abs(cy0 - last_end[1]) > 1e-9:
            if ox and not math.isnan(ox[-1]):
                ox.append(np.nan)
                oy.append(np.nan)
            ox.extend([cx0, cx1])
            oy.extend([cy0, cy1])
        else:
            ox.append(cx1)
            oy.append(cy1)
        last_end = (cx1, cy1)
    return np.array(ox, dtype=float), np.array(oy, dtype=float)

# Sutherland-Hodgman 多邊形與矩形裁切
def _clip_edge(pts, inside_fn, intersect_fn):
    if not pts:
        return []
    out = []
    prev = pts[-1]
    prev_in = inside_fn(prev)
    for cur in pts:
        cur_in = inside_fn(cur)
        if cur_in:
            if not prev_in:
                out.append(intersect_fn(prev, cur))
            out.append(cur)
        elif prev_in:
            out.append(intersect_fn(prev, cur))
        prev, prev_in = cur, cur_in
    return out

def _lerp_x(a, b, xv):
    dx = b[0] - a[0]
    t = 0.0 if abs(dx) < 1e-15 else (xv - a[0]) / dx
    return (xv, a[1] + t * (b[1] - a[1]))

def _lerp_y(a, b, yv):
    dy = b[1] - a[1]
    t = 0.0 if abs(dy) < 1e-15 else (yv - a[1]) / dy
    return (a[0] + t * (b[0] - a[0]), yv)

def clip_polygon_rect(pts, xmin, xmax, ymin, ymax):
    res = list(pts)
    res = _clip_edge(res, lambda p: p[0] >= xmin - 1e-12, lambda a, b: _lerp_x(a, b, xmin))
    res = _clip_edge(res, lambda p: p[0] <= xmax + 1e-12, lambda a, b: _lerp_x(a, b, xmax))
    res = _clip_edge(res, lambda p: p[1] >= ymin - 1e-12, lambda a, b: _lerp_y(a, b, ymin))
    res = _clip_edge(res, lambda p: p[1] <= ymax + 1e-12, lambda a, b: _lerp_y(a, b, ymax))
    return res

def clip_band_polygon(xs, y_lo, y_hi, xmin, xmax, ymin, ymax):
    pts = [(float(x), float(l)) for x, l in zip(xs, y_lo) if math.isfinite(x) and math.isfinite(l)]
    pts += [(float(x), float(h)) for x, h in zip(xs[::-1], y_hi[::-1]) if math.isfinite(x) and math.isfinite(h)]
    if len(pts) < 3:
        return []
    return clip_polygon_rect(pts, xmin, xmax, ymin, ymax)

# 純向量幾何網紋（完全不產生 SVG <pattern> 與 <clipPath>，且始終維持視覺正 45 度角）
def register_hatch(ax, x0, y0, x1, y1, pat, col, lw=0.55, zorder=3.4):
    if not pat:
        return
    fig = ax.get_figure()
    if not hasattr(fig, "_wu_hatches"):
        fig._wu_hatches = []
    fig._wu_hatches.append((ax, float(min(x0, x1)), float(min(y0, y1)), float(max(x0, x1)), float(max(y0, y1)), pat, col, lw, zorder))

def finalize_deferred_hatches(fig):
    items = getattr(fig, "_wu_hatches", None)
    if not items:
        return
    for (ax, x0, y0, x1, y1, pat, col, lw, zorder) in items:
        bbox = ax.get_window_extent()
        w_pt = max(bbox.width * 72.0 / fig.dpi, 1.0)
        h_pt = max(bbox.height * 72.0 / fig.dpi, 1.0)
        xl0, xl1 = ax.get_xlim()
        yl0, yl1 = ax.get_ylim()
        dx_ax = xl1 - xl0 if abs(xl1 - xl0) > 1e-12 else 1.0
        dy_ax = yl1 - yl0 if abs(yl1 - yl0) > 1e-12 else 1.0

        def to_pt(x, y):
            return ((x - xl0) / dx_ax * w_pt, (y - yl0) / dy_ax * h_pt)

        def to_data(px, py):
            return (xl0 + px / w_pt * dx_ax, yl0 + py / h_pt * dy_ax)

        p0x, p0y = to_pt(x0, y0)
        p1x, p1y = to_pt(x1, y1)
        rx0, rx1 = min(p0x, p1x), max(p0x, p1x)
        ry0, ry1 = min(p0y, p1y), max(p0y, p1y)
        pad = 0.55
        if rx1 - rx0 <= 2.2 * pad or ry1 - ry0 <= 2.2 * pad:
            continue
        rx0 += pad; rx1 -= pad; ry0 += pad; ry1 -= pad

        if pat == "...":
            step = 4.6
            xs_pt, ys_pt = [], []
            row_i = 0
            py = ry0 + 1.4
            while py <= ry1 - 1.2:
                px = rx0 + 1.4 + (step * 0.5 if row_i % 2 else 0.0)
                while px <= rx1 - 1.2:
                    dx, dy = to_data(px, py)
                    xs_pt.append(dx)
                    ys_pt.append(dy)
                    px += step
                py += step * 0.85
                row_i += 1
            if xs_pt:
                ax.scatter(xs_pt, ys_pt, s=2.2, color=col, edgecolors="none", clip_on=False, zorder=zorder)
            continue

        segs_pt = []
        step = 4.5
        if "/" in pat:
            # px - py = c
            c0, c1 = rx0 - ry1, rx1 - ry0
            c = math.floor(c0 / step) * step
            while c <= c1 + 1e-6:
                s = clip_segment(rx0 - 2.0, rx0 - 2.0 - c, rx1 + 2.0, rx1 + 2.0 - c, rx0, rx1, ry0, ry1)
                if s is not None:
                    segs_pt.append(s)
                c += step
        if "\\" in pat:
            # px + py = c
            c0, c1 = rx0 + ry0, rx1 + ry1
            c = math.floor(c0 / step) * step
            while c <= c1 + 1e-6:
                s = clip_segment(rx0 - 2.0, c - (rx0 - 2.0), rx1 + 2.0, c - (rx1 + 2.0), rx0, rx1, ry0, ry1)
                if s is not None:
                    segs_pt.append(s)
                c += step
        if "x" in pat:
            c0, c1 = rx0 - ry1, rx1 - ry0
            c = math.floor(c0 / (step * 1.15)) * (step * 1.15)
            while c <= c1 + 1e-6:
                s = clip_segment(rx0 - 2.0, rx0 - 2.0 - c, rx1 + 2.0, rx1 + 2.0 - c, rx0, rx1, ry0, ry1)
                if s is not None:
                    segs_pt.append(s)
                c += step * 1.15
            c0, c1 = rx0 + ry0, rx1 + ry1
            c = math.floor(c0 / (step * 1.15)) * (step * 1.15)
            while c <= c1 + 1e-6:
                s = clip_segment(rx0 - 2.0, c - (rx0 - 2.0), rx1 + 2.0, c - (rx1 + 2.0), rx0, rx1, ry0, ry1)
                if s is not None:
                    segs_pt.append(s)
                c += step * 1.15
        if "-" in pat:
            py = ry0 + 2.0
            while py <= ry1 - 1.5:
                segs_pt.append((rx0, py, rx1, py))
                py += step * 0.9
        if "|" in pat:
            px = rx0 + 2.0
            while px <= rx1 - 1.5:
                segs_pt.append((px, ry0, px, ry1))
                px += step * 0.9

        if segs_pt:
            data_segs = [[to_data(a, b), to_data(c, d)] for (a, b, c, d) in segs_pt]
            lc = LineCollection(data_segs, colors=col, linewidths=lw, capstyle="butt", clip_on=False, zorder=zorder)
            ax.add_collection(lc)
        ax.set_xlim(xl0, xl1)
        ax.set_ylim(yl0, yl1)

# ---------- 文字、CSV 與共用軸設定 ----------

_LATEX_MAP = {
    r"\tau": "τ", r"\alpha": "α", r"\beta": "β", r"\gamma": "γ", r"\delta": "δ",
    r"\Delta": "Δ", r"\epsilon": "ε", r"\varepsilon": "ε", r"\sigma": "σ",
    r"\Sigma": "Σ", r"\mu": "μ", r"\lambda": "λ", r"\theta": "θ", r"\omega": "ω",
    r"\pm": "±", r"\leq": "≤", r"\le": "≤", r"\geq": "≥", r"\ge": "≥",
    r"\neq": "≠", r"\ne": "≠", r"\approx": "≈", r"\times": "×", r"\cdot": "·",
    r"\infty": "∞", r"\to": "→", r"\rightarrow": "→",
}
_SUP_DIGITS = str.maketrans("0123456789+-=()", "⁰¹²³⁴⁵⁶⁷⁸⁹⁺⁻⁼⁽⁾")

def has_cjk(s):
    return any("\u4e00" <= c <= "\u9fff" or "\u3400" <= c <= "\u4dbf" or "\uf900" <= c <= "\ufaff" for c in s)

def clean_label(s):
    if not s:
        return ""
    if not has_cjk(s):
        return s
    def conv_math(m):
        inner = m.group(1)
        for k, v in _LATEX_MAP.items():
            inner = inner.replace(k, v)
        inner = re.sub(r"\\text\{([^}]*)\}", r"\1", inner)
        # Times New Roman / 標楷體缺少 Unicode U+2080..2089 下標字形，簡潔轉為一般字元避免缺字
        inner = re.sub(r"_\{([^}]*)\}", lambda g: g.group(1) if len(g.group(1)) <= 2 else "_" + g.group(1), inner)
        inner = re.sub(r"_([0-9a-zA-Z])", r"\1", inner)
        inner = re.sub(r"\^\{([^}]*)\}", lambda g: g.group(1).translate(_SUP_DIGITS), inner)
        inner = re.sub(r"\^([0-9])", lambda g: g.group(1).translate(_SUP_DIGITS), inner)
        return inner.replace("{", "").replace("}", "")
    return re.sub(r"\$([^$]+)\$", conv_math, s)

def read_csv_rows(path):
    with open(path, "r", encoding="utf-8-sig", newline="") as f:
        rows = [r for r in csv.reader(f) if any(c.strip() for c in r)]
    return rows

def try_float(v):
    try:
        return float(str(v).strip())
    except Exception:
        return None

def parse_series_with_err(rows):
    headers = [h.strip() for h in rows[0]]
    data_rows = rows[1:]
    x_raw = [r[0].strip() if len(r) > 0 else "" for r in data_rows]
    x_nums = [try_float(x) for x in x_raw]
    x_is_num = all(v is not None for v in x_nums)
    x_vals = np.array(x_nums, dtype=float) if x_is_num else np.arange(len(data_rows), dtype=float)

    series = []
    c = 1
    while c < len(headers):
        name = headers[c]
        y = np.array([try_float(r[c]) if c < len(r) else np.nan for r in data_rows], dtype=float)
        err_lo = None
        err_hi = None
        step = 1
        if c + 1 < len(headers):
            nh = headers[c + 1]
            if nh.startswith("±") or nh.endswith("_err"):
                ev = np.array([abs(try_float(r[c + 1]) or 0.0) if c + 1 < len(r) else 0.0 for r in data_rows], dtype=float)
                err_lo, err_hi = ev, ev
                step = 2
            elif nh.endswith("_plus") or nh.endswith("_hi"):
                ep = np.array([abs(try_float(r[c + 1]) or 0.0) if c + 1 < len(r) else 0.0 for r in data_rows], dtype=float)
                err_hi = ep
                step = 2
                if c + 2 < len(headers) and (headers[c + 2].endswith("_minus") or headers[c + 2].endswith("_lo")):
                    em = np.array([abs(try_float(r[c + 2]) or 0.0) if c + 2 < len(r) else 0.0 for r in data_rows], dtype=float)
                    err_lo = em
                    step = 3
                else:
                    err_lo = ep
        series.append({"name": name, "y": y, "err_lo": err_lo, "err_hi": err_hi})
        c += step
    return x_raw, x_vals, x_is_num, series

def apply_pub_axes(ax, opts, theme, panel=False, grid_x=True, grid_y=True):
    fs_tick = 8.0 if panel else 9.0
    is_open = (theme["frame"] == "l")
    tdir = theme["tick_dir"]
    sc = theme["spine_col"]
    tc = theme.get("tick_text_col", sc)
    fcol = theme.get("face_col", "white")
    ax.set_facecolor(fcol)
    for sp in ("top", "right", "bottom", "left"):
        vis = (sp in ("bottom", "left")) if is_open else True
        ax.spines[sp].set_visible(vis)
        ax.spines[sp].set_color("#CBD5E1" if (fcol != "white" and sp == "left") else sc)
        ax.spines[sp].set_linewidth(0.60 if (fcol != "white" and sp == "left") else 0.72)
    ax.tick_params(axis="both", which="major", direction=tdir,
                   top=(not is_open), right=(not is_open),
                   length=2.8 if fcol != "white" else (3.2 if is_open else 3.5),
                   width=0.62, color=sc, labelcolor=tc, labelsize=fs_tick, pad=3.0)
    ax.tick_params(axis="both", which="minor", direction=tdir,
                   top=(not is_open), right=(not is_open),
                   length=1.5 if is_open else 1.8, width=0.45, color=sc)
    if opts.get("ylog") == "1":
        ax.set_yscale("log")
    else:
        ax.yaxis.set_minor_locator(mticker.AutoMinorLocator(2))
    gcol = theme["grid_col"]
    glw = float(theme.get("grid_lw", 0.45 if is_open else 0.5))
    if grid_x:
        ax.xaxis.grid(True, which="major", color=gcol, linestyle="-" if is_open else "--", linewidth=glw, zorder=0)
    if grid_y:
        ax.yaxis.grid(True, which="major", color=gcol, linestyle="-" if is_open else "--", linewidth=glw, zorder=0)
    ax.set_axisbelow(True)

def apply_axis_labels(ax, opts, panel=False, y2label="", y2col="#1D6F65"):
    fs_title = 9.0 if panel else 10.0
    xl = clean_label(opts.get("xlabel", ""))
    yl = clean_label(opts.get("ylabel", ""))
    if xl:
        ax.set_xlabel(xl, fontsize=fs_title, color="#1A1A1A", labelpad=3.0 if panel else 4.2)
    if yl:
        ax.set_ylabel(yl, fontsize=fs_title, color="#1A1A1A", labelpad=3.2 if panel else 5.0)
    if y2label:
        ax.set_ylabel(clean_label(y2label), fontsize=fs_title, color=y2col, labelpad=4.0)

def format_num_ticks(ax, axis="y", ratio_mode=False, pct_mode=False):
    ax_obj = ax.yaxis if axis == "y" else ax.xaxis
    lo, hi = (ax.get_ylim() if axis == "y" else ax.get_xlim())
    if axis == "y" and ax.get_yscale() == "log":
        return
    def fmt_fn(val, _pos):
        if pct_mode and axis == "y":
            return f"{int(round(val))}%"
        if ratio_mode and axis == "y":
            span_r = abs(hi - lo)
            if span_r <= 0.06:
                return f"{val:.3f}"
            if span_r <= 0.85:
                return f"{val:.2f}"
            return f"{val:.1f}"
        if abs(val) < 1e-12:
            return "0"
        span = abs(hi - lo)
        if span >= 20 or abs(val - round(val)) < 1e-6:
            return f"{int(round(val)):,}"
        if span >= 2:
            return f"{val:,.1f}".rstrip("0").rstrip(".")
        return f"{val:,.2f}".rstrip("0").rstrip(".")
    ax_obj.set_major_formatter(mticker.FuncFormatter(fmt_fn))

def place_legend(ax, handles, labels, mode, panel=False):
    if not handles or mode in ("none", "0", "shared"):
        return False
    fs_leg = 7.4 if panel else 8.5
    if mode == "top":
        if panel:
            leg_p = ax.legend(handles, labels, loc="lower center", bbox_to_anchor=(0.5, 1.03),
                              ncol=min(len(labels), 3), frameon=True, fancybox=False, framealpha=1.0,
                              facecolor="#FFFFFF", edgecolor="#1A1A1A", fontsize=fs_leg,
                              handlelength=2.5, columnspacing=0.9, borderpad=0.28)
            leg_p.get_frame().set_linewidth(0.60)
        else:
            leg_s = ax.get_figure().legend(handles, labels, loc="outside upper center",
                                           ncol=min(len(labels), 5), frameon=True, fancybox=False, framealpha=1.0,
                                           facecolor="#FFFFFF", edgecolor="#1A1A1A", fontsize=fs_leg,
                                           handlelength=2.7, columnspacing=1.2, borderpad=0.34)
            leg_s.get_frame().set_linewidth(0.65)
        return False
    loc_map = {"tl": "upper left", "bl": "lower left", "br": "lower right", "tr": "upper right"}
    loc = loc_map.get(mode, "upper right")
    leg = ax.legend(handles, labels, loc=loc, frameon=True, fancybox=False, framealpha=1.0,
                    facecolor="#FFFFFF", edgecolor="#8C8C8C", fontsize=fs_leg,
                    handlelength=1.8, borderpad=0.28, labelspacing=0.20)
    leg.get_frame().set_linewidth(0.55)
    leg.set_zorder(10)
    return loc == "upper right"

def pick_inset_box(x_vals, series_list, has_tr_legend=True):
    candidates = [
        [0.46, 0.47, 0.48, 0.21],
        [0.45, 0.44, 0.49, 0.23],
        [0.44, 0.36, 0.50, 0.24],
        [0.16, 0.17, 0.45, 0.24],
    ]
    if not has_tr_legend:
        candidates = [[0.44, 0.54, 0.50, 0.34]] + candidates
    xmin, xmax = float(np.nanmin(x_vals)), float(np.nanmax(x_vals))
    ys_all = np.concatenate([s["y"] for s in series_list])
    ymin, ymax = float(np.nanmin(ys_all)), float(np.nanmax(ys_all))
    xr = max(xmax - xmin, 1e-9)
    yr = max(ymax - ymin, 1e-9)
    dense_x = np.linspace(xmin, xmax, 100)

    best_box = candidates[0]
    best_score = 1e18
    for idx, box in enumerate(candidates):
        bx0, by0, bw, bh = box
        bx1, by1 = bx0 + bw, by0 + bh
        score = idx * 0.05
        if has_tr_legend and bx1 > 0.58 and by1 > 0.67:
            score += 90.0
        for s in series_list:
            dense_y = np.interp(dense_x, x_vals, s["y"])
            nx = (dense_x - xmin) / xr
            ny = (dense_y - ymin) / yr
            # 包含子窗左側與下方刻度字空間（特別保護底緣刻度不撞曲線）
            inside = np.sum((nx >= bx0 - 0.11) & (nx <= bx1 + 0.02) & (ny >= by0 - 0.12) & (ny <= by1 + 0.02))
            score += float(inside)
        if score < best_score:
            best_score = score
            best_box = box
    return best_box

def register_inset_connectors(ax, ix0, ix1, iy0, iy1, box):
    fig = ax.get_figure()
    if not hasattr(fig, "_wu_insets"):
        fig._wu_insets = []
    fig._wu_insets.append((ax, ix0, ix1, iy0, iy1, box))

def finalize_inset_connectors(fig):
    items = getattr(fig, "_wu_insets", None)
    if not items:
        return
    for (ax, ix0, ix1, iy0, iy1, box) in items:
        xlim0, xlim1 = ax.get_xlim()
        ylim0, ylim1 = ax.get_ylim()
        xr = max(xlim1 - xlim0, 1e-9)
        if ax.get_yscale() == "log":
            l0, l1 = math.log10(max(ylim0, 1e-12)), math.log10(max(ylim1, 1e-12))
            ly0, ly1 = math.log10(max(iy0, 1e-12)), math.log10(max(iy1, 1e-12))
            zy0 = (ly0 - l0) / max(l1 - l0, 1e-9)
            zy1 = (ly1 - l0) / max(l1 - l0, 1e-9)
        else:
            yr = max(ylim1 - ylim0, 1e-9)
            zy0 = (iy0 - ylim0) / yr
            zy1 = (iy1 - ylim0) / yr
        zx0 = (ix0 - xlim0) / xr
        zx1 = (ix1 - xlim0) / xr
        bx0, by0, bw, bh = box
        bx1, by1 = bx0 + bw, by0 + bh

        # 畫被放大的區域外框（於資料/軸百分比座標，不依賴 clipPath）
        rect_pts = [(max(0.0, zx0), max(0.0, zy0)), (min(1.0, zx1), min(1.0, zy1))]
        rw = rect_pts[1][0] - rect_pts[0][0]
        rh = rect_pts[1][1] - rect_pts[0][1]
        if rw > 0 and rh > 0:
            ax.add_patch(Rectangle(rect_pts[0], rw, rh, transform=ax.transAxes,
                                   fill=False, edgecolor="#666666", linewidth=0.65,
                                   linestyle="-", clip_on=False, zorder=6))
        if by0 >= zy1 - 0.02:
            pairs = [((zx0, zy1), (bx0, by0)), ((zx1, zy1), (bx1, by0))]
        elif by1 <= zy0 + 0.02:
            pairs = [((zx0, zy0), (bx0, by1)), ((zx1, zy0), (bx1, by1))]
        else:
            pairs = [((zx0, zy0), (bx1, by0)), ((zx0, zy1), (bx1, by1))]
        for pA, pB in pairs:
            ax.plot([pA[0], pB[0]], [pA[1], pB[1]], transform=ax.transAxes,
                    color="#666666", linestyle="--", linewidth=0.55, clip_on=False, zorder=6)

# ---------- 13 大圖表繪製函式 ----------

def render_line_or_band(ax, rows, opts, theme, panel=False, is_band=False):
    x_raw, x_vals, x_is_num, series = parse_series_with_err(rows)
    is_trellis = (opts.get("_trellis") == "1")
    is_ypct = (opts.get("y_pct") == "1")
    gx_on = not bool(theme.get("hgrid_only"))
    apply_pub_axes(ax, opts, theme, panel=panel, grid_x=gx_on, grid_y=True)
    cols = theme["colors"]
    n = len(x_vals)
    def_stride = 1 if (not x_is_num and n <= 20) else max(1, math.ceil(n / 11.0))
    stride = int(opts["stride"]) if opts.get("stride", "").isdigit() and int(opts["stride"]) > 0 else def_stride
    mark_idx = list(range(0, n, stride))
    if (n - 1) not in mark_idx:
        mark_idx.append(n - 1)

    xmin_opt = try_float(opts.get("xmin", ""))
    xmax_opt = try_float(opts.get("xmax", ""))
    ymin_opt = try_float(opts.get("ymin", ""))
    ymax_opt = try_float(opts.get("ymax", ""))
    if opts.get("yzero") == "1" and ymin_opt is None:
        ymin_opt = 0.0

    t_nrows = int(opts.get("_nrows", "1")) if opts.get("_nrows", "").isdigit() else 1
    t_ncols = int(opts.get("_ncols", "1")) if opts.get("_ncols", "").isdigit() else 1
    is_xlog = (x_is_num and opts.get("xlog") == "1" and np.all(x_vals > 0))
    is_yratio = (opts.get("y_ratio") == "1")
    if is_yratio and not opts.get("hline"):
        opts = dict(opts)
        opts["hline"] = "1.0"

    # 先計算最終 X/Y 界限，便於所有線段與色帶精確幾何預裁切
    if is_xlog:
        raw_x = x_vals.copy()
        r_xmin = xmin_opt if (xmin_opt is not None and xmin_opt > 0) else float(raw_x[0])
        r_xmax = xmax_opt if (xmax_opt is not None and xmax_opt > 0) else float(raw_x[-1])
        x_vals = np.log10(raw_x)
        u_min, u_max = math.log10(r_xmin), math.log10(r_xmax)
        pad_u = 0.045 * max(u_max - u_min, 0.5)
        x_lo, x_hi = u_min - pad_u, u_max + pad_u
        ax.set_xlim(x_lo, x_hi)
        if r_xmin <= 0.025:
            cand_ms = [0.01, 0.1, 1.0, 10.0, 300.0]
        elif r_xmin <= 0.5:
            cand_ms = [0.1, 1.0, 10.0, 60.0, 300.0]
        elif r_xmin <= 2.0:
            cand_ms = [1.0, 10.0, 60.0, 300.0]
        elif r_xmin >= 8.0:
            cand_ms = [10.0, 30.0, 60.0, 300.0]
        else:
            cand_ms = [6.0, 10.0, 30.0, 60.0, 300.0]
        ms_ticks = [mt for mt in cand_ms if r_xmin * 0.94 <= mt <= r_xmax * 1.06]
        if not ms_ticks:
            ms_ticks = [r_xmin, r_xmax]
        ax.set_xticks([math.log10(mt) for mt in ms_ticks])
        fs_xt = (6.0 if (is_trellis and t_ncols >= 4) else (6.9 if panel else 8.8))
        ax.set_xticklabels([f"{mt:g}s" for mt in ms_ticks], fontsize=fs_xt)
        ax.tick_params(axis="x", which="minor", bottom=False, top=False)
        if is_trellis:
            ax.tick_params(axis="x", which="major", pad=2.0, length=2.4)
        m_set = []
        for mt in ms_ticks:
            best_i = int(np.argmin(np.abs(raw_x - mt)))
            if abs(raw_x[best_i] - mt) / max(mt, 1e-9) <= 0.12 and best_i not in m_set:
                m_set.append(best_i)
        if m_set:
            mark_idx = sorted(m_set)
    elif x_is_num:
        x_lo = xmin_opt if xmin_opt is not None else float(x_vals[0])
        x_hi = xmax_opt if xmax_opt is not None else float(x_vals[-1])
        ax.set_xlim(x_lo, x_hi)
        ax.xaxis.set_minor_locator(mticker.AutoMinorLocator(2))
        format_num_ticks(ax, "x")
    else:
        x_lo, x_hi = -0.35, float(max(n - 1, 1)) + 0.35
        ax.set_xlim(x_lo, x_hi)
        ax.set_xticks(x_vals)
        fs_xt = (6.3 if (is_trellis and t_ncols >= 4) else (6.7 if n >= 6 else 7.5)) if panel else 8.8
        ax.set_xticklabels([clean_label(t) for t in x_raw], fontsize=fs_xt)
        ax.tick_params(axis="x", which="minor", bottom=False, top=False)
        if is_trellis:
            ax.tick_params(axis="x", which="major", pad=2.0, length=2.4)

    all_lo = [s["y"] - (s["err_lo"] if is_band and s["err_lo"] is not None else 0.0) for s in series]
    all_hi = [s["y"] + (s["err_hi"] if is_band and s["err_hi"] is not None else 0.0) for s in series]
    dmin = float(np.nanmin(np.concatenate(all_lo)))
    dmax = float(np.nanmax(np.concatenate(all_hi)))
    if opts.get("hline"):
        hv = try_float(opts["hline"])
        if hv is not None:
            dmin, dmax = min(dmin, hv), max(dmax, hv)
    if is_yratio and ymax_opt is None:
        y_cap = try_float(opts.get("y_cap", "")) or 1.25
        dmin = min(dmin, 1.0)
        dmax = min(max(dmax, 1.015), y_cap)
    elif opts.get("y_focus") == "1" and ymax_opt is None and len(series) >= 2 and n >= 3:
        tail_vals = np.concatenate([s["y"][max(1, n // 3):] for s in series[:min(3, len(series))]])
        fin_vals = np.array([s["y"][-1] for s in series], dtype=float)
        ref_hi = max(float(np.nanmax(tail_vals)), float(np.nanpercentile(fin_vals, 75)))
        core_span = max(ref_hi - dmin, max(abs(dmin) * 0.015, 2.0))
        cap_hi = dmin + 2.6 * core_span
        if dmax > cap_hi * 1.35:
            dmax = cap_hi
    span = max(dmax - dmin, 1e-6)
    if opts.get("ylog") == "1":
        y_lo = ymin_opt if (ymin_opt is not None and ymin_opt > 0) else max(dmin * 0.85, 1e-6)
        y_hi = ymax_opt if (ymax_opt is not None and ymax_opt > y_lo) else dmax * 1.18
    elif is_ypct:
        y_lo = ymin_opt if ymin_opt is not None else -4.0
        y_hi = ymax_opt if ymax_opt is not None else 104.5
    elif is_yratio:
        base_lo = ymin_opt if ymin_opt is not None else 1.0 - 0.06 * span
        y_lo = base_lo
        y_hi = ymax_opt if ymax_opt is not None else dmax + 0.04 * span
    else:
        if is_trellis and span < 0.4:
            mid = 0.5 * (dmin + dmax)
            half = max(0.25, abs(mid) * 0.0015)
            dmin, dmax = mid - half, mid + half
            span = dmax - dmin
        y_lo = ymin_opt if ymin_opt is not None else dmin - 0.08 * span
        y_hi = ymax_opt if ymax_opt is not None else dmax + 0.10 * span
    ax.set_ylim(y_lo, y_hi)
    if is_ypct:
        pticks = [0.0, 50.0, 100.0] if is_trellis else [0.0, 25.0, 50.0, 75.0, 100.0]
        ax.set_yticks([pt for pt in pticks if y_lo - 1e-6 <= pt <= y_hi + 1e-6])
        ax.tick_params(axis="y", which="minor", left=False, right=False)
        if is_trellis:
            ax.tick_params(axis="y", which="major", labelsize=6.2 if t_nrows >= 6 else 6.8, pad=2.0, length=2.4)
    elif is_yratio and y_lo <= 1.0 <= y_hi and (y_hi - 1.0) >= 0.05:
        target_steps = 2 if (is_trellis and t_nrows >= 6) else 3
        raw_step = (y_hi - 1.0) * 0.97 / target_steps
        nice_cands = [0.02, 0.04, 0.05, 0.08, 0.10, 0.15, 0.20, 0.25, 0.30, 0.40, 0.50, 1.0]
        step_r = min(nice_cands, key=lambda s: abs(s - raw_step))
        rticks = [1.0]
        k_r = 1
        while 1.0 + k_r * step_r <= y_hi + 1e-9:
            rticks.append(round(1.0 + k_r * step_r, 4))
            k_r += 1
        ax.set_yticks(rticks)
        if is_trellis:
            ax.tick_params(axis="y", which="major", labelsize=6.2 if t_nrows >= 6 else 6.8, pad=2.0, length=2.4)
            ax.tick_params(axis="y", which="minor", left=False, right=False)
    elif is_trellis:
        ax.yaxis.set_major_locator(mticker.MaxNLocator(3 if t_nrows >= 6 else 4))
        ax.tick_params(axis="y", which="major", labelsize=6.2 if t_nrows >= 6 else 6.8, pad=2.0, length=2.4)
        ax.tick_params(axis="y", which="minor", left=False, right=False)
    format_num_ticks(ax, "y", ratio_mode=is_yratio, pct_mode=is_ypct)

    # 若為標準差包絡帶，依反向次序以實心預混色繪製，避免遮蔽且絕不使用 alpha < 1
    if is_band:
        for si in range(len(series) - 1, -1, -1):
            s = series[si]
            if s["err_lo"] is None or s["err_hi"] is None:
                continue
            if si > 0 and len(series) > 3:
                continue
            col = cols[si % len(cols)]
            fill_hex = blend_hex(col, 0.22 if si == 0 else 0.13)
            bpts = clip_band_polygon(x_vals, s["y"] - s["err_lo"], s["y"] + s["err_hi"], x_lo, x_hi, y_lo, y_hi)
            if len(bpts) >= 3:
                ax.add_patch(Polygon(bpts, closed=True, facecolor=fill_hex, edgecolor="none",
                                     clip_on=False, zorder=1.6 + (0.6 if si == 0 else 0.0)))
            if si == 0:
                edge_hex = blend_hex(col, 0.48)
                lx, ly = clip_polyline_rect(x_vals, s["y"] - s["err_lo"], x_lo, x_hi, y_lo, y_hi)
                hx, hy = clip_polyline_rect(x_vals, s["y"] + s["err_hi"], x_lo, x_hi, y_lo, y_hi)
                if len(lx) > 0:
                    ax.plot(lx, ly, color=edge_hex, linewidth=0.5, clip_on=False, zorder=2.5)
                if len(hx) > 0:
                    ax.plot(hx, hy, color=edge_hex, linewidth=0.5, clip_on=False, zorder=2.5)

    solid_mode = (opts.get("solid") == "1" or (bool(theme.get("solid_lines")) and opts.get("solid") != "0"))
    pair_mode = (opts.get("pair_style") == "1")
    bg_hex = theme.get("face_col", "#FFFFFF")

    if opts.get("fill_zero") == "1" and len(series) >= 1:
        z_base = np.zeros_like(series[0]["y"])
        bpts0 = clip_band_polygon(x_vals, np.minimum(series[0]["y"], z_base), np.maximum(series[0]["y"], z_base), x_lo, x_hi, y_lo, y_hi)
        if len(bpts0) >= 3:
            ax.add_patch(Polygon(bpts0, closed=True, facecolor=blend_hex(cols[0], 0.14, bg_hex), edgecolor="none", clip_on=False, zorder=1.5))
    elif opts.get("fill_hero") == "1" and len(series) >= 1:
        bpts0 = clip_band_polygon(x_vals, np.full_like(series[0]["y"], y_lo), series[0]["y"], x_lo, x_hi, y_lo, y_hi)
        if len(bpts0) >= 3:
            ax.add_patch(Polygon(bpts0, closed=True, facecolor=blend_hex(cols[0], 0.11, bg_hex), edgecolor="none", clip_on=False, zorder=1.5))
    elif pair_mode and opts.get("fill_pair") == "1" and len(series) >= 2:
        bpts_p = clip_band_polygon(x_vals, series[1]["y"], series[0]["y"], x_lo, x_hi, y_lo, y_hi)
        if len(bpts_p) >= 3:
            ax.add_patch(Polygon(bpts_p, closed=True, facecolor=blend_hex(cols[0], 0.13, bg_hex), edgecolor="none", clip_on=False, zorder=1.6))
        bpts_s = clip_band_polygon(x_vals, np.zeros_like(series[1]["y"]), series[1]["y"], x_lo, x_hi, y_lo, y_hi)
        if len(bpts_s) >= 3:
            ax.add_patch(Polygon(bpts_s, closed=True, facecolor=blend_hex(cols[0], 0.24, bg_hex), edgecolor="none", clip_on=False, zorder=1.7))

    handles, labels = [], []
    bcols = theme["borders"]
    THICK_DASHES = ["-", (0, (4.4, 1.8)), (0, (4.8, 1.7, 1.2, 1.7)), (0, (1.8, 1.5)), (0, (5.2, 1.7, 1.2, 1.7, 1.2, 1.7)), "--"]
    for si, s in enumerate(series):
        if pair_mode:
            col = cols[(si // 2) % len(cols)]
            bcol = bcols[(si // 2) % len(bcols)]
            ls = THICK_DASHES[si % len(THICK_DASHES)]
            mk = "o" if (si // 2 == 0) else "s"
            mfc = col if (si % 2 == 0) else "#FFFFFF"
            mec = "#FFFFFF" if (si % 2 == 0) else bcol
            lw = 1.75 if (si // 2 == 0) else 1.40
            ms = (4.8 if panel else 5.3) if (si % 2 == 0) else (4.3 if panel else 4.8)
            mew = 0.80 if (si % 2 == 0) else 1.05
            z = 5.5 - si * 0.15
        elif solid_mode:
            col = cols[si % len(cols)]
            bcol = bcols[si % len(bcols)]
            ls = "-" if opts.get("solid") == "1" else THICK_DASHES[si % len(THICK_DASHES)]
            mk = MARKERS[si % len(MARKERS)]
            mfc = col if si == 0 else "#FFFFFF"
            mec = "#FFFFFF" if si == 0 else bcol
            if is_trellis:
                if t_ncols >= 4:
                    lw = 1.30 if si == 0 else 1.05
                    ms = 3.2 if si == 0 else 2.8
                    mew = 0.62 if si == 0 else 0.78
                else:
                    lw = 1.45 if si == 0 else 1.15
                    ms = 3.7 if si == 0 else 3.2
                    mew = 0.68 if si == 0 else 0.86
            else:
                lw = 1.75 if si == 0 else 1.38
                ms = (4.8 if panel else 5.3) if si == 0 else (4.3 if panel else 4.8)
                mew = 0.80 if si == 0 else 1.05
            z = 5.5 if si == 0 else (4.5 - min(si, 4) * 0.12)
        else:
            col = cols[si % len(cols)]
            ls = DASHES[si % len(DASHES)]
            mk = MARKERS[si % len(MARKERS)]
            if is_trellis:
                lw = 1.40 if si == 0 else 0.95
                ms = (3.2 if t_nrows >= 6 else 3.6) if si == 0 else (2.6 if t_nrows >= 6 else 3.0)
                mew = 0.65 if si == 0 else 0.78
            else:
                lw = 1.85 if si == 0 else 1.25
                ms = (4.8 if panel else 5.5) if si == 0 else (4.0 if panel else 4.7)
                mew = 0.85 if si == 0 else 1.0
            mfc = col if si == 0 else "white"
            mec = "white" if si == 0 else col
            z = 5 if si == 0 else (4 - min(si, 4) * 0.1)

        if not is_band and s["err_lo"] is not None and s["err_hi"] is not None:
            m_ok = [i for i in mark_idx if x_lo <= x_vals[i] <= x_hi and y_lo <= s["y"][i] <= y_hi]
            if m_ok:
                el = np.clip(s["y"][m_ok] - s["err_lo"][m_ok], y_lo, y_hi)
                eh = np.clip(s["y"][m_ok] + s["err_hi"][m_ok], y_lo, y_hi)
                ax.errorbar(x_vals[m_ok], s["y"][m_ok],
                            yerr=[s["y"][m_ok] - el, eh - s["y"][m_ok]],
                            fmt="none", ecolor=blend_hex(col, 0.85), elinewidth=0.75, capsize=2.2, capthick=0.75, zorder=z - 0.5)

        cx, cy = clip_polyline_rect(x_vals, s["y"], x_lo, x_hi, y_lo, y_hi)
        if len(cx) > 0:
            ax.plot(cx, cy, color=col, linestyle=ls, linewidth=lw,
                    solid_joinstyle="round", solid_capstyle="round", dash_capstyle="butt", clip_on=False, zorder=z)
        m_vis = [i for i in mark_idx if x_lo <= x_vals[i] <= x_hi and y_lo <= s["y"][i] <= y_hi]
        if m_vis:
            ax.plot(x_vals[m_vis], s["y"][m_vis], color=col, linestyle="none",
                    marker=mk, markersize=ms, markerfacecolor=mfc, markeredgecolor=mec,
                    markeredgewidth=mew, clip_on=False, zorder=z + 0.1)
        lbl = clean_label(s["name"])
        handles.append(Line2D([0], [0], color=col, linestyle=ls, linewidth=lw,
                              marker=mk, markersize=ms, markerfacecolor=mfc,
                              markeredgecolor=mec, markeredgewidth=mew, label=lbl))
        labels.append(lbl)

    if opts.get("hline"):
        hv = try_float(opts["hline"])
        if hv is not None and y_lo <= hv <= y_hi:
            ax.plot([x_lo, x_hi], [hv, hv], color="#64748B", linestyle=(0, (4, 2)),
                    linewidth=0.85, clip_on=False, zorder=2.8)
            if opts.get("hlabel"):
                ax.text(x_hi, hv, " " + clean_label(opts["hlabel"]), fontsize=7.4 if panel else 8.2,
                        color="#475569", va="bottom", ha="right")

    if opts.get("vline"):
        vv = try_float(opts["vline"])
        if vv is not None and x_lo <= vv <= x_hi:
            ax.plot([vv, vv], [y_lo, y_hi], color="#94A3B8", linestyle=(0, (4, 2.2)),
                    linewidth=0.90, clip_on=False, zorder=2.6)
            if opts.get("vtags") and "," in opts["vtags"]:
                vt_l, vt_r = [clean_label(t.strip()) for t in opts["vtags"].split(",", 1)]
                y_tag = y_lo + 0.52 * (y_hi - y_lo)
                ax.text(vv - 0.28, y_tag, vt_l, fontsize=7.8 if panel else 8.4, color="#64748B", ha="right", va="center", fontweight="bold")
                ax.text(vv + 0.28, y_tag, vt_r, fontsize=7.8 if panel else 8.4, color="#1E40AF", ha="left", va="center", fontweight="bold")

    leg_mode = (opts.get("legend") or "inset").lower()
    has_tr_leg = False
    if len(series) > 1:
        has_tr_leg = place_legend(ax, handles, labels, leg_mode, panel=panel)

    # 零 <clipPath> 局部放大鏡子窗：曲線、色帶與標記全部事先裁切至 (ix0, ix1, iy0, iy1)
    if opts.get("inset") in ("1", "true", "tr", "mr", "br", "bl") and x_is_num and n >= 5:
        ix0 = x_lo + 0.58 * (x_hi - x_lo)
        ix1 = x_hi
        if opts.get("inset_x") and "," in opts["inset_x"]:
            ps = [try_float(v) for v in opts["inset_x"].split(",")]
            if len(ps) == 2 and ps[0] is not None and ps[1] is not None:
                ix0, ix1 = ps[0], ps[1]
        mask = (x_vals >= ix0 - 1e-9) & (x_vals <= ix1 + 1e-9)
        if np.sum(mask) >= 2:
            sub_ys = [s["y"][mask] for s in series]
            sub_cat = np.concatenate(sub_ys)
            iy0, iy1 = float(np.nanmin(sub_cat)), float(np.nanmax(sub_cat))
            ispan = max(iy1 - iy0, 1e-6)
            iy0 -= 0.16 * ispan
            iy1 += 0.16 * ispan
            box = pick_inset_box(x_vals, series, has_tr_legend=has_tr_leg)
            axins = ax.inset_axes(box, zorder=8)
            axins.set_in_layout(False)
            axins.set_facecolor("#FFFFFF")
            for sp in ("top", "right", "bottom", "left"):
                axins.spines[sp].set_color("#595959")
                axins.spines[sp].set_linewidth(0.6)

            if is_band and series[0]["err_lo"] is not None:
                col0 = cols[0]
                bpts = clip_band_polygon(x_vals, series[0]["y"] - series[0]["err_lo"],
                                         series[0]["y"] + series[0]["err_hi"], ix0, ix1, iy0, iy1)
                if len(bpts) >= 3:
                    axins.add_patch(Polygon(bpts, closed=True, facecolor=blend_hex(col0, 0.20),
                                            edgecolor="none", clip_on=False, zorder=2))

            dx_in, dy_in = max(ix1 - ix0, 1e-9), max(iy1 - iy0, 1e-9)
            for si, s in enumerate(series):
                col = cols[si % len(cols)]
                ls = DASHES[si % len(DASHES)]
                mk = MARKERS[si % len(MARKERS)]
                lw = 1.4 if si == 0 else 1.0
                ms = 3.4 if si == 0 else 3.0
                mfc = col if si == 0 else "white"
                mec = "white" if si == 0 else col
                cx, cy = clip_polyline_rect(x_vals, s["y"], ix0, ix1, iy0, iy1)
                if len(cx) > 0:
                    axins.plot(cx, cy, color=col, linestyle=ls, linewidth=lw,
                               clip_on=False, zorder=4 if si == 0 else 3)
                ins_marks = [i for i in mark_idx
                             if (ix0 + 0.02 * dx_in <= x_vals[i] <= ix1 - 0.02 * dx_in)
                             and (iy0 + 0.04 * dy_in <= s["y"][i] <= iy1 - 0.04 * dy_in)]
                if ins_marks:
                    axins.plot(x_vals[ins_marks], s["y"][ins_marks], color=col, linestyle="none",
                               marker=mk, markersize=ms, markerfacecolor=mfc, markeredgecolor=mec,
                               markeredgewidth=0.7, clip_on=False, zorder=4.5 if si == 0 else 3.5)

            axins.set_xlim(ix0, ix1)
            axins.set_ylim(iy0, iy1)
            axins.tick_params(axis="both", which="major", direction="in", top=True, right=True,
                              length=2.2, width=0.45, labelsize=6.2 if panel else 7.0, pad=1.8, colors="#333333")
            axins.xaxis.set_major_locator(mticker.MaxNLocator(3))
            axins.yaxis.set_major_locator(mticker.MaxNLocator(3))
            format_num_ticks(axins, "x")
            format_num_ticks(axins, "y")
            axins.grid(True, color="#E6E9ED", linestyle=":", linewidth=0.45)
            register_inset_connectors(ax, ix0, ix1, iy0, iy1, box)

    apply_axis_labels(ax, opts, panel=panel)
    return handles, labels

def extract_groups_for_dist(rows):
    headers = [h.strip() for h in rows[0]]
    lower = [h.lower() for h in headers]
    summary_mode = len(headers) >= 6 and "min" in lower and "median" in lower and "q1" in lower and "q3" in lower
    groups = []
    if summary_mode:
        im = {h: idx for idx, h in enumerate(lower)}
        for r in rows[1:]:
            if len(r) < 6:
                continue
            mn, q1, md, q3, mx = [try_float(r[im[k]]) for k in ("min", "q1", "median", "q3", "max")]
            mean = try_float(r[im["mean"]]) if "mean" in im else md
            samp = np.concatenate([
                np.linspace(mn, q1, 8, endpoint=False),
                np.linspace(q1, md, 12, endpoint=False),
                np.linspace(md, q3, 12, endpoint=False),
                np.linspace(q3, mx, 9),
            ])
            groups.append({
                "name": r[0].strip(), "samples": samp,
                "min": mn, "q1": q1, "median": md, "q3": q3, "max": mx, "mean": mean, "raw": False,
            })
    else:
        h0 = headers[0].strip().lower()
        id_headers = {"seed", "seeds", "run", "runs", "id", "index", "idx", "no", "case", "instance", "編號", "種子", "組別", "案例", "次"}
        start_col = 1 if (try_float(rows[1][0]) is None or h0 in id_headers) else 0
        for c in range(start_col, len(headers)):
            vals = [try_float(r[c]) for r in rows[1:] if c < len(r)]
            vals = np.array([v for v in vals if v is not None], dtype=float)
            if len(vals) == 0:
                continue
            q1, md, q3 = np.percentile(vals, [25, 50, 75])
            iqr = q3 - q1
            lo_w = float(np.min(vals[vals >= q1 - 1.5 * iqr])) if np.any(vals >= q1 - 1.5 * iqr) else float(np.min(vals))
            hi_w = float(np.max(vals[vals <= q3 + 1.5 * iqr])) if np.any(vals <= q3 + 1.5 * iqr) else float(np.max(vals))
            groups.append({
                "name": headers[c], "samples": vals,
                "min": lo_w, "q1": float(q1), "median": float(md), "q3": float(q3), "max": hi_w,
                "mean": float(np.mean(vals)), "raw": True,
            })
    return groups

def pval_stars(p):
    if p < 0.001:
        return "***"
    if p < 0.01:
        return "**"
    if p < 0.05:
        return "*"
    return "n.s."

def render_raincloud_or_box(ax, rows, opts, theme, panel=False, raincloud=True):
    groups = extract_groups_for_dist(rows)
    apply_pub_axes(ax, opts, theme, panel=panel, grid_x=False, grid_y=True)
    rng = np.random.default_rng(2026)
    fs_tick = 8.0 if panel else 9.0
    pos = np.arange(1, len(groups) + 1, dtype=float)
    cols, tints, bcols = theme["colors"], theme["tints"], theme["borders"]
    use_h = theme["use_hatches"]

    for gi, g in enumerate(groups):
        p = pos[gi]
        col = cols[gi % len(cols)]
        tint = tints[gi % len(tints)]
        bcol = bcols[gi % len(bcols)]
        samp = g["samples"]

        if raincloud:
            if np.std(samp) > 1e-9 and len(samp) >= 4:
                kde = stats.gaussian_kde(samp, bw_method=0.45)
                ys_lo = float(np.min(samp)) - 0.1 * max(g["max"] - g["min"], 1e-3)
                ys_hi = float(np.max(samp)) + 0.1 * max(g["max"] - g["min"], 1e-3)
                y_grid = np.linspace(ys_lo, ys_hi, 120)
                dens = kde(y_grid)
                if np.max(dens) > 0:
                    dens = dens / np.max(dens) * 0.28
                    ax.fill_betweenx(y_grid, p - 0.07 - dens, p - 0.07,
                                     facecolor=blend_hex(col, 0.28), edgecolor="none", zorder=2)
                    ax.plot(p - 0.07 - dens, y_grid, color=bcol, linewidth=0.9, zorder=3)
            bw = 0.10
            ax.plot([p, p], [g["min"], g["q1"]], color="#1A1A1A", linewidth=0.8, zorder=3)
            ax.plot([p, p], [g["q3"], g["max"]], color="#1A1A1A", linewidth=0.8, zorder=3)
            ax.plot([p - 0.035, p + 0.035], [g["min"], g["min"]], color="#1A1A1A", linewidth=0.8, zorder=3)
            ax.plot([p - 0.035, p + 0.035], [g["max"], g["max"]], color="#1A1A1A", linewidth=0.8, zorder=3)
            rect = Rectangle((p - bw / 2, g["q1"]), bw, max(g["q3"] - g["q1"], 1e-6),
                             facecolor=tint, edgecolor=bcol, linewidth=0.85, zorder=4)
            ax.add_patch(rect)
            ax.plot([p - bw / 2, p + bw / 2], [g["median"], g["median"]], color="white" if (theme["is_bw"] and gi == 0) else "#1A1A1A", linewidth=1.35, zorder=5)
            jitter = rng.uniform(0.08, 0.25, size=len(samp))
            ax.scatter(p + jitter, samp, s=13 if panel else 16, facecolor=blend_hex(col, 0.65),
                       edgecolors=bcol, linewidths=0.35, zorder=3.5)
            ax.scatter([p], [g["mean"]], marker="D", s=24 if panel else 30,
                       facecolor=cols[0] if gi == 0 else bcol, edgecolor="white", linewidth=0.75, zorder=6)
        else:
            bw = 0.38
            ax.plot([p, p], [g["min"], g["q1"]], color="#1A1A1A", linewidth=0.85, zorder=3)
            ax.plot([p, p], [g["q3"], g["max"]], color="#1A1A1A", linewidth=0.85, zorder=3)
            ax.plot([p - 0.09, p + 0.09], [g["min"], g["min"]], color="#1A1A1A", linewidth=0.85, zorder=3)
            ax.plot([p - 0.09, p + 0.09], [g["max"], g["max"]], color="#1A1A1A", linewidth=0.85, zorder=3)
            rect = Rectangle((p - bw / 2, g["q1"]), bw, max(g["q3"] - g["q1"], 1e-6),
                             facecolor=tint, edgecolor=bcol, linewidth=0.9, zorder=3.5)
            ax.add_patch(rect)
            if use_h and HATCHES[gi % len(HATCHES)]:
                register_hatch(ax, p - bw / 2, g["q1"], p + bw / 2, g["q3"], HATCHES[gi % len(HATCHES)], bcol, lw=0.5, zorder=3.8)
            ax.plot([p - bw / 2, p + bw / 2], [g["median"], g["median"]],
                    color="white" if (theme["is_bw"] and gi == 0) else "#1A1A1A", linewidth=1.4, zorder=5)
            if g["raw"]:
                jitter = rng.uniform(-0.10, 0.10, size=len(samp))
                ax.scatter(p + jitter, samp, s=11, facecolor=blend_hex(col, 0.55), edgecolors=bcol, linewidths=0.3, zorder=4.5)
            ax.scatter([p], [g["mean"]], marker="D", s=26, facecolor=cols[0], edgecolor="white", linewidth=0.8, zorder=6)

    ax.set_xlim(0.35, len(groups) + 0.55)
    ax.set_xticks(pos)
    ax.set_xticklabels([clean_label(g["name"]) for g in groups], fontsize=fs_tick)
    ax.tick_params(axis="x", which="minor", bottom=False, top=False)
    all_v = np.concatenate([g["samples"] for g in groups] + [np.array([g["min"], g["max"]]) for g in groups])
    dmin, dmax = float(np.min(all_v)), float(np.max(all_v))
    span = max(dmax - dmin, 1e-6)

    # 統計顯著性檢定標示 (sig=1)：自動計算本研究與主要對照組之 Mann-Whitney U 雙尾檢定
    extra_top = 0.0
    if opts.get("sig") == "1" and len(groups) >= 2 and all(g["raw"] for g in groups):
        pairs = []
        if opts.get("sig_pairs"):
            for pr in opts["sig_pairs"].split(","):
                if "-" in pr:
                    a, b = pr.split("-", 1)
                    if a.strip().isdigit() and b.strip().isdigit():
                        ia, ib = int(a.strip()), int(b.strip())
                        if 0 <= ia < len(groups) and 0 <= ib < len(groups) and ia != ib:
                            pairs.append((min(ia, ib), max(ia, ib)))
        if not pairs:
            if len(groups) == 2:
                pairs = [(0, 1)]
            elif len(groups) == 3:
                pairs = [(0, 1), (0, 2)]
            else:
                pairs = [(0, 1), (0, len(groups) - 2), (0, len(groups) - 1)]
        step_h = 0.10 * span
        base_y = dmax + 0.055 * span
        fs_sig = 7.4 if panel else 8.2
        for bi, (ia, ib) in enumerate(pairs[:3]):
            y_br = base_y + bi * step_h
            cap = 0.025 * span
            _, pv = stats.mannwhitneyu(groups[ia]["samples"], groups[ib]["samples"], alternative="two-sided")
            lbl = pval_stars(float(pv))
            ax.plot([pos[ia], pos[ia], pos[ib], pos[ib]], [y_br - cap, y_br, y_br, y_br - cap],
                    color="#1A1A1A", linewidth=0.75, zorder=7)
            ax.text((pos[ia] + pos[ib]) / 2.0, y_br + 0.006 * span, lbl,
                    ha="center", va="bottom", fontsize=fs_sig,
                    fontweight="bold" if "*" in lbl else "normal", color="#1A1A1A", zorder=7)
        extra_top = (len(pairs[:3]) * 0.105 + 0.09) * span

    ax.set_ylim(dmin - 0.09 * span, dmax + 0.09 * span + extra_top)
    format_num_ticks(ax, "y")
    apply_axis_labels(ax, opts, panel=panel)
    return [], []

def render_bar(ax, rows, opts, theme, panel=False):
    x_raw, x_vals, _, series = parse_series_with_err(rows)
    apply_pub_axes(ax, opts, theme, panel=panel, grid_x=False, grid_y=True)
    m = len(series)
    group_w = 0.72
    bw = group_w / max(m, 1)
    cols, tints, bcols = theme["colors"], theme["tints"], theme["borders"]
    use_h = theme["use_hatches"]

    all_hi = [s["y"] + (s["err_hi"] if s["err_hi"] is not None else 0.0) for s in series]
    all_lo = [s["y"] - (s["err_lo"] if s["err_lo"] is not None else 0.0) for s in series]
    dmin, dmax = float(np.nanmin(np.concatenate(all_lo))), float(np.nanmax(np.concatenate(all_hi)))
    ymin_opt, ymax_opt = try_float(opts.get("ymin", "")), try_float(opts.get("ymax", ""))
    if opts.get("yzero") == "1":
        y0_lim = 0.0
    elif dmin > 0 and (dmax - dmin) / max(dmax, 1e-9) < 0.65:
        y0_lim = max(0.0, dmin - 0.15 * max(dmax - dmin, 1e-6))
    else:
        y0_lim = 0.0
    y1_lim = dmax + 0.12 * max(dmax - y0_lim, 1e-6)
    if ymin_opt is not None: y0_lim = ymin_opt
    if ymax_opt is not None: y1_lim = ymax_opt
    ax.set_ylim(y0_lim, y1_lim)
    format_num_ticks(ax, "y")

    handles, labels = [], []
    for si, s in enumerate(series):
        offset = (si - (m - 1) / 2.0) * bw
        xs = x_vals + offset
        fc = cols[0] if (si == 0 and not theme["is_bw"]) else tints[si % len(tints)]
        ec = bcols[si % len(bcols)]
        w_b = bw * 0.86
        ax.bar(xs, s["y"], width=w_b, color=fc, edgecolor=ec, linewidth=0.75, zorder=3)
        if use_h and HATCHES[si % len(HATCHES)]:
            for xi, yi in zip(xs, s["y"]):
                register_hatch(ax, xi - w_b / 2, max(0.0, y0_lim), xi + w_b / 2, yi,
                               HATCHES[si % len(HATCHES)], ec, lw=0.5, zorder=3.4)
        if s["err_lo"] is not None:
            ax.errorbar(xs, s["y"], yerr=[s["err_lo"], s["err_hi"]], fmt="none",
                        ecolor="#1A1A1A", elinewidth=0.75, capsize=2.2, capthick=0.75, zorder=4)
        if opts.get("values") == "1":
            for xi, yi in zip(xs, s["y"]):
                ax.text(xi, yi, f"{yi:g}", ha="center", va="bottom",
                        fontsize=7.3 if panel else 8.2, color="#1A1A1A")
        lbl = clean_label(s["name"])
        handles.append(Patch(facecolor=fc, edgecolor=ec, linewidth=0.75,
                             hatch=HATCHES[si % len(HATCHES)] if use_h else None, label=lbl))
        labels.append(lbl)

    if opts.get("hline"):
        hv = try_float(opts["hline"])
        if hv is not None:
            ax.plot([-0.5, len(x_vals) - 0.5], [hv, hv], color="#595959", linestyle="-.", linewidth=0.8, zorder=2.5)
    ax.set_xlim(-0.55, len(x_vals) - 0.45)
    ax.set_xticks(x_vals)
    ax.set_xticklabels([clean_label(t) for t in x_raw], fontsize=8.0 if panel else 9.0)
    ax.tick_params(axis="x", which="minor", bottom=False, top=False)
    if m > 1:
        place_legend(ax, handles, labels, (opts.get("legend") or "top").lower(), panel=panel)
    apply_axis_labels(ax, opts, panel=panel)
    return handles, labels

def render_hbar(ax, rows, opts, theme, panel=False):
    x_raw, _, _, series = parse_series_with_err(rows)
    apply_pub_axes(ax, opts, theme, panel=panel, grid_x=True, grid_y=False)
    s = series[0]
    labels = [clean_label(t) for t in x_raw][::-1]
    vals = s["y"][::-1]
    ys = np.arange(len(labels), dtype=float)
    base_val = float(s["y"][0])
    n = len(labels)
    cols, tints, bcols, tcols = theme["colors"], theme["tints"], theme["borders"], theme["text_colors"]
    use_h = theme["use_hatches"]
    is_lolli = opts.get("lollipop") == "1"

    dmin, dmax = float(np.nanmin(vals)), float(np.nanmax(vals))
    span = max(dmax - dmin, 1e-6)
    x_lo = max(0.0, dmin - 0.14 * span) if (dmin > 0 and opts.get("yzero") != "1") else 0.0
    pad_r = (0.86 if panel else 0.50) if opts.get("delta") == "1" else 0.24
    x_hi_bar = dmax + pad_r * span
    ax.set_xlim(x_lo, x_hi_bar)
    ax.set_ylim(-0.55, n - 0.45)

    if theme.get("solid_lines") and n >= 2:
        ax.add_patch(Rectangle((x_lo, ys[-1] - 0.38), x_hi_bar - x_lo, 0.76,
                               facecolor="#E8F0FE", edgecolor="none", clip_on=False, zorder=1.2))

    # 基準垂直虛線（嚴格鎖在繪圖區上下界且不透明，杜絕 +10pt 偏移與穿框）
    ax.plot([base_val, base_val], [-0.55, n - 0.45],
            color=blend_hex(cols[0], 0.50), linestyle="--", linewidth=0.85, clip_on=False, zorder=2.5)

    bh = 0.56
    for idx, (y_pos, val) in enumerate(zip(ys, vals)):
        is_best = (idx == n - 1)
        sec_tint = "#E2E8F0" if theme.get("solid_lines") else tints[1]
        sec_ec = "#64748B" if theme.get("solid_lines") else bcols[1]
        sec_tc = "#334155" if theme.get("solid_lines") else tcols[1]
        fc = cols[0] if (is_best and not theme["is_bw"]) else (tints[0] if is_best else sec_tint)
        ec = bcols[0] if is_best else sec_ec
        if is_lolli:
            ax.plot([x_lo, val], [y_pos, y_pos], color=cols[0] if is_best else ec,
                    linewidth=2.1 if is_best else 1.45, solid_capstyle="round", zorder=3)
            ax.scatter([val], [y_pos], s=64 if is_best else 42, facecolor=cols[0] if is_best else "#FFFFFF",
                       edgecolor="#FFFFFF" if is_best else ec, linewidths=0.95 if is_best else 1.15, zorder=4)
        else:
            ax.barh(y_pos, val - x_lo, left=x_lo, height=bh, color=fc, edgecolor=ec, linewidth=0.75, zorder=3)
            if use_h and not is_best:
                register_hatch(ax, x_lo, y_pos - bh / 2, val, y_pos + bh / 2,
                               HATCHES[(n - 1 - idx) % len(HATCHES)] or "///", ec, lw=0.5, zorder=3.4)
        if opts.get("values", "1") != "0":
            lbl_txt = f"{val:g}"
            if opts.get("delta") == "1" and not is_best and abs(base_val) > 1e-9:
                pct = (val - base_val) / base_val * 100.0
                lbl_txt = f"{val:g} ({pct:+.1f}%)"
            tc = tcols[0] if is_best else sec_tc
            ax.annotate(lbl_txt, xy=(val, y_pos), xytext=(6.8, 0), textcoords="offset points",
                        va="center", ha="left", fontsize=7.6 if panel else 8.6,
                        fontweight="bold" if is_best else "normal", color=tc, annotation_clip=False)

    ax.set_yticks(ys)
    ax.set_yticklabels(labels, fontsize=8.0 if panel else 9.0)
    ax.tick_params(axis="y", which="minor", left=False, right=False)
    ax.xaxis.set_minor_locator(mticker.AutoMinorLocator(2))
    format_num_ticks(ax, "x")
    apply_axis_labels(ax, opts, panel=panel)
    return [], []

def render_stacked(ax, rows, opts, theme, panel=False):
    x_raw, x_vals, _, series = parse_series_with_err(rows)
    horiz = opts.get("horizontal") == "1"
    percent = opts.get("percent") == "1"
    apply_pub_axes(ax, opts, theme, panel=panel, grid_x=horiz, grid_y=not horiz)

    mat = np.array([s["y"] for s in series], dtype=float)  # (S, N)
    totals = np.sum(mat, axis=0)
    if percent:
        totals_safe = np.where(totals > 1e-12, totals, 1.0)
        mat = mat / totals_safe * 100.0
        totals = np.sum(mat, axis=0)

    cols, tints, bcols = theme["colors"], theme["tints"], theme["borders"]
    use_h = theme["use_hatches"]
    n = len(x_raw)
    m = len(series)
    bw = 0.56 if horiz else 0.46
    handles, labels = [], []
    show_vals = opts.get("values", "1") != "0"
    max_tot = float(np.max(totals)) if len(totals) > 0 else 1.0
    wtl_mode = (horiz and percent and m == 3 and bool(theme.get("solid_lines")))

    if horiz:
        ys = np.arange(n, dtype=float)[::-1]
        ax.set_ylim(-0.55, n - 0.45)
        ax.set_xlim(0, 100.0 if percent else max_tot * 1.12)
        lefts = np.zeros(n, dtype=float)
        wtl_fc = [cols[0], "#E2E8F0", "#F59E0B"]
        wtl_ec = [bcols[0], "#CBD5E1", "#D97706"]
        for si, s in enumerate(series):
            vals = mat[si]
            if wtl_mode:
                fc, ec = wtl_fc[si], wtl_ec[si]
            else:
                fc = cols[0] if (si == 0 and not theme["is_bw"]) else tints[si % len(tints)]
                ec = bcols[si % len(bcols)]
            pat = HATCHES[si % len(HATCHES)] if use_h else ""
            for yi, l0, v in zip(ys, lefts, vals):
                ax.barh(yi, v, left=l0, height=bw, color=fc, edgecolor=ec, linewidth=0.75, zorder=3)
                if pat:
                    register_hatch(ax, l0, yi - bw / 2, l0 + v, yi + bw / 2, pat, ec, lw=0.5, zorder=3.4)
                if show_vals and v / max(ax.get_xlim()[1], 1e-9) >= 0.095:
                    dark = (si == 0)
                    t_c = "white" if dark else "#1A1A1A"
                    bbox_kw = {"facecolor": "white", "edgecolor": "none", "pad": 1.0} if pat else None
                    ax.text(l0 + v / 2, yi, f"{v:.1f}%" if percent else f"{v:g}",
                            ha="center", va="center", fontsize=7.4 if panel else 8.2,
                            fontweight="bold" if si == 0 else "normal",
                            color="#1A1A1A" if pat else t_c, bbox=bbox_kw, zorder=5)
            lefts += vals
            lbl = clean_label(s["name"])
            handles.append(Patch(facecolor=fc, edgecolor=ec, linewidth=0.75, hatch=pat or None, label=lbl))
            labels.append(lbl)
        ax.set_yticks(ys)
        ax.set_yticklabels([clean_label(t) for t in x_raw], fontsize=8.0 if panel else 9.0)
        ax.tick_params(axis="y", which="minor", left=False, right=False)
        ax.xaxis.set_minor_locator(mticker.AutoMinorLocator(2))
        format_num_ticks(ax, "x")
    else:
        xs = np.arange(n, dtype=float)
        ax.set_xlim(-0.55, n - 0.45)
        ax.set_ylim(0, 100.0 if percent else max_tot * 1.12)
        bottoms = np.zeros(n, dtype=float)
        for si, s in enumerate(series):
            vals = mat[si]
            fc = cols[0] if (si == 0 and not theme["is_bw"]) else tints[si % len(tints)]
            ec = bcols[si % len(bcols)]
            pat = HATCHES[si % len(HATCHES)] if use_h else ""
            for xi, b0, v in zip(xs, bottoms, vals):
                ax.bar(xi, v, bottom=b0, width=bw, color=fc, edgecolor=ec, linewidth=0.75, zorder=3)
                if pat:
                    register_hatch(ax, xi - bw / 2, b0, xi + bw / 2, b0 + v, pat, ec, lw=0.5, zorder=3.4)
                if show_vals and v / max(ax.get_ylim()[1], 1e-9) >= 0.085:
                    dark = (si == 0)
                    t_c = "white" if dark else "#1A1A1A"
                    bbox_kw = {"facecolor": "white", "edgecolor": "none", "pad": 1.0} if pat else None
                    ax.text(xi, b0 + v / 2, f"{v:.1f}%" if percent else f"{v:g}",
                            ha="center", va="center", fontsize=6.6 if panel else 8.2,
                            fontweight="bold" if si == 0 else "normal",
                            color="#1A1A1A" if pat else t_c, bbox=bbox_kw, zorder=5)
            bottoms += vals
            lbl = clean_label(s["name"])
            handles.append(Patch(facecolor=fc, edgecolor=ec, linewidth=0.75, hatch=pat or None, label=lbl))
            labels.append(lbl)
        if opts.get("totals") == "1" and not percent:
            for xi, tot in zip(xs, totals):
                ax.text(xi, tot, f"{tot:g}", ha="center", va="bottom", fontsize=7.2 if panel else 8.4, color="#1A1A1A")
        ax.set_xticks(xs)
        ax.set_xticklabels([clean_label(t) for t in x_raw], fontsize=(7.2 if n >= 5 else 7.8) if panel else 9.0)
        ax.tick_params(axis="x", which="minor", bottom=False, top=False)
        format_num_ticks(ax, "y")

    if m > 1:
        place_legend(ax, handles, labels, (opts.get("legend") or "top").lower(), panel=panel)
    apply_axis_labels(ax, opts, panel=panel)
    return handles, labels

def render_combo(ax, rows, opts, theme, panel=False):
    x_raw, x_vals, _, series = parse_series_with_err(rows)
    apply_pub_axes(ax, opts, theme, panel=panel, grid_x=False, grid_y=True)
    cols, tints, bcols = theme["colors"], theme["tints"], theme["borders"]
    use_h = theme["use_hatches"]

    y2_n = 1
    if opts.get("y2cols") and opts["y2cols"].isdigit():
        y2_n = max(1, min(len(series) - 1, int(opts["y2cols"])))
    bar_s = series[:-y2_n]
    line_s = series[-y2_n:]

    y1_top = float(np.nanmax(np.concatenate([s["y"] for s in bar_s]))) * 1.15
    ax.set_ylim(0.0, y1_top)
    format_num_ticks(ax, "y")
    ax.set_xlim(-0.55, len(x_vals) - 0.45)

    m = len(bar_s)
    bw = 0.64 / max(m, 1)
    handles, labels = [], []
    for si, s in enumerate(bar_s):
        offset = (si - (m - 1) / 2.0) * bw
        xs = x_vals + offset
        fc = cols[0] if (si == 0 and not theme["is_bw"]) else tints[si % len(tints)]
        ec = bcols[si % len(bcols)]
        wb = bw * 0.88
        ax.bar(xs, s["y"], width=wb, color=fc, edgecolor=ec, linewidth=0.75, zorder=3)
        pat = HATCHES[si % len(HATCHES)] if use_h else ""
        if pat:
            for xi, yi in zip(xs, s["y"]):
                register_hatch(ax, xi - wb / 2, 0.0, xi + wb / 2, yi, pat, ec, lw=0.5, zorder=3.4)
        lbl = clean_label(s["name"])
        handles.append(Patch(facecolor=fc, edgecolor=ec, linewidth=0.75, hatch=pat or None, label=lbl))
        labels.append(lbl)

    ax.set_xticks(x_vals)
    ax.set_xticklabels([clean_label(t) for t in x_raw], fontsize=8.0 if panel else 9.0)
    ax.tick_params(axis="x", which="minor", bottom=False, top=False)
    ax.tick_params(axis="y", right=False)

    ax2 = ax.twinx()
    y2_col = theme["text_colors"][2 % len(cols)]
    ax2.spines["top"].set_visible(False)
    ax2.spines["left"].set_visible(False)
    ax2.spines["bottom"].set_visible(False)
    ax2.spines["right"].set_visible(True)
    ax2.spines["right"].set_color(y2_col)
    ax2.spines["right"].set_linewidth(0.85)
    ax2.tick_params(axis="y", which="major", direction=theme["tick_dir"], length=3.5, width=0.65,
                    colors=y2_col, labelsize=8.0 if panel else 9.0, pad=3.2)
    ax2.tick_params(axis="y", which="minor", direction=theme["tick_dir"], length=1.8, width=0.45, colors=y2_col)
    ax2.yaxis.set_minor_locator(mticker.AutoMinorLocator(2))

    for li, s in enumerate(line_s):
        col = cols[(li + 2) % len(cols)]
        mk = MARKERS[(li + 2) % len(MARKERS)]
        ax2.plot(x_vals, s["y"], color=col, linewidth=1.65, marker=mk, markersize=5.0,
                 markerfacecolor="white", markeredgecolor=col, markeredgewidth=1.05, zorder=6)
        lbl = clean_label(s["name"])
        handles.append(Line2D([0], [0], color=col, linewidth=1.65, marker=mk, markersize=5.0,
                              markerfacecolor="white", markeredgecolor=col, markeredgewidth=1.05, label=lbl))
        labels.append(lbl)

    ax2.set_ylim(0.0, float(np.nanmax(np.concatenate([s["y"] for s in line_s]))) * 1.18)
    format_num_ticks(ax2, "y")
    place_legend(ax, handles, labels, (opts.get("legend") or "top").lower(), panel=panel)
    apply_axis_labels(ax, opts, panel=panel)
    apply_axis_labels(ax2, {}, panel=panel, y2label=opts.get("y2label", ""), y2col=y2_col)
    return handles, labels

def render_pareto(ax, rows, opts, theme, panel=False):
    # 時間-品質權衡散點與柏拉圖前緣 (CSV: 方法,X,Y[,Size])
    apply_pub_axes(ax, opts, theme, panel=panel, grid_x=True, grid_y=True)
    headers = [h.strip() for h in rows[0]]
    pts = []
    for r in rows[1:]:
        if len(r) < 3:
            continue
        xv, yv = try_float(r[1]), try_float(r[2])
        if xv is None or yv is None:
            continue
        sv = try_float(r[3]) if len(r) >= 4 else None
        pts.append({"name": clean_label(r[0].strip()), "x": xv, "y": yv, "s": sv})
    if not pts:
        return [], []

    xs = np.array([p["x"] for p in pts], dtype=float)
    ys = np.array([p["y"] for p in pts], dtype=float)
    xmin, xmax = float(np.min(xs)), float(np.max(xs))
    ymin, ymax = float(np.min(ys)), float(np.max(ys))
    xr, yr = max(xmax - xmin, 1e-6), max(ymax - ymin, 1e-6)
    x_lo, x_hi = xmin - 0.14 * xr, xmax + 0.24 * xr
    y_lo, y_hi = ymin - 0.16 * yr, ymax + 0.22 * yr
    ax.set_xlim(x_lo, x_hi)
    ax.set_ylim(y_lo, y_hi)

    # 非支配柏拉圖前緣計算（預設雙小最優 minmin）
    pdir = (opts.get("pareto_dir") or "minmin").lower()
    x_min_better = not pdir.startswith("max")
    y_min_better = not pdir.endswith("max")
    front = []
    for i, pi in enumerate(pts):
        dominated = False
        for j, pj in enumerate(pts):
            if i == j:
                continue
            bx = (pj["x"] <= pi["x"]) if x_min_better else (pj["x"] >= pi["x"])
            by = (pj["y"] <= pi["y"]) if y_min_better else (pj["y"] >= pi["y"])
            sx = (pj["x"] < pi["x"]) if x_min_better else (pj["x"] > pi["x"])
            sy = (pj["y"] < pi["y"]) if y_min_better else (pj["y"] > pi["y"])
            if bx and by and (sx or sy):
                dominated = True
                break
        if not dominated:
            front.append(pi)
    front.sort(key=lambda p: p["x"])
    if len(front) >= 2:
        fx = [p["x"] for p in front]
        fy = [p["y"] for p in front]
        ax.plot(fx, fy, color=blend_hex(theme["colors"][0], 0.65), linestyle="--", linewidth=1.25, zorder=3)

    # 8 方位文字排斥避讓
    cols = theme["colors"]
    placed = []
    offsets_cand = [(0.055, 0.045, "left", "bottom"), (-0.055, 0.045, "right", "bottom"),
                    (0.055, -0.055, "left", "top"), (-0.055, -0.055, "right", "top"),
                    (0.0, 0.075, "center", "bottom"), (0.0, -0.075, "center", "top")]
    ax_xr = max(x_hi - x_lo, 1e-9)
    ax_yr = max(y_hi - y_lo, 1e-9)
    fs_lbl = 7.6 if panel else 8.6

    for idx, p in enumerate(pts):
        col = cols[idx % len(cols)]
        mk = "*" if idx == 0 else MARKERS[idx % len(MARKERS)]
        base_sz = (125 if idx == 0 else 58) if not panel else (98 if idx == 0 else 44)
        if p["s"] is not None:
            s_vals = [q["s"] for q in pts if q["s"] is not None]
            smin, smax = min(s_vals), max(s_vals)
            frac = 0.7 + 0.6 * ((p["s"] - smin) / max(smax - smin, 1e-9)) if smax > smin else 1.0
            base_sz *= frac
        ax.scatter([p["x"]], [p["y"]], s=base_sz, marker=mk,
                   facecolor=col if (idx == 0 or p in front) else "white",
                   edgecolor="white" if idx == 0 else col, linewidths=1.05, zorder=5 if idx == 0 else 4)

        nx = (p["x"] - x_lo) / ax_xr
        ny = (p["y"] - y_lo) / ax_yr
        best_pos = offsets_cand[0]
        best_cost = 1e18
        for ox, oy, ha, va in offsets_cand:
            lx = nx + ox
            ly = ny + oy
            cost = 0.0
            if lx < 0.08 or lx > 0.86 or ly < 0.10 or ly > 0.86:
                cost += 60.0
            for q in pts:
                qnx, qny = (q["x"] - x_lo) / ax_xr, (q["y"] - y_lo) / ax_yr
                if math.hypot(lx - qnx, ly - qny) < 0.11:
                    cost += 15.0
            for (plx, ply) in placed:
                if abs(lx - plx) < 0.22 and abs(ly - ply) < 0.11:
                    cost += 12.0
            if cost < best_cost:
                best_cost = cost
                best_pos = (ox, oy, ha, va)
        placed.append((nx + best_pos[0], ny + best_pos[1]))
        ax.text(p["x"] + best_pos[0] * ax_xr, p["y"] + best_pos[1] * ax_yr, p["name"],
                ha=best_pos[2], va=best_pos[3], fontsize=fs_lbl,
                fontweight="bold" if idx == 0 else "normal",
                color=theme["text_colors"][0] if idx == 0 else "#1A1A1A", zorder=6)

    if not opts.get("xlabel") and len(headers) >= 2:
        opts = dict(opts, xlabel=headers[1])
    if not opts.get("ylabel") and len(headers) >= 3:
        opts = dict(opts, ylabel=headers[2])
    ax.xaxis.set_minor_locator(mticker.AutoMinorLocator(2))
    format_num_ticks(ax, "x")
    format_num_ticks(ax, "y")
    apply_axis_labels(ax, opts, panel=panel)
    return [], []

def render_radar(ax, rows, opts, theme, panel=False):
    # 多維度指標雷達圖（純笛卡兒多邊形座標，零極座標 <clipPath>）
    headers = [h.strip() for h in rows[0]]
    # 自動辨識方向：cols 為方法 or rows 為方法
    row_names = [r[0].strip() for r in rows[1:]]
    if any("本研究" in nm or nm.lower() == "ours" for nm in row_names):
        metrics = [clean_label(h) for h in headers[1:]]
        methods = [clean_label(nm) for nm in row_names]
        raw_mat = np.array([[try_float(r[c]) or 0.0 for c in range(1, len(headers))] for r in rows[1:]], dtype=float).T
    else:
        metrics = [clean_label(nm) for nm in row_names]
        methods = [clean_label(h) for h in headers[1:]]
        raw_mat = np.array([[try_float(r[c]) or 0.0 for c in range(1, len(headers))] for r in rows[1:]], dtype=float)

    K, M = raw_mat.shape  # K metrics, M methods
    max_v = float(np.max(raw_mat)) if raw_mat.size else 1.0
    min_v = float(np.min(raw_mat)) if raw_mat.size else 0.0
    if opts.get("norm") == "1":
        norm_mat = np.zeros_like(raw_mat)
        for ki in range(K):
            rmin, rmax = float(np.min(raw_mat[ki])), float(np.max(raw_mat[ki]))
            norm_mat[ki] = 0.25 + 0.75 * (raw_mat[ki] - rmin) / max(rmax - rmin, 1e-9)
    elif max_v <= 1.05 and min_v >= 0.0:
        norm_mat = raw_mat
    elif max_v <= 100.5 and min_v >= 0.0:
        norm_mat = raw_mat / 100.0
    else:
        norm_mat = raw_mat / max(max_v, 1e-9)

    ax.set_facecolor("white")
    ax.set_aspect("equal")
    for sp in ("top", "right", "bottom", "left"):
        ax.spines[sp].set_visible(False)
    ax.set_xticks([])
    ax.set_yticks([])

    angles = np.linspace(math.pi / 2.0, math.pi / 2.0 - 2.0 * math.pi, K, endpoint=False)
    grid_col = theme["grid_col"]

    # 多邊形資料層先鋪本研究淡底，再疊正多邊形格線，免用 alpha<1
    cols = theme["colors"]
    handles, labels = [], []
    for mi in range(M):
        r_vals = norm_mat[:, mi]
        xs = np.append(r_vals * np.cos(angles), r_vals[0] * np.cos(angles[0]))
        ys = np.append(r_vals * np.sin(angles), r_vals[0] * np.sin(angles[0]))
        col = cols[mi % len(cols)]
        ls = DASHES[mi % len(DASHES)]
        mk = MARKERS[mi % len(MARKERS)]
        lw = 1.9 if mi == 0 else 1.2
        ms = 4.4 if mi == 0 else 3.8
        mfc = col if mi == 0 else "white"
        mec = "white" if mi == 0 else col
        if mi == 0:
            ax.add_patch(Polygon(list(zip(xs[:-1], ys[:-1])), closed=True,
                                 facecolor=blend_hex(col, 0.14), edgecolor="none", zorder=1.5))
        ax.plot(xs, ys, color=col, linestyle=ls, linewidth=lw,
                marker=mk, markersize=ms, markerfacecolor=mfc, markeredgecolor=mec,
                markeredgewidth=0.75, clip_on=False, zorder=5 if mi == 0 else 4)
        handles.append(Line2D([0], [0], color=col, linestyle=ls, linewidth=lw,
                              marker=mk, markersize=ms, markerfacecolor=mfc,
                              markeredgecolor=mec, markeredgewidth=0.75, label=methods[mi]))
        labels.append(methods[mi])

    # 同心正 K 邊形網格與輻射軸線（疊在底色之上保持通透感，仍在線段之下）
    for rad in (0.25, 0.50, 0.75, 1.00):
        rx = np.append(rad * np.cos(angles), rad * np.cos(angles[0]))
        ry = np.append(rad * np.sin(angles), rad * np.sin(angles[0]))
        ax.plot(rx, ry, color="#B8B8B8" if rad == 1.0 else grid_col,
                linestyle="-" if rad == 1.0 else "--", linewidth=0.75 if rad == 1.0 else 0.55, zorder=2.5)
    for ang, m_name in zip(angles, metrics):
        ax.plot([0.0, math.cos(ang)], [0.0, math.sin(ang)], color=grid_col, linewidth=0.55, zorder=2.5)
        tx, ty = 1.13 * math.cos(ang), 1.13 * math.sin(ang)
        ha = "center" if abs(math.cos(ang)) < 0.25 else ("left" if math.cos(ang) > 0 else "right")
        va = "center" if abs(math.sin(ang)) < 0.25 else ("bottom" if math.sin(ang) > 0 else "top")
        ax.text(tx, ty, m_name, ha=ha, va=va, fontsize=7.8 if panel else 9.0, color="#1A1A1A", zorder=6)

    ang_mid = (angles[0] + angles[1]) / 2.0 if len(angles) >= 2 else (math.pi / 4.0)
    cos_m, sin_m = math.cos(ang_mid), math.sin(ang_mid)
    for rad in (0.50, 0.75):
        ax.text(rad * cos_m * 0.92, rad * sin_m * 0.92, f"{int(round(rad * 100))}%",
                ha="center", va="center", fontsize=6.4 if panel else 7.2, color="#666666",
                bbox={"facecolor": "white", "edgecolor": "none", "pad": 0.6}, zorder=3.2)

    lim = 1.38 if panel else 1.36
    ax.set_xlim(-lim, lim)
    ax.set_ylim(-lim + 0.04, lim + 0.06)
    leg_mode = (opts.get("legend") or "top").lower()
    if M > 1 and leg_mode != "shared":
        place_legend(ax, handles, labels, leg_mode if leg_mode in ("top", "none", "0") else "top", panel=panel)
    return handles, labels

def render_heatmap(ax, rows, opts, theme, cax=None, panel=False):
    headers = [clean_label(h.strip()) for h in rows[0][1:]]
    ylabels = [clean_label(r[0].strip()) for r in rows[1:]]
    mat = np.array([[try_float(c) or 0.0 for c in r[1:]] for r in rows[1:]], dtype=float)
    nr, nc = mat.shape
    vmin, vmax = float(np.min(mat)), float(np.max(mat))
    vspan = max(vmax - vmin, 1e-9)
    cmap = plt.get_cmap(opts.get("cmap") or theme["cmap"])

    best_mode = (opts.get("best") or "").lower()
    best_r, best_c = -1, -1
    if best_mode == "min":
        best_r, best_c = np.unravel_index(np.argmin(mat), mat.shape)
    elif best_mode == "max":
        best_r, best_c = np.unravel_index(np.argmax(mat), mat.shape)

    ax.set_facecolor("white")
    for r in range(nr):
        for c in range(nc):
            norm = (mat[r, c] - vmin) / vspan
            rgba = cmap(norm)
            ax.add_patch(Rectangle((c, nr - 1 - r), 1.0, 1.0, facecolor=rgba, edgecolor="white", linewidth=0.9, zorder=2))
            lum = 0.299 * rgba[0] + 0.587 * rgba[1] + 0.114 * rgba[2]
            tcol = "white" if lum < 0.54 else "#1A1A1A"
            is_best = (r == best_r and c == best_c)
            ax.text(c + 0.5, nr - 0.5 - r, f"{mat[r, c]:g}", ha="center", va="center",
                    fontsize=7.6 if panel else 8.8,
                    fontweight="bold" if is_best else "normal", color=tcol, zorder=4)
            if is_best:
                ax.add_patch(Rectangle((c + 0.04, nr - 1 - r + 0.04), 0.92, 0.92,
                                       fill=False, edgecolor=theme["colors"][0], linewidth=1.8, zorder=5))

    ax.set_xlim(0, nc)
    ax.set_ylim(0, nr)
    ax.set_xticks(np.arange(nc) + 0.5)
    ax.set_xticklabels(headers, fontsize=7.8 if panel else 8.8)
    ax.set_yticks(np.arange(nr) + 0.5)
    ax.set_yticklabels(ylabels[::-1], fontsize=7.8 if panel else 8.8)
    ax.tick_params(axis="both", which="both", length=0)
    for sp in ("top", "right", "bottom", "left"):
        ax.spines[sp].set_color(theme["spine_col"])
        ax.spines[sp].set_linewidth(0.75)

    # 純向量連續階梯色棒（優先放入專用 cax 以納入 constrained_layout）
    if cax is None:
        cax = ax.inset_axes([1.03, 0.0, 0.04, 1.0])
    nsteps = 84
    for k in range(nsteps):
        rgba = cmap(k / max(nsteps - 1, 1))
        cax.add_patch(Rectangle((0, k / nsteps), 1.0, 1.0 / nsteps + 0.002, facecolor=rgba, edgecolor="none"))
    cax.set_xlim(0, 1)
    cax.set_ylim(0, 1)
    cax.set_xticks([])
    cax.yaxis.tick_right()
    ticks_norm = [0.0, 0.25, 0.5, 0.75, 1.0]
    cax.set_yticks(ticks_norm)
    cax.set_yticklabels([f"{vmin + t * vspan:g}" for t in ticks_norm], fontsize=7.2 if panel else 8.0)
    cax.tick_params(axis="y", direction="in", length=2.4, width=0.5, colors=theme["spine_col"])
    for sp in ("top", "right", "bottom", "left"):
        cax.spines[sp].set_color(theme["spine_col"])
        cax.spines[sp].set_linewidth(0.6)
    apply_axis_labels(ax, opts, panel=panel)
    return [], []

def render_gantt(ax, rows, opts, theme, panel=False):
    # 支援 (A) 排班班表矩陣（人員 × 天數）與 (B) 資源時段甘特條（資源,任務,開始,結束[,組別]）
    headers = [h.strip() for h in rows[0]]
    hl = [h.lower() for h in headers]
    has_start = any(k in h for h in hl for k in ("start", "開始", "begin", "起"))
    has_end = any(k in h for h in hl for k in ("end", "結束", "finish", "迄"))
    is_interval = (opts.get("gantt_mode") or "").lower() == "interval" or (len(headers) >= 4 and has_start and has_end)
    cols, tints, bcols = theme["colors"], theme["tints"], theme["borders"]
    use_h = theme["use_hatches"]

    if is_interval:
        apply_pub_axes(ax, opts, theme, panel=panel, grid_x=True, grid_y=False)
        lanes = []
        for r in rows[1:]:
            res = clean_label(r[0].strip())
            if res not in lanes:
                lanes.append(res)
        grps = []
        tmin, tmax = math.inf, -math.inf
        bars = []
        for r in rows[1:]:
            res = clean_label(r[0].strip())
            task = clean_label(r[1].strip())
            st, en = try_float(r[2]) or 0.0, try_float(r[3]) or 0.0
            grp = clean_label(r[4].strip()) if len(r) >= 5 and r[4].strip() else task
            if grp not in grps:
                grps.append(grp)
            tmin, tmax = min(tmin, st), max(tmax, en)
            bars.append((lanes.index(res), task, st, en, grps.index(grp)))
        nl = len(lanes)
        bh = 0.56
        ax.set_xlim(tmin, tmax + 0.05 * max(tmax - tmin, 1e-6))
        ax.set_ylim(-0.55, nl - 0.45)
        for li, task, st, en, gi in bars:
            y_pos = nl - 1 - li
            fc = cols[0] if (gi == 0 and not theme["is_bw"]) else tints[gi % len(tints)]
            ec = bcols[gi % len(bcols)]
            ax.barh(y_pos, en - st, left=st, height=bh, color=fc, edgecolor=ec, linewidth=0.75, zorder=3)
            pat = HATCHES[gi % len(HATCHES)] if use_h else ""
            if pat:
                register_hatch(ax, st, y_pos - bh / 2, en, y_pos + bh / 2, pat, ec, lw=0.45, zorder=3.4)
            ax.text((st + en) / 2.0, y_pos, task, ha="center", va="center",
                    fontsize=7.2 if panel else 8.0, color="white" if (gi == 0 and not pat) else "#1A1A1A",
                    bbox={"facecolor": "white", "edgecolor": "none", "pad": 0.8} if pat else None, zorder=5)
        ax.set_yticks(np.arange(nl))
        ax.set_yticklabels(lanes[::-1], fontsize=7.8 if panel else 8.8)
        ax.tick_params(axis="y", which="minor", left=False, right=False)
        format_num_ticks(ax, "x")
        apply_axis_labels(ax, opts, panel=panel)
        return [], []

    # 排班班表矩陣模式
    days = [clean_label(h) for h in headers[1:]]
    nurses = [clean_label(r[0].strip()) for r in rows[1:]]
    nr, nc = len(nurses), len(days)
    shift_map = {
        "1": (0, "早"), "d": (0, "早"), "早": (0, "早"), "早班": (0, "早"),
        "2": (1, "小夜"), "e": (1, "小夜"), "小夜": (1, "小夜"), "晚": (1, "小夜"),
        "3": (2, "大夜"), "n": (2, "大夜"), "大夜": (2, "大夜"), "夜": (2, "大夜"),
        "4": (3, "休"), "o": (3, "休"), "off": (3, "休"), "休": (3, "休"), "-": (3, "休"),
    }
    ax.set_facecolor("white")
    ax.set_xlim(0, nc)
    ax.set_ylim(0, nr)
    seen_types = set()
    shift_lbl_mode = (opts.get("labels") or "code").lower()
    for r in range(nr):
        for c in range(nc):
            raw_v = rows[r + 1][c + 1].strip() if c + 1 < len(rows[r + 1]) else "4"
            idx_s, cname = shift_map.get(raw_v.lower(), (min(abs(hash(raw_v)) % 3, 2), clean_label(raw_v)))
            seen_types.add(idx_s)
            if idx_s == 3:
                fc, ec = "#F7F8FA" if not theme["is_bw"] else "#FFFFFF", "#D0D4DA"
            else:
                fc = blend_hex(cols[idx_s % len(cols)], 0.24) if not theme["is_bw"] else tints[idx_s % len(tints)]
                ec = "white"
            ax.add_patch(Rectangle((c + 0.04, nr - 1 - r + 0.05), 0.92, 0.90,
                                   facecolor=fc, edgecolor=ec, linewidth=0.75, zorder=2))
            if use_h and idx_s < 3 and HATCHES[idx_s + 1]:
                register_hatch(ax, c + 0.04, nr - 1 - r + 0.05, c + 0.96, nr - 1 - r + 0.95,
                               HATCHES[idx_s + 1], "#111111", lw=0.45, zorder=2.6)
            disp = cname if shift_lbl_mode == "zh" else clean_label(raw_v)
            tc = "#8C8C8C" if idx_s == 3 else ("white" if (theme["is_bw"] and idx_s == 0) else bcols[idx_s % len(bcols)])
            ax.text(c + 0.5, nr - 0.5 - r, disp, ha="center", va="center",
                    fontsize=7.3 if panel else 8.4,
                    fontweight="bold" if idx_s < 3 else "normal",
                    color="#1A1A1A" if (use_h and idx_s in (1, 2)) else tc,
                    bbox={"facecolor": "white", "edgecolor": "none", "pad": 0.6} if (use_h and idx_s in (1, 2)) else None, zorder=5)

    ax.set_xticks(np.arange(nc) + 0.5)
    ax.set_xticklabels(days, fontsize=7.6 if panel else 8.8)
    ax.set_yticks(np.arange(nr) + 0.5)
    ax.set_yticklabels(nurses[::-1], fontsize=7.6 if panel else 8.8)
    ax.tick_params(axis="both", which="both", length=0)
    for sp in ("top", "right", "bottom", "left"):
        ax.spines[sp].set_color(theme["spine_col"])
        ax.spines[sp].set_linewidth(0.75)

    shift_legend_names = [(0, "早班 (1)"), (1, "小夜 (2)"), (2, "大夜 (3)"), (3, "休假 (4)")]
    handles, labels = [], []
    for idx_s, sname in shift_legend_names:
        if idx_s not in seen_types:
            continue
        fc = "#F7F8FA" if idx_s == 3 else (blend_hex(cols[idx_s % len(cols)], 0.24) if not theme["is_bw"] else tints[idx_s % len(tints)])
        ec = "#B0B5BC" if idx_s == 3 else bcols[idx_s % len(bcols)]
        pat = HATCHES[idx_s + 1] if (use_h and idx_s < 3) else None
        handles.append(Patch(facecolor=fc, edgecolor=ec, linewidth=0.75, hatch=pat, label=sname))
        labels.append(sname)
    if handles:
        leg_mode = (opts.get("legend") or "top").lower()
        if panel and leg_mode == "top":
            ax.legend(handles, labels, loc="lower center", bbox_to_anchor=(0.5, 1.02),
                      ncol=2, frameon=False, fontsize=7.0, handlelength=1.4, columnspacing=0.8)
        else:
            place_legend(ax, handles, labels, leg_mode, panel=panel)
    apply_axis_labels(ax, opts, panel=panel)
    return handles, labels

def render_cd(ax, rows, opts, theme, panel=False):
    headers = [h.strip() for h in rows[0]]
    pairs = []
    cd_val = try_float(opts.get("cd", ""))
    if len(headers) == 2 and any("rank" in h.lower() or "排名" in h for h in headers):
        for r in rows[1:]:
            if len(r) >= 2 and try_float(r[1]) is not None:
                pairs.append((clean_label(r[0].strip()), float(try_float(r[1]))))
    else:
        start_c = 1 if try_float(rows[1][0]) is None else 0
        names = [clean_label(h) for h in headers[start_c:]]
        mat = np.array([[try_float(r[c]) for c in range(start_c, len(headers))] for r in rows[1:]], dtype=float)
        if opts.get("higher_better") == "1":
            mat = -mat
        ranks = np.array([stats.rankdata(row) for row in mat])
        avg_ranks = np.mean(ranks, axis=0)
        pairs = list(zip(names, avg_ranks))
        k = len(names)
        n_inst = len(mat)
        q_table = {2: 1.960, 3: 2.344, 4: 2.569, 5: 2.728, 6: 2.850, 7: 2.949, 8: 3.031, 9: 3.102, 10: 3.164}
        q = q_table.get(k, 2.728)
        if cd_val is None:
            cd_val = q * math.sqrt(k * (k + 1) / (6.0 * max(n_inst, 1)))
    if cd_val is None:
        cd_val = 0.8

    pairs.sort(key=lambda x: x[1])
    k = len(pairs)
    lo_r, hi_r = 1.0, float(max(k, 2))
    ax.set_facecolor("white")
    for sp in ("top", "right", "bottom", "left"):
        ax.spines[sp].set_visible(False)
    ax.set_xticks([])
    ax.set_yticks([])

    half = math.ceil(k / 2.0)
    left_items = pairs[:half]
    right_items = pairs[half:][::-1]

    # 先計算 cliques 決定主軸下方最低橫槓 y，讓整個 CD 圖上下高度緊湊無大片留白
    cliques = []
    if opts.get("cliques"):
        name_to_idx = {nm: i for i, (nm, _) in enumerate(pairs)}
        for grp in opts["cliques"].split(","):
            pts = [name_to_idx[clean_label(g.strip())] for g in grp.split("-") if clean_label(g.strip()) in name_to_idx]
            if len(pts) >= 2:
                cliques.append((min(pts), max(pts)))
    else:
        for i in range(k):
            j = i
            while j + 1 < k and (pairs[j + 1][1] - pairs[i][1]) <= cd_val + 1e-9:
                j += 1
            if j > i and (not cliques or j > cliques[-1][1]):
                cliques.append((i, j))

    n_rows = max(len(left_items), len(right_items), 1)
    row_step = 0.145
    axis_y = 0.72
    first_row_y = axis_y - max(0.20, len(cliques) * 0.055 + 0.09)
    min_row_y = first_row_y - (n_rows - 1) * row_step

    ax.set_xlim(lo_r - 1.85, hi_r + 1.85)
    ax.set_ylim(min_row_y - 0.09, 1.04)

    cd_y = 0.90
    ax.plot([lo_r, lo_r + cd_val], [cd_y, cd_y], color="#1A1A1A", linewidth=1.35)
    ax.plot([lo_r, lo_r], [cd_y - 0.025, cd_y + 0.025], color="#1A1A1A", linewidth=1.1)
    ax.plot([lo_r + cd_val, lo_r + cd_val], [cd_y - 0.025, cd_y + 0.025], color="#1A1A1A", linewidth=1.1)
    ax.text(lo_r + cd_val / 2.0, cd_y + 0.04, f"CD = {cd_val:.2f}", ha="center", va="bottom",
            fontsize=8.0 if panel else 9.0, fontweight="bold", color="#1A1A1A")

    ax.plot([lo_r, hi_r], [axis_y, axis_y], color="#1A1A1A", linewidth=1.05)
    for tick in range(1, k + 1):
        ax.plot([tick, tick], [axis_y, axis_y + 0.032], color="#1A1A1A", linewidth=0.9)
        ax.text(tick, axis_y + 0.048, str(tick), ha="center", va="bottom",
                fontsize=8.0 if panel else 9.0, color="#1A1A1A")
        if tick < k:
            ax.plot([tick + 0.5, tick + 0.5], [axis_y, axis_y + 0.018], color="#1A1A1A", linewidth=0.6)

    fs_lbl = 8.2 if panel else 9.2
    best_col = theme["text_colors"][0]
    for idx, (nm, rk) in enumerate(left_items):
        y_row = first_row_y - idx * row_step
        col = best_col if idx == 0 else "#1A1A1A"
        ax.plot([rk, rk, lo_r - 0.35], [axis_y, y_row, y_row], color=col, linewidth=1.05 if idx == 0 else 0.85)
        ax.text(lo_r - 0.42, y_row, f"{nm} ({rk:.2f})", ha="right", va="center",
                fontsize=fs_lbl, fontweight="bold" if idx == 0 else "normal", color=col)

    for idx, (nm, rk) in enumerate(right_items):
        y_row = first_row_y - idx * row_step
        ax.plot([rk, rk, hi_r + 0.35], [axis_y, y_row, y_row], color="#1A1A1A", linewidth=0.85)
        ax.text(hi_r + 0.42, y_row, f"{nm} ({rk:.2f})", ha="left", va="center", fontsize=fs_lbl, color="#1A1A1A")

    for ci, (a, b) in enumerate(cliques):
        cy = axis_y - 0.055 - ci * 0.048
        ax.plot([pairs[a][1] - 0.05, pairs[b][1] + 0.05], [cy, cy], color="#1A1A1A", linewidth=2.6, solid_capstyle="butt")
    return [], []

def dispatch_chart(ax, rows, opts, panel=False, cax=None):
    typ = (opts.get("type") or "line").strip().lower()
    theme = get_theme(opts)
    if typ == "line":
        return render_line_or_band(ax, rows, opts, theme, panel=panel, is_band=False)
    if typ == "band":
        return render_line_or_band(ax, rows, opts, theme, panel=panel, is_band=True)
    if typ in ("raincloud", "violin"):
        return render_raincloud_or_box(ax, rows, opts, theme, panel=panel, raincloud=True)
    if typ == "box":
        return render_raincloud_or_box(ax, rows, opts, theme, panel=panel, raincloud=False)
    if typ == "bar":
        return render_bar(ax, rows, opts, theme, panel=panel)
    if typ == "hbar":
        return render_hbar(ax, rows, opts, theme, panel=panel)
    if typ == "stacked":
        return render_stacked(ax, rows, opts, theme, panel=panel)
    if typ == "combo":
        return render_combo(ax, rows, opts, theme, panel=panel)
    if typ in ("pareto", "scatter"):
        return render_pareto(ax, rows, opts, theme, panel=panel)
    if typ == "radar":
        return render_radar(ax, rows, opts, theme, panel=panel)
    if typ == "heatmap":
        return render_heatmap(ax, rows, opts, theme, cax=cax, panel=panel)
    if typ in ("gantt", "schedule"):
        return render_gantt(ax, rows, opts, theme, panel=panel)
    if typ == "cd":
        return render_cd(ax, rows, opts, theme, panel=panel)
    raise ValueError(f"unsupported chart type for emf engine: {typ}")

def parse_composite_placements(opts, panels):
    lay = (opts.get("layout") or "").strip().lower()
    n = len(panels)
    if lay == "1+2" and n >= 3:
        return 2, 2, [(0, slice(0, 2), 0), (1, slice(0, 1), 1), (1, slice(1, 2), 2)]
    if lay == "2+1" and n >= 3:
        return 2, 2, [(0, slice(0, 1), 0), (0, slice(1, 2), 1), (1, slice(0, 2), 2)]
    if lay == "1+3" and n >= 4:
        return 2, 3, [(0, slice(0, 3), 0), (1, slice(0, 1), 1), (1, slice(1, 2), 2), (1, slice(2, 3), 3)]
    if lay == "3+1" and n >= 4:
        return 2, 3, [(0, slice(0, 1), 0), (0, slice(1, 2), 1), (0, slice(2, 3), 2), (1, slice(0, 3), 3)]

    cols = int(opts["cols"]) if opts.get("cols", "").isdigit() and int(opts["cols"]) >= 1 else 2
    if "x" in lay:
        ps = lay.split("x", 1)
        if ps[0].strip().isdigit() and ps[1].strip().isdigit():
            cols = max(1, int(ps[1].strip()))
    placements = []
    r, c = 0, 0
    for pi, p in enumerate(panels):
        popts = p.get("opts", {})
        sp = int(popts["span"]) if popts.get("span", "").isdigit() and int(popts["span"]) > 1 else 1
        sp = min(sp, cols)
        if c + sp > cols:
            r += 1
            c = 0
        placements.append((r, slice(c, c + sp), pi))
        c += sp
        if c >= cols:
            r += 1
            c = 0
    nrows = (r + 1) if c > 0 else max(r, 1)
    return nrows, cols, placements

def render_single(job, out_dir):
    rows = read_csv_rows(job["csv"])
    opts = job.get("opts", {})
    w_cm = float(job.get("w_cm", 15.0))
    h_cm = float(job.get("h_cm", 8.5))
    panel = opts.get("panel") == "1"
    typ = (opts.get("type") or "line").lower()

    if typ == "cd":
        fig = plt.figure(figsize=(w_cm / 2.54, h_cm / 2.54), dpi=300)
        ax = fig.add_subplot(111)
        fig.subplots_adjust(left=0.02, right=0.98, top=0.96, bottom=0.04)
        dispatch_chart(ax, rows, opts, panel=panel)
    elif typ == "heatmap":
        fig = plt.figure(figsize=(w_cm / 2.54, h_cm / 2.54), dpi=300, layout="constrained")
        gs = fig.add_gridspec(1, 2, width_ratios=[18, 1], wspace=0.06)
        ax = fig.add_subplot(gs[0, 0])
        cax = fig.add_subplot(gs[0, 1])
        fig.set_constrained_layout_pads(w_pad=0.03, h_pad=0.03, hspace=0.02, wspace=0.04)
        dispatch_chart(ax, rows, opts, panel=panel, cax=cax)
    else:
        fig = plt.figure(figsize=(w_cm / 2.54, h_cm / 2.54), dpi=300, layout="constrained")
        ax = fig.add_subplot(111)
        fig.set_constrained_layout_pads(w_pad=0.025, h_pad=0.025, hspace=0.02, wspace=0.02)
        dispatch_chart(ax, rows, opts, panel=panel)

    fig.canvas.draw()
    finalize_inset_connectors(fig)
    finalize_deferred_hatches(fig)

    pdf_path = os.path.join(out_dir, job["key"] + ".pdf")
    fig.savefig(pdf_path, format="pdf", bbox_inches="tight", pad_inches=0.05, facecolor="white", edgecolor="none")
    plt.close(fig)

def render_composite(job, out_dir):
    opts = job.get("opts", {})
    panels = job["panels"]
    w_cm = float(job.get("w_cm", 15.0))
    h_cm = float(job.get("h_cm", 11.4))
    nrows, ncols, placements = parse_composite_placements(opts, panels)
    is_trellis = (opts.get("trellis") == "1" or nrows >= 4)
    col_hdrs = [clean_label(s.strip()) for s in opts.get("col_headers", "").split(",") if s.strip()]
    row_hdrs = [clean_label(s.strip()) for s in opts.get("row_headers", "").split(",") if s.strip()]

    fig = plt.figure(figsize=(w_cm / 2.54, h_cm / 2.54), dpi=300, layout="constrained")
    if is_trellis:
        if opts.get("subcap_below") == "1":
            h_pad_in = 0.14
            fig.set_constrained_layout_pads(w_pad=0.035, h_pad=h_pad_in, wspace=0.045, hspace=0.11)
        else:
            h_pad_in = 0.03 if col_hdrs else 0.05
            fig.set_constrained_layout_pads(w_pad=0.025, h_pad=h_pad_in, wspace=0.035, hspace=0.045 if col_hdrs else 0.075)
    else:
        h_pad_in = 0.22 if nrows > 1 else 0.04
        fig.set_constrained_layout_pads(w_pad=0.05, h_pad=h_pad_in, wspace=0.05, hspace=0.14 if nrows > 1 else 0.04)
    gs = fig.add_gridspec(nrows, ncols)

    panel_axes = []  # (row_idx, [axs...], subcap, popts)
    shared_handles, shared_labels = [], []
    seen_leg_lbls = set()

    for (r_idx, col_sl, pi) in placements:
        p = panels[pi]
        popts = dict(p.get("opts", {}))
        if is_trellis:
            popts["_trellis"] = "1"
            popts["_nrows"] = str(nrows)
            popts["_ncols"] = str(ncols)
            popts.pop("xlabel", None)
            popts.pop("ylabel", None)
            for inh_k in ("y_focus", "xlog", "y_ratio", "y_pct", "solid", "y_cap", "ymax", "ymin", "hline"):
                if opts.get(inh_k) and inh_k not in popts:
                    popts[inh_k] = opts[inh_k]
        rows = read_csv_rows(p["csv"])
        typ = (popts.get("type") or "line").lower()
        if typ == "heatmap":
            subgs = gs[r_idx, col_sl].subgridspec(1, 2, width_ratios=[18, 1], wspace=0.06)
            ax = fig.add_subplot(subgs[0, 0])
            cax = fig.add_subplot(subgs[0, 1])
            axs = [ax, cax]
        else:
            ax = fig.add_subplot(gs[r_idx, col_sl])
            cax = None
            axs = [ax]

        hs, ls = dispatch_chart(ax, rows, popts, panel=True, cax=cax)
        c_start = col_sl.start if isinstance(col_sl.start, int) else 0
        subcap_clean = clean_label(p.get("subcap", ""))
        if is_trellis:
            use_bot_cap = (not col_hdrs and bool(subcap_clean) and opts.get("subcap_below") == "1")
            if r_idx < nrows - 1 and opts.get("share_x", "1") != "0" and not use_bot_cap:
                ax.tick_params(axis="x", labelbottom=False)
            elif r_idx == nrows - 1 and opts.get("xlabel") and not use_bot_cap:
                ax.set_xlabel(clean_label(opts["xlabel"]), fontsize=7.6 if ncols >= 4 else 8.2, labelpad=2.6, color="#111111")
            if c_start > 0 and opts.get("share_y") == "1":
                ax.tick_params(axis="y", labelleft=False)
            if col_hdrs and r_idx == 0 and c_start < len(col_hdrs):
                ax.set_title(col_hdrs[c_start], fontsize=8.8, pad=4.0, fontweight="bold", color="#111111")
            elif not col_hdrs and subcap_clean and not use_bot_cap:
                ax.set_title(subcap_clean, fontsize=7.6 if nrows >= 5 else 8.0, pad=2.8, fontweight="bold", color="#111111")
            if row_hdrs and c_start == 0 and r_idx < len(row_hdrs):
                ax.set_ylabel(row_hdrs[r_idx], fontsize=7.8 if nrows >= 6 else 8.2, labelpad=5.2, fontweight="bold", color="#111111")
            elif not row_hdrs and c_start == 0 and opts.get("ylabel"):
                ax.set_ylabel(clean_label(opts["ylabel"]), fontsize=7.8, labelpad=4.2, color="#111111")
        for h, l in zip(hs, ls):
            if l not in seen_leg_lbls:
                seen_leg_lbls.add(l)
                shared_handles.append(h)
                shared_labels.append(l)
        bot_sc = subcap_clean if (not is_trellis or (not col_hdrs and opts.get("subcap_below") == "1")) else ""
        panel_axes.append((r_idx, axs, bot_sc, popts))

    if (opts.get("legend") or "").lower() == "shared" and shared_handles:
        tot_leg_ch = sum(len(s) for s in shared_labels)
        leg_ncol = 2 if (len(shared_handles) == 4 and tot_leg_ch >= 34) else min(len(shared_handles), 6)
        leg_f = fig.legend(shared_handles, shared_labels, loc="outside upper center",
                           ncol=leg_ncol, frameon=True, fancybox=False, framealpha=1.0,
                           facecolor="#FFFFFF", edgecolor="#1A1A1A", fontsize=8.4,
                           handlelength=2.65, columnspacing=1.35, borderpad=0.36)
        leg_f.get_frame().set_linewidth(0.65)

    fig.canvas.draw()
    renderer = fig.canvas.get_renderer()
    fig_h_pt = fig.get_figheight() * 72.0

    # 若跨排間距不足以清爽容納子圖說明，擴大 h_pad 重排一次
    if nrows > 1 and any(sc for (_, _, sc, _) in panel_axes):
        row_ymin, row_ymax = {}, {}
        inv_fig = fig.transFigure.inverted()
        for (r_idx, axs, _, _) in panel_axes:
            for a in axs:
                tb = a.get_tightbbox(renderer)
                if tb is None:
                    continue
                (x0, y0), (x1, y1) = inv_fig.transform([(tb.x0, tb.y0), (tb.x1, tb.y1)])
                row_ymin[r_idx] = min(row_ymin.get(r_idx, 1.0), y0)
                row_ymax[r_idx] = max(row_ymax.get(r_idx, 0.0), y1)
        min_gap_pt = 999.0
        for ri in range(nrows - 1):
            if ri in row_ymin and (ri + 1) in row_ymax:
                min_gap_pt = min(min_gap_pt, (row_ymin[ri] - row_ymax[ri + 1]) * fig_h_pt)
        target_gap = 18.5 if nrows >= 4 else 22.0
        if min_gap_pt < target_gap:
            extra_in = (target_gap + 1.0 - min_gap_pt) / 72.0
            fig.set_constrained_layout_pads(h_pad=h_pad_in + extra_in)
            fig.canvas.draw()
            renderer = fig.canvas.get_renderer()

    finalize_inset_connectors(fig)
    finalize_deferred_hatches(fig)

    # 依每排實際緊緻底緣水平對齊輸出 (a) / (b) / (c) / (d) 子圖說明
    inv_fig = fig.transFigure.inverted()
    row_min_y = {}
    panel_x_ctr = []
    for (r_idx, axs, subcap, popts) in panel_axes:
        x0s, x1s, y0s = [], [], []
        for a in axs:
            tb = a.get_tightbbox(renderer)
            if tb is None:
                continue
            (fx0, fy0), (fx1, fy1) = inv_fig.transform([(tb.x0, tb.y0), (tb.x1, tb.y1)])
            x0s.append(fx0); x1s.append(fx1); y0s.append(fy0)
        main_pos = axs[0].get_position()
        cx = (min(x0s) + max(x1s)) / 2.0 if len(axs) > 1 and x0s else (main_pos.x0 + main_pos.x1) / 2.0
        ry0 = min(y0s) if y0s else main_pos.y0
        row_min_y[r_idx] = min(row_min_y.get(r_idx, 1.0), ry0)
        panel_x_ctr.append((r_idx, cx, subcap))

    dy_cap = (3.5 if nrows >= 4 else 5.0) / fig_h_pt
    fs_sub = 8.0 if nrows >= 4 else 9.5
    for (r_idx, cx, subcap) in panel_x_ctr:
        if not subcap:
            continue
        fig.text(cx, row_min_y[r_idx] - dy_cap, subcap, ha="center", va="top",
                 fontsize=fs_sub, color="#111111")

    pdf_path = os.path.join(out_dir, job["key"] + ".pdf")
    fig.savefig(pdf_path, format="pdf", bbox_inches="tight", pad_inches=0.11 if is_trellis else 0.05, facecolor="white", edgecolor="none")
    plt.close(fig)

def render_job(job, out_dir):
    if job.get("panels"):
        render_composite(job, out_dir)
    else:
        render_single(job, out_dir)

def main():
    jobs_file = sys.argv[1]
    out_dir = sys.argv[2]
    os.makedirs(out_dir, exist_ok=True)
    with open(jobs_file, "r", encoding="utf-8") as f:
        jobs = json.load(f)
    for job in jobs:
        render_job(job, out_dir)

if __name__ == "__main__":
    main()
`
