// thesisgen 把論文原始檔（thesis.meta、Markdown 章節、refs.bib）組成純文字外觀的 Word 論文：
// 以原始 OOXML 組出 docx，經 Word 量測目錄頁碼後另存 .doc 與 PDF，並檢查成品是否只用允許的 Word 功能。
//
//	thesisgen init    <src-dir>
//	thesisgen build   <src-dir> [-o out-base] [--cite apa|ieee] [--no-word] [--no-mathtype]
//	thesisgen check   <file.doc|file.docx|file.pdf|src-dir> [--strict-prose] [--no-prose]
//	thesisgen render  <file.pdf> [-r dpi]
//	thesisgen doctor  [--json]
//	thesisgen version
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var version = "dev"

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  thesisgen init    <src-dir>                                    write a starter source folder
  thesisgen build   <src-dir> [-o out-base] [--cite apa|ieee] [--no-word] [--no-mathtype]
  thesisgen check   <file.doc|file.docx|file.pdf|src-dir> [--strict-prose] [--no-prose]
  thesisgen render  <file.pdf> [-r dpi]                          PDF pages to PNG (pdftoppm)
  thesisgen doctor  [--json]                                     check Tier 0/1/2 environment readiness
  thesisgen version                                              print binary version`)
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd := os.Args[1]
	if cmd == "--version" || cmd == "-v" || cmd == "version" {
		fmt.Printf("thesisgen %s\n", version)
		return
	}
	if cmd == "-h" || cmd == "--help" || cmd == "help" {
		usage()
	}
	if cmd == "doctor" {
		asJSON := false
		for _, f := range os.Args[2:] {
			if f == "--json" {
				asJSON = true
			} else {
				fail("unknown flag " + f)
			}
		}
		if err := printDoctor(asJSON); err != nil {
			fail(err.Error())
		}
		return
	}
	if len(os.Args) < 3 {
		usage()
	}
	arg := os.Args[2]
	rest := os.Args[3:]
	var err error
	switch cmd {
	case "build":
		opt := buildOpts{src: arg}
		for i := 0; i < len(rest); i++ {
			switch rest[i] {
			case "-o":
				i++
				if i < len(rest) {
					opt.out = rest[i]
				}
			case "--no-word":
				opt.noWord = true
			case "--no-mathtype":
				opt.noMathType = true
			case "--cite":
				i++
				if i < len(rest) {
					opt.cite = rest[i]
				}
			default:
				fail("unknown flag " + rest[i])
			}
		}
		err = build(opt)
	case "check":
		var chkOpt checkSourceOpts
		for _, f := range rest {
			switch f {
			case "--strict-prose":
				chkOpt.strictProse = true
			case "--no-prose":
				chkOpt.noProse = true
			default:
				fail("unknown flag " + f)
			}
		}
		var n int
		if st, e := os.Stat(arg); e == nil && st.IsDir() {
			n, err = checkSourceWithOpts(arg, chkOpt)
		} else {
			n, err = checkDoc(arg)
		}
		if err == nil && n > 0 {
			os.Exit(1)
		}
	case "render":
		dpi := 80
		for i := 0; i < len(rest); i++ {
			if rest[i] == "-r" && i+1 < len(rest) {
				dpi, _ = strconv.Atoi(rest[i+1])
				i++
			}
		}
		err = renderPNG(arg, dpi)
	case "init":
		err = initSource(arg)
	default:
		usage()
	}
	if err != nil {
		fail(err.Error())
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, "thesisgen: "+msg)
	os.Exit(1)
}

func absPath(p string) string {
	a, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return a
}

func winPath(p string) string { return strings.ReplaceAll(absPath(p), "/", `\`) }
