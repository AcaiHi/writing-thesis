package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// OleAsset 是一個可嵌入的 OLE 物件與其預覽圖（或 PureEMF 純向量 EMF 圖檔）。
type OleAsset struct {
	ProgID           string
	Bin, Img         []byte
	BinExt, ImgExt   string
	DxaOrig, DyaOrig int
	W, H             float64 // pt
	Position         int     // 半點，負值表示往下移
	PureEMF          bool    // true 時以 <w:pict> 純向量 EMF 嵌入，不封裝 OLE
}

func hashOf(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])[:12]
}

// skillScript 依序探測配套自動化腳本：環境變數覆寫 -> 執行檔鄰近 scripts/ -> 常見 Agent skills 目錄。
func skillScript(skill, script string) string {
	envKey := "THESISGEN_" + strings.ToUpper(strings.ReplaceAll(strings.TrimPrefix(skill, "using-"), "-", "_")) + "_SCRIPT"
	if p := strings.TrimSpace(os.Getenv(envKey)); p != "" {
		return p
	}
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "..", "scripts", script),
			filepath.Join(exeDir, "scripts", script),
		)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".agents-hub", "skills", skill, "scripts", script),
			filepath.Join(home, ".claude", "skills", skill, "scripts", script),
			filepath.Join(home, ".gemini", "config", "skills", skill, "scripts", script),
			filepath.Join(home, ".gemini", "antigravity-cli", "skills", skill, "scripts", script),
		)
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return script
}

// findMathTypePrefs 優先使用 MATHTYPE_PREFS 環境變數，否則自動探測常見 MathType 7 安裝路徑下的 Times+Symbol 12.eqp。
func findMathTypePrefs() string {
	if p := strings.TrimSpace(os.Getenv("MATHTYPE_PREFS")); p != "" {
		return p
	}
	for _, cand := range []string{
		`C:\Program Files (x86)\MathType\Preferences\Times+Symbol 12.eqp`,
		`C:\Program Files\MathType\Preferences\Times+Symbol 12.eqp`,
	} {
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return ""
}

// mathTypeAssets 為每條複雜陳列公式取得 MathType 物件。結果以 LaTeX 的雜湊快取在 cache 目錄；
// 缺少的公式一次批次交給 using-mathtype 的 tex_to_mathtype.py 產生，再從容器 docx 拆出物件。
func mathTypeAssets(texs []string, cache string) (map[string]*OleAsset, error) {
	out := map[string]*OleAsset{}
	if len(texs) == 0 {
		return out, nil
	}
	dir := filepath.Join(cache, "mathtype")
	os.MkdirAll(dir, 0o755)
	var todo []string
	seen := map[string]bool{}
	for _, t := range texs {
		if seen[t] {
			continue
		}
		seen[t] = true
		if _, err := os.Stat(filepath.Join(dir, hashOf(t)+".json")); err != nil {
			todo = append(todo, t)
		}
	}
	if len(todo) > 0 {
		list := filepath.Join(dir, "batch.txt")
		if err := os.WriteFile(list, []byte(strings.Join(todo, "\n")+"\n"), 0o644); err != nil {
			return nil, err
		}
		container := filepath.Join(dir, "batch.docx")
		os.Remove(container)
		args := []string{skillScript("using-mathtype", "tex_to_mathtype.py"), container, "--file", list}
		if prefs := findMathTypePrefs(); prefs != "" {
			args = append(args, "--prefs", prefs)
		}
		cmd := exec.Command("python", args...)
		cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8")
		msg, err := cmd.CombinedOutput()
		if err != nil {
			return nil, fmt.Errorf("tex_to_mathtype.py failed: %v\n%s", err, msg)
		}
		objs, err := harvestOLE(container)
		if err != nil {
			return nil, err
		}
		if len(objs) != len(todo) {
			return nil, fmt.Errorf("MathType container has %d objects for %d equations:\n%s", len(objs), len(todo), msg)
		}
		for k, t := range todo {
			h := hashOf(t)
			a := objs[k]
			os.WriteFile(filepath.Join(dir, h+".bin"), a.Bin, 0o644)
			os.WriteFile(filepath.Join(dir, h+"."+a.ImgExt), a.Img, 0o644)
			meta, _ := json.Marshal(map[string]any{"tex": t, "dxa": a.DxaOrig, "dya": a.DyaOrig, "w": a.W, "h": a.H, "pos": a.Position, "img": a.ImgExt})
			os.WriteFile(filepath.Join(dir, h+".json"), meta, 0o644)
		}
	}
	for t := range seen {
		h := hashOf(t)
		var m struct {
			Dxa, Dya int
			W, H     float64
			Pos      int
			Img      string
		}
		b, err := os.ReadFile(filepath.Join(dir, h+".json"))
		if err != nil {
			return nil, err
		}
		json.Unmarshal(b, &m)
		bin, err1 := os.ReadFile(filepath.Join(dir, h+".bin"))
		img, err2 := os.ReadFile(filepath.Join(dir, h+"."+m.Img))
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("MathType cache incomplete for %s; delete %s and rebuild", t, dir)
		}
		out[t] = &OleAsset{ProgID: "Equation.DSMT4", Bin: bin, Img: img, BinExt: "bin", ImgExt: m.Img,
			DxaOrig: m.Dxa, DyaOrig: m.Dya, W: m.W, H: m.H, Position: m.Pos}
	}
	return out, nil
}

var (
	reObj   = regexp.MustCompile(`(?s)<w:r[ >].*?</w:r>`)
	reDxa   = regexp.MustCompile(`w:dxaOrig="(\d+)" w:dyaOrig="(\d+)"`)
	reStyle = regexp.MustCompile(`width:([\d.]+)pt;height:([\d.]+)pt`)
	reImgID = regexp.MustCompile(`<v:imagedata r:id="(\w+)"`)
	reOleID = regexp.MustCompile(`<o:OLEObject [^>]*r:id="(\w+)"`)
	rePos   = regexp.MustCompile(`<w:position w:val="(-?\d+)"/>`)
	reRel   = regexp.MustCompile(`<Relationship Id="(\w+)" Type="[^"]+" Target="([^"]+)"/>`)
)

// harvestOLE 依文件順序取出容器 docx 中每個 w:object 的 OLE 資料、預覽圖與尺寸。
func harvestOLE(path string) ([]*OleAsset, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	files := map[string][]byte{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = b
	}
	rels := map[string]string{}
	for _, m := range reRel.FindAllStringSubmatch(string(files["word/_rels/document.xml.rels"]), -1) {
		rels[m[1]] = m[2]
	}
	var out []*OleAsset
	for _, r := range reObj.FindAllString(string(files["word/document.xml"]), -1) {
		if !strings.Contains(r, "<w:object") {
			continue
		}
		a := &OleAsset{ProgID: "Equation.DSMT4", BinExt: "bin"}
		if m := reDxa.FindStringSubmatch(r); m != nil {
			a.DxaOrig, _ = strconv.Atoi(m[1])
			a.DyaOrig, _ = strconv.Atoi(m[2])
		}
		if m := reStyle.FindStringSubmatch(r); m != nil {
			a.W, _ = strconv.ParseFloat(m[1], 64)
			a.H, _ = strconv.ParseFloat(m[2], 64)
		}
		if m := rePos.FindStringSubmatch(r); m != nil {
			a.Position, _ = strconv.Atoi(m[1])
		}
		im, om := reImgID.FindStringSubmatch(r), reOleID.FindStringSubmatch(r)
		if im == nil || om == nil {
			return nil, fmt.Errorf("%s: object without image or OLE relationship", path)
		}
		a.Img = files["word/"+rels[im[1]]]
		a.ImgExt = strings.TrimPrefix(filepath.Ext(rels[im[1]]), ".")
		a.Bin = files["word/"+rels[om[1]]]
		out = append(out, a)
	}
	return out, nil
}

var (
	reMarkerRev = regexp.MustCompile(`(?s)<marker\b([^>]*?)orient\s*=\s*["']auto-start-reverse["']([^>]*)>(.*?)</marker>`)
	reAttrID    = regexp.MustCompile(`\bid\s*=\s*["']([^"']+)["']`)
	reAttrRefX  = regexp.MustCompile(`\brefX\s*=\s*["']([^"']+)["']`)
	reAttrRefY  = regexp.MustCompile(`\brefY\s*=\s*["']([^"']+)["']`)
	reSVGRoot   = regexp.MustCompile(`(?s)<svg\b[^>]*>`)
	reSizePct   = regexp.MustCompile(`\s(width|height)\s*=\s*["'][^"']*%["']`)
	reViewBox   = regexp.MustCompile(`\bviewBox\s*=\s*["']\s*[-\d.]+[\s,]+[-\d.]+[\s,]+([\d.]+)[\s,]+([\d.]+)\s*["']`)
)

// visioSafeSVG 改寫 Visio 匯入不支援的 SVG 寫法（兩者皆經 Visio 實測）：
//   - marker 的 orient="auto-start-reverse" 會讓 Visio 匯入直接取消：改成 orient="auto"，
//     另複製一份內容旋轉 180° 的「id__rev」marker 給 marker-start 使用；
//   - 根節點 width/height 為百分比（網頁寫法）時 Visio 會把頁面放大成數十吋：改用 viewBox 的寬高（px）。
func visioSafeSVG(svg string) (string, bool) {
	changed := false
	var revIDs []string
	svg = reMarkerRev.ReplaceAllStringFunc(svg, func(m string) string {
		g := reMarkerRev.FindStringSubmatch(m)
		attrs := g[1] + `orient="auto"` + g[2]
		id := reAttrID.FindStringSubmatch(attrs)
		if id == nil {
			return `<marker` + attrs + `>` + g[3] + `</marker>`
		}
		rx, ry := "0", "0"
		if v := reAttrRefX.FindStringSubmatch(attrs); v != nil {
			rx = v[1]
		}
		if v := reAttrRefY.FindStringSubmatch(attrs); v != nil {
			ry = v[1]
		}
		changed = true
		revIDs = append(revIDs, id[1])
		rev := reAttrID.ReplaceAllString(attrs, `id="`+id[1]+`__rev"`)
		return `<marker` + attrs + `>` + g[3] + `</marker><marker` + rev + `><g transform="rotate(180 ` + rx + ` ` + ry + `)">` + g[3] + `</g></marker>`
	})
	for _, id := range revIDs {
		q := regexp.QuoteMeta(id)
		re := regexp.MustCompile(`(marker-start\s*[:=]\s*["']?\s*url\(\s*["']?#)` + q + `(["']?\s*\))`)
		svg = re.ReplaceAllString(svg, `${1}`+id+`__rev${2}`)
	}
	if root := reSVGRoot.FindString(svg); root != "" && reSizePct.MatchString(root) {
		if vb := reViewBox.FindStringSubmatch(root); vb != nil {
			nr := reSizePct.ReplaceAllString(root, "")
			nr = strings.Replace(nr, "<svg", `<svg width="`+vb[1]+`px" height="`+vb[2]+`px"`, 1)
			svg = strings.Replace(svg, root, nr, 1)
			changed = true
		}
	}
	return svg, changed
}

// visioAsset 把 .svg 或 .vsd 變成 Visio.Drawing.11 物件：SVG 先經 using-visio 的 svg_to_vsd.py 轉成無邊界 .vsd，
// 預覽 EMF 由 Visio 匯出，尺寸取自 EMF 標頭的 rclFrame（單位 0.01 mm）。
func visioAsset(src, cache string) (*OleAsset, error) {
	dir := filepath.Join(cache, "visio")
	os.MkdirAll(dir, 0o755)
	data, err := os.ReadFile(src)
	if err != nil {
		return nil, err
	}
	base := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src)) + "-" + hashOf(string(data))
	vsd := src
	if strings.EqualFold(filepath.Ext(src), ".svg") {
		vsd = filepath.Join(dir, base+".vsd")
		if _, err := os.Stat(vsd); err != nil {
			in := src
			if fixed, changed := visioSafeSVG(string(data)); changed {
				in = filepath.Join(dir, base+"-visio.svg")
				if err := os.WriteFile(in, []byte(fixed), 0o644); err != nil {
					return nil, err
				}
			}
			cmd := exec.Command("python", skillScript("using-visio", "svg_to_vsd.py"), absPath(in), absPath(vsd))
			cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8")
			if msg, err := cmd.CombinedOutput(); err != nil {
				return nil, fmt.Errorf("svg_to_vsd.py failed: %v\n%s", err, msg)
			}
		}
	}
	emf := filepath.Join(dir, base+".emf")
	if _, err := os.Stat(emf); err != nil {
		if err := visioEMF(vsd, emf); err != nil {
			return nil, err
		}
	}
	img, err := os.ReadFile(emf)
	if err != nil {
		return nil, err
	}
	bin, err := os.ReadFile(vsd)
	if err != nil {
		return nil, err
	}
	if len(img) < 40 {
		return nil, fmt.Errorf("%s: not an EMF", emf)
	}
	l := int32(binary.LittleEndian.Uint32(img[24:]))
	t := int32(binary.LittleEndian.Uint32(img[28:]))
	r := int32(binary.LittleEndian.Uint32(img[32:]))
	b := int32(binary.LittleEndian.Uint32(img[36:]))
	w := float64(r-l) / 2540 * 72
	h := float64(b-t) / 2540 * 72
	a := &OleAsset{ProgID: "Visio.Drawing.11", Bin: bin, Img: img, BinExt: "vsd", ImgExt: "emf",
		DxaOrig: int(math.Round(w * 20)), DyaOrig: int(math.Round(h * 20)), W: w, H: h}
	// 顯示寬度不超過版心寬；超過時等比例縮小，物件原始尺寸不變。
	if maxW := float64(textW) / 20; a.W > maxW {
		a.H = a.H * maxW / a.W
		a.W = maxW
	}
	return a, nil
}

// ---------- Excel 原生圖表 ----------

// chartPalette 封裝單組可選主題色盤（六色主軸、淡色填底、深色細外框、標籤字色與黑白網紋設定）。
type chartPalette struct {
	color, tint, band, border, textColor []string
	isBW                                 bool
}

var (
	serDash   = []string{"solid", "dash", "lgDash", "sysDash", "dashDot", "lgDashDot"}
	serMarker = []string{"circle", "square", "triangle", "diamond", "x", "plus"}
	serPatt   = []string{"", "wdUpDiag", "dnDiag", "dkDnDiag", "smGrid", "trellis"}
)

