package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode"
)

// Entry 是一筆 BibTeX 文獻。
type Entry struct {
	Type   string
	Key    string
	F      map[string]string
	Zh     bool   // 中文文獻
	Names  []Name // 作者
	Eds    []Name // 編者（editor 欄位）
	EdBook bool   // 無作者、以編者為作者的編輯成書
	raw    map[string]string
	suffix string // APA 同作者同年份的 a、b
	num    int    // IEEE 編號
	seen   int    // 本次建置中被引用的次數
}

// Name 是一位作者；中文作者只有 Full。機構作者（bib 中以雙層大括號 {{...}} 包住）只有 Last。
type Name struct {
	Last, First, Full string
	Corp              bool
}

// Bib 是整個文獻庫與引用紀錄。
type Bib struct {
	entries []*Entry
	byKey   map[string]*Entry
	style   string // apa 或 ieee
	etal    bool
	order   []*Entry // 第一次被引用的順序
	cited   map[string]bool
	missing map[string]bool
}

func hasCJK(s string) bool {
	for _, r := range s {
		if isCJK(r) {
			return true
		}
	}
	return false
}

func parseBib(path string) (*Bib, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	s := []rune(strings.TrimPrefix(string(data), "\ufeff"))
	b := &Bib{byKey: map[string]*Entry{}}
	i := 0
	skipWS := func() {
		for i < len(s) && unicode.IsSpace(s[i]) {
			i++
		}
	}
	for {
		for i < len(s) && s[i] != '@' {
			i++
		}
		if i >= len(s) {
			break
		}
		i++
		j := i
		for i < len(s) && s[i] != '{' && s[i] != '(' {
			i++
		}
		if i >= len(s) {
			return nil, fmt.Errorf("%s: truncated entry", path)
		}
		typ := strings.ToLower(strings.TrimSpace(string(s[j:i])))
		i++
		j = i
		for i < len(s) && s[i] != ',' {
			i++
		}
		e := &Entry{Type: typ, Key: strings.TrimSpace(string(s[j:i])), F: map[string]string{}, raw: map[string]string{}}
		if typ == "comment" || typ == "string" || typ == "preamble" {
			continue
		}
		i++
		for {
			skipWS()
			if i >= len(s) || s[i] == '}' || s[i] == ')' {
				i++
				break
			}
			j = i
			for i < len(s) && s[i] != '=' {
				i++
			}
			name := strings.ToLower(strings.TrimSpace(string(s[j:i])))
			i++
			skipWS()
			var val string
			switch {
			case i < len(s) && s[i] == '{':
				depth := 0
				j = i + 1
				for ; i < len(s); i++ {
					if s[i] == '{' {
						depth++
					} else if s[i] == '}' {
						depth--
						if depth == 0 {
							break
						}
					}
				}
				val = string(s[j:i])
				i++
			case i < len(s) && s[i] == '"':
				j = i + 1
				i++
				for i < len(s) && s[i] != '"' {
					i++
				}
				val = string(s[j:i])
				i++
			default:
				j = i
				for i < len(s) && s[i] != ',' && s[i] != '}' {
					i++
				}
				val = strings.TrimSpace(string(s[j:i]))
			}
			e.raw[name] = val
			val = strings.Join(strings.Fields(strings.NewReplacer("{", "", "}", "").Replace(val)), " ")
			if name != "url" && name != "doi" {
				val = latexUnescape.Replace(val)
			}
			e.F[name] = val
			skipWS()
			if i < len(s) && s[i] == ',' {
				i++
			}
		}
		if _, dup := b.byKey[e.Key]; dup {
			return nil, fmt.Errorf("%s: duplicate key %s", path, e.Key)
		}
		e.Zh = hasCJK(e.F["title"]) || hasCJK(e.F["author"])
		e.Names = splitNames(e.raw["author"])
		e.Eds = splitNames(e.raw["editor"])
		if len(e.Names) == 0 && len(e.Eds) > 0 {
			e.Names, e.EdBook = e.Eds, true
		}
		b.entries = append(b.entries, e)
		b.byKey[e.Key] = e
	}
	return b, nil
}

