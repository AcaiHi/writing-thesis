package main

import (
	"fmt"
	"strings"
	"unicode"
)

// Resolver 把引用鍵與交互參照標籤轉成純文字。
type Resolver interface {
	Cite(keys []string, narrative bool) (string, error)
	Ref(label string) (string, error)
	HasKey(key string) bool
}

func isCJK(r rune) bool {
	return (r >= 0x4e00 && r <= 0x9fff) || (r >= 0x3400 && r <= 0x4dbf) || (r >= 0xf900 && r <= 0xfaff)
}

func isAlnum(r rune) bool {
	return r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) || (r >= 0x391 && r <= 0x3c9)
}

// parseInline 把行內標記（**粗體**、*斜體*、$公式$、[@鍵]、@鍵、@fig:標籤）轉成 runs，
// 並在中文與西文、數字、半形括號之間補上半形空白。
func parseInline(s string, res Resolver, base Run) ([]Run, []string) {
	var runs []Run
	var errs []string
	var buf strings.Builder
	cur := base
	inBest := false
	flush := func() {
		if buf.Len() > 0 {
			r := cur
			r.Text = buf.String()
			runs = append(runs, r)
			buf.Reset()
		}
	}
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case c == '\\' && i+1 < len(rs) && strings.ContainsRune(`*$@[\=`, rs[i+1]):
			buf.WriteRune(rs[i+1])
			i++
		case c == '=' && i+1 < len(rs) && rs[i+1] == '=':
			flush()
			inBest = !inBest
			if inBest {
				cur.B = true
				cur.I = true
				cur.Color = bestHighlightHex
			} else {
				cur.B = base.B
				cur.I = base.I
				cur.Color = base.Color
			}
			i++
		case c == '*' && inBest:
			buf.WriteRune('*')
		case c == '*' && i+1 < len(rs) && rs[i+1] == '*':
			flush()
			cur.B = !cur.B
			i++
		case c == '*':
			flush()
			cur.I = !cur.I
		case c == '$':
			j := i + 1
			for j < len(rs) && rs[j] != '$' {
				j++
			}
			if j >= len(rs) {
				errs = append(errs, "unclosed $ in: "+s)
				buf.WriteRune(c)
				continue
			}
			flush()
			mr, err := mathRuns(string(rs[i+1:j]), false)
			if err != nil {
				errs = append(errs, err.Error())
			}
			for _, m := range mr {
				m.B = m.B || cur.B
				m.Size = cur.Size
				runs = append(runs, m)
			}
			i = j
		case c == '[' && i+1 < len(rs) && rs[i+1] == '@':
			j := i
			for j < len(rs) && rs[j] != ']' {
				j++
			}
			if j >= len(rs) {
				buf.WriteRune(c)
				continue
			}
			var keys []string
			for _, k := range strings.Split(string(rs[i+1:j]), ";") {
				keys = append(keys, strings.TrimPrefix(strings.TrimSpace(k), "@"))
			}
			flush()
			t, err := res.Cite(keys, false)
			if err != nil {
				errs = append(errs, err.Error())
			}
			r := base
			r.Text = t
			runs = append(runs, r)
			i = j
		case c == '@' && (i == 0 || !isAlnum(rs[i-1])):
			j := i + 1
			for j < len(rs) && (isAlnum(rs[j]) || strings.ContainsRune("_:-", rs[j])) {
				j++
			}
			key := strings.TrimRight(string(rs[i+1:j]), ":-")
			j = i + 1 + len([]rune(key))
			if key == "" {
				buf.WriteRune(c)
				continue
			}
			var t string
			var err error
			switch {
			case strings.Contains(key, ":"):
				t, err = res.Ref(key)
			case res.HasKey(key):
				t, err = res.Cite([]string{key}, true)
			default:
				buf.WriteRune(c)
				continue
			}
			if err != nil {
				errs = append(errs, err.Error())
			}
			if tr := []rune(t); len(tr) > 0 && isCJK(tr[0]) {
				trimSpaceAfterCJK(&buf, runs)
			}
			flush()
			r := base
			r.Text = t
			runs = append(runs, r)
			i = j - 1
		default:
			buf.WriteRune(c)
		}
	}
	flush()
	return cjkSpace(runs), errs
}

