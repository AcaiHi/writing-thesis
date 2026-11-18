package main

import (
	"fmt"
	"os"
	"path/filepath"
)

var starter = map[string]string{
	"thesis.meta": `# 論文設定：key: value，一行一項
school_zh: 國立示範大學
institute_zh: 資訊工程研究所
degree_zh: 碩士論文
title_zh: 論文中文題目
title_en: English Title of the Thesis
student_zh: 王小明
student_en: Hsiao-Ming Wang
advisor_zh: 陳大文
advisor_en: Ta-Wen Chen
advisor_title_en: Dr.
date_zh: 中華民國一一五年七月
date_en: July 2026
place_en: Taipei, Taiwan, Republic of China
school_en: National Demo University
institute_en: Department of Computer Science and Information Engineering
degree_en: Master
field_en: Computer Science and Information Engineering
keywords_zh: 關鍵詞一；關鍵詞二；關鍵詞三
keywords_en: keyword one; keyword two; keyword three
ack_sign: 王小明 謹誌|國立示範大學資訊工程研究所|中華民國一一五年七月
cite: apa
bib: refs.bib
# watermark: logo.jpg
`,
	"abstract-zh.md":     "中文摘要第一段。\n",
	"abstract-en.md":     "First paragraph of the English abstract.\n",
	"acknowledgement.md": "誌謝內容。\n",
	"chapters/01-緒論.md":  "# 緒論\n\n## 研究背景\n\n內文段落 [@key2020]。\n\n步驟一：第一項步驟說明。\n步驟二：第二項步驟說明：\n   規則一：第一條子規則說明。\n   規則二：第二條子規則說明。\n",
	"refs.bib":           "@article{key2020,\n  author = {Last, First},\n  title = {Title of the article},\n  journal = {Journal Name},\n  year = {2020},\n  volume = {1},\n  number = {2},\n  pages = {3--4}\n}\n",
}

// initSource 建立起手用的原始檔資料夾；已存在的檔案不覆寫。
func initSource(dir string) error {
	for name, body := range starter {
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err == nil {
			fmt.Println("keep:", p)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			return err
		}
		fmt.Println("write:", p)
	}
	return nil
}