func themePalette(theme string) chartPalette {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "bw", "mono", "grayscale", "print":
		return chartPalette{
			color:     []string{"111111", "3D3D3D", "636363", "858585", "222222", "4F4F4F"},
			tint:      []string{"262626", "FFFFFF", "E5E5E5", "FFFFFF", "D4D4D4", "FFFFFF"},
			band:      []string{"DCDCDC", "EBEBEB", "F2F2F2", "F5F5F5", "E6E6E6", "EDEDED"},
			border:    []string{"111111", "111111", "1A1A1A", "1A1A1A", "222222", "222222"},
			textColor: []string{"111111", "111111", "222222", "333333", "111111", "444444"},
			isBW:      true,
		}
	case "nature", "npg":
		return chartPalette{
			color:     []string{"E64B35", "4DBBD5", "00A087", "3C5488", "F39B7F", "8491B4"},
			tint:      []string{"F9D7D2", "D8F0F6", "C7EAE4", "D4D9E5", "FCE9E3", "E4E7EF"},
			band:      []string{"FADDD8", "DCF1F7", "CCECE7", "D8DDE8", "FCEBE5", "E8EBF2"},
			border:    []string{"B53322", "2C8AA0", "007360", "28395C", "C56D51", "5A6685"},
			textColor: []string{"B53322", "2C8AA0", "007360", "28395C", "B85C3F", "5A6685"},
		}
	case "science", "aaas":
		return chartPalette{
			color:     []string{"3B4992", "EE0000", "008B45", "631879", "008280", "BB0021"},
			tint:      []string{"D6DAF0", "FCD4D4", "CBE8D9", "DFCDE6", "CCE6E5", "F3CCD2"},
			band:      []string{"D8DCF0", "FCD6D6", "CEEAD9", "E2D0E8", "CEE8E7", "F4CFD6"},
			border:    []string{"263063", "B20000", "006130", "451054", "005958", "880018"},
			textColor: []string{"263063", "B20000", "006130", "451054", "005958", "880018"},
		}
	case "ieee":
		return chartPalette{
			color:     []string{"0072BD", "D95319", "EDB120", "7E2F8E", "77AC30", "A2142F"},
			tint:      []string{"CCE3F2", "F7DDD1", "FBEFD2", "E5D5E8", "E4EED6", "ECD0D5"},
			band:      []string{"CFE5F3", "F8DFD4", "FCF1D5", "E7D8EA", "E6F0D9", "EED2D8"},
			border:    []string{"005187", "A33B0E", "B5840E", "5A2066", "557D20", "750D20"},
			textColor: []string{"005187", "A33B0E", "9C7108", "5A2066", "557D20", "750D20"},
		}
	case "okabe", "okabe-ito", "cb":
		return chartPalette{
			color:     []string{"D55E00", "0072B2", "009E73", "CC79A7", "E69F00", "56B4E9"},
			tint:      []string{"F7DFCC", "CCE3F0", "CCECE3", "F5E4ED", "FAECCC", "DDF0FB"},
			band:      []string{"F8E2D0", "CFE5F1", "CFEFE6", "F6E6EF", "FBEED0", "E0F2FC"},
			border:    []string{"9E4500", "00507E", "006E50", "994D77", "AD7600", "2C82B5"},
			textColor: []string{"9E4500", "00507E", "006E50", "994D77", "9E6B00", "2C82B5"},
		}
	case "nord", "minimal":
		return chartPalette{
			color:     []string{"BF616A", "5E81AC", "88B06B", "D08770", "5AA9BC", "A47EAD"},
			tint:      []string{"F2DFE1", "DFE6EE", "E7EFE1", "F6E7E2", "DEEEF2", "EDE5EF"},
			band:      []string{"F4E2E4", "E1E8F0", "EAF1E4", "F7EAE5", "E1F0F4", "EFE8F1"},
			border:    []string{"914149", "425C7D", "608247", "A15F4A", "3B7A8A", "795682"},
			textColor: []string{"914149", "425C7D", "608247", "A15F4A", "3B7A8A", "795682"},
		}
	case "ocean", "modern", "slate", "teal":
		return chartPalette{
			color:     []string{"0F766E", "2563EB", "64748B", "EA580C", "7C3AED", "0284C7"},
			tint:      []string{"CCFBF1", "DBEAFE", "E2E8F0", "FFEDD5", "EDE9FE", "E0F2FE"},
			band:      []string{"D5F5EE", "DFECFE", "E7EDF4", "FFF1DE", "F0ECFE", "E4F4FE"},
			border:    []string{"115E59", "1D4ED8", "475569", "C2410C", "6D28D9", "0369A1"},
			textColor: []string{"115E59", "1D4ED8", "334155", "C2410C", "6D28D9", "0369A1"},
		}
	case "editorial", "clean":
		return chartPalette{
			color:     []string{"1D4ED8", "0D9488", "64748B", "D97706", "7C3AED", "E11D48"},
			tint:      []string{"DBEAFE", "CCFBF1", "E2E8F0", "FEF3C7", "EDE9FE", "FFE4E6"},
			band:      []string{"DFECFE", "D5F5EE", "E7EDF4", "FEF5D1", "F0ECFE", "FFE8EA"},
			border:    []string{"1E40AF", "0F766E", "475569", "B45309", "6D28D9", "BE123C"},
			textColor: []string{"1E40AF", "0F766E", "334155", "B45309", "6D28D9", "BE123C"},
		}
	default:
		// classic / crimson：本研究方法深紅主視覺，對照組為藏青、青綠、琥珀金、鋼藍、紫檀。
		return chartPalette{
			color:     []string{"B2182B", "1F3A5F", "2A9D8F", "D99B26", "2C6FAC", "6D4C7D"},
			tint:      []string{"F6DDDF", "DCE6F2", "DDF0ED", "FBF0D9", "E6F0FA", "EFEAF2"},
			band:      []string{"F4D4D7", "DCE6F2", "DDF0ED", "FBF0D9", "E6F0FA", "EFEAF2"},
			border:    []string{"7A101D", "1F3A5F", "1D6F65", "9A6F12", "2C6FAC", "6D4C7D"},
			textColor: []string{"B2182B", "1F3A5F", "1D6F65", "9A6F12", "2C6FAC", "6D4C7D"},
		}
	}
}

const txFont = `<a:latin typeface="Times New Roman"/><a:ea typeface="標楷體"/>`

func fmtFloat(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "0"
	}
	if math.Abs(v) < 1e-12 {
		return "0"
	}
	return strconv.FormatFloat(math.Round(v*1e8)/1e8, 'f', -1, 64)
}

func clampFrac(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func isPureCJKTitle(s string) bool {
	has := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '　' {
			continue
		}
		if r >= 0x2E80 {
			has = true
		} else {
			return false
		}
	}
	return has
}

func txPr(sz int, color string, bold bool, rot string) string {
	b := "0"
	if bold {
		b = "1"
	}
	body := `<a:bodyPr/>`
	if rot == "wordArtVert" {
		body = `<a:bodyPr vert="wordArtVert"/>`
	} else if rot != "" {
		body = `<a:bodyPr rot="` + rot + `" vert="horz"/>`
	}
	return fmt.Sprintf(`<c:txPr>%s<a:lstStyle/><a:p><a:pPr><a:defRPr sz="%d" b="%s"><a:solidFill><a:srgbClr val="%s"/></a:solidFill>%s</a:defRPr></a:pPr><a:endParaRPr lang="zh-TW"/></a:p></c:txPr>`, body, sz, b, color, txFont)
}

func axisTitle(t, mode, color string, sz int, x, y float64) string {
	if t == "" {
		return ""
	}
	body := `<a:bodyPr/>`
	if mode == "wordArtVert" {
		body = `<a:bodyPr vert="wordArtVert"/>`
	} else if mode != "" {
		body = `<a:bodyPr rot="` + mode + `" vert="horz"/>`
	}
	lay := ""
	if x > 0 || y > 0 {
		lay = fmt.Sprintf(`<c:layout><c:manualLayout><c:xMode val="edge"/><c:yMode val="edge"/><c:x val="%s"/><c:y val="%s"/></c:manualLayout></c:layout>`,
			fmtFloat(clampFrac(x, 0.005, 0.98)), fmtFloat(clampFrac(y, 0.005, 0.98)))
	}
	return fmt.Sprintf(`<c:title><c:tx><c:rich>%s<a:lstStyle/><a:p><a:pPr><a:defRPr sz="%d" b="0">%s</a:defRPr></a:pPr><a:r><a:rPr lang="zh-TW" sz="%d" b="0"><a:solidFill><a:srgbClr val="%s"/></a:solidFill>%s</a:rPr><a:t>%s</a:t></a:r></a:p></c:rich></c:tx>%s<c:overlay val="0"/></c:title>`,
		body, sz, txFont, sz, color, txFont, esc(t), lay)
}

func estTextSpanPt(s string, sz int) float64 {
	scale := float64(sz) / 900.0
	return (chartLabelWidth(s, false) - 2.0) * scale
}

func horizTitleXY(t string, sz int, px, pw, py, ph, chartW, chartH float64) (float64, float64) {
	tw := estTextSpanPt(t, sz)
	x := px + pw/2 - tw/(2*chartW)
	tickH := float64(sz)/100.0 + 5.5
	y := py + ph + tickH/chartH
	maxY := 1.0 - (float64(sz)/100.0*1.35)/chartH
	return clampFrac(x, 0.02, 0.90), clampFrac(y, py+ph+0.03, maxY)
}

func vertTitleXY(t string, sz int, vx, py, ph, chartH float64) (string, float64, float64) {
	mode := "-5400000"
	spanPt := estTextSpanPt(t, sz)
	if isPureCJKTitle(t) {
		mode = "wordArtVert"
		cnt := 0
		for _, r := range t {
			if r >= 0x2E80 {
				cnt++
			}
		}
		spanPt = float64(cnt) * (float64(sz) / 100.0) * 1.18
	}
	y := py + ph/2 - spanPt/(2*chartH)
	return mode, clampFrac(vx, 0.005, 0.96), clampFrac(y, 0.04, 0.80)
}

func estAxisTickWidthPt(b axBounds, isX bool, szTick int) float64 {
	scale := float64(szTick) / 900.0
	vals := []float64{b.lo, b.hi}
	if !b.isLog && b.major > 0 {
		vals = append(vals, b.lo+b.major, b.hi-b.major)
	}
	dec := 0
	if !b.isLog && b.major > 0 {
		if b.major < 0.1 {
			dec = 2
		} else if b.major < 1 || math.Abs(b.major-math.Round(b.major)) > 1e-6 {
			dec = 1
		}
	} else if b.isLog && b.lo > 0 && b.lo < 1 {
		dec = 2
	}
	maxW := 10.0 * scale
	for _, v := range vals {
		av := math.Abs(v)
		intPart := math.Floor(av + 1e-9)
		digits := 1
		if intPart >= 10 {
			digits = int(math.Floor(math.Log10(intPart))) + 1
		}
		commas := 0
		if !isX && digits > 3 {
			commas = (digits - 1) / 3
		}
		w := float64(digits) * 5.2 * scale
		w += float64(commas) * 2.6 * scale
		if v < -1e-9 {
			w += 5.2 * scale
		}
		if dec > 0 {
			w += (2.6 + float64(dec)*5.2) * scale
		}
		if w > maxW {
			maxW = w
		}
	}
	return maxW + 5.5
}

// calcHorizPlotLayout 依縱軸最大刻度字串寬度與標題厚度（pt），動態計算繪圖區左右位置（px, pw）與雙側標題座標（vx1, vx2）。
func calcHorizPlotLayout(ylabel string, yb axBounds, y2label string, yb2 *axBounds, szTitle, szTick int, chartW float64, isPanel, directRight bool) (px, pw, vx1, vx2 float64) {
	tickW1 := estAxisTickWidthPt(yb, false, szTick)
	outer1 := 5.5
	gap1 := 9.0
	if isPanel {
		outer1 = 2.2
		gap1 = 7.0
		if chartW < 150 {
			gap1 = 5.0
		}
	}
	vx1 = outer1 / chartW
	leftPt := tickW1 + 6.0
	if ylabel != "" {
		titleThick := 15.0 * float64(szTitle) / 1000.0
		leftPt = outer1 + titleThick + gap1 + tickW1
	}
	minPx := 0.14
	if isPanel {
		minPx = 0.21
	}
	px = clampFrac(math.Max(minPx, leftPt/chartW), 0.12, 0.38)

	if yb2 != nil {
		tickW2 := estAxisTickWidthPt(*yb2, false, szTick)
		outer2 := 5.5
		gap2 := 9.0
		if isPanel {
			outer2 = 2.5
			gap2 = 7.0
		}
		titleThick2 := 15.0 * float64(szTitle) / 1000.0
		rightPt := tickW2 + 6.0
		if y2label != "" {
			rightPt = tickW2 + gap2 + titleThick2 + outer2
		}
		rightFrac := math.Max(0.13, rightPt/chartW)
		pw = clampFrac(1.0-px-rightFrac, 0.34, 0.80)
		vx2 = clampFrac(px+pw+(tickW2+gap2)/chartW, px+pw+0.04, 1.0-(titleThick2+1.5)/chartW)
		return
	}
	if directRight {
		rightFrac := 0.17
		if isPanel {
			rightFrac = 0.19
		}
		pw = clampFrac(1.0-px-rightFrac, 0.36, 0.72)
		return
	}
	rightFrac := math.Max(0.04, 11.0/chartW)
	pw = clampFrac(1.0-px-rightFrac, 0.40, 0.82)
	return
}

func colName(i int) string {
	var b []byte
	for i >= 0 {
		b = append([]byte{byte('A' + i%26)}, b...)
		i = i/26 - 1
	}
	return string(b)
}

type axBounds struct {
	lo, hi       float64
	major, minor float64
	isLog        bool
}

// niceTightBounds 計算緊湊且對齊漂亮刻度的座標軸上下界與主副刻度間距。
func niceTightBounds(vmin, vmax float64, isLog, forceZero, barFloor, extraTop bool, minOpt, maxOpt string) axBounds {
	if isLog {
		loExp := math.Floor(math.Log10(math.Max(vmin, 1e-9)))
		hiExp := math.Ceil(math.Log10(math.Max(vmax, 1e-9)))
		if hiExp <= loExp {
			hiExp = loExp + 1
		}
		lo, hi := math.Pow(10, loExp), math.Pow(10, hiExp)
		if v, e := strconv.ParseFloat(minOpt, 64); e == nil && v > 0 {
			lo = v
		}
		if v, e := strconv.ParseFloat(maxOpt, 64); e == nil && v > lo {
			hi = v
		}
		return axBounds{lo: lo, hi: hi, isLog: true}
	}
	if vmax < vmin {
		vmin, vmax = vmax, vmin
	}
	hasMin, hasMax := false, false
	var userMin, userMax float64
	if v, e := strconv.ParseFloat(minOpt, 64); e == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
		userMin, hasMin = v, true
	}
	if v, e := strconv.ParseFloat(maxOpt, 64); e == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
		userMax, hasMax = v, true
	}
	span := vmax - vmin
	if span <= 0 {
		span = math.Max(math.Abs(vmax)*0.1, 1.0)
	}
	loTarget := vmin - 0.06*span
	hiTarget := vmax + 0.06*span
	if extraTop {
		hiTarget = vmax + 0.13*span
	}
	if vmin >= 0 {
		if forceZero || (vmax > 0 && (vmax-vmin)/vmax >= 0.65) {
			loTarget = 0
			span0 := vmax - 0
			if span0 <= 0 {
				span0 = 1
			}
			hiTarget = vmax + 0.06*span0
			if extraTop {
				hiTarget = vmax + 0.13*span0
			}
		} else if loTarget < 0 {
			loTarget = 0
		}
	}
	if hasMin {
		loTarget = userMin
	}
	if hasMax {
		hiTarget = userMax
	}
	if hiTarget <= loTarget {
		hiTarget = loTarget + 1
	}
	rawStep := (hiTarget - loTarget) / 5.5
	mag := math.Pow(10, math.Floor(math.Log10(rawStep)))
	major := mag
	lo, hi := loTarget, hiTarget
	for _, mult := range []float64{1, 2, 2.5, 5, 10} {
		u := mult * mag
		l := math.Floor(loTarget/u) * u
		h := math.Ceil(hiTarget/u) * u
		if barFloor && !hasMin && !forceZero && vmin > 0 && l > 0 && vmin-l < 0.35*u {
			l = math.Max(0, l-u)
		}
		if hasMin {
			l = userMin
		}
		if hasMax {
			h = userMax
		}
		cnt := (h - l) / u
		if cnt >= 3.5 && cnt <= 8.5 && h > l {
			major, lo, hi = u, l, h
			break
		}
		major, lo, hi = u, l, h
	}
	minor := major / 2
	if math.Abs(major/mag-2.5) < 1e-6 || math.Abs(major/mag-5) < 1e-6 {
		minor = major / 5
	}
	return axBounds{lo: lo, hi: hi, major: major, minor: minor}
}