// trimSpaceAfterCJK 消除緊鄰在中文字後、且即將接上中文字開頭參照前的多餘半形空白（如「如 @fig:x」→「如圖 2.1」）。
func trimSpaceAfterCJK(buf *strings.Builder, runs []Run) {
	if buf.Len() > 0 {
		bs := []rune(buf.String())
		k := len(bs)
		for k > 0 && bs[k-1] == ' ' {
			k--
		}
		if k == len(bs) {
			return
		}
		if k > 0 {
			if isCJK(bs[k-1]) {
				buf.Reset()
				buf.WriteString(string(bs[:k]))
			}
			return
		}
		if len(runs) > 0 {
			p := runs[len(runs)-1]
			if p.Raw == "" && !p.Tab && !p.PageBreak && !p.Math && p.Text != "" {
				pr := []rune(p.Text)
				if isCJK(pr[len(pr)-1]) {
					buf.Reset()
				}
			}
		}
		return
	}
	if len(runs) > 0 {
		p := &runs[len(runs)-1]
		if p.Raw == "" && !p.Tab && !p.PageBreak && !p.Math && p.Text != "" {
			pr := []rune(p.Text)
			k := len(pr)
			for k > 0 && pr[k-1] == ' ' {
				k--
			}
			if k < len(pr) && k > 0 && isCJK(pr[k-1]) {
				p.Text = string(pr[:k])
			}
		}
	}
}

// cjkSpace 在中文與西文（含公式 run）之間、中文與半形括號之間補一個半形空白，
// 已有空白時不重複。
func cjkSpace(runs []Run) []Run {
	need := func(a, b rune, aMath, bMath bool) bool {
		aw := isAlnum(a) || aMath
		bw := isAlnum(b) || bMath
		switch {
		case isCJK(a) && (bw || b == '('):
			return true
		case (aw || a == ')') && isCJK(b):
			return true
		}
		return false
	}
	out := make([]Run, 0, len(runs))
	for _, r := range runs {
		if r.Raw != "" || r.Tab || r.PageBreak {
			out = append(out, r)
			continue
		}
		if !r.Math {
			rs := []rune(r.Text)
			var b strings.Builder
			for k, c := range rs {
				if k > 0 && need(rs[k-1], c, false, false) {
					b.WriteByte(' ')
				}
				b.WriteRune(c)
			}
			r.Text = b.String()
		}
		if len(out) > 0 && r.Text != "" {
			p := &out[len(out)-1]
			if p.Raw == "" && !p.Tab && !p.PageBreak && p.Text != "" {
				pr := []rune(p.Text)
				last := pr[len(pr)-1]
				first := []rune(r.Text)[0]
				if need(last, first, p.Math, r.Math) {
					if r.Math {
						if !p.Math {
							p.Text += " "
						} else {
							r.Text = " " + r.Text
						}
					} else {
						r.Text = " " + r.Text
					}
				}
			}
		}
		out = append(out, r)
	}
	return out
}

// ---------- 打字公式 ----------

var mathSym = map[string]string{
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ε", "varepsilon": "ε", "zeta": "ζ", "eta": "η",
	"theta": "θ", "iota": "ι", "kappa": "κ", "lambda": "λ", "mu": "μ", "nu": "ν", "xi": "ξ", "pi": "π", "rho": "ρ",
	"sigma": "σ", "tau": "τ", "upsilon": "υ", "phi": "φ", "varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω",
	"Gamma": "Γ", "Delta": "Δ", "Theta": "Θ", "Lambda": "Λ", "Xi": "Ξ", "Pi": "Π", "Sigma": "Σ", "Phi": "Φ", "Psi": "Ψ", "Omega": "Ω",
	"cdot": "·", "times": "×", "div": "÷", "le": "≤", "leq": "≤", "ge": "≥", "geq": "≥", "ne": "≠", "neq": "≠", "approx": "≈",
	"in": "∈", "notin": "∉", "subseteq": "⊆", "subset": "⊂", "cup": "∪", "cap": "∩", "leftarrow": "←", "rightarrow": "→",
	"to": "→", "gets": "←", "infty": "∞", "partial": "∂", "pm": "±", "ldots": "…", "cdots": "⋯", "forall": "∀", "exists": "∃",
	"nabla": "∇", "lvert": "|", "rvert": "|", "vert": "|", "mid": "|", "{": "{", "}": "}", "%": "%", "emptyset": "∅", "neg": "¬",
	"wedge": "∧", "vee": "∨", "equiv": "≡", "propto": "∝", "sim": "∼", "prime": "′", "Rightarrow": "⇒", "Leftrightarrow": "⇔",
	",": " ", ";": " ", ":": " ", "quad": "  ", "qquad": "    ", "!": "", " ": " ", "lfloor": "⌊", "rfloor": "⌋", "lceil": "⌈", "rceil": "⌉",
}