// latexUnescape 還原 bib 中常見的 LaTeX 跳脫與重音寫法（大括號已先剝除）；其他 LaTeX 指令請直接寫 UTF-8。
var latexUnescape = strings.NewReplacer(`\&`, "&", `\%`, "%", `\_`, "_", `\$`, "$", `\#`, "#",
	`\"a`, "ä", `\"o`, "ö", `\"u`, "ü", `\"A`, "Ä", `\"O`, "Ö", `\"U`, "Ü", `\'e`, "é", `\'a`, "á", `\'o`, "ó",
	`\'c`, "ć", `\'n`, "ń", "\\`e", "è", `\Ho`, "ő", `\H o`, "ő", `\~n`, "ñ", `\cc`, "ç", `\c c`, "ç", `\ss`, "ß")

// splitNames 以最外層的 " and " 切開作者清單；整段被大括號包住者視為機構作者，不拆姓名。
func splitNames(raw string) []Name {
	var segs []string
	depth, start := 0, 0
	rs := []rune(raw)
	for i := 0; i < len(rs); i++ {
		switch rs[i] {
		case '{':
			depth++
		case '}':
			depth--
		}
		if depth == 0 && i+5 <= len(rs) && strings.EqualFold(string(rs[i:i+5]), " and ") {
			segs = append(segs, string(rs[start:i]))
			start = i + 5
			i += 4
		}
	}
	segs = append(segs, string(rs[start:]))
	var out []Name
	for _, seg := range segs {
		seg = strings.TrimSpace(seg)
		clean := latexUnescape.Replace(strings.Join(strings.Fields(strings.NewReplacer("{", "", "}", "").Replace(seg)), " "))
		if clean == "" {
			continue
		}
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") && !hasCJK(clean) {
			out = append(out, Name{Last: clean, Corp: true})
			continue
		}
		out = append(out, parseName(clean))
	}
	return out
}

func parseName(a string) Name {
	if hasCJK(a) {
		return Name{Full: a, Last: a}
	}
	if k := strings.Index(a, ","); k >= 0 {
		return Name{Last: strings.TrimSpace(a[:k]), First: strings.TrimSpace(a[k+1:])}
	}
	f := strings.Fields(a)
	if len(f) == 1 {
		return Name{Last: f[0]}
	}
	return Name{Last: f[len(f)-1], First: strings.Join(f[:len(f)-1], " ")}
}

// initials 把 "Hui-Ting Mary" 轉成 "H.-T. M."。
func initials(first string) string {
	var parts []string
	for _, w := range strings.Fields(first) {
		var hy []string
		for _, h := range strings.Split(w, "-") {
			r := []rune(strings.TrimSuffix(h, "."))
			if len(r) > 0 {
				hy = append(hy, string(unicode.ToUpper(r[0]))+".")
			}
		}
		parts = append(parts, strings.Join(hy, "-"))
	}
	return strings.Join(parts, " ")
}

// sortKey 依參考文獻表的排序：中文在前（依 Big5 碼，即筆畫序），英文依姓氏字母，再依年份。
func (e *Entry) sortKey() string {
	year := e.F["year"]
	if e.Zh {
		var names []string
		for _, n := range e.Names {
			names = append(names, strokeKey(n.Full))
		}
		return "0" + strings.Join(names, "\x01") + "\x02" + year
	}
	var names []string
	for _, n := range e.Names {
		names = append(names, strings.ToLower(n.Last+" "+n.First))
	}
	return "1" + strings.Join(names, "\x01") + "\x02" + year + e.F["title"]
}

func (b *Bib) prepare(style string, etal bool) {
	b.style, b.etal = style, etal
	b.cited, b.missing = map[string]bool{}, map[string]bool{}
	b.order = nil
	// APA：同一組作者同年份的文獻依標題加 a、b 字尾。
	groups := map[string][]*Entry{}
	for _, e := range b.entries {
		e.suffix, e.num, e.seen = "", 0, 0
		k := e.authorKey() + "|" + e.F["year"]
		groups[k] = append(groups[k], e)
	}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		sort.Slice(g, func(i, j int) bool { return g[i].F["title"] < g[j].F["title"] })
		for k, e := range g {
			e.suffix = string(rune('a' + k))
		}
	}
}

func (e *Entry) authorKey() string {
	var s []string
	for _, n := range e.Names {
		s = append(s, n.Last+","+n.First)
	}
	return strings.Join(s, ";")
}

func (e *Entry) year() string {
	y := e.F["year"]
	if y == "" {
		if e.Zh {
			y = "無日期"
		} else {
			y = "n.d."
		}
	}
	return y + e.suffix
}

// HasKey 回報鍵是否存在於文獻庫。
func (b *Bib) HasKey(k string) bool { _, ok := b.byKey[k]; return ok }