// niceXBounds 為數值橫軸（如迭代次數 0..300）產生貼齊資料起訖的範圍與漂亮主副刻度。
func niceXBounds(xmin, xmax float64, padRight bool, minOpt, maxOpt string) axBounds {
	if xmax < xmin {
		xmin, xmax = xmax, xmin
	}
	lo, hi := xmin, xmax
	if lo == hi {
		hi = lo + 1
	}
	if padRight {
		hi += 0.05 * (hi - lo)
	}
	if v, e := strconv.ParseFloat(minOpt, 64); e == nil {
		lo = v
	}
	if v, e := strconv.ParseFloat(maxOpt, 64); e == nil && v > lo {
		hi = v
	}
	rawStep := (hi - lo) / 6.0
	mag := math.Pow(10, math.Floor(math.Log10(rawStep)))
	major := mag
	for _, mult := range []float64{1, 2, 2.5, 5, 10} {
		u := mult * mag
		cnt := (hi - lo) / u
		if cnt >= 3.5 && cnt <= 8.5 {
			major = u
			break
		}
		major = u
	}
	if padRight {
		hi = math.Ceil(hi/major) * major
	}
	minor := major / 2
	if math.Abs(major/mag-5) < 1e-6 {
		minor = major / 5
	}
	return axBounds{lo: lo, hi: hi, major: major, minor: minor}
}

func (a axBounds) scalingXML() string {
	if a.isLog {
		return fmt.Sprintf(`<c:scaling><c:logBase val="10"/><c:orientation val="minMax"/><c:max val="%s"/><c:min val="%s"/></c:scaling>`, fmtFloat(a.hi), fmtFloat(a.lo))
	}
	return fmt.Sprintf(`<c:scaling><c:orientation val="minMax"/><c:max val="%s"/><c:min val="%s"/></c:scaling>`, fmtFloat(a.hi), fmtFloat(a.lo))
}

func (a axBounds) unitsXML() string {
	if a.isLog || a.major <= 0 {
		return ""
	}
	if a.minor > 0 {
		return fmt.Sprintf(`<c:majorUnit val="%s"/><c:minorUnit val="%s"/>`, fmtFloat(a.major), fmtFloat(a.minor))
	}
	return fmt.Sprintf(`<c:majorUnit val="%s"/>`, fmtFloat(a.major))
}

func (a axBounds) numFmtCode(isX bool) string {
	// 切勿在 sourceLinked="0" 下回傳 "General"，否則繁中 Excel BIFF8 會將 G/e 解析為「民國」紀年格式。
	if a.isLog {
		if a.lo > 0 && a.lo < 0.1 {
			return "0.##"
		}
		if a.lo > 0 && a.lo < 1 {
			return "0.#"
		}
		if isX {
			return "0"
		}
		return "#,##0"
	}
	if a.major > 0 && a.major < 0.1 {
		return "0.##"
	}
	if a.major > 0 && a.major < 1 {
		return "0.#"
	}
	if a.major > 0 && math.Abs(a.major-math.Round(a.major)) > 1e-6 {
		if isX {
			return "0.#"
		}
		return "#,##0.#"
	}
	if isX {
		return "0"
	}
	return "#,##0"
}

type lblPlacement struct {
	idx int
	pos string
}

type lblPoint struct {
	idx    int
	px, py float64
}

type lblRect struct {
	x0, y0, x1, y1 float64
}

func chartLabelWidth(s string, bold bool) float64 {
	w := 0.0
	for _, r := range s {
		switch {
		case r >= 0x2E80:
			w += 9.6
		case r == 'M' || r == 'W' || r == 'm' || r == 'w' || r == '@' || r == '%':
			w += 7.8
		case r >= 'A' && r <= 'Z':
			w += 6.5
		case r == ' ':
			w += 3.0
		default:
			w += 5.2
		}
	}
	if bold {
		w *= 1.06
	}
	return w + 2.0
}

func chartGlyphBox(px, py, w float64, pos string) lblRect {
	const h = 7.2
	switch pos {
	case "t":
		return lblRect{px - w/2, py - 4.8 - h, px + w/2, py - 4.8}
	case "b":
		return lblRect{px - w/2, py + 4.8, px + w/2, py + 4.8 + h}
	case "l":
		return lblRect{px - 4.2 - w, py - h/2, px - 4.2, py + h/2}
	default:
		return lblRect{px + 4.2, py - h/2, px + 4.2 + w, py + h/2}
	}
}

func ptSegDist(px, py, ax, ay, bx, by float64) float64 {
	vx, vy := bx-ax, by-ay
	wx, wy := px-ax, py-ay
	c1 := vx*wx + vy*wy
	if c1 <= 0 {
		return math.Hypot(px-ax, py-ay)
	}
	c2 := vx*vx + vy*vy
	if c2 <= c1 {
		return math.Hypot(px-bx, py-by)
	}
	t := c1 / c2
	return math.Hypot(px-(ax+t*vx), py-(ay+t*vy))
}

func ptRectDist(px, py float64, b lblRect) float64 {
	dx := math.Max(math.Max(b.x0-px, px-b.x1), 0)
	dy := math.Max(math.Max(b.y0-py, py-b.y1), 0)
	return math.Hypot(dx, dy)
}

func segIntersectsRect(ax, ay, bx, by float64, b lblRect) bool {
	dx, dy := bx-ax, by-ay
	t0, t1 := 0.0, 1.0
	clip := func(p, q float64) bool {
		if p == 0 {
			return q >= 0
		}
		r := q / p
		if p < 0 {
			if r > t1 {
				return false
			}
			if r > t0 {
				t0 = r
			}
		} else {
			if r < t0 {
				return false
			}
			if r < t1 {
				t1 = r
			}
		}
		return true
	}
	return clip(-dx, ax-b.x0) && clip(dx, b.x1-ax) && clip(-dy, ay-b.y0) && clip(dy, b.y1-ay)
}

func segRectDist(ax, ay, bx, by float64, b lblRect) float64 {
	if segIntersectsRect(ax, ay, bx, by, b) {
		return 0
	}
	d := math.Min(ptRectDist(ax, ay, b), ptRectDist(bx, by, b))
	for _, c := range [][2]float64{{b.x0, b.y0}, {b.x1, b.y0}, {b.x0, b.y1}, {b.x1, b.y1}} {
		if ds := ptSegDist(c[0], c[1], ax, ay, bx, by); ds < d {
			d = ds
		}
	}
	return d
}

func rectDist(a, b lblRect) float64 {
	dx := math.Max(math.Max(a.x0-b.x1, b.x0-a.x1), 0)
	dy := math.Max(math.Max(a.y0-b.y1, b.y0-a.y1), 0)
	return math.Hypot(dx, dy)
}

func chartInterpY(sp []lblPoint, px float64) (float64, bool) {
	if len(sp) == 1 {
		if math.Abs(sp[0].px-px) < 5.0 {
			return sp[0].py, true
		}
		return 0, false
	}
	for j := 0; j < len(sp)-1; j++ {
		x0, y0 := sp[j].px, sp[j].py
		x1, y1 := sp[j+1].px, sp[j+1].py
		if (x0 <= px && px <= x1) || (x1 <= px && px <= x0) {
			if math.Abs(x1-x0) < 1e-9 {
				return y0, true
			}
			return y0 + (px-x0)/(x1-x0)*(y1-y0), true
		}
	}
	return 0, false
}

// placeLineLabels 為 legend=direct 模式挑選不重疊且不壓線的資料點標籤位置；若無法清晰分離則回傳 false 改用圖例。
func placeLineLabels(names []string, seriesPts [][]lblPoint, plotW, plotH, rightM, topM float64) ([]lblPlacement, bool) {
	numSer := len(names)
	if numSer <= 0 || numSer > 5 {
		return nil, false
	}
	type cand struct {
		pen float64
		idx int
		pos string
		box lblRect
	}
	cands := make([][]cand, numSer)
	for s := 0; s < numSer; s++ {
		pts := seriesPts[s]
		m := len(pts)
		if m == 0 {
			return nil, false
		}
		w := chartLabelWidth(names[s], s == 0)
		type spec struct {
			k   int
			pos string
			pen float64
		}
		specs := []spec{{m - 1, "r", 0.0}, {m - 1, "t", 2.0}, {m - 1, "b", 2.0}}
		lastT, lastB := pts[m-1].px, pts[m-1].px
		for step := 1; step < m; step++ {
			k := m - 1 - step
			px := pts[k].px
			if px < 0.35*plotW && len(specs) >= 7 {
				break
			}
			if math.Abs(lastT-px) >= 10.0 || m <= 12 {
				specs = append(specs, spec{k, "t", 3.0 + float64(step)*1.2})
				lastT = px
			}
			if math.Abs(lastB-px) >= 10.0 || m <= 12 {
				specs = append(specs, spec{k, "b", 3.0 + float64(step)*1.2})
				lastB = px
			}
		}
		var sc []cand
		for _, sp := range specs {
			if len(sc) >= 10 {
				break
			}
			pt := pts[sp.k]
			box := chartGlyphBox(pt.px, pt.py, w, sp.pos)
			if box.x0 < 2.0 || box.x1 > plotW+rightM-2.0 || box.y0 < -topM+1.0 || box.y1 > plotH-2.5 {
				continue
			}
			if sp.pos == "t" || sp.pos == "b" {
				own := true
				for s2 := 0; s2 < numSer; s2++ {
					if s2 == s {
						continue
					}
					if y2, ok := chartInterpY(seriesPts[s2], pt.px); ok {
						if sp.pos == "t" && y2 >= box.y0-6.0 && y2 < pt.py+2.0 {
							own = false
							break
						}
						if sp.pos == "b" && y2 > pt.py-2.0 && y2 <= box.y1+6.0 {
							own = false
							break
						}
					}
				}
				if !own {
					continue
				}
			}
			dline := 1e9
			for s2 := 0; s2 < numSer; s2++ {
				sp2 := seriesPts[s2]
				for j := 0; j < len(sp2)-1 && dline >= 2.2; j++ {
					a, b := sp2[j], sp2[j+1]
					if math.Max(a.px, b.px) < box.x0-2.5 || math.Min(a.px, b.px) > box.x1+2.5 ||
						math.Max(a.py, b.py) < box.y0-2.5 || math.Min(a.py, b.py) > box.y1+2.5 {
						continue
					}
					if d := segRectDist(a.px, a.py, b.px, b.py, box); d < dline {
						dline = d
					}
				}
				for j := 0; j < len(sp2) && dline >= 2.2; j++ {
					mp := sp2[j]
					if d := ptRectDist(mp.px, mp.py, box); d < dline {
						dline = d
					}
				}
			}
			if dline < 2.2 {
				continue
			}
			sc = append(sc, cand{pen: sp.pen - math.Min(dline, 8.0)*0.04, idx: pt.idx, pos: sp.pos, box: box})
		}
		if len(sc) == 0 {
			return nil, false
		}
		cands[s] = sc
	}
	bestCost := math.Inf(1)
	var best []lblPlacement
	chosen := make([]cand, 0, numSer)
	var dfs func(s int, cost float64)
	dfs = func(s int, cost float64) {
		if cost >= bestCost {
			return
		}
		if s == numSer {
			bestCost = cost
			best = make([]lblPlacement, numSer)
			for i, ch := range chosen {
				best[i] = lblPlacement{idx: ch.idx, pos: ch.pos}
			}
			return
		}
		for _, c := range cands[s] {
			ok := true
			extra := 0.0
			for _, prev := range chosen {
				d := rectDist(c.box, prev.box)
				req := 4.0
				if c.pos == "r" && prev.pos == "r" {
					req = 1.8
				}
				if d < req {
					ok = false
					break
				}
				if d < 8.0 {
					extra += (8.0 - d) * 0.15
				}
			}
			if ok {
				chosen = append(chosen, c)
				dfs(s+1, cost+c.pen+extra)
				chosen = chosen[:len(chosen)-1]
			}
		}
	}
	dfs(0, 0)
	if best == nil {
		return nil, false
	}
	return best, true
}

type serSpec struct {
	name     string
	valCol   int
	plusCol  int
	minusCol int
}

// parseSeriesCols 解析表頭欄位，將 ± / _err / _std / _plus / _minus 自動歸入前一數列的誤差欄位。
func parseSeriesCols(headers []string) []serSpec {
	var specs []serSpec
	for c := 1; c < len(headers); c++ {
		h := strings.TrimSpace(headers[c])
		hl := strings.ToLower(h)
		if len(specs) > 0 {
			pl := strings.ToLower(specs[len(specs)-1].name)
			if h == "±" || strings.HasPrefix(h, "±") || hl == "err" || hl == "std" || hl == "sd" ||
				hl == pl+"_err" || hl == pl+"_std" || hl == pl+"_sd" {
				specs[len(specs)-1].plusCol = c
				specs[len(specs)-1].minusCol = c
				continue
			}
			if h == "+" || hl == "plus" || hl == pl+"_plus" {
				specs[len(specs)-1].plusCol = c
				continue
			}
			if h == "-" || hl == "minus" || hl == pl+"_minus" {
				specs[len(specs)-1].minusCol = c
				continue
			}
		}
		specs = append(specs, serSpec{name: h, valCol: c, plusCol: -1, minusCol: -1})
	}
	return specs
}

func markerXML(pal chartPalette, k int, isPrimary, isPanel bool) string {
	sym := serMarker[k]
	col := pal.color[k]
	if isPrimary {
		sz := 6
		if isPanel {
			sz = 5
		}
		return fmt.Sprintf(`<c:marker><c:symbol val="circle"/><c:size val="%d"/><c:spPr><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:ln w="9525"><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr></c:marker>`, sz, col)
	}
	sz := 6
	if sym == "square" || sym == "x" || sym == "plus" {
		sz = 5
	}
	if isPanel && sz > 4 {
		sz--
	}
	if sym == "x" || sym == "plus" {
		return fmt.Sprintf(`<c:marker><c:symbol val="%s"/><c:size val="%d"/><c:spPr><a:noFill/><a:ln w="11430"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr></c:marker>`, sym, sz, col)
	}
	return fmt.Sprintf(`<c:marker><c:symbol val="%s"/><c:size val="%d"/><c:spPr><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill><a:ln w="11430"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr></c:marker>`, sym, sz, col)
}