var mathFunc = map[string]bool{"exp": true, "log": true, "ln": true, "max": true, "min": true, "sin": true, "cos": true, "tan": true,
	"arg": true, "argmax": true, "argmin": true, "mod": true, "det": true, "sup": true, "inf": true, "lim": false}

var mathComplex = map[string]bool{"frac": true, "dfrac": true, "tfrac": true, "sum": true, "prod": true, "int": true, "oint": true,
	"sqrt": true, "lim": true, "begin": true, "end": true, "overline": true, "underline": true, "hat": true, "bar": true,
	"tilde": true, "vec": true, "dot": true, "ddot": true, "binom": true, "underbrace": true, "overbrace": true,
	"stackrel": true, "overset": true, "underset": true, "cases": true, "bigcup": true, "bigcap": true, "displaystyle": true}

var binOps = "=<>≤≥≠≈←→∈∉⊆⊂≡⇒⇔∝"

// mathIsComplex 判斷 LaTeX 能否以斜體、上下標文字排出；不能時陳列公式改走 MathType。
func mathIsComplex(tex string) bool {
	_, err := mathRuns(tex, true)
	return err != nil
}

// mathRuns 把簡單 LaTeX 排成 Times New Roman 文字：變數斜體、數字與運算子正體、
// _ 與 ^ 轉為下標與上標。遇到分式、加總、根號等二維結構時回傳錯誤；公式內嚴禁包含中文字。
func mathRuns(tex string, display bool) ([]Run, error) {
	for _, r := range tex {
		if isCJK(r) {
			return nil, fmt.Errorf("Chinese character %q is forbidden inside math expression", string(r))
		}
	}
	p := &mparser{rs: []rune(tex), display: display}
	runs, err := p.seq(0, false, false, false)
	if err != nil {
		return nil, fmt.Errorf("%v in $%s$", err, tex)
	}
	var out []Run
	for _, r := range runs {
		r.Math = true
		if len(out) > 0 {
			q := &out[len(out)-1]
			if q.I == r.I && q.B == r.B && q.Sub == r.Sub && q.Sup == r.Sup {
				q.Text += r.Text
				continue
			}
		}
		out = append(out, r)
	}
	return out, nil
}

type mparser struct {
	rs      []rune
	i       int
	display bool
	depth   int
}

