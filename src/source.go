package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// Meta 是 thesis.meta 的「key: value」設定。
type Meta map[string]string

func (m Meta) get(k, def string) string {
	if v, ok := m[k]; ok && v != "" {
		return v
	}
	return def
}

func readMeta(path string) (Meta, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m := Meta{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.Index(line, ":")
		if i < 0 {
			return nil, fmt.Errorf("%s: line without ':' %q", path, line)
		}
		m[strings.TrimSpace(line[:i])] = strings.TrimSpace(line[i+1:])
	}
	return m, sc.Err()
}

// Block 是章節原始檔解析後的一個區塊。
type Block struct {
	Kind     string // heading, para, eq, fig, chart, charts, table, steps, numbered, bullets
	Level    int
	Prefix   string // steps 的標籤前綴（步驟、規則、條件、性質、特色、階段）
	Text     string
	NoIndent bool // para 取消首行縮排（同段接續）
	Label    string
	Path     string
	Opts     map[string]string
	Panels   []Panel
	Rows     [][]string
	HeadRows int
	RowSep   map[int]bool // 表身第 r 列下方附加淡灰群組分隔線（r >= HeadRows）
	Items    []Item
	Line     int
	File     string
}

// Panel 是 !charts 多面板組合圖中的一個子圖面板。
type Panel struct {
	Text string
	Path string
	Opts map[string]string
	Line int
}

// Item 是步驟或項目清單的一項，Children 為縮排在該項之下的段落、子清單與公式。
type Item struct {
	Text     string
	Children []Block
	Line     int
}

var (
	reHeading   = regexp.MustCompile(`^(#{1,3})\s+(.+?)\s*(\{#[a-z]+:[\w\-]+\})?\s*$`)
	reFig       = regexp.MustCompile(`^!\[(.*)\]\((.+?)\)\s*(\{.*\})?\s*$`)
	reChart     = regexp.MustCompile(`^!chart\[(.*)\]\((.+?)\)\s*(\{.*\})?\s*$`)
	reCharts    = regexp.MustCompile(`^!charts\[(.*)\]\s*(\{.*\})?\s*$`)
	reTableC    = regexp.MustCompile(`^(?:Table:|表：)\s*(.+?)\s*(\{.*\})?\s*$`)
	reNamedStep = regexp.MustCompile(`^(步驟|規則|條件|性質|特色|階段)\s*(?:[一二三四五六七八九十百〇零]+|\d+)\s*[：:.、]\s*(.*)$`)
	reNumItem   = regexp.MustCompile(`^\d+\.\s+(.*)$`)
	reBullet    = regexp.MustCompile(`^[-*]\s+(.*)$`)
	reAttr      = regexp.MustCompile(`#([a-z]+:[\w\-]+)|(\w+)=("[^"]*"|\S+)`)
)

func isListStart(t string) bool {
	return reNamedStep.MatchString(t) || reNumItem.MatchString(t) || reBullet.MatchString(t)
}

func stripNoIndentPrefix(s string) (string, bool) {
	if strings.HasPrefix(s, ": ") {
		return strings.TrimSpace(s[2:]), true
	}
	const texCmd = `\noindent`
	if strings.HasPrefix(s, texCmd) {
		rest := s[len(texCmd):]
		if rest == "" {
			return s, false
		}
		r, _ := utf8.DecodeRuneInString(rest)
		if rest[0] == ' ' || rest[0] == '\t' || r > 127 {
			return strings.TrimSpace(rest), true
		}
	}
	return s, false
}

func parseAttrs(s string) (label string, opts map[string]string) {
	opts = map[string]string{}
	s = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(s), "{"), "}")
	for _, m := range reAttr.FindAllStringSubmatch(s, -1) {
		if m[1] != "" {
			label = m[1]
		} else {
			opts[m[2]] = strings.Trim(m[3], `"`)
		}
	}
	return
}