// Cite 產生內文引用；APA 為作者年份括號，IEEE 為依首次引用順序的方括號編號。
func (b *Bib) Cite(keys []string, narrative bool) (string, error) {
	var es []*Entry
	var missing []string
	for _, k := range keys {
		e, ok := b.byKey[k]
		if !ok {
			b.missing[k] = true
			missing = append(missing, k)
			continue
		}
		e.seen++
		if !b.cited[k] {
			b.cited[k] = true
			b.order = append(b.order, e)
			e.num = len(b.order)
		}
		es = append(es, e)
	}
	var err error
	if len(missing) > 0 {
		err = fmt.Errorf("citation key not in bib: %s", strings.Join(missing, ", "))
	}
	if len(es) == 0 {
		return "(" + strings.Join(missing, "; ") + "?)", err
	}
	if b.style == "ieee" {
		var nums []string
		for _, e := range es {
			nums = append(nums, fmt.Sprintf("[%d]", e.num))
		}
		s := strings.Join(nums, ", ")
		if narrative {
			s = ieeeNarr(es[0]) + " " + s
		}
		return s, err
	}
	if narrative {
		var parts []string
		for _, e := range es {
			parts = append(parts, apaNames(e, true, b.etal)+" ("+e.year()+")")
		}
		return strings.Join(parts, "、"), err
	}
	sort.SliceStable(es, func(i, j int) bool { return es[i].sortKey() < es[j].sortKey() })
	var parts []string
	allZh := true
	for k := 0; k < len(es); k++ {
		e := es[k]
		allZh = allZh && e.Zh
		names := apaNames(e, false, b.etal)
		ys := []string{e.year()}
		for k+1 < len(es) && apaNames(es[k+1], false, b.etal) == names {
			k++
			ys = append(ys, es[k].year())
		}
		if e.Zh {
			parts = append(parts, names+"，"+strings.Join(ys, "，"))
		} else {
			parts = append(parts, names+", "+strings.Join(ys, ", "))
		}
	}
	sep := "; "
	if allZh {
		sep = "；"
	}
	return "(" + strings.Join(parts, sep) + ")", err
}

func ieeeNarr(e *Entry) string {
	if len(e.Names) == 0 {
		return e.F["title"]
	}
	n := e.Names[0].Last
	switch {
	case e.Zh && len(e.Names) >= 3:
		return n + "等人"
	case e.Zh && len(e.Names) == 2:
		return n + "與" + e.Names[1].Last
	case len(e.Names) >= 3:
		return n + " et al."
	case len(e.Names) == 2:
		return n + " and " + e.Names[1].Last
	}
	return n
}

// apaNames 產生內文引用的作者部分。預設列出全部作者；etal 為真時套用 APA6 的 et al. 規則。
func apaNames(e *Entry, narrative, etal bool) string {
	var ns []string
	for _, n := range e.Names {
		ns = append(ns, n.Last)
	}
	if len(ns) == 0 {
		return e.F["title"]
	}
	if etal && len(ns) >= 3 && (len(ns) >= 6 || e.seen > 1) {
		if e.Zh {
			return ns[0] + "等"
		}
		return ns[0] + " et al."
	}
	if e.Zh {
		if narrative && len(ns) > 1 {
			return strings.Join(ns[:len(ns)-1], "、") + "與" + ns[len(ns)-1]
		}
		return strings.Join(ns, "、")
	}
	conj := "&"
	if narrative {
		conj = "and"
	}
	switch len(ns) {
	case 1:
		return ns[0]
	case 2:
		return ns[0] + " " + conj + " " + ns[1]
	}
	return strings.Join(ns[:len(ns)-1], ", ") + ", " + conj + " " + ns[len(ns)-1]
}

// RefEntry 是參考文獻表的一筆，Runs 已含斜體。
type RefEntry struct {
	Label string // IEEE 的 [n]；APA 為空
	Runs  []Run
}

// References 依樣式產生參考文獻表；APA 列出被引用的文獻並排序，IEEE 依首次引用順序。
func (b *Bib) References() []RefEntry {
	var list []*Entry
	if b.style == "ieee" {
		list = b.order
	} else {
		for _, e := range b.entries {
			if b.cited[e.Key] {
				list = append(list, e)
			}
		}
		sort.SliceStable(list, func(i, j int) bool { return list[i].sortKey() < list[j].sortKey() })
	}
	var out []RefEntry
	for _, e := range list {
		if b.style == "ieee" {
			out = append(out, RefEntry{Label: fmt.Sprintf("[%d]", e.num), Runs: ieeeRef(e)})
		} else {
			out = append(out, RefEntry{Runs: apaRef(e)})
		}
	}
	return out
}