func (p *mparser) seq(stop rune, sub, sup, upright bool) ([]Run, error) {
	var out []Run
	add := func(t string, it bool) {
		out = append(out, Run{Text: t, I: it && !upright, Sub: sub, Sup: sup})
	}
	for p.i < len(p.rs) {
		c := p.rs[p.i]
		if stop != 0 && c == stop {
			p.i++
			return out, nil
		}
		switch {
		case c == '{':
			p.i++
			g, err := p.seq('}', sub, sup, upright)
			if err != nil {
				return nil, err
			}
			out = append(out, g...)
		case c == '_' || c == '^':
			if sub || sup {
				return nil, fmt.Errorf("nested script")
			}
			p.i++
			arg, err := p.arg(c == '_', c == '^', upright)
			if err != nil {
				return nil, err
			}
			out = append(out, arg...)
		case c == '\\':
			p.i++
			name := p.cmdName()
			switch {
			case name == "text" || name == "mathrm" || name == "textrm" || name == "operatorname":
				g, err := p.arg(sub, sup, true)
				if err != nil {
					return nil, err
				}
				out = append(out, g...)
			case name == "mathbf" || name == "boldsymbol":
				g, err := p.arg(sub, sup, upright)
				if err != nil {
					return nil, err
				}
				for k := range g {
					g[k].B = true
				}
				out = append(out, g...)
			case name == "mathit":
				g, err := p.arg(sub, sup, false)
				if err != nil {
					return nil, err
				}
				out = append(out, g...)
			case name == "left" || name == "right" || name == "big" || name == "Big" || name == "bigl" || name == "bigr":
			case mathComplex[name]:
				return nil, fmt.Errorf("\\%s needs MathType", name)
			case mathFunc[name]:
				add(name, false)
			default:
				sym, ok := mathSym[name]
				if !ok {
					return nil, fmt.Errorf("unsupported \\%s", name)
				}
				it := len([]rune(sym)) == 1 && unicode.IsLower([]rune(sym)[0]) && []rune(sym)[0] >= 0x3b1
				p.op(&out, sym, it, sub, sup, upright)
			}
		case c == ' ':
			p.i++
		case c == '(' || c == '[':
			p.depth++
			add(string(c), false)
			p.i++
		case c == ')' || c == ']':
			p.depth--
			add(string(c), false)
			p.i++
		case unicode.IsLetter(c) && c < 128:
			j := p.i
			for j < len(p.rs) && unicode.IsLetter(p.rs[j]) && p.rs[j] < 128 {
				j++
			}
			w := string(p.rs[p.i:j])
			if mathFunc[w] {
				add(w, false)
			} else {
				add(w, true)
			}
			p.i = j
		case unicode.IsDigit(c) || c == '.':
			add(string(c), false)
			p.i++
		default:
			p.op(&out, string(c), false, sub, sup, upright)
			p.i++
		}
	}
	if stop != 0 {
		return nil, fmt.Errorf("missing %c", stop)
	}
	return out, nil
}

// op 寫出運算子；陳列公式中關係符號兩側、以及括號外的加減號兩側各留一個空白。
func (p *mparser) op(out *[]Run, sym string, it, sub, sup, upright bool) {
	t := sym
	if sym == "-" {
		t = "−"
	}
	spaced := p.display && !sub && !sup && (strings.Contains(binOps, sym) || ((sym == "+" || sym == "-") && p.depth == 0 && len(*out) > 0))
	if spaced {
		t = " " + t + " "
	}
	*out = append(*out, Run{Text: t, I: it && !upright, Sub: sub, Sup: sup})
}

func (p *mparser) cmdName() string {
	if p.i >= len(p.rs) {
		return ""
	}
	if !unicode.IsLetter(p.rs[p.i]) {
		p.i++
		return string(p.rs[p.i-1])
	}
	j := p.i
	for j < len(p.rs) && unicode.IsLetter(p.rs[j]) {
		j++
	}
	n := string(p.rs[p.i:j])
	p.i = j
	return n
}

func (p *mparser) arg(sub, sup, upright bool) ([]Run, error) {
	for p.i < len(p.rs) && p.rs[p.i] == ' ' {
		p.i++
	}
	if p.i >= len(p.rs) {
		return nil, fmt.Errorf("missing argument")
	}
	if p.rs[p.i] == '{' {
		p.i++
		return p.seq('}', sub, sup, upright)
	}
	if p.rs[p.i] == '\\' {
		save := p.i
		p.i++
		name := p.cmdName()
		if sym, ok := mathSym[name]; ok {
			it := []rune(sym)[0] >= 0x3b1 && unicode.IsLower([]rune(sym)[0])
			return []Run{{Text: sym, I: it && !upright, Sub: sub, Sup: sup}}, nil
		}
		p.i = save
		return nil, fmt.Errorf("complex script argument")
	}
	c := p.rs[p.i]
	p.i++
	it := unicode.IsLetter(c) && c < 128
	return []Run{{Text: string(c), I: it && !upright, Sub: sub, Sup: sup}}, nil
}
