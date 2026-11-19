//go:build !windows

package main

import "fmt"

const errWindowsCOM = "Microsoft Office COM automation requires Windows; pass --no-word to build pure OOXML .docx on this platform"

func wordMeasure(docx string, targets []string, tracks []tblTrack) (*Hits, error) {
	return nil, fmt.Errorf("%s", errWindowsCOM)
}

func wordFinish(docx, doc, pdf, pdfx string, targets []string) (*Finish, error) {
	return nil, fmt.Errorf("%s", errWindowsCOM)
}

func wordToDocx(doc, docx string) ([]string, error) {
	return nil, fmt.Errorf("checking .doc files requires Microsoft Word on Windows; check the .docx file instead")
}

func visioEMF(vsd, emf string) error {
	return fmt.Errorf("Visio COM automation requires Windows; use .emf or .pdf vector figures on this platform")
}