func apaAuthorList(e *Entry) string {
	var ns []string
	for _, n := range e.Names {
		if e.Zh {
			ns = append(ns, n.Full)
		} else if n.First != "" {
			ns = append(ns, n.Last+", "+initials(n.First))
		} else {
			ns = append(ns, n.Last)
		}
	}
	if e.Zh {
		return strings.Join(ns, "、")
	}
	if len(ns) >= 8 { // APA6：8 位以上作者列前 6 位、刪節號、最後一位
		return strings.Join(ns[:6], ", ") + ", . . . " + ns[len(ns)-1]
	}
	switch len(ns) {
	case 0:
		return ""
	case 1:
		return ns[0]
	}
	return strings.Join(ns[:len(ns)-1], ", ") + ", & " + ns[len(ns)-1]
}

func pages(p string) string { return strings.ReplaceAll(p, "--", "-") }

// edition 把 edition 欄位轉成 APA 的「3rd ed.」；欄位已含序數字尾或文字時原樣接「ed.」。
func edition(v string) string {
	v = strings.TrimSuffix(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "ed.")), " ")
	n := 0
	if _, err := fmt.Sscanf(v, "%d", &n); err == nil && fmt.Sprint(n) == v {
		suf := "th"
		if n%100 < 11 || n%100 > 13 {
			switch n % 10 {
			case 1:
				suf = "st"
			case 2:
				suf = "nd"
			case 3:
				suf = "rd"
			}
		}
		v = fmt.Sprintf("%d%s", n, suf)
	}
	return v + " ed."
}

// edsIn 產生「In」子句中的編者：名字縮寫在前（J. Smith & K. Lee (Eds.)）。
func edsIn(eds []Name) string {
	var ns []string
	for _, n := range eds {
		if n.First != "" {
			ns = append(ns, initials(n.First)+" "+n.Last)
		} else {
			ns = append(ns, n.Last)
		}
	}
	s := ""
	switch len(ns) {
	case 0:
		return ""
	case 1:
		s = ns[0]
	case 2:
		s = ns[0] + " & " + ns[1]
	default:
		s = strings.Join(ns[:len(ns)-1], ", ") + ", & " + ns[len(ns)-1]
	}
	if len(ns) > 1 {
		return s + " (Eds.)"
	}
	return s + " (Ed.)"
}

var monthNum = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}
var monthName = []string{"", "January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}

// fullDate 由 year、month、day 欄位組出 APA 完整日期：中文「2026 年 5 月 15 日」、英文「2026, May 15」；沒有 month 時回傳空字串。
func (e *Entry) fullDate() string {
	m := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(e.F["month"]), "."))
	if m == "" || e.F["year"] == "" {
		return ""
	}
	mi := 0
	if v, ok := monthNum[m[:min(3, len(m))]]; ok {
		mi = v
	} else {
		fmt.Sscanf(m, "%d", &mi)
	}
	if mi < 1 || mi > 12 {
		return ""
	}
	d := strings.TrimSpace(e.F["day"])
	if e.Zh {
		s := fmt.Sprintf("%s 年 %d 月", e.F["year"], mi)
		if d != "" {
			s += " " + d + " 日"
		}
		return s + e.suffix
	}
	s := e.F["year"] + e.suffix + ", " + monthName[mi]
	if d != "" {
		s += " " + d
	}
	return s
}