func calcMarkerKeep(n int, strideOpt string, forceIdx int) []bool {
	keep := make([]bool, n)
	if n == 0 {
		return keep
	}
	stride := 1
	if v, e := strconv.Atoi(strideOpt); e == nil && v >= 1 {
		stride = v
	} else if n > 16 {
		stride = (n + 15) / 16
	}
	lastKept := 0
	for i := 0; i < n; i++ {
		if i == 0 || i == n-1 || i%stride == 0 {
			keep[i] = true
			if i < n-1 {
				lastKept = i
			}
		}
	}
	if stride > 1 && n > 2 && lastKept > 0 && (n-1-lastKept) < (stride+1)/2 {
		keep[lastKept] = false
	}
	if forceIdx >= 0 && forceIdx < n {
		keep[forceIdx] = true
	}
	return keep
}

func strideDPtXML(keep []bool) string {
	var b strings.Builder
	for i, k := range keep {
		if !k {
			fmt.Fprintf(&b, `<c:dPt><c:idx val="%d"/><c:marker><c:symbol val="none"/></c:marker></c:dPt>`, i)
		}
	}
	return b.String()
}

func buildNumCache(sheetRows [][]string, col, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<c:numCache><c:formatCode>General</c:formatCode><c:ptCount val="%d"/>`, n)
	for i := 1; i <= n; i++ {
		if i < len(sheetRows) && col < len(sheetRows[i]) {
			v := strings.TrimSpace(sheetRows[i][col])
			if v != "" {
				if _, err := strconv.ParseFloat(v, 64); err == nil {
					fmt.Fprintf(&b, `<c:pt idx="%d"><c:v>%s</c:v></c:pt>`, i-1, v)
				}
			}
		}
	}
	b.WriteString(`</c:numCache>`)
	return b.String()
}

func buildStrCache(sheetRows [][]string, col, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<c:strCache><c:ptCount val="%d"/>`, n)
	for i := 1; i <= n; i++ {
		val := ""
		if i < len(sheetRows) && col < len(sheetRows[i]) {
			val = strings.TrimSpace(sheetRows[i][col])
		}
		fmt.Fprintf(&b, `<c:pt idx="%d"><c:v>%s</c:v></c:pt>`, i-1, esc(val))
	}
	b.WriteString(`</c:strCache>`)
	return b.String()
}

func sheetRangeRef(sheet string, col, r1, r2 int) string {
	return fmt.Sprintf("%s!$%s$%d:$%s$%d", sheet, colName(col), r1, colName(col), r2)
}

func serNameXML(sheet string, col int, title string) string {
	return fmt.Sprintf(`<c:tx><c:strRef><c:f>%s!$%s$1</c:f><c:strCache><c:ptCount val="1"/><c:pt idx="0"><c:v>%s</c:v></c:pt></c:strCache></c:strRef></c:tx>`, sheet, colName(col), esc(title))
}