// parseMarkdown 把一個章節檔解析成區塊序列。
func parseMarkdown(path string) ([]Block, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	src := strings.ReplaceAll(strings.TrimPrefix(string(data), "\ufeff"), "\r\n", "\n")
	lines := strings.Split(src, "\n")
	var out []Block
	i := 0
	blankBefore := true
	errf := func(n int, f string, a ...any) error {
		return fmt.Errorf("%s:%d: %s", path, n+1, fmt.Sprintf(f, a...))
	}
	for i < len(lines) {
		raw := lines[i]
		line := strings.TrimSpace(raw)
		switch {
		case line == "":
			blankBefore = true
			i++
		case strings.HasPrefix(line, "<!--"):
			i++
		case reHeading.MatchString(line):
			m := reHeading.FindStringSubmatch(line)
			lab, opts := parseAttrs(m[3])
			out = append(out, Block{Kind: "heading", Level: len(m[1]), Text: strings.TrimSpace(m[2]), Label: lab, Opts: opts, Line: i + 1, File: path})
			blankBefore = false
			i++
		case strings.HasPrefix(line, "$$"):
			b, n, e := parseEq(lines, i)
			if e != nil {
				return nil, errf(i, "%v", e)
			}
			b.File = path
			out = append(out, b)
			blankBefore = false
			i = n
		case reCharts.MatchString(line):
			m := reCharts.FindStringSubmatch(line)
			lab, opts := parseAttrs(m[2])
			b := Block{Kind: "charts", Text: m[1], Label: lab, Opts: opts, Line: i + 1, File: path}
			i++
			for i < len(lines) {
				pl := strings.TrimSpace(lines[i])
				if strings.HasPrefix(pl, "<!--") {
					i++
					continue
				}
				bm := reBullet.FindStringSubmatch(pl)
				if bm == nil {
					break
				}
				parts := strings.SplitN(bm[1], "|", 3)
				if len(parts) < 2 || strings.TrimSpace(parts[1]) == "" {
					return nil, errf(i, "!charts item needs '- subcaption | path.csv [| opts]'")
				}
				pOpts := map[string]string{}
				if len(parts) == 3 {
					_, pOpts = parseAttrs(parts[2])
				}
				b.Panels = append(b.Panels, Panel{
					Text: strings.TrimSpace(parts[0]),
					Path: strings.TrimSpace(parts[1]),
					Opts: pOpts,
					Line: i + 1,
				})
				i++
			}
			if len(b.Panels) == 0 {
				return nil, errf(b.Line-1, "!charts needs at least one '- subcaption | path.csv' panel line")
			}
			out = append(out, b)
			blankBefore = false
		case reChart.MatchString(line):
			m := reChart.FindStringSubmatch(line)
			lab, opts := parseAttrs(m[3])
			out = append(out, Block{Kind: "chart", Text: m[1], Path: m[2], Label: lab, Opts: opts, Line: i + 1, File: path})
			blankBefore = false
			i++
		case reFig.MatchString(line):
			m := reFig.FindStringSubmatch(line)
			lab, opts := parseAttrs(m[3])
			out = append(out, Block{Kind: "fig", Text: m[1], Path: m[2], Label: lab, Opts: opts, Line: i + 1, File: path})
			blankBefore = false
			i++
		case reTableC.MatchString(line) && i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i+1]), "|"):
			m := reTableC.FindStringSubmatch(line)
			lab, opts := parseAttrs(m[2])
			b := Block{Kind: "table", Text: m[1], Label: lab, Opts: opts, Line: i + 1, File: path}
			i++
			sepSeen := false
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|") {
				row := splitRow(strings.TrimSpace(lines[i]))
				if isSepRow(row) {
					if !sepSeen {
						sepSeen = true
						b.HeadRows = len(b.Rows)
					} else if len(b.Rows) > b.HeadRows {
						if b.RowSep == nil {
							b.RowSep = map[int]bool{}
						}
						b.RowSep[len(b.Rows)-1] = true
					}
				} else {
					b.Rows = append(b.Rows, row)
				}
				i++
			}
			if !sepSeen || b.HeadRows == 0 {
				return nil, errf(b.Line-1, "table needs header rows and a |---| separator")
			}
			out = append(out, b)
			blankBefore = false
		case isListStart(line):
			b, n := parseListAt(lines, i, path, indentOf(raw))
			out = append(out, b)
			blankBefore = false
			i = n
		default:
			var parts []string
			start := i
			for i < len(lines) {
				t := strings.TrimSpace(lines[i])
				if t == "" || reHeading.MatchString(t) || strings.HasPrefix(t, "$$") || reFig.MatchString(t) || reChart.MatchString(t) || reCharts.MatchString(t) {
					break
				}
				if reTableC.MatchString(t) && i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i+1]), "|") {
					break
				}
				if len(parts) > 0 && isListStart(t) {
					break
				}
				if _, ok := stripNoIndentPrefix(t); len(parts) > 0 && ok {
					break
				}
				parts = append(parts, t)
				i++
			}
			stripped, explicit := stripNoIndentPrefix(parts[0])
			if explicit {
				parts[0] = stripped
			}
			noInd := explicit || (!blankBefore && len(out) > 0 && out[len(out)-1].Kind != "heading")
			out = append(out, Block{Kind: "para", Text: joinLines(parts), NoIndent: noInd, Line: start + 1, File: path})
			blankBefore = false
		}
	}
	return out, nil
}

