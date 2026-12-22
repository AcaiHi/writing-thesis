package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// DoctorCheck 表示單一環境前置依賴的檢查結果。
type DoctorCheck struct {
	Tier   string `json:"tier"`
	Name   string `json:"name"`
	Status string `json:"status"` // ok, warn, missing, skipped
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

// DoctorReport 彙整分級環境就緒狀態與逐項檢查清單。
type DoctorReport struct {
	Version    string        `json:"version"`
	OS         string        `json:"os"`
	Arch       string        `json:"arch"`
	Tier0Ready bool          `json:"tier0_ready"`
	Tier1Ready bool          `json:"tier1_ready"`
	Tier2Ready bool          `json:"tier2_ready"`
	Checks     []DoctorCheck `json:"checks"`
}

func findPythonCmd() string {
	for _, cand := range []string{"python", "python3"} {
		if p, err := exec.LookPath(cand); err == nil {
			return p
		}
	}
	return ""
}

func checkPythonModule(py, mod string) (bool, string) {
	cmd := exec.Command(py, "-c", fmt.Sprintf("import %s; print(getattr(%s, '__version__', 'installed'))", mod, mod))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, ""
	}
	return true, strings.TrimSpace(string(out))
}

// checkCompanionCLIs 檢查外部原生配套 CLI（mathtype-cli、visio-cli）是否可透過環境變數覆寫或 PATH 取得。
func checkCompanionCLIs() []DoctorCheck {
	specs := []struct {
		name   string
		envKey string
		skill  string
		find   func() (string, error)
	}{
		{"CLI:mathtype-cli", "THESISGEN_MATHTYPE_BIN", "using-mathtype", findMathTypeCLI},
		{"CLI:visio-cli", "THESISGEN_VISIO_BIN", "using-visio", findVisioCLI},
	}
	checks := make([]DoctorCheck, 0, len(specs))
	for _, s := range specs {
		if p, err := s.find(); err == nil {
			checks = append(checks, DoctorCheck{Tier: "tier2", Name: s.name, Status: "ok", Detail: p})
		} else {
			checks = append(checks, DoctorCheck{
				Tier:   "tier2",
				Name:   s.name,
				Status: "warn",
				Detail: fmt.Sprintf("not found in PATH (%v)", err),
				Fix:    fmt.Sprintf("Install %s onto PATH or set %s", s.skill, s.envKey),
			})
		}
	}
	return checks
}

func runDoctor() DoctorReport {
	rep := DoctorReport{
		Version:    version,
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		Tier0Ready: true,
	}

	// Tier 0: Pure Go OOXML core (always ready cross-platform)
	rep.Checks = append(rep.Checks, DoctorCheck{
		Tier:   "tier0",
		Name:   "Pure Go OOXML engine",
		Status: "ok",
		Detail: fmt.Sprintf("thesisgen %s (%s/%s) - init, check <src>, build --no-word --no-mathtype ready", version, runtime.GOOS, runtime.GOARCH),
	})

	// Tier 1: Vector charts & PDF rendering (Python + Matplotlib/SciPy/NumPy, Poppler, LibreOffice)
	t1OK := true
	py := findPythonCmd()
	if py != "" {
		rep.Checks = append(rep.Checks, DoctorCheck{Tier: "tier1", Name: "Python", Status: "ok", Detail: py})
		for _, mod := range []string{"matplotlib", "scipy", "numpy"} {
			if ok, ver := checkPythonModule(py, mod); ok {
				rep.Checks = append(rep.Checks, DoctorCheck{Tier: "tier1", Name: "Python:" + mod, Status: "ok", Detail: ver})
			} else {
				t1OK = false
				rep.Checks = append(rep.Checks, DoctorCheck{
					Tier:   "tier1",
					Name:   "Python:" + mod,
					Status: "missing",
					Detail: "not importable",
					Fix:    "pip install matplotlib scipy numpy",
				})
			}
		}
	} else {
		t1OK = false
		rep.Checks = append(rep.Checks, DoctorCheck{
			Tier:   "tier1",
			Name:   "Python",
			Status: "missing",
			Detail: "python/python3 not found in PATH",
			Fix:    "Install Python 3.9+ and pip install matplotlib scipy numpy",
		})
	}

	if p2c, err := findPdftocairo(); err == nil {
		rep.Checks = append(rep.Checks, DoctorCheck{Tier: "tier1", Name: "Poppler:pdftocairo", Status: "ok", Detail: p2c})
	} else {
		t1OK = false
		rep.Checks = append(rep.Checks, DoctorCheck{
			Tier:   "tier1",
			Name:   "Poppler:pdftocairo",
			Status: "missing",
			Detail: "not found in PATH",
			Fix:    "Install Poppler (winget install oschwartz10612.Poppler / brew install poppler / apt install poppler-utils)",
		})
	}

	if ppm, err := findPdftoppm(); err == nil {
		rep.Checks = append(rep.Checks, DoctorCheck{Tier: "tier1", Name: "Poppler:pdftoppm", Status: "ok", Detail: ppm})
	} else {
		rep.Checks = append(rep.Checks, DoctorCheck{
			Tier:   "tier1",
			Name:   "Poppler:pdftoppm",
			Status: "warn",
			Detail: "not found in PATH or WinGet Poppler package (needed for thesisgen render)",
			Fix:    "Install Poppler and ensure pdftoppm is on PATH",
		})
	}

	if p2t, err := findPdftotext(); err == nil {
		rep.Checks = append(rep.Checks, DoctorCheck{Tier: "tier1", Name: "Poppler:pdftotext", Status: "ok", Detail: p2t})
	} else {
		rep.Checks = append(rep.Checks, DoctorCheck{
			Tier:   "tier1",
			Name:   "Poppler:pdftotext",
			Status: "warn",
			Detail: "not found in PATH or WinGet Poppler package (needed for PDF short-tail and sparse-page layout warnings)",
			Fix:    "Install Poppler and ensure pdftotext is on PATH",
		})
	}

	if lo, err := findSoffice(); err == nil {
		rep.Checks = append(rep.Checks, DoctorCheck{Tier: "tier1", Name: "LibreOffice:soffice", Status: "ok", Detail: lo})
	} else {
		t1OK = false
		rep.Checks = append(rep.Checks, DoctorCheck{
			Tier:   "tier1",
			Name:   "LibreOffice:soffice",
			Status: "missing",
			Detail: "not found",
			Fix:    "Install LibreOffice for headless SVG -> EMF conversion",
		})
	}
	rep.Tier1Ready = t1OK

	// Tier 2: Platform-specific Office/MathType/Visio COM checks
	t2Checks, t2OK := doctorTier2()
	rep.Checks = append(rep.Checks, t2Checks...)
	rep.Tier2Ready = t2OK

	return rep
}

func printDoctor(asJSON bool) error {
	rep := runDoctor()
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	fmt.Printf("thesisgen doctor (%s, %s/%s)\n", rep.Version, rep.OS, rep.Arch)
	fmt.Printf("Readiness: Tier0(OOXML)=%v  Tier1(VectorCharts)=%v  Tier2(WindowsCOM)=%v\n\n",
		rep.Tier0Ready, rep.Tier1Ready, rep.Tier2Ready)
	for _, c := range rep.Checks {
		tag := strings.ToUpper(c.Status)
		fmt.Printf("[%s] (%s) %-26s %s\n", tag, c.Tier, c.Name, c.Detail)
		if c.Fix != "" && (c.Status == "missing" || c.Status == "warn") {
			fmt.Printf("       fix: %s\n", c.Fix)
		}
	}
	return nil
}