func apaRef(e *Entry) []Run {
	f := e.F
	var r []Run
	add := func(s string, it bool) {
		if s != "" {
			r = append(r, Run{Text: s, I: it})
		}
	}
	au := apaAuthorList(e)
	if e.EdBook && !e.Zh {
		if len(e.Names) > 1 {
			au += " (Eds.)"
		} else {
			au += " (Ed.)"
		}
	}
	if e.EdBook && e.Zh {
		au += "（主編）"
	}
	yr := e.year()
	if fd := e.fullDate(); fd != "" && (e.Type == "misc" || e.Type == "online" || e.Type == "electronic" || e.Type == "webpage") {
		yr = fd
	}
	if e.Zh {
		add(au+" ("+yr+")。", false)
		switch e.Type {
		case "article":
			add(f["title"]+"。", false)
			s := f["journal"]
			if f["volume"] != "" {
				s += "，" + f["volume"]
				if f["number"] != "" {
					s += "(" + f["number"] + ")"
				}
			}
			if f["pages"] != "" {
				s += "，" + pages(f["pages"])
			}
			add(s+"。", false)
		case "mastersthesis", "phdthesis":
			kind := "未出版之碩士論文"
			if e.Type == "phdthesis" {
				kind = "未出版之博士論文"
			}
			add(f["title"]+" ("+kind+")。"+f["school"], false)
			if f["address"] != "" {
				add("，"+f["address"], false)
			}
			add("。", false)
		case "inproceedings", "incollection":
			add(f["title"]+"。"+f["booktitle"], false)
			if f["pages"] != "" {
				add("，"+pages(f["pages"]), false)
			}
			add("。", false)
		default:
			add(f["title"]+"。", false)
			if f["publisher"] != "" {
				s := f["publisher"]
				if f["address"] != "" {
					s = f["address"] + "：" + s
				}
				add(s+"。", false)
			}
			if f["url"] != "" {
				add("取自 "+f["url"], false)
			}
		}
		return r
	}
	if au != "" && !strings.HasSuffix(au, ".") {
		au += "." // 機構作者或編者標記之後補句點（APA6：World Health Organization. (2025).）
	}
	add(au+" ("+yr+"). ", false)
	switch e.Type {
	case "article":
		add(f["title"]+". ", false)
		add(f["journal"], true)
		if f["volume"] != "" {
			add(", ", false)
			add(f["volume"], true)
			if f["number"] != "" {
				add("("+f["number"]+")", false)
			}
		}
		if f["pages"] != "" {
			add(", "+pages(f["pages"]), false)
		}
		add(".", false)
		if f["volume"] == "" && f["pages"] == "" {
			add(" Advance online publication.", false) // 線上優先、尚無卷期頁
		}
		if f["doi"] != "" {
			add(" doi:"+f["doi"], false)
		}
	case "book":
		add(f["title"], true)
		var par []string
		if f["edition"] != "" {
			par = append(par, edition(f["edition"]))
		}
		if f["volume"] != "" {
			par = append(par, "Vol. "+f["volume"])
		}
		if len(par) > 0 {
			add(" ("+strings.Join(par, ", ")+")", false)
		}
		add(". ", false)
		pub := f["publisher"]
		if f["address"] != "" {
			pub = f["address"] + ": " + pub
		}
		add(pub+".", false)
		if f["doi"] != "" {
			add(" doi:"+f["doi"], false)
		}
	case "inproceedings", "incollection":
		add(f["title"]+". In ", false)
		if ed := edsIn(e.Eds); ed != "" {
			add(ed+", ", false)
		}
		add(f["booktitle"], true)
		var par []string
		if f["edition"] != "" {
			par = append(par, edition(f["edition"]))
		}
		switch {
		case f["series"] != "" && f["volume"] != "":
			par = append(par, f["series"]+": Vol. "+f["volume"])
		case f["series"] != "":
			par = append(par, f["series"])
		case f["volume"] != "":
			par = append(par, "Vol. "+f["volume"])
		}
		if f["pages"] != "" {
			par = append(par, "pp. "+pages(f["pages"]))
		}
		if len(par) > 0 {
			add(" ("+strings.Join(par, ", ")+")", false)
		}
		add(".", false)
		if f["publisher"] != "" {
			pub := f["publisher"]
			if f["address"] != "" {
				pub = f["address"] + ": " + pub
			}
			add(" "+pub+".", false)
		}
		if f["doi"] != "" {
			add(" doi:"+f["doi"], false)
		}
	case "mastersthesis", "phdthesis":
		kind := "Unpublished master's thesis"
		if e.Type == "phdthesis" {
			kind = "Unpublished doctoral dissertation"
		}
		add(f["title"], true)
		add(" ("+kind+"). "+f["school"], false)
		if f["address"] != "" {
			add(", "+f["address"], false)
		}
		add(".", false)
	default:
		add(f["title"], true)
		add(". ", false)
		if f["url"] != "" {
			add("Retrieved from "+f["url"], false)
		} else if f["publisher"] != "" {
			add(f["publisher"]+".", false)
		}
	}
	return r
}