func parseEq(lines []string, i int) (Block, int, error) {
	start := i
	var body []string
	first := strings.TrimPrefix(strings.TrimSpace(lines[i]), "$$")
	rest := ""
	if j := strings.Index(first, "$$"); j >= 0 {
		body = append(body, first[:j])
		rest = first[j+2:]
		i++
	} else {
		body = append(body, first)
		i++
		for ; i < len(lines); i++ {
			t := strings.TrimSpace(lines[i])
			if j := strings.Index(t, "$$"); j >= 0 {
				body = append(body, t[:j])
				rest = t[j+2:]
				i++
				break
			}
			body = append(body, t)
		}
		if i > len(lines) {
			return Block{}, i, fmt.Errorf("unclosed $$")
		}
	}
	lab, opts := parseAttrs(rest)
	tex := strings.TrimSpace(strings.Join(body, " "))
	if tex == "" {
		return Block{}, i, fmt.Errorf("empty equation")
	}
	return Block{Kind: "eq", Text: tex, Label: lab, Opts: opts, Line: start + 1}, i, nil
}

func parseListAt(lines []string, i int, path string, baseIndent int) (Block, int) {
	first := strings.TrimSpace(lines[i])
	b := Block{Kind: "steps", Line: i + 1, File: path, Opts: map[string]string{}}
	var matchItem func(string) (string, bool)
	switch {
	case reNamedStep.MatchString(first):
		m := reNamedStep.FindStringSubmatch(first)
		b.Kind, b.Prefix = "steps", m[1]
		matchItem = func(t string) (string, bool) {
			sm := reNamedStep.FindStringSubmatch(t)
			if sm == nil || sm[1] != b.Prefix {
				return "", false
			}
			return sm[2], true
		}
	case reBullet.MatchString(first):
		b.Kind = "bullets"
		matchItem = func(t string) (string, bool) {
			sm := reBullet.FindStringSubmatch(t)
			if sm == nil {
				return "", false
			}
			return sm[1], true
		}
	default:
		b.Kind = "numbered"
		matchItem = func(t string) (string, bool) {
			sm := reNumItem.FindStringSubmatch(t)
			if sm == nil {
				return "", false
			}
			return sm[1], true
		}
	}
	for i < len(lines) {
		if indentOf(lines[i]) != baseIndent {
			break
		}
		itemText, ok := matchItem(strings.TrimSpace(lines[i]))
		if !ok {
			break
		}
		it := Item{Text: itemText, Line: i + 1}
		i++
		// 項目文字可延續到下一行；縮排比基準多三格以上的區塊屬於該項目（公式、子清單或延續段落）。
		for i < len(lines) {
			l := lines[i]
			t := strings.TrimSpace(l)
			if t == "" {
				j := i
				for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
					j++
				}
				if j < len(lines) && indentOf(lines[j]) >= baseIndent+3 {
					i = j
					continue
				}
				break
			}
			ind := indentOf(l)
			if ind < baseIndent {
				break
			}
			if ind >= baseIndent+3 {
				if strings.HasPrefix(t, "$$") {
					eq, n, err := parseEq(lines, i)
					if err == nil {
						eq.File = path
						it.Children = append(it.Children, eq)
						i = n
						continue
					}
				}
				if isListStart(t) {
					sub, n := parseListAt(lines, i, path, ind)
					it.Children = append(it.Children, sub)
					i = n
					continue
				}
				var parts []string
				start := i
				for i < len(lines) {
					cl := lines[i]
					ct := strings.TrimSpace(cl)
					if indentOf(cl) < baseIndent+3 || ct == "" || strings.HasPrefix(ct, "$$") || isListStart(ct) {
						break
					}
					parts = append(parts, ct)
					i++
				}
				it.Children = append(it.Children, Block{Kind: "para", Text: joinLines(parts), Line: start + 1, File: path})
				continue
			}
			if _, explicitNoInd := stripNoIndentPrefix(t); explicitNoInd || reHeading.MatchString(t) || strings.HasPrefix(t, "$$") || reFig.MatchString(t) || reChart.MatchString(t) || reCharts.MatchString(t) || isListStart(t) {
				break
			}
			it.Text = joinLines([]string{it.Text, t})
			i++
		}
		b.Items = append(b.Items, it)
		if i < len(lines) && strings.TrimSpace(lines[i]) == "" {
			j := i
			for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
				j++
			}
			if j < len(lines) && indentOf(lines[j]) == baseIndent {
				if _, ok := matchItem(strings.TrimSpace(lines[j])); ok {
					i = j
				}
			}
		}
	}
	return b, i
}

