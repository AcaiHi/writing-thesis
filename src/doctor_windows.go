//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func regKeyExists(key string) bool {
	cmd := exec.Command("reg", "query", key)
	return cmd.Run() == nil
}

func runningWordPIDs() []string {
	out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq WINWORD.EXE", "/FO", "CSV", "/NH").Output()
	if err != nil {
		return nil
	}
	var pids []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(strings.ToLower(line), "winword.exe") {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) >= 2 {
			pids = append(pids, strings.Trim(parts[1], `"`))
		}
	}
	return pids
}

func doctorTier2() ([]DoctorCheck, bool) {
	var checks []DoctorCheck
	wordOK := false

	comChecks := []struct {
		name     string
		progID   string
		required bool
		fix      string
	}{
		{"COM:Word.Application", `HKCR\Word.Application\CLSID`, true, "Install Microsoft Word (desktop) for page measurement, .doc export, and PDF"},
		{"COM:Excel.Application", `HKCR\Excel.Application\CLSID`, false, "Install Microsoft Excel if using engine=excel editable charts"},
		{"COM:Visio.InvisibleApp", `HKCR\Visio.InvisibleApp\CLSID`, false, "Install Microsoft Visio if embedding .svg/.vsd editable diagrams"},
		{"COM:Equation.DSMT4", `HKCR\Equation.DSMT4\CLSID`, false, "Install MathType 7 if embedding complex display equations"},
	}

	for _, c := range comChecks {
		if regKeyExists(c.progID) {
			checks = append(checks, DoctorCheck{Tier: "tier2", Name: c.name, Status: "ok", Detail: "registered"})
			if c.required {
				wordOK = true
			}
		} else {
			st := "warn"
			if c.required {
				st = "missing"
			}
			checks = append(checks, DoctorCheck{Tier: "tier2", Name: c.name, Status: st, Detail: "not registered", Fix: c.fix})
		}
	}

	if prefs := findMathTypePrefs(); prefs != "" {
		checks = append(checks, DoctorCheck{Tier: "tier2", Name: "MathType:.eqp", Status: "ok", Detail: prefs})
	} else {
		checks = append(checks, DoctorCheck{
			Tier:   "tier2",
			Name:   "MathType:.eqp",
			Status: "warn",
			Detail: "Times+Symbol 12.eqp not found (will fall back to MathType default)",
			Fix:    "Set MATHTYPE_PREFS env var or install MathType 7",
		})
	}

	for _, pair := range [][2]string{
		{"using-mathtype", "tex_to_mathtype.py"},
		{"using-visio", "svg_to_vsd.py"},
	} {
		p := skillScript(pair[0], pair[1])
		if _, err := os.Stat(p); err == nil {
			checks = append(checks, DoctorCheck{Tier: "tier2", Name: "Script:" + pair[1], Status: "ok", Detail: p})
		} else {
			checks = append(checks, DoctorCheck{
				Tier:   "tier2",
				Name:   "Script:" + pair[1],
				Status: "warn",
				Detail: "not found (" + p + ")",
				Fix:    fmt.Sprintf("Install companion skill %s or set env override", pair[0]),
			})
		}
	}

	if pids := runningWordPIDs(); len(pids) > 0 {
		checks = append(checks, DoctorCheck{
			Tier:   "tier2",
			Name:   "Process:WINWORD.EXE",
			Status: "warn",
			Detail: fmt.Sprintf("running (PIDs: %s); close target .doc/.docx before build to avoid SaveAs lock errors", strings.Join(pids, ", ")),
		})
	} else {
		checks = append(checks, DoctorCheck{Tier: "tier2", Name: "Process:WINWORD.EXE", Status: "ok", Detail: "no active Word process"})
	}

	return checks, wordOK
}