var months = map[string]string{"1": "Jan.", "2": "Feb.", "3": "Mar.", "4": "Apr.", "5": "May", "6": "Jun.", "7": "Jul.",
	"8": "Aug.", "9": "Sep.", "10": "Oct.", "11": "Nov.", "12": "Dec.", "jan": "Jan.", "feb": "Feb.", "mar": "Mar.",
	"apr": "Apr.", "may": "May", "jun": "Jun.", "jul": "Jul.", "aug": "Aug.", "sep": "Sep.", "oct": "Oct.", "nov": "Nov.", "dec": "Dec."}

func ieeeAuthors(e *Entry) string {
	var ns []string
	for _, n := range e.Names {
		if e.Zh {
			ns = append(ns, n.Full)
		} else if n.First != "" {
			ns = append(ns, initials(n.First)+" "+n.Last)
		} else {
			ns = append(ns, n.Last)
		}
	}
	if e.Zh {
		return strings.Join(ns, "、")
	}
	if len(ns) > 6 {
		return ns[0] + " et al."
	}
	switch len(ns) {
	case 0:
		return ""
	case 1:
		return ns[0]
	case 2:
		return ns[0] + " and " + ns[1]
	}
	return strings.Join(ns[:len(ns)-1], ", ") + ", and " + ns[len(ns)-1]
}

func ieeeRef(e *Entry) []Run {
	f := e.F
	var r []Run
	add := func(s string, it bool) {
		if s != "" {
			r = append(r, Run{Text: s, I: it})
		}
	}
	au := ieeeAuthors(e)
	year := f["year"]
	if year == "" {
		year = "(n.d.)"
	}
	if e.Zh {
		s := au + "，「" + f["title"] + "」，"
		switch e.Type {
		case "article":
			s += f["journal"]
			if f["volume"] != "" {
				s += "，第 " + f["volume"] + " 卷"
			}
			if f["number"] != "" {
				s += "，第 " + f["number"] + " 期"
			}
			if f["pages"] != "" {
				s += "，頁 " + pages(f["pages"])
			}
			s += "，" + year + "。"
		case "mastersthesis", "phdthesis":
			kind := "碩士論文"
			if e.Type == "phdthesis" {
				kind = "博士論文"
			}
			s += f["school"] + kind + "，" + year + "。"
		case "inproceedings", "incollection":
			s += f["booktitle"]
			if f["pages"] != "" {
				s += "，頁 " + pages(f["pages"])
			}
			s += "，" + year + "。"
		default:
			if f["publisher"] != "" {
				s += f["publisher"] + "，"
			}
			s += year + "。"
		}
		add(s, false)
		return r
	}
	mon := months[strings.ToLower(strings.TrimSuffix(f["month"], "."))]
	date := year
	if mon != "" {
		date = mon + " " + year
	}
	switch e.Type {
	case "article":
		add(au+", “"+f["title"]+",” ", false)
		add(f["journal"], true)
		s := ""
		if f["volume"] != "" {
			s += ", vol. " + f["volume"]
		}
		if f["number"] != "" {
			s += ", no. " + f["number"]
		}
		if f["pages"] != "" {
			s += ", pp. " + strings.ReplaceAll(pages(f["pages"]), "-", "–")
		}
		s += ", " + date
		if f["doi"] != "" {
			s += ", doi: " + f["doi"]
		}
		add(s+".", false)
	case "book":
		add(au+", ", false)
		add(f["title"], true)
		s := ""
		if f["edition"] != "" {
			s += ", " + f["edition"] + " ed"
		}
		s += ". "
		if f["address"] != "" {
			s += f["address"] + ": "
		}
		add(s+f["publisher"]+", "+year+".", false)
	case "inproceedings", "incollection":
		add(au+", “"+f["title"]+",” in ", false)
		add(f["booktitle"], true)
		s := ""
		if f["address"] != "" {
			s += ", " + f["address"]
		}
		s += ", " + year
		if f["pages"] != "" {
			s += ", pp. " + strings.ReplaceAll(pages(f["pages"]), "-", "–")
		}
		add(s+".", false)
	case "mastersthesis", "phdthesis":
		kind := "M.S. thesis"
		if e.Type == "phdthesis" {
			kind = "Ph.D. dissertation"
		}
		s := au + ", “" + f["title"] + ",” " + kind + ", " + f["school"]
		if f["address"] != "" {
			s += ", " + f["address"]
		}
		add(s+", "+year+".", false)
	default:
		s := au + ". “" + f["title"] + ".” "
		if f["url"] != "" {
			s += "[Online]. Available: " + f["url"]
		} else {
			s += year + "."
		}
		add(s, false)
	}
	return r
}