func indentOf(s string) int {
	n := 0
	for _, c := range s {
		if c == ' ' {
			n++
		} else if c == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

func splitRow(s string) []string {
	s = strings.TrimSuffix(strings.TrimPrefix(s, "|"), "|")
	parts := strings.Split(s, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func isSepRow(r []string) bool {
	for _, c := range r {
		if strings.Trim(c, ":- ") != "" || !strings.Contains(c, "-") {
			return false
		}
	}
	return true
}

// joinLines 接合斷行：兩側都是西文字元時補一個空白，否則直接相接。
func joinLines(parts []string) string {
	var b strings.Builder
	for k, p := range parts {
		if k > 0 && b.Len() > 0 {
			prev := []rune(b.String())
			last := prev[len(prev)-1]
			fr := []rune(p)[0]
			if !isCJK(last) && !isCJK(fr) {
				b.WriteByte(' ')
			}
		}
		b.WriteString(p)
	}
	return b.String()
}

// Source 是整份論文的原始資料。
type Source struct {
	Dir      string
	Meta     Meta
	AbsZh    []Block
	AbsEn    []Block
	Ack      []Block
	Chapters [][]Block
	Bib      *Bib
}

func loadSource(dir string) (*Source, error) {
	s := &Source{Dir: dir}
	var err error
	if s.Meta, err = readMeta(filepath.Join(dir, "thesis.meta")); err != nil {
		return nil, err
	}
	opt := func(name string) ([]Block, error) {
		p := filepath.Join(dir, name)
		if _, e := os.Stat(p); e != nil {
			return nil, nil
		}
		return parseMarkdown(p)
	}
	if s.AbsZh, err = opt("abstract-zh.md"); err != nil {
		return nil, err
	}
	if s.AbsEn, err = opt("abstract-en.md"); err != nil {
		return nil, err
	}
	if s.Ack, err = opt("acknowledgement.md"); err != nil {
		return nil, err
	}
	files, _ := filepath.Glob(filepath.Join(dir, "chapters", "*.md"))
	sort.Strings(files)
	if len(files) == 0 {
		return nil, fmt.Errorf("no chapters/*.md in %s", dir)
	}
	for _, f := range files {
		bl, e := parseMarkdown(f)
		if e != nil {
			return nil, e
		}
		if len(bl) == 0 || bl[0].Kind != "heading" || bl[0].Level != 1 {
			return nil, fmt.Errorf("%s: first line must be a '# 章名' heading", f)
		}
		s.Chapters = append(s.Chapters, bl)
	}
	bibPath := filepath.Join(dir, s.Meta.get("bib", "refs.bib"))
	if _, e := os.Stat(bibPath); e == nil {
		if s.Bib, err = parseBib(bibPath); err != nil {
			return nil, err
		}
	} else {
		s.Bib = &Bib{byKey: map[string]*Entry{}}
	}
	return s, nil
}