func errBarsXML(sheet string, sheetRows [][]string, n, plusCol, minusCol int, color string, withDirY bool) string {
	if plusCol < 0 && minusCol < 0 {
		return ""
	}
	dir := ""
	if withDirY {
		dir = `<c:errDir val="y"/>`
	}
	ebType := "both"
	if plusCol >= 0 && minusCol < 0 {
		ebType = "plus"
	} else if minusCol >= 0 && plusCol < 0 {
		ebType = "minus"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<c:errBars>%s<c:errBarType val="%s"/><c:errValType val="cust"/><c:noEndCap val="0"/>`, dir, ebType)
	if plusCol >= 0 {
		fmt.Fprintf(&b, `<c:plus><c:numRef><c:f>%s</c:f>%s</c:numRef></c:plus>`,
			sheetRangeRef(sheet, plusCol, 2, n+1), buildNumCache(sheetRows, plusCol, n))
	}
	if minusCol >= 0 {
		fmt.Fprintf(&b, `<c:minus><c:numRef><c:f>%s</c:f>%s</c:numRef></c:minus>`,
			sheetRangeRef(sheet, minusCol, 2, n+1), buildNumCache(sheetRows, minusCol, n))
	}
	fmt.Fprintf(&b, `<c:spPr><a:ln w="9525" cap="flat"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr></c:errBars>`, color)
	return b.String()
}

// buildInsetLegendXML 產生繪圖區內嵌白底細框圖例，並可自動挑選最空曠角落（預設優先右上角 tr）。
func buildInsetLegendXML(mode string, visNames []string, deletedIdxs []int, normPts [][2]float64, px, py, pw, ph, chartW, chartH float64, sz int) string {
	if len(visNames) == 0 {
		return ""
	}
	maxTextW := 0.0
	for _, nm := range visNames {
		if w := estTextSpanPt(nm, sz); w > maxTextW {
			maxTextW = w
		}
	}
	lw := clampFrac((maxTextW+54.0)/chartW, 0.20, math.Min(0.54, pw*0.68))
	rowH := (float64(sz) / 100.0 * 1.62) / chartH
	lh := clampFrac(float64(len(visNames))*rowH+12.0/chartH, 0.12, ph*0.80)
	mx, my := 6.0/chartW, 5.0/chartH

	corners := map[string][2]float64{
		"tr": {px + pw - lw - mx, py + my},
		"br": {px + pw - lw - mx, py + ph - lh - my},
		"tl": {px + mx, py + my},
	}
	chosen := "tr"
	if mode == "tr" || mode == "br" || mode == "tl" {
		chosen = mode
	} else if len(normPts) > 0 {
		bestScore := -1e9
		for _, c := range []string{"tr", "br", "tl"} {
			xy := corners[c]
			rx0, ry0, rx1, ry1 := xy[0], xy[1], xy[0]+lw, xy[1]+lh
			minD := 1.0
			hits := 0
			for _, p := range normPts {
				gx := px + p[0]*pw
				gy := py + p[1]*ph
				dx := math.Max(math.Max(rx0-gx, gx-rx1), 0)
				dy := math.Max(math.Max(ry0-gy, gy-ry1), 0)
				d := math.Hypot(dx, dy)
				if d == 0 {
					hits++
				}
				if d < minD {
					minD = d
				}
			}
			score := minD - float64(hits)*0.25
			if c == "tr" {
				score += 0.03
			}
			if score > bestScore {
				bestScore = score
				chosen = c
			}
		}
	}
	posXY := corners[chosen]
	var del strings.Builder
	sortedDel := append([]int{}, deletedIdxs...)
	sort.Ints(sortedDel)
	for _, idx := range sortedDel {
		fmt.Fprintf(&del, `<c:legendEntry><c:idx val="%d"/><c:delete val="1"/></c:legendEntry>`, idx)
	}
	return fmt.Sprintf(`<c:legend><c:legendPos val="tr"/>%s<c:layout><c:manualLayout><c:xMode val="edge"/><c:yMode val="edge"/><c:x val="%s"/><c:y val="%s"/><c:w val="%s"/><c:h val="%s"/></c:manualLayout></c:layout><c:overlay val="1"/><c:spPr><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill><a:ln w="6350" cap="sq"><a:solidFill><a:srgbClr val="8C8C8C"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr>%s</c:legend>`,
		del.String(), fmtFloat(clampFrac(posXY[0], 0.02, 0.95)), fmtFloat(clampFrac(posXY[1], 0.02, 0.95)),
		fmtFloat(lw), fmtFloat(lh), txPr(sz, "1A1A1A", false, ""))
}

func buildTopLegendXML(deletedIdxs []int, sz int) string {
	var del strings.Builder
	sortedDel := append([]int{}, deletedIdxs...)
	sort.Ints(sortedDel)
	for _, idx := range sortedDel {
		fmt.Fprintf(&del, `<c:legendEntry><c:idx val="%d"/><c:delete val="1"/></c:legendEntry>`, idx)
	}
	return `<c:legend><c:legendPos val="t"/>` + del.String() + `<c:overlay val="0"/><c:spPr><a:noFill/><a:ln><a:noFill/></a:ln></c:spPr>` + txPr(sz, "1A1A1A", false, "") + `</c:legend>`
}

func quantileSorted(sorted []float64, q float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	pos := q * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	return sorted[lo] + (pos-float64(lo))*(sorted[hi]-sorted[lo])
}

// cloneRows 複製二維字串表，方便附加輔助欄（如誤差帶或基準線）而不改動呼叫端切片。
func cloneRows(rows [][]string) [][]string {
	out := make([][]string, len(rows))
	for i := range rows {
		out[i] = append([]string{}, rows[i]...)
	}
	return out
}

func appendHelperCol(sheetRows [][]string, header string, vals []string) int {
	col := len(sheetRows[0])
	sheetRows[0] = append(sheetRows[0], header)
	for i := 1; i < len(sheetRows); i++ {
		for len(sheetRows[i]) < col {
			sheetRows[i] = append(sheetRows[i], "")
		}
		v := ""
		if i-1 < len(vals) {
			v = vals[i-1]
		}
		sheetRows[i] = append(sheetRows[i], v)
	}
	return col
}

// chartFromCSV 由 CSV（第一列為表頭，第一欄為 x 或類別）產生頂刊風格原生圖表 XML 與內嵌活頁簿。
// 支援 type=line|band|bar|hbar|box|combo、xlabel、ylabel、y2label、y2cols、legend=inset|direct|top|tr|tl|br|none、
// ylog=1、ymin、ymax、yzero=1、stride、values=0|1、pattern=0|1、hline、hlabel、w、h（cm）。
func chartFromCSV(path string, opts map[string]string) ([]byte, []byte, int64, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, 0, 0, err
	}
	defer f.Close()
	rawRows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil, nil, 0, 0, fmt.Errorf("%s: %v", path, err)
	}
	var rows [][]string
	for _, r := range rawRows {
		nonEmpty := false
		for _, cell := range r {
			if strings.TrimSpace(cell) != "" {
				nonEmpty = true
				break
			}
		}
		if nonEmpty {
			rows = append(rows, r)
		}
	}
	if len(rows) < 2 || len(rows[0]) < 2 {
		return nil, nil, 0, 0, fmt.Errorf("%s: need a header row and at least two columns", path)
	}
	for i := range rows[0] {
		rows[0][i] = strings.TrimSpace(strings.TrimPrefix(rows[0][i], "\ufeff"))
	}

	typ := strings.ToLower(strings.TrimSpace(opts["type"]))
	if typ == "" {
		typ = "line"
	}
	wcm, hcm := 15.0, 8.5
	if v, e := strconv.ParseFloat(opts["w"], 64); e == nil && v > 0 {
		wcm = v
	}
	if v, e := strconv.ParseFloat(opts["h"], 64); e == nil && v > 0 {
		hcm = v
	}
	isPanel := (opts["panel"] == "1" && wcm < 10.5) || wcm < 9.5 || hcm < 6.2
	szTitle, szTick := 1000, 900
	if isPanel {
		szTitle, szTick = 950, 850
	}
	chartW, chartH := wcm*72.0/2.54, hcm*72.0/2.54

	sheet := "Sheet1"
	axLineBlk := `<c:spPr><a:noFill/><a:ln w="9525" cap="sq"><a:solidFill><a:srgbClr val="1A1A1A"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr>`
	plotBoxPr := `<c:spPr><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill><a:ln w="9525" cap="sq"><a:solidFill><a:srgbClr val="1A1A1A"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr>`
	gridDash := `<c:majorGridlines><c:spPr><a:ln w="6350"><a:solidFill><a:srgbClr val="D9DFE4"/></a:solidFill><a:prstDash val="dash"/></a:ln></c:spPr></c:majorGridlines>`

	pal := themePalette(opts["theme"])
	ylog := opts["ylog"] == "1"
	forceZero := opts["yzero"] == "1"
	usePattern := opts["pattern"] == "1" || opts["hatches"] == "1" || pal.isBW
	hasHline := false
	hlineVal := 0.0
	if v, e := strconv.ParseFloat(opts["hline"], 64); e == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
		if !ylog || v > 0 {
			hasHline, hlineVal = true, v
		}
	}
	hlabel := strings.TrimSpace(opts["hlabel"])

	var sheetRows [][]string
	catIsText := typ != "line"
	var plotXML, layoutXML, legendXML string

	switch typ {
	case "box":
		// 支援統計摘要模式（方法,min,q1,median,q3,max[,mean]）或原始隨機種子多列數據模式。
		type boxStat struct {
			name                     string
			min, q1, med, q3, max, m float64
		}
		var stats []boxStat
		h1 := strings.ToLower(rows[0][1])
		isSummary := len(rows[0]) >= 6 && (h1 == "min" || h1 == "最小值")
		if isSummary {
			for i := 1; i < len(rows); i++ {
				if len(rows[i]) < 6 {
					continue
				}
				v0, e0 := strconv.ParseFloat(strings.TrimSpace(rows[i][1]), 64)
				v1, e1 := strconv.ParseFloat(strings.TrimSpace(rows[i][2]), 64)
				v2, e2 := strconv.ParseFloat(strings.TrimSpace(rows[i][3]), 64)
				v3, e3 := strconv.ParseFloat(strings.TrimSpace(rows[i][4]), 64)
				v4, e4 := strconv.ParseFloat(strings.TrimSpace(rows[i][5]), 64)
				if e0 != nil || e1 != nil || e2 != nil || e3 != nil || e4 != nil {
					continue
				}
				mv := (v1 + v2 + v3) / 3.0
				if len(rows[i]) >= 7 {
					if vm, em := strconv.ParseFloat(strings.TrimSpace(rows[i][6]), 64); em == nil {
						mv = vm
					}
				}
				stats = append(stats, boxStat{name: strings.TrimSpace(rows[i][0]), min: v0, q1: v1, med: v2, q3: v3, max: v4, m: mv})
			}
		} else {
			startCol := 0
			c0 := strings.ToLower(rows[0][0])
			if c0 == "seed" || c0 == "run" || c0 == "id" || c0 == "樣本" || c0 == "種子" || c0 == "編號" || c0 == "次數" {
				startCol = 1
			} else {
				if _, err := strconv.ParseFloat(strings.TrimSpace(rows[1][0]), 64); err != nil {
					startCol = 1
				}
			}
			for c := startCol; c < len(rows[0]); c++ {
				var vals []float64
				sum := 0.0
				for i := 1; i < len(rows); i++ {
					if c < len(rows[i]) {
						if v, e := strconv.ParseFloat(strings.TrimSpace(rows[i][c]), 64); e == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
							vals = append(vals, v)
							sum += v
						}
					}
				}
				if len(vals) == 0 {
					continue
				}
				sort.Float64s(vals)
				stats = append(stats, boxStat{
					name: rows[0][c],
					min:  vals[0],
					q1:   quantileSorted(vals, 0.25),
					med:  quantileSorted(vals, 0.50),
					q3:   quantileSorted(vals, 0.75),
					max:  vals[len(vals)-1],
					m:    sum / float64(len(vals)),
				})
			}
		}
		if len(stats) == 0 {
			return nil, nil, 0, 0, fmt.Errorf("%s: no valid boxplot series found", path)
		}
		m := len(stats)
		sheetRows = [][]string{{"方法", "Q1", "下半盒", "上半盒", "下鬚", "上鬚", "平均值"}}
		vmin, vmax := math.Inf(1), math.Inf(-1)
		for _, st := range stats {
			if st.min < vmin {
				vmin = st.min
			}
			if st.max > vmax {
				vmax = st.max
			}
			sheetRows = append(sheetRows, []string{
				st.name,
				fmtFloat(st.q1),
				fmtFloat(math.Max(0, st.med-st.q1)),
				fmtFloat(math.Max(0, st.q3-st.med)),
				fmtFloat(math.Max(0, st.q1-st.min)),
				fmtFloat(math.Max(0, st.max-st.q3)),
				fmtFloat(st.m),
			})
		}
		if hasHline {
			vmin = math.Min(vmin, hlineVal)
			vmax = math.Max(vmax, hlineVal)
		}
		yb := niceTightBounds(vmin, vmax, ylog, forceZero, false, false, opts["ymin"], opts["ymax"])
		py, ph := 0.06, 0.76
		if isPanel {
			py, ph = 0.06, 0.71
		}
		px, pw, vx1, _ := calcHorizPlotLayout(opts["ylabel"], yb, "", nil, szTitle, szTick, chartW, isPanel, false)
		catRef := sheetRangeRef(sheet, 0, 2, m+1)
		catCache := buildStrCache(sheetRows, 0, m)
		boxFillDef := fmt.Sprintf(`<c:spPr><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:ln w="9525" cap="sq"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr>`, pal.tint[1], pal.border[1])
		boxDPt0 := fmt.Sprintf(`<c:dPt><c:idx val="0"/><c:invertIfNegative val="0"/><c:spPr><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:ln w="9525" cap="sq"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr></c:dPt>`, pal.color[0], pal.border[0])
		if !pal.isBW {
			boxDPt0 = fmt.Sprintf(`<c:dPt><c:idx val="0"/><c:invertIfNegative val="0"/><c:spPr><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:ln w="9525" cap="sq"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr></c:dPt>`, pal.tint[0], pal.border[0])
		}

		var barSer strings.Builder
		// Series 0: 透明底座 Q1 + 下鬚誤差棒
		fmt.Fprintf(&barSer, `<c:ser><c:idx val="0"/><c:order val="0"/>%s<c:spPr><a:noFill/><a:ln><a:noFill/></a:ln></c:spPr><c:invertIfNegative val="0"/>%s<c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val></c:ser>`,
			serNameXML(sheet, 1, "Q1"), errBarsXML(sheet, sheetRows, m, -1, 4, "1A1A1A", false),
			catRef, catCache, sheetRangeRef(sheet, 1, 2, m+1), buildNumCache(sheetRows, 1, m))
		// Series 1: 下半四分位盒 Med - Q1
		fmt.Fprintf(&barSer, `<c:ser><c:idx val="1"/><c:order val="1"/>%s%s<c:invertIfNegative val="0"/>%s<c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val></c:ser>`,
			serNameXML(sheet, 2, "下半盒"), boxFillDef, boxDPt0,
			catRef, catCache, sheetRangeRef(sheet, 2, 2, m+1), buildNumCache(sheetRows, 2, m))
		// Series 2: 上半四分位盒 Q3 - Med + 上鬚誤差棒
		fmt.Fprintf(&barSer, `<c:ser><c:idx val="2"/><c:order val="2"/>%s%s<c:invertIfNegative val="0"/>%s%s<c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val></c:ser>`,
			serNameXML(sheet, 3, "上半盒"), boxFillDef, boxDPt0, errBarsXML(sheet, sheetRows, m, 5, -1, "1A1A1A", false),
			catRef, catCache, sheetRangeRef(sheet, 3, 2, m+1), buildNumCache(sheetRows, 3, m))

		var lineSer strings.Builder
		dmSz := 6
		if isPanel {
			dmSz = 5
		}
		fmt.Fprintf(&lineSer, `<c:ser><c:idx val="3"/><c:order val="3"/>%s<c:spPr><a:ln><a:noFill/></a:ln></c:spPr><c:marker><c:symbol val="diamond"/><c:size val="%d"/><c:spPr><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:ln w="9525"><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr></c:marker><c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val><c:smooth val="0"/></c:ser>`,
			serNameXML(sheet, 6, "平均值"), dmSz, pal.color[0], catRef, catCache, sheetRangeRef(sheet, 6, 2, m+1), buildNumCache(sheetRows, 6, m))
		if hasHline {
			var hv []string
			for i := 0; i < m; i++ {
				hv = append(hv, fmtFloat(hlineVal))
			}
			hc := appendHelperCol(sheetRows, hlabel, hv)
			fmt.Fprintf(&lineSer, `<c:ser><c:idx val="4"/><c:order val="4"/>%s<c:spPr><a:ln w="9525" cap="flat"><a:solidFill><a:srgbClr val="595959"/></a:solidFill><a:prstDash val="dashDot"/></a:ln></c:spPr><c:marker><c:symbol val="none"/></c:marker><c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val><c:smooth val="0"/></c:ser>`,
				serNameXML(sheet, hc, hlabel), catRef, catCache, sheetRangeRef(sheet, hc, 2, m+1), buildNumCache(sheetRows, hc, m))
		}
		tx, ty := horizTitleXY(opts["xlabel"], szTitle, px, pw, py, ph, chartW, chartH)
		vm, vx, vy := vertTitleXY(opts["ylabel"], szTitle, vx1, py, ph, chartH)
		plotXML = `<c:barChart><c:barDir val="col"/><c:grouping val="stacked"/><c:varyColors val="0"/>` + barSer.String() + `<c:gapWidth val="120"/><c:overlap val="100"/><c:axId val="1001"/><c:axId val="1002"/></c:barChart>` +
			`<c:lineChart><c:grouping val="standard"/><c:varyColors val="0"/>` + lineSer.String() + `<c:marker val="1"/><c:smooth val="0"/><c:axId val="1001"/><c:axId val="1002"/></c:lineChart>` +
			`<c:catAx><c:axId val="1001"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="0"/><c:axPos val="b"/>` + axisTitle(opts["xlabel"], "", "1A1A1A", szTitle, tx, ty) +
			`<c:numFmt formatCode="@" sourceLinked="0"/><c:majorTickMark val="in"/><c:minorTickMark val="none"/><c:tickLblPos val="nextTo"/>` + axLineBlk + txPr(szTick, "1A1A1A", false, "") +
			`<c:crossAx val="1002"/><c:crosses val="autoZero"/><c:auto val="0"/><c:lblAlgn val="ctr"/><c:lblOffset val="100"/><c:noMultiLvlLbl val="0"/></c:catAx>` +
			`<c:valAx><c:axId val="1002"/>` + yb.scalingXML() + `<c:delete val="0"/><c:axPos val="l"/>` + gridDash + axisTitle(opts["ylabel"], vm, "1A1A1A", szTitle, vx, vy) +
			`<c:numFmt formatCode="` + yb.numFmtCode(false) + `" sourceLinked="0"/><c:majorTickMark val="in"/><c:minorTickMark val="in"/><c:tickLblPos val="nextTo"/>` + axLineBlk + txPr(szTick, "1A1A1A", false, "") +
			`<c:crossAx val="1001"/><c:crosses val="autoZero"/><c:crossBetween val="between"/>` + yb.unitsXML() + `</c:valAx>`
		layoutXML = fmt.Sprintf(`<c:layout><c:manualLayout><c:layoutTarget val="inner"/><c:xMode val="edge"/><c:yMode val="edge"/><c:x val="%s"/><c:y val="%s"/><c:w val="%s"/><c:h val="%s"/></c:manualLayout></c:layout>`,
			fmtFloat(px), fmtFloat(py), fmtFloat(pw), fmtFloat(ph))

	case "hbar":
		// 橫向長條圖：反轉資料列使 CSV 第一筆排在圖表最上方，並保持 orientation="minMax" 讓數值軸穩居底部。
		specs := parseSeriesCols(rows[0])
		if len(specs) == 0 {
			return nil, nil, 0, 0, fmt.Errorf("%s: no data series found", path)
		}
		n := len(rows) - 1
		sheetRows = make([][]string, n+1)
		sheetRows[0] = append([]string{}, rows[0]...)
		for i := 1; i <= n; i++ {
			sheetRows[i] = append([]string{}, rows[n+1-i]...)
		}
		showVals := opts["values"] != "0"
		vmin, vmax := math.Inf(1), math.Inf(-1)
		for _, sp := range specs {
			for i := 1; i <= n; i++ {
				if sp.valCol >= len(sheetRows[i]) {
					continue
				}
				v, e := strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.valCol]), 64)
				if e != nil || math.IsNaN(v) || math.IsInf(v, 0) {
					continue
				}
				pErr, mErr := 0.0, 0.0
				if sp.plusCol >= 0 && sp.plusCol < len(sheetRows[i]) {
					pErr, _ = strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.plusCol]), 64)
				}
				if sp.minusCol >= 0 && sp.minusCol < len(sheetRows[i]) {
					mErr, _ = strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.minusCol]), 64)
				}
				vmin = math.Min(vmin, v-math.Abs(mErr))
				vmax = math.Max(vmax, v+math.Abs(pErr))
			}
		}
		if math.IsInf(vmin, 1) {
			vmin, vmax = 0, 1
		}
		xb := niceTightBounds(vmin, vmax, ylog, forceZero, true, showVals, opts["ymin"], opts["ymax"])
		useTopLeg := len(specs) > 1 && opts["legend"] != "none" && opts["legend"] != "0"
		px, py, pw, ph := 0.24, 0.06, 0.71, 0.76
		if useTopLeg {
			py, ph = 0.15, 0.67
		}
		if isPanel {
			px, pw = 0.28, 0.67
			if useTopLeg {
				py, ph = 0.17, 0.60
			} else {
				py, ph = 0.06, 0.71
			}
		}
		catRef := sheetRangeRef(sheet, 0, 2, n+1)
		catCache := buildStrCache(sheetRows, 0, n)
		var barSer strings.Builder
		for s, sp := range specs {
			k := s % len(pal.color)
			fillCol, bdrCol, bdrW := pal.tint[k], pal.border[k], 9525
			if len(specs) > 1 && s == 0 {
				fillCol, bdrCol, bdrW = pal.color[0], pal.border[0], 6350
			} else if len(specs) == 1 {
				fillCol, bdrCol, bdrW = pal.tint[1], pal.border[1], 9525
			}
			fillXML := fmt.Sprintf(`<a:solidFill><a:srgbClr val="%s"/></a:solidFill>`, fillCol)
			if usePattern && serPatt[k] != "" {
				fillXML = fmt.Sprintf(`<a:pattFill prst="%s"><a:fgClr><a:srgbClr val="%s"/></a:fgClr><a:bgClr><a:srgbClr val="FFFFFF"/></a:bgClr></a:pattFill>`, serPatt[k], bdrCol)
			}
			dPtXML := ""
			if len(specs) == 1 {
				hiIdx := n - 1
				for i := 1; i <= n; i++ {
					nm := strings.TrimSpace(sheetRows[i][0])
					if strings.Contains(nm, "本研究") || strings.Contains(nm, "完整") {
						hiIdx = i - 1
						break
					}
				}
				dPtXML = fmt.Sprintf(`<c:dPt><c:idx val="%d"/><c:invertIfNegative val="0"/><c:spPr><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:ln w="6350" cap="sq"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr></c:dPt>`,
					hiIdx, pal.color[0], pal.border[0])
			}
			dLblXML := ""
			if showVals {
				dLblXML = `<c:dLbls><c:spPr><a:noFill/><a:ln><a:noFill/></a:ln></c:spPr>` + txPr(szTick-50, "1A1A1A", false, "") + `<c:dLblPos val="outEnd"/><c:showLegendKey val="0"/><c:showVal val="1"/><c:showCatName val="0"/><c:showSerName val="0"/><c:showPercent val="0"/><c:showBubbleSize val="0"/></c:dLbls>`
			}
			ebXML := errBarsXML(sheet, sheetRows, n, sp.plusCol, sp.minusCol, bdrCol, false)
			fmt.Fprintf(&barSer, `<c:ser><c:idx val="%d"/><c:order val="%d"/>%s<c:spPr>%s<a:ln w="%d" cap="sq"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr><c:invertIfNegative val="0"/>%s%s%s<c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val></c:ser>`,
				s, s, serNameXML(sheet, sp.valCol, sp.name), fillXML, bdrW, bdrCol, dPtXML, dLblXML, ebXML,
				catRef, catCache, sheetRangeRef(sheet, sp.valCol, 2, n+1), buildNumCache(sheetRows, sp.valCol, n))
		}
		xTitle := opts["xlabel"]
		if xTitle == "" {
			xTitle = opts["ylabel"]
		}
		tx, ty := horizTitleXY(xTitle, szTitle, px, pw, py, ph, chartW, chartH)
		plotXML = `<c:barChart><c:barDir val="bar"/><c:grouping val="clustered"/><c:varyColors val="0"/>` + barSer.String() +
			`<c:gapWidth val="75"/><c:overlap val="-10"/><c:axId val="1001"/><c:axId val="1002"/></c:barChart>` +
			`<c:catAx><c:axId val="1001"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="0"/><c:axPos val="l"/>` +
			`<c:numFmt formatCode="@" sourceLinked="0"/><c:majorTickMark val="none"/><c:minorTickMark val="none"/><c:tickLblPos val="nextTo"/>` + axLineBlk + txPr(szTick, "1A1A1A", false, "") +
			`<c:crossAx val="1002"/><c:crosses val="autoZero"/><c:auto val="0"/><c:lblAlgn val="ctr"/><c:lblOffset val="100"/><c:noMultiLvlLbl val="0"/></c:catAx>` +
			`<c:valAx><c:axId val="1002"/>` + xb.scalingXML() + `<c:delete val="0"/><c:axPos val="b"/>` + gridDash + axisTitle(xTitle, "", "1A1A1A", szTitle, tx, ty) +
			`<c:numFmt formatCode="` + xb.numFmtCode(false) + `" sourceLinked="0"/><c:majorTickMark val="in"/><c:minorTickMark val="in"/><c:tickLblPos val="nextTo"/>` + axLineBlk + txPr(szTick, "1A1A1A", false, "") +
			`<c:crossAx val="1001"/><c:crosses val="autoZero"/><c:crossBetween val="between"/>` + xb.unitsXML() + `</c:valAx>`
		layoutXML = fmt.Sprintf(`<c:layout><c:manualLayout><c:layoutTarget val="inner"/><c:xMode val="edge"/><c:yMode val="edge"/><c:x val="%s"/><c:y val="%s"/><c:w val="%s"/><c:h val="%s"/></c:manualLayout></c:layout>`,
			fmtFloat(px), fmtFloat(py), fmtFloat(pw), fmtFloat(ph))
		if useTopLeg {
			legendXML = buildTopLegendXML(nil, szTick)
		}

	case "bar":
		specs := parseSeriesCols(rows[0])
		if len(specs) == 0 {
			return nil, nil, 0, 0, fmt.Errorf("%s: no data series found", path)
		}
		sheetRows = cloneRows(rows)
		n := len(sheetRows) - 1
		showVals := opts["values"] == "1"
		vmin, vmax := math.Inf(1), math.Inf(-1)
		for _, sp := range specs {
			for i := 1; i <= n; i++ {
				if sp.valCol >= len(sheetRows[i]) {
					continue
				}
				v, e := strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.valCol]), 64)
				if e != nil || math.IsNaN(v) || math.IsInf(v, 0) || (ylog && v <= 0) {
					continue
				}
				pErr, mErr := 0.0, 0.0
				if sp.plusCol >= 0 && sp.plusCol < len(sheetRows[i]) {
					pErr, _ = strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.plusCol]), 64)
				}
				if sp.minusCol >= 0 && sp.minusCol < len(sheetRows[i]) {
					mErr, _ = strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.minusCol]), 64)
				}
				vmin = math.Min(vmin, v-math.Abs(mErr))
				vmax = math.Max(vmax, v+math.Abs(pErr))
			}
		}
		if hasHline {
			vmin = math.Min(vmin, hlineVal)
			vmax = math.Max(vmax, hlineVal)
		}
		if math.IsInf(vmin, 1) {
			vmin, vmax = 0, 1
		}
		yb := niceTightBounds(vmin, vmax, ylog, forceZero, true, showVals, opts["ymin"], opts["ymax"])
		legMode := opts["legend"]
		if legMode == "" {
			legMode = "top"
		}
		py, ph := 0.15, 0.67
		if legMode == "none" || legMode == "0" {
			py, ph = 0.06, 0.76
		}
		if isPanel {
			if legMode == "none" || legMode == "0" {
				py, ph = 0.06, 0.71
			} else {
				py, ph = 0.17, 0.60
			}
		}
		px, pw, vx1, _ := calcHorizPlotLayout(opts["ylabel"], yb, "", nil, szTitle, szTick, chartW, isPanel, false)
		catRef := sheetRangeRef(sheet, 0, 2, n+1)
		catCache := buildStrCache(sheetRows, 0, n)
		var barSer strings.Builder
		for s, sp := range specs {
			k := s % len(pal.color)
			fillCol, bdrCol, bdrW := pal.tint[k], pal.border[k], 9525
			if s == 0 {
				fillCol, bdrCol, bdrW = pal.color[0], pal.border[0], 6350
			}
			fillXML := fmt.Sprintf(`<a:solidFill><a:srgbClr val="%s"/></a:solidFill>`, fillCol)
			if usePattern && serPatt[k] != "" {
				fillXML = fmt.Sprintf(`<a:pattFill prst="%s"><a:fgClr><a:srgbClr val="%s"/></a:fgClr><a:bgClr><a:srgbClr val="FFFFFF"/></a:bgClr></a:pattFill>`, serPatt[k], bdrCol)
			}
			dLblXML := ""
			if showVals {
				dLblXML = `<c:dLbls><c:spPr><a:noFill/><a:ln><a:noFill/></a:ln></c:spPr>` + txPr(szTick-50, "1A1A1A", false, "") + `<c:dLblPos val="outEnd"/><c:showLegendKey val="0"/><c:showVal val="1"/><c:showCatName val="0"/><c:showSerName val="0"/><c:showPercent val="0"/><c:showBubbleSize val="0"/></c:dLbls>`
			}
			ebXML := errBarsXML(sheet, sheetRows, n, sp.plusCol, sp.minusCol, bdrCol, false)
			fmt.Fprintf(&barSer, `<c:ser><c:idx val="%d"/><c:order val="%d"/>%s<c:spPr>%s<a:ln w="%d" cap="sq"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr><c:invertIfNegative val="0"/>%s%s<c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val></c:ser>`,
				s, s, serNameXML(sheet, sp.valCol, sp.name), fillXML, bdrW, bdrCol, dLblXML, ebXML,
				catRef, catCache, sheetRangeRef(sheet, sp.valCol, 2, n+1), buildNumCache(sheetRows, sp.valCol, n))
		}
		var deletedLeg []int
		extraLineXML := ""
		if hasHline {
			var hv []string
			for i := 0; i < n; i++ {
				hv = append(hv, fmtFloat(hlineVal))
			}
			hc := appendHelperCol(sheetRows, hlabel, hv)
			sIdx := len(specs)
			if hlabel == "" {
				deletedLeg = append(deletedLeg, sIdx)
			}
			extraLineXML = fmt.Sprintf(`<c:lineChart><c:grouping val="standard"/><c:varyColors val="0"/><c:ser><c:idx val="%d"/><c:order val="%d"/>%s<c:spPr><a:ln w="9525" cap="flat"><a:solidFill><a:srgbClr val="595959"/></a:solidFill><a:prstDash val="dashDot"/></a:ln></c:spPr><c:marker><c:symbol val="none"/></c:marker><c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val><c:smooth val="0"/></c:ser><c:marker val="1"/><c:smooth val="0"/><c:axId val="1001"/><c:axId val="1002"/></c:lineChart>`,
				sIdx, sIdx, serNameXML(sheet, hc, hlabel), catRef, catCache, sheetRangeRef(sheet, hc, 2, n+1), buildNumCache(sheetRows, hc, n))
		}
		tx, ty := horizTitleXY(opts["xlabel"], szTitle, px, pw, py, ph, chartW, chartH)
		vm, vx, vy := vertTitleXY(opts["ylabel"], szTitle, vx1, py, ph, chartH)
		plotXML = `<c:barChart><c:barDir val="col"/><c:grouping val="clustered"/><c:varyColors val="0"/>` + barSer.String() +
			`<c:gapWidth val="90"/><c:overlap val="-15"/><c:axId val="1001"/><c:axId val="1002"/></c:barChart>` + extraLineXML +
			`<c:catAx><c:axId val="1001"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="0"/><c:axPos val="b"/>` + axisTitle(opts["xlabel"], "", "1A1A1A", szTitle, tx, ty) +
			`<c:numFmt formatCode="@" sourceLinked="0"/><c:majorTickMark val="in"/><c:minorTickMark val="none"/><c:tickLblPos val="nextTo"/>` + axLineBlk + txPr(szTick, "1A1A1A", false, "") +
			`<c:crossAx val="1002"/><c:crosses val="autoZero"/><c:auto val="0"/><c:lblAlgn val="ctr"/><c:lblOffset val="100"/><c:noMultiLvlLbl val="0"/></c:catAx>` +
			`<c:valAx><c:axId val="1002"/>` + yb.scalingXML() + `<c:delete val="0"/><c:axPos val="l"/>` + gridDash + axisTitle(opts["ylabel"], vm, "1A1A1A", szTitle, vx, vy) +
			`<c:numFmt formatCode="` + yb.numFmtCode(false) + `" sourceLinked="0"/><c:majorTickMark val="in"/><c:minorTickMark val="in"/><c:tickLblPos val="nextTo"/>` + axLineBlk + txPr(szTick, "1A1A1A", false, "") +
			`<c:crossAx val="1001"/><c:crosses val="autoZero"/><c:crossBetween val="between"/>` + yb.unitsXML() + `</c:valAx>`
		layoutXML = fmt.Sprintf(`<c:layout><c:manualLayout><c:layoutTarget val="inner"/><c:xMode val="edge"/><c:yMode val="edge"/><c:x val="%s"/><c:y val="%s"/><c:w val="%s"/><c:h val="%s"/></c:manualLayout></c:layout>`,
			fmtFloat(px), fmtFloat(py), fmtFloat(pw), fmtFloat(ph))
		if legMode != "none" && legMode != "0" {
			legendXML = buildTopLegendXML(deletedLeg, szTick)
		}

	case "combo":
		// 雙 Y 軸組合圖：左側主軸繪製群組長條，右側副軸繪製折線標記並以同色系呼應右軸刻度與標題。
		specs := parseSeriesCols(rows[0])
		if len(specs) < 2 {
			return nil, nil, 0, 0, fmt.Errorf("%s: combo chart needs at least two series", path)
		}
		sheetRows = cloneRows(rows)
		n := len(sheetRows) - 1
		isRight := make([]bool, len(specs))
		y2Opt := strings.TrimSpace(opts["y2cols"])
		if y2Opt == "" {
			isRight[len(specs)-1] = true
		} else if k, e := strconv.Atoi(y2Opt); e == nil && k >= 1 && k < len(specs) {
			for i := len(specs) - k; i < len(specs); i++ {
				isRight[i] = true
			}
		} else {
			want := map[string]bool{}
			for _, part := range strings.Split(y2Opt, ",") {
				want[strings.TrimSpace(part)] = true
			}
			matched := false
			for i, sp := range specs {
				if want[sp.name] {
					isRight[i] = true
					matched = true
				}
			}
			if !matched {
				isRight[len(specs)-1] = true
			}
		}
		vmin1, vmax1 := math.Inf(1), math.Inf(-1)
		vmin2, vmax2 := math.Inf(1), math.Inf(-1)
		for s, sp := range specs {
			for i := 1; i <= n; i++ {
				if sp.valCol >= len(sheetRows[i]) {
					continue
				}
				v, e := strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.valCol]), 64)
				if e != nil || math.IsNaN(v) || math.IsInf(v, 0) {
					continue
				}
				pErr, mErr := 0.0, 0.0
				if sp.plusCol >= 0 && sp.plusCol < len(sheetRows[i]) {
					pErr, _ = strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.plusCol]), 64)
				}
				if sp.minusCol >= 0 && sp.minusCol < len(sheetRows[i]) {
					mErr, _ = strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.minusCol]), 64)
				}
				if isRight[s] {
					vmin2 = math.Min(vmin2, v-math.Abs(mErr))
					vmax2 = math.Max(vmax2, v+math.Abs(pErr))
				} else {
					vmin1 = math.Min(vmin1, v-math.Abs(mErr))
					vmax1 = math.Max(vmax1, v+math.Abs(pErr))
				}
			}
		}
		if math.IsInf(vmin1, 1) {
			vmin1, vmax1 = 0, 1
		}
		if math.IsInf(vmin2, 1) {
			vmin2, vmax2 = 0, 1
		}
		yb1 := niceTightBounds(vmin1, vmax1, ylog, forceZero, true, false, opts["ymin"], opts["ymax"])
		yb2 := niceTightBounds(vmin2, vmax2, false, false, false, false, opts["y2min"], opts["y2max"])

		py, ph := 0.15, 0.67
		if isPanel {
			py, ph = 0.17, 0.60
		}
		px, pw, vx1, vx2 := calcHorizPlotLayout(opts["ylabel"], yb1, opts["y2label"], &yb2, szTitle, szTick, chartW, isPanel, false)
		catRef := sheetRangeRef(sheet, 0, 2, n+1)
		catCache := buildStrCache(sheetRows, 0, n)
		keep := calcMarkerKeep(n, opts["stride"], -1)
		dPtHide := strideDPtXML(keep)

		var barSer, lineSer strings.Builder
		serIdx := 0
		barCount := 0
		for s, sp := range specs {
			if isRight[s] {
				continue
			}
			k := barCount % len(pal.color)
			fillCol, bdrCol, bdrW := pal.tint[k], pal.border[k], 9525
			if barCount == 0 {
				fillCol, bdrCol, bdrW = pal.color[0], pal.border[0], 6350
			}
			fillXML := fmt.Sprintf(`<a:solidFill><a:srgbClr val="%s"/></a:solidFill>`, fillCol)
			if usePattern && serPatt[k] != "" {
				fillXML = fmt.Sprintf(`<a:pattFill prst="%s"><a:fgClr><a:srgbClr val="%s"/></a:fgClr><a:bgClr><a:srgbClr val="FFFFFF"/></a:bgClr></a:pattFill>`, serPatt[k], bdrCol)
			}
			ebXML := errBarsXML(sheet, sheetRows, n, sp.plusCol, sp.minusCol, bdrCol, false)
			fmt.Fprintf(&barSer, `<c:ser><c:idx val="%d"/><c:order val="%d"/>%s<c:spPr>%s<a:ln w="%d" cap="sq"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr><c:invertIfNegative val="0"/>%s<c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val></c:ser>`,
				serIdx, serIdx, serNameXML(sheet, sp.valCol, sp.name), fillXML, bdrW, bdrCol, ebXML,
				catRef, catCache, sheetRangeRef(sheet, sp.valCol, 2, n+1), buildNumCache(sheetRows, sp.valCol, n))
			serIdx++
			barCount++
		}
		rightAxisCol := pal.color[2%len(pal.color)]
		rightTextCol := pal.textColor[2%len(pal.textColor)]
		lineCount := 0
		for s, sp := range specs {
			if !isRight[s] {
				continue
			}
			k := (lineCount + 2) % len(pal.color)
			col := pal.color[k]
			if lineCount == 0 {
				rightAxisCol = col
				rightTextCol = pal.textColor[k]
			}
			ebXML := errBarsXML(sheet, sheetRows, n, sp.plusCol, sp.minusCol, col, true)
			fmt.Fprintf(&lineSer, `<c:ser><c:idx val="%d"/><c:order val="%d"/>%s<c:spPr><a:ln w="19050" cap="flat"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="solid"/><a:round/></a:ln></c:spPr>%s%s%s<c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val><c:smooth val="0"/></c:ser>`,
				serIdx, serIdx, serNameXML(sheet, sp.valCol, sp.name), col, markerXML(pal, k, false, isPanel), dPtHide, ebXML,
				catRef, catCache, sheetRangeRef(sheet, sp.valCol, 2, n+1), buildNumCache(sheetRows, sp.valCol, n))
			serIdx++
			lineCount++
		}
		axLineRight := fmt.Sprintf(`<c:spPr><a:noFill/><a:ln w="9525" cap="sq"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="solid"/></a:ln></c:spPr>`, rightAxisCol)
		tx, ty := horizTitleXY(opts["xlabel"], szTitle, px, pw, py, ph, chartW, chartH)
		vm1, vx1, vy1 := vertTitleXY(opts["ylabel"], szTitle, vx1, py, ph, chartH)
		vm2, vx2, vy2 := vertTitleXY(opts["y2label"], szTitle, vx2, py, ph, chartH)

		plotXML = `<c:barChart><c:barDir val="col"/><c:grouping val="clustered"/><c:varyColors val="0"/>` + barSer.String() +
			`<c:gapWidth val="90"/><c:overlap val="-15"/><c:axId val="2001"/><c:axId val="2002"/></c:barChart>` +
			`<c:lineChart><c:grouping val="standard"/><c:varyColors val="0"/>` + lineSer.String() +
			`<c:marker val="1"/><c:smooth val="0"/><c:axId val="2003"/><c:axId val="2004"/></c:lineChart>` +
			`<c:catAx><c:axId val="2001"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="0"/><c:axPos val="b"/>` + axisTitle(opts["xlabel"], "", "1A1A1A", szTitle, tx, ty) +
			`<c:numFmt formatCode="@" sourceLinked="0"/><c:majorTickMark val="in"/><c:minorTickMark val="none"/><c:tickLblPos val="nextTo"/>` + axLineBlk + txPr(szTick, "1A1A1A", false, "") +
			`<c:crossAx val="2002"/><c:crosses val="autoZero"/><c:auto val="0"/><c:lblAlgn val="ctr"/><c:lblOffset val="100"/><c:noMultiLvlLbl val="0"/></c:catAx>` +
			`<c:valAx><c:axId val="2002"/>` + yb1.scalingXML() + `<c:delete val="0"/><c:axPos val="l"/>` + gridDash + axisTitle(opts["ylabel"], vm1, "1A1A1A", szTitle, vx1, vy1) +
			`<c:numFmt formatCode="` + yb1.numFmtCode(false) + `" sourceLinked="0"/><c:majorTickMark val="in"/><c:minorTickMark val="in"/><c:tickLblPos val="nextTo"/>` + axLineBlk + txPr(szTick, "1A1A1A", false, "") +
			`<c:crossAx val="2001"/><c:crosses val="autoZero"/><c:crossBetween val="between"/>` + yb1.unitsXML() + `</c:valAx>` +
			`<c:catAx><c:axId val="2003"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="1"/><c:axPos val="b"/>` +
			`<c:numFmt formatCode="@" sourceLinked="0"/><c:majorTickMark val="none"/><c:minorTickMark val="none"/><c:tickLblPos val="nextTo"/>` + axLineBlk + txPr(szTick, "1A1A1A", false, "") +
			`<c:crossAx val="2004"/><c:crosses val="autoZero"/><c:auto val="0"/><c:lblAlgn val="ctr"/><c:lblOffset val="100"/><c:noMultiLvlLbl val="0"/></c:catAx>` +
			`<c:valAx><c:axId val="2004"/>` + yb2.scalingXML() + `<c:delete val="0"/><c:axPos val="r"/>` + axisTitle(opts["y2label"], vm2, rightTextCol, szTitle, vx2, vy2) +
			`<c:numFmt formatCode="` + yb2.numFmtCode(false) + `" sourceLinked="0"/><c:majorTickMark val="in"/><c:minorTickMark val="in"/><c:tickLblPos val="nextTo"/>` + axLineRight + txPr(szTick, rightTextCol, false, "") +
			`<c:crossAx val="2003"/><c:crosses val="max"/><c:crossBetween val="between"/>` + yb2.unitsXML() + `</c:valAx>`
		layoutXML = fmt.Sprintf(`<c:layout><c:manualLayout><c:layoutTarget val="inner"/><c:xMode val="edge"/><c:yMode val="edge"/><c:x val="%s"/><c:y val="%s"/><c:w val="%s"/><c:h val="%s"/></c:manualLayout></c:layout>`,
			fmtFloat(px), fmtFloat(py), fmtFloat(pw), fmtFloat(ph))
		if opts["legend"] != "none" && opts["legend"] != "0" {
			legendXML = buildTopLegendXML(nil, szTick)
		}

	case "band":
		// 均值曲線＋半透明標準差包絡帶：主數列展開為堆疊 areaChart（透明底層 low + 半透明 span），疊合均值 lineChart。
		specs := parseSeriesCols(rows[0])
		if len(specs) == 0 {
			return nil, nil, 0, 0, fmt.Errorf("%s: no data series found", path)
		}
		sheetRows = cloneRows(rows)
		n := len(sheetRows) - 1
		vmin, vmax := math.Inf(1), math.Inf(-1)
		for _, sp := range specs {
			for i := 1; i <= n; i++ {
				if sp.valCol >= len(sheetRows[i]) {
					continue
				}
				v, e := strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.valCol]), 64)
				if e != nil || math.IsNaN(v) || math.IsInf(v, 0) || (ylog && v <= 0) {
					continue
				}
				pErr, mErr := 0.0, 0.0
				if sp.plusCol >= 0 && sp.plusCol < len(sheetRows[i]) {
					pErr, _ = strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.plusCol]), 64)
				}
				if sp.minusCol >= 0 && sp.minusCol < len(sheetRows[i]) {
					mErr, _ = strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.minusCol]), 64)
				}
				loV := v - math.Abs(mErr)
				if ylog && loV <= 0 {
					loV = v * 0.5
				}
				vmin = math.Min(vmin, loV)
				vmax = math.Max(vmax, v+math.Abs(pErr))
			}
		}
		if hasHline {
			vmin = math.Min(vmin, hlineVal)
			vmax = math.Max(vmax, hlineVal)
		}
		if math.IsInf(vmin, 1) {
			vmin, vmax = 0, 1
		}
		yb := niceTightBounds(vmin, vmax, ylog, forceZero, false, false, opts["ymin"], opts["ymax"])

		legMode := opts["legend"]
		if legMode == "" {
			legMode = "inset"
		}
		py, ph := 0.06, 0.76
		if legMode == "top" {
			py, ph = 0.15, 0.67
		}
		if isPanel {
			if legMode == "top" {
				py, ph = 0.17, 0.60
			} else {
				py, ph = 0.06, 0.71
			}
		}
		px, pw, vx1, _ := calcHorizPlotLayout(opts["ylabel"], yb, "", nil, szTitle, szTick, chartW, isPanel, false)
		catRef := sheetRangeRef(sheet, 0, 2, n+1)
		catCache := buildStrCache(sheetRows, 0, n)
		keep := calcMarkerKeep(n, opts["stride"], -1)
		dPtHide := strideDPtXML(keep)

		serIdx := 0
		var deletedLeg []int
		areaXML := ""
		bandTarget := -1
		for s, sp := range specs {
			if sp.plusCol >= 0 || sp.minusCol >= 0 {
				bandTarget = s
				break
			}
		}
		if bandTarget >= 0 {
			sp := specs[bandTarget]
			var lowVals, spanVals []string
			for i := 1; i <= n; i++ {
				if sp.valCol >= len(sheetRows[i]) {
					lowVals = append(lowVals, "")
					spanVals = append(spanVals, "")
					continue
				}
				v, e := strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.valCol]), 64)
				if e != nil {
					lowVals = append(lowVals, "")
					spanVals = append(spanVals, "")
					continue
				}
				pErr, mErr := 0.0, 0.0
				if sp.plusCol >= 0 && sp.plusCol < len(sheetRows[i]) {
					pErr, _ = strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.plusCol]), 64)
				}
				if sp.minusCol >= 0 && sp.minusCol < len(sheetRows[i]) {
					mErr, _ = strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.minusCol]), 64)
				}
				loV := v - math.Abs(mErr)
				if ylog && loV <= 0 {
					loV = v * 0.5
				}
				hiV := v + math.Abs(pErr)
				lowVals = append(lowVals, fmtFloat(loV))
				spanVals = append(spanVals, fmtFloat(math.Max(0, hiV-loV)))
			}
			lowCol := appendHelperCol(sheetRows, sp.name+"_low", lowVals)
			spanCol := appendHelperCol(sheetRows, sp.name+"_band", spanVals)
			bCol := pal.band[bandTarget%len(pal.band)]
			var areaSer strings.Builder
			fmt.Fprintf(&areaSer, `<c:ser><c:idx val="0"/><c:order val="0"/>%s<c:spPr><a:noFill/><a:ln><a:noFill/></a:ln></c:spPr><c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val></c:ser>`,
				serNameXML(sheet, lowCol, sp.name+"_low"), catRef, catCache, sheetRangeRef(sheet, lowCol, 2, n+1), buildNumCache(sheetRows, lowCol, n))
			fmt.Fprintf(&areaSer, `<c:ser><c:idx val="1"/><c:order val="1"/>%s<c:spPr><a:solidFill><a:srgbClr val="%s"><a:alpha val="55000"/></a:srgbClr></a:solidFill><a:ln><a:noFill/></a:ln></c:spPr><c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val></c:ser>`,
				serNameXML(sheet, spanCol, sp.name+"_band"), bCol, catRef, catCache, sheetRangeRef(sheet, spanCol, 2, n+1), buildNumCache(sheetRows, spanCol, n))
			areaXML = `<c:areaChart><c:grouping val="stacked"/><c:varyColors val="0"/>` + areaSer.String() + `<c:axId val="1001"/><c:axId val="1002"/></c:areaChart>`
			deletedLeg = append(deletedLeg, 0, 1)
			serIdx = 2
		}

		var lineSer strings.Builder
		var visNames []string
		var normPts [][2]float64
		for s, sp := range specs {
			k := s % len(pal.color)
			col := pal.color[k]
			lw := 15875
			if s == 0 {
				lw = 22225
			}
			ebXML := ""
			if s != bandTarget && (sp.plusCol >= 0 || sp.minusCol >= 0) {
				pCol, mCol := sp.plusCol, sp.minusCol
				if n > 16 {
					filterErr := func(origCol int, tag string) int {
						if origCol < 0 {
							return -1
						}
						var vals []string
						for i := 1; i <= n; i++ {
							if keep[i-1] && origCol < len(sheetRows[i]) {
								vals = append(vals, strings.TrimSpace(sheetRows[i][origCol]))
							} else {
								vals = append(vals, "")
							}
						}
						return appendHelperCol(sheetRows, sp.name+tag, vals)
					}
					if pCol == mCol {
						fc := filterErr(pCol, "_eb")
						pCol, mCol = fc, fc
					} else {
						pCol = filterErr(pCol, "_ebp")
						mCol = filterErr(mCol, "_ebm")
					}
				}
				ebXML = errBarsXML(sheet, sheetRows, n, pCol, mCol, col, true)
			}
			fmt.Fprintf(&lineSer, `<c:ser><c:idx val="%d"/><c:order val="%d"/>%s<c:spPr><a:ln w="%d" cap="flat"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="%s"/><a:round/></a:ln></c:spPr>%s%s%s<c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val><c:smooth val="0"/></c:ser>`,
				serIdx, serIdx, serNameXML(sheet, sp.valCol, sp.name), lw, col, serDash[k], markerXML(pal, k, s == 0, isPanel), dPtHide, ebXML,
				catRef, catCache, sheetRangeRef(sheet, sp.valCol, 2, n+1), buildNumCache(sheetRows, sp.valCol, n))
			visNames = append(visNames, sp.name)
			for i := 1; i <= n; i++ {
				if sp.valCol < len(sheetRows[i]) {
					if v, e := strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.valCol]), 64); e == nil {
						nx := 0.0
						if n > 1 {
							nx = float64(i-1) / float64(n-1)
						}
						ny := (yb.hi - v) / (yb.hi - yb.lo)
						if ylog && v > 0 {
							ny = (math.Log10(yb.hi) - math.Log10(v)) / (math.Log10(yb.hi) - math.Log10(yb.lo))
						}
						normPts = append(normPts, [2]float64{nx, ny})
					}
				}
			}
			serIdx++
		}
		if hasHline {
			var hv []string
			for i := 0; i < n; i++ {
				hv = append(hv, fmtFloat(hlineVal))
			}
			hc := appendHelperCol(sheetRows, hlabel, hv)
			if hlabel == "" {
				deletedLeg = append(deletedLeg, serIdx)
			} else {
				visNames = append(visNames, hlabel)
			}
			fmt.Fprintf(&lineSer, `<c:ser><c:idx val="%d"/><c:order val="%d"/>%s<c:spPr><a:ln w="9525" cap="flat"><a:solidFill><a:srgbClr val="595959"/></a:solidFill><a:prstDash val="dashDot"/></a:ln></c:spPr><c:marker><c:symbol val="none"/></c:marker><c:cat><c:strRef><c:f>%s</c:f>%s</c:strRef></c:cat><c:val><c:numRef><c:f>%s</c:f>%s</c:numRef></c:val><c:smooth val="0"/></c:ser>`,
				serIdx, serIdx, serNameXML(sheet, hc, hlabel), catRef, catCache, sheetRangeRef(sheet, hc, 2, n+1), buildNumCache(sheetRows, hc, n))
		}
		skipXML := ""
		if n > 12 {
			sk := (n + 5) / 6
			loSk := (n - 1 + 6) / 7
			hiSk := (n - 1 + 3) / 4
			for cand := loSk; cand <= hiSk; cand++ {
				if cand >= 1 && (n-1)%cand == 0 {
					sk = cand
					break
				}
			}
			skipXML = fmt.Sprintf(`<c:tickLblSkip val="%d"/><c:tickMarkSkip val="%d"/>`, sk, sk)
		}
		tx, ty := horizTitleXY(opts["xlabel"], szTitle, px, pw, py, ph, chartW, chartH)
		vm, vx, vy := vertTitleXY(opts["ylabel"], szTitle, vx1, py, ph, chartH)
		plotXML = areaXML + `<c:lineChart><c:grouping val="standard"/><c:varyColors val="0"/>` + lineSer.String() + `<c:marker val="1"/><c:smooth val="0"/><c:axId val="1001"/><c:axId val="1002"/></c:lineChart>` +
			`<c:catAx><c:axId val="1001"/><c:scaling><c:orientation val="minMax"/></c:scaling><c:delete val="0"/><c:axPos val="b"/>` + gridDash + axisTitle(opts["xlabel"], "", "1A1A1A", szTitle, tx, ty) +
			`<c:numFmt formatCode="@" sourceLinked="0"/><c:majorTickMark val="in"/><c:minorTickMark val="none"/><c:tickLblPos val="nextTo"/>` + axLineBlk + txPr(szTick, "1A1A1A", false, "") +
			`<c:crossAx val="1002"/><c:crosses val="autoZero"/><c:auto val="0"/><c:lblAlgn val="ctr"/><c:lblOffset val="100"/>` + skipXML + `<c:noMultiLvlLbl val="0"/></c:catAx>` +
			`<c:valAx><c:axId val="1002"/>` + yb.scalingXML() + `<c:delete val="0"/><c:axPos val="l"/>` + gridDash + axisTitle(opts["ylabel"], vm, "1A1A1A", szTitle, vx, vy) +
			`<c:numFmt formatCode="` + yb.numFmtCode(false) + `" sourceLinked="0"/><c:majorTickMark val="in"/><c:minorTickMark val="in"/><c:tickLblPos val="nextTo"/>` + axLineBlk + txPr(szTick, "1A1A1A", false, "") +
			`<c:crossAx val="1001"/><c:crosses val="autoZero"/><c:crossBetween val="midCat"/>` + yb.unitsXML() + `</c:valAx>`
		layoutXML = fmt.Sprintf(`<c:layout><c:manualLayout><c:layoutTarget val="inner"/><c:xMode val="edge"/><c:yMode val="edge"/><c:x val="%s"/><c:y val="%s"/><c:w val="%s"/><c:h val="%s"/></c:manualLayout></c:layout>`,
			fmtFloat(px), fmtFloat(py), fmtFloat(pw), fmtFloat(ph))
		switch legMode {
		case "none", "0":
		case "top":
			legendXML = buildTopLegendXML(deletedLeg, szTick)
		default:
			legendXML = buildInsetLegendXML(legMode, visNames, deletedLeg, normPts, px, py, pw, ph, chartW, chartH, szTick)
		}

	default:
		// type=line：數值橫軸 scatterChart，支援 ± 誤差棒、stride 步距標記抽樣、hline 基準線、內嵌圖例與防重疊直接標籤。
		specs := parseSeriesCols(rows[0])
		if len(specs) == 0 {
			return nil, nil, 0, 0, fmt.Errorf("%s: no data series found", path)
		}
		sheetRows = cloneRows(rows)
		n := len(sheetRows) - 1
		xmin, xmax := math.Inf(1), math.Inf(-1)
		vmin, vmax := math.Inf(1), math.Inf(-1)
		for i := 1; i <= n; i++ {
			xv, ex := strconv.ParseFloat(strings.TrimSpace(sheetRows[i][0]), 64)
			if ex != nil || math.IsNaN(xv) || math.IsInf(xv, 0) {
				continue
			}
			xmin = math.Min(xmin, xv)
			xmax = math.Max(xmax, xv)
			for _, sp := range specs {
				if sp.valCol >= len(sheetRows[i]) {
					continue
				}
				yv, ey := strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.valCol]), 64)
				if ey != nil || math.IsNaN(yv) || math.IsInf(yv, 0) || (ylog && yv <= 0) {
					continue
				}
				pErr, mErr := 0.0, 0.0
				if sp.plusCol >= 0 && sp.plusCol < len(sheetRows[i]) {
					pErr, _ = strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.plusCol]), 64)
				}
				if sp.minusCol >= 0 && sp.minusCol < len(sheetRows[i]) {
					mErr, _ = strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.minusCol]), 64)
				}
				loV := yv - math.Abs(mErr)
				if ylog && loV <= 0 {
					loV = yv * 0.5
				}
				vmin = math.Min(vmin, loV)
				vmax = math.Max(vmax, yv+math.Abs(pErr))
			}
		}
		if hasHline {
			vmin = math.Min(vmin, hlineVal)
			vmax = math.Max(vmax, hlineVal)
		}
		if math.IsInf(xmin, 1) {
			xmin, xmax = 0, 1
		}
		if math.IsInf(vmin, 1) {
			vmin, vmax = 0, 1
		}
		legMode := opts["legend"]
		if legMode == "" {
			legMode = "inset"
		}
		xb := niceXBounds(xmin, xmax, legMode == "direct", opts["xmin"], opts["xmax"])
		yb := niceTightBounds(vmin, vmax, ylog, forceZero, false, false, opts["ymin"], opts["ymax"])

		py, ph := 0.06, 0.76
		if legMode == "top" {
			py, ph = 0.15, 0.67
		}
		if isPanel {
			if legMode == "top" {
				py, ph = 0.17, 0.60
			} else {
				py, ph = 0.06, 0.71
			}
		}
		px, pw, vx1, _ := calcHorizPlotLayout(opts["ylabel"], yb, "", nil, szTitle, szTick, chartW, isPanel, legMode == "direct")

		var directLbls []lblPlacement
		if legMode == "direct" {
			plotW, plotH := pw*chartW, ph*chartH
			rightM, topM := (1.0-px-pw)*chartW, py*chartH
			names := make([]string, len(specs))
			sPts := make([][]lblPoint, len(specs))
			logLo, logHi := yb.lo, yb.hi
			if ylog {
				logLo, logHi = math.Log10(yb.lo), math.Log10(yb.hi)
			}
			for s, sp := range specs {
				names[s] = sp.name
				for i := 1; i <= n; i++ {
					if sp.valCol >= len(sheetRows[i]) {
						continue
					}
					xv, ex := strconv.ParseFloat(strings.TrimSpace(sheetRows[i][0]), 64)
					yv, ey := strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.valCol]), 64)
					if ex != nil || ey != nil || (ylog && yv <= 0) {
						continue
					}
					ym := yv
					if ylog {
						ym = math.Log10(yv)
					}
					sPts[s] = append(sPts[s], lblPoint{
						idx: i - 1,
						px:  (xv - xb.lo) / (xb.hi - xb.lo) * plotW,
						py:  (logHi - ym) / (logHi - logLo) * plotH,
					})
				}
			}
			var ok bool
			directLbls, ok = placeLineLabels(names, sPts, plotW, plotH, rightM, topM)
			if !ok {
				legMode = "inset"
				px, pw, vx1, _ = calcHorizPlotLayout(opts["ylabel"], yb, "", nil, szTitle, szTick, chartW, isPanel, false)
				xb = niceXBounds(xmin, xmax, false, opts["xmin"], opts["xmax"])
			}
		}

		xRef := sheetRangeRef(sheet, 0, 2, n+1)
		xCache := buildNumCache(sheetRows, 0, n)
		var scatSer strings.Builder
		var visNames []string
		var deletedLeg []int
		var normPts [][2]float64

		for s, sp := range specs {
			k := s % len(pal.color)
			col := pal.color[k]
			tcol := pal.textColor[k]
			lw := 15875
			if s == 0 {
				lw = 22225
			}
			forceIdx := -1
			if legMode == "direct" && s < len(directLbls) {
				forceIdx = directLbls[s].idx
			}
			keep := calcMarkerKeep(n, opts["stride"], forceIdx)
			dPtHide := strideDPtXML(keep)

			dLblXML := `<c:dLbls><c:showLegendKey val="0"/><c:showVal val="0"/><c:showCatName val="0"/><c:showSerName val="0"/><c:showPercent val="0"/><c:showBubbleSize val="0"/></c:dLbls>`
			if legMode == "direct" && s < len(directLbls) {
				lp := directLbls[s]
				dLblXML = fmt.Sprintf(`<c:dLbls><c:dLbl><c:idx val="%d"/><c:spPr><a:noFill/><a:ln><a:noFill/></a:ln></c:spPr>%s<c:dLblPos val="%s"/><c:showLegendKey val="0"/><c:showVal val="0"/><c:showCatName val="0"/><c:showSerName val="1"/><c:showPercent val="0"/><c:showBubbleSize val="0"/></c:dLbl><c:delete val="1"/></c:dLbls>`,
					lp.idx, txPr(szTick, tcol, s == 0, ""), lp.pos)
			}

			pCol, mCol := sp.plusCol, sp.minusCol
			if (pCol >= 0 || mCol >= 0) && n > 16 {
				filterErr := func(origCol int, tag string) int {
					if origCol < 0 {
						return -1
					}
					var vals []string
					for i := 1; i <= n; i++ {
						if keep[i-1] && origCol < len(sheetRows[i]) {
							vals = append(vals, strings.TrimSpace(sheetRows[i][origCol]))
						} else {
							vals = append(vals, "")
						}
					}
					return appendHelperCol(sheetRows, sp.name+tag, vals)
				}
				if pCol == mCol {
					fc := filterErr(pCol, "_eb")
					pCol, mCol = fc, fc
				} else {
					pCol = filterErr(pCol, "_ebp")
					mCol = filterErr(mCol, "_ebm")
				}
			}
			ebXML := errBarsXML(sheet, sheetRows, n, pCol, mCol, col, true)

			fmt.Fprintf(&scatSer, `<c:ser><c:idx val="%d"/><c:order val="%d"/>%s<c:spPr><a:ln w="%d" cap="flat"><a:solidFill><a:srgbClr val="%s"/></a:solidFill><a:prstDash val="%s"/><a:round/></a:ln></c:spPr>%s%s%s%s<c:xVal><c:numRef><c:f>%s</c:f>%s</c:numRef></c:xVal><c:yVal><c:numRef><c:f>%s</c:f>%s</c:numRef></c:yVal><c:smooth val="0"/></c:ser>`,
				s, s, serNameXML(sheet, sp.valCol, sp.name), lw, col, serDash[k], markerXML(pal, k, s == 0, isPanel), dPtHide, dLblXML, ebXML,
				xRef, xCache, sheetRangeRef(sheet, sp.valCol, 2, n+1), buildNumCache(sheetRows, sp.valCol, n))
			visNames = append(visNames, sp.name)

			for i := 1; i <= n; i++ {
				if sp.valCol < len(sheetRows[i]) {
					xv, ex := strconv.ParseFloat(strings.TrimSpace(sheetRows[i][0]), 64)
					yv, ey := strconv.ParseFloat(strings.TrimSpace(sheetRows[i][sp.valCol]), 64)
					if ex == nil && ey == nil {
						nx := (xv - xb.lo) / (xb.hi - xb.lo)
						ny := (yb.hi - yv) / (yb.hi - yb.lo)
						if ylog && yv > 0 {
							ny = (math.Log10(yb.hi) - math.Log10(yv)) / (math.Log10(yb.hi) - math.Log10(yb.lo))
						}
						normPts = append(normPts, [2]float64{nx, ny})
					}
				}
			}
		}
		if hasHline {
			sIdx := len(specs)
			hxCol := appendHelperCol(sheetRows, "_hx", []string{fmtFloat(xb.lo), fmtFloat(xb.hi)})
			hyCol := appendHelperCol(sheetRows, hlabel, []string{fmtFloat(hlineVal), fmtFloat(hlineVal)})
			if hlabel == "" {
				deletedLeg = append(deletedLeg, sIdx)
			} else {
				visNames = append(visNames, hlabel)
			}
			fmt.Fprintf(&scatSer, `<c:ser><c:idx val="%d"/><c:order val="%d"/>%s<c:spPr><a:ln w="9525" cap="flat"><a:solidFill><a:srgbClr val="595959"/></a:solidFill><a:prstDash val="dashDot"/></a:ln></c:spPr><c:marker><c:symbol val="none"/></c:marker><c:dLbls><c:showLegendKey val="0"/><c:showVal val="0"/><c:showCatName val="0"/><c:showSerName val="0"/><c:showPercent val="0"/><c:showBubbleSize val="0"/></c:dLbls><c:xVal><c:numRef><c:f>%s</c:f>%s</c:numRef></c:xVal><c:yVal><c:numRef><c:f>%s</c:f>%s</c:numRef></c:yVal><c:smooth val="0"/></c:ser>`,
				sIdx, sIdx, serNameXML(sheet, hyCol, hlabel),
				sheetRangeRef(sheet, hxCol, 2, 3), buildNumCache(sheetRows, hxCol, 2),
				sheetRangeRef(sheet, hyCol, 2, 3), buildNumCache(sheetRows, hyCol, 2))
		}

		tx, ty := horizTitleXY(opts["xlabel"], szTitle, px, pw, py, ph, chartW, chartH)
		vm, vx, vy := vertTitleXY(opts["ylabel"], szTitle, vx1, py, ph, chartH)
		plotXML = `<c:scatterChart><c:scatterStyle val="lineMarker"/><c:varyColors val="0"/>` + scatSer.String() + `<c:axId val="1001"/><c:axId val="1002"/></c:scatterChart>` +
			`<c:valAx><c:axId val="1001"/>` + xb.scalingXML() + `<c:delete val="0"/><c:axPos val="b"/>` + gridDash + axisTitle(opts["xlabel"], "", "1A1A1A", szTitle, tx, ty) +
			`<c:numFmt formatCode="` + xb.numFmtCode(true) + `" sourceLinked="0"/><c:majorTickMark val="in"/><c:minorTickMark val="in"/><c:tickLblPos val="nextTo"/>` + axLineBlk + txPr(szTick, "1A1A1A", false, "") +
			`<c:crossAx val="1002"/><c:crosses val="min"/><c:crossBetween val="midCat"/>` + xb.unitsXML() + `</c:valAx>` +
			`<c:valAx><c:axId val="1002"/>` + yb.scalingXML() + `<c:delete val="0"/><c:axPos val="l"/>` + gridDash + axisTitle(opts["ylabel"], vm, "1A1A1A", szTitle, vx, vy) +
			`<c:numFmt formatCode="` + yb.numFmtCode(false) + `" sourceLinked="0"/><c:majorTickMark val="in"/><c:minorTickMark val="in"/><c:tickLblPos val="nextTo"/>` + axLineBlk + txPr(szTick, "1A1A1A", false, "") +
			`<c:crossAx val="1001"/><c:crosses val="min"/><c:crossBetween val="between"/>` + yb.unitsXML() + `</c:valAx>`
		layoutXML = fmt.Sprintf(`<c:layout><c:manualLayout><c:layoutTarget val="inner"/><c:xMode val="edge"/><c:yMode val="edge"/><c:x val="%s"/><c:y val="%s"/><c:w val="%s"/><c:h val="%s"/></c:manualLayout></c:layout>`,
			fmtFloat(px), fmtFloat(py), fmtFloat(pw), fmtFloat(ph))
		switch legMode {
		case "direct", "none", "0":
		case "top":
			legendXML = buildTopLegendXML(deletedLeg, szTick)
		default:
			legendXML = buildInsetLegendXML(legMode, visNames, deletedLeg, normPts, px, py, pw, ph, chartW, chartH, szTick)
		}
	}

	chart := xmlHead + `<c:chartSpace xmlns:c="http://schemas.openxmlformats.org/drawingml/2006/chart" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
		`<c:roundedCorners val="0"/><c:chart><c:autoTitleDeleted val="1"/><c:plotArea>` + layoutXML + plotXML + plotBoxPr +
		`</c:plotArea>` + legendXML + `<c:plotVisOnly val="1"/><c:dispBlanksAs val="gap"/></c:chart>` +
		`<c:spPr><a:noFill/><a:ln><a:noFill/></a:ln></c:spPr>` + txPr(szTick, "1A1A1A", false, "") +
		`<c:externalData r:id="rId1"><c:autoUpdate val="0"/></c:externalData></c:chartSpace>`
	xlsx, err := xlsxFrom(sheetRows, catIsText)
	if err != nil {
		return nil, nil, 0, 0, err
	}
	return []byte(chart), xlsx, int64(wcm * 360000), int64(hcm * 360000), nil
}

// xlsxFrom 以最少的 part 手寫一個活頁簿；catIsText 為真時第 0 欄一律寫成 inlineStr，防止繁中 Excel 誤判數字類別為民國日期。
func xlsxFrom(rows [][]string, catIsText bool) ([]byte, error) {
	var sd strings.Builder
	for r, row := range rows {
		fmt.Fprintf(&sd, `<row r="%d">`, r+1)
		for c, v := range row {
			cell := fmt.Sprintf("%s%d", colName(c), r+1)
			v = strings.TrimSpace(v)
			if v == "" && r > 0 && !(catIsText && c == 0) {
				continue
			}
			if _, err := strconv.ParseFloat(v, 64); err == nil && r > 0 && !(catIsText && c == 0) {
				fmt.Fprintf(&sd, `<c r="%s"><v>%s</v></c>`, cell, v)
			} else {
				fmt.Fprintf(&sd, `<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, cell, esc(v))
			}
		}
		sd.WriteString(`</row>`)
	}
	parts := map[string]string{
		"[Content_Types].xml":        xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`,
		"_rels/.rels":                xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + relBase + `officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            xmlHead + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + relBase + `worksheet" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml":   xmlHead + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>` + sd.String() + `</sheetData></worksheet>`,
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/worksheets/sheet1.xml"} {
		w, err := zw.Create(n)
		if err != nil {
			return nil, err
		}
		w.Write([]byte(parts[n]))
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
