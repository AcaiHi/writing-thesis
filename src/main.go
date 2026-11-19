// thesisgen 把論文原始檔（thesis.meta、Markdown 章節、refs.bib）組成純文字外觀的 Word 論文：
// 以原始 OOXML 組出 docx，經 Word 量測目錄頁碼後另存 .doc 與 PDF，並檢查成品是否只用允許的 Word 功能。
//
//	thesisgen init   <src-dir>
//	thesisgen build  <src-dir> [-o out-base] [--no-word] [--no-mathtype]
//	thesisgen check  <file.doc|file.docx|src-dir>
//	thesisgen render <file.pdf> [-r dpi]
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
  thesisgen init   <src-dir>                       write a starter source folder
  thesisgen build  <src-dir> [-o out-base] [--no-word] [--no-mathtype]
  thesisgen check  <file.doc|file.docx|src-dir>     report format violations
  thesisgen render <file.pdf> [-r dpi]              PDF pages to PNG (pdftoppm)`)
	os.Exit(2)
}

func main() {
	if len(os.Args) < 3 {
		usage()
	}
	cmd, arg := os.Args[1], os.Args[2]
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
		var n int
		if st, e := os.Stat(arg); e == nil && st.IsDir() {
			n, err = checkSource(arg)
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
