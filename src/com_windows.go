//go:build windows

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// runPS 把內嵌的 PowerShell 腳本寫到暫存檔（含 UTF-8 BOM，Windows PowerShell 5 才會以 UTF-8 讀取中文）
// 後執行，逾時即中止。Office 的 COM 自動化只在這裡發生。
func runPS(script string, timeout time.Duration, args ...string) ([]byte, error) {
	dir, err := os.MkdirTemp("", "thesisgen-ps")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	ps1 := filepath.Join(dir, "run.ps1")
	if err := os.WriteFile(ps1, append([]byte{0xEF, 0xBB, 0xBF}, []byte(script)...), 0o644); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell", append([]string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", ps1}, args...)...)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return out, fmt.Errorf("powershell timed out after %s", timeout)
	}
	if err != nil {
		return out, fmt.Errorf("powershell: %v\n%s", err, out)
	}
	return out, nil
}

const psWordHead = `$ErrorActionPreference = 'Stop'
$script:newWordPids = @()
function Get-WordPids {
  return @(Get-Process -Name WINWORD -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Id)
}
function Start-Word {
  $before = Get-WordPids
  $app = New-Object -ComObject Word.Application
  $after = Get-WordPids
  $script:newWordPids = @($after | Where-Object { $before -notcontains $_ })
  $app.Visible = $false
  $app.DisplayAlerts = 0
  return $app
}
function Open-Doc($w, $p) { return $w.Documents.Open($p, $false, $true, $false) }
function Measure-Targets($d, $targets) {
  $res = @()
  $pos = 0
  foreach ($t in $targets) {
    $q = $t
    if ($q.Length -gt 250) { $q = $q.Substring(0, 250) }
    $q = $q.Replace('^', '^^')
    $hit = $null
    while ($true) {
      $r = $d.Range($pos, $d.Content.End)
      $f = $r.Find
      $f.ClearFormatting()
      $f.Text = $q
      $f.MatchCase = $true
      $f.MatchWildcards = $false
      $f.Forward = $true
      $f.Wrap = 0
      if (-not $f.Execute()) { break }
      $pt = $r.Paragraphs.Item(1).Range.Text.Replace([string][char]12, '').TrimEnd([char]13, [char]7)
      $pos = $r.End
      if (-not $pt.Contains([string][char]9) -and ($pt -eq $t -or ($t.Length -gt 250 -and $pt.StartsWith($q)))) { $hit = $r; break }
    }
    if ($hit -eq $null) { $res += ,@(-1, -1) } else { $res += ,@($hit.Information(1), $hit.Information(2)) }
  }
  return ,$res
}
function Measure-Tables($d, $tblSpecs) {
  $res = @()
  if ($null -eq $tblSpecs -or $tblSpecs.Count -eq 0) { return ,$res }
  $pos = 0
  foreach ($sp in $tblSpecs) {
    $t = [string]$sp.capText
    $q = $t
    if ($q.Length -gt 250) { $q = $q.Substring(0, 250) }
    $q = $q.Replace('^', '^^')
    $hit = $null
    while ($true) {
      $r = $d.Range($pos, $d.Content.End)
      $f = $r.Find
      $f.ClearFormatting()
      $f.Text = $q
      $f.MatchCase = $true
      $f.MatchWildcards = $false
      $f.Forward = $true
      $f.Wrap = 0
      if (-not $f.Execute()) { break }
      $pt = $r.Paragraphs.Item(1).Range.Text.Replace([string][char]12, '').TrimEnd([char]13, [char]7)
      $pos = $r.End
      if (-not $pt.Contains([string][char]9) -and ($pt -eq $t -or ($t.Length -gt 250 -and $pt.StartsWith($q)))) { $hit = $r; break }
    }
    if ($null -eq $hit) {
      $res += ,@{ key = $sp.key; capPage = -1; rowPages = @() }
      continue
    }
    $capPg = $hit.Information(1)
    # 緊接在該標題段落後方的第一個表格。
    $after = $d.Range($hit.Paragraphs.Item(1).Range.End, $d.Content.End)
    $rowPgs = @()
    if ($after.Tables.Count -gt 0) {
      $tbl = $after.Tables.Item(1)
      $rc = $tbl.Rows.Count
      $rowStarts = New-Object 'System.Collections.Generic.SortedDictionary[int,int]'
      foreach ($c in $tbl.Range.Cells) {
        $ri = [int]$c.RowIndex
        if (-not $rowStarts.ContainsKey($ri) -or $c.Range.Start -lt $rowStarts[$ri]) {
          $rowStarts[$ri] = [int]$c.Range.Start
        }
      }
      for ($ri = 1; $ri -le $rc; $ri++) {
        if ($rowStarts.ContainsKey($ri)) {
          $cStart = $rowStarts[$ri]
          $probeRng = $d.Range($cStart, $cStart)
          $rowPgs += ,[int]$probeRng.Information(1)
        } else {
          $rowPgs += ,[int]$capPg
        }
      }
      $pos = $tbl.Range.End
    }
    $res += ,@{ key = $sp.key; capPage = [int]$capPg; rowPages = $rowPgs }
  }
  return ,$res
}
function Close-Word($w) {
  if ($null -ne $w) {
    try {
      foreach ($docItem in @($w.Documents)) {
        try { $docItem.Close(0) } catch {}
      }
    } catch {}
    try { $w.Quit(0) } catch {}
    try { [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($w) } catch {}
  }
  if ($script:newWordPids.Count -gt 0) {
    Start-Sleep -Seconds 1
    foreach ($wpid in $script:newWordPids) {
      if (Get-Process -Id $wpid -ErrorAction SilentlyContinue) {
        try { Stop-Process -Id $wpid -Force -ErrorAction SilentlyContinue } catch {}
      }
    }
  }
}
`

const psMeasure = psWordHead + `
$docx = $args[0]; $tfile = $args[1]; $out = $args[2]; $tblfile = $args[3]
$w = $null
try {
  $targets = [System.IO.File]::ReadAllText($tfile, [System.Text.Encoding]::UTF8) | ConvertFrom-Json
  $tblSpecs = @()
  if ($tblfile -and (Test-Path $tblfile)) {
    $parsed = [System.IO.File]::ReadAllText($tblfile, [System.Text.Encoding]::UTF8) | ConvertFrom-Json
    if ($null -ne $parsed) {
      if ($parsed -is [System.Array]) { $tblSpecs = $parsed } else { $tblSpecs = @($parsed) }
    }
  }
  $w = Start-Word
  $d = Open-Doc $w $docx
  $res = Measure-Targets $d $targets
  $tblRes = Measure-Tables $d $tblSpecs
  $pages = $d.ComputeStatistics(2)
  $d.Close(0)
  $json = @{ pages = $pages; hits = $res; tables = $tblRes } | ConvertTo-Json -Compress -Depth 5
  [System.IO.File]::WriteAllText($out, $json, (New-Object System.Text.UTF8Encoding $false))
} finally { Close-Word $w }
`

const psFinish = psWordHead + `
$docx = $args[0]; $doc = $args[1]; $pdf = $args[2]; $tfile = $args[3]; $out = $args[4]; $pdfx = $args[5]
$w = $null
$xlApps = @()
try {
  $targets = [System.IO.File]::ReadAllText($tfile, [System.Text.Encoding]::UTF8) | ConvertFrom-Json
  $w = Start-Word
  $d = Open-Doc $w $docx
  $a = Measure-Targets $d $targets
  $pa = $d.ComputeStatistics(2)
  $d.ExportAsFixedFormat($pdfx, 17)
  $d.SaveAs2($doc, 0)
  $d.Close(0)
  $d = $w.Documents.Open($doc, $false, $false, $false)
  $upgraded = $false
  $cnt = $d.InlineShapes.Count
  for ($idx = 1; $idx -le $cnt; $idx++) {
    $s = $d.InlineShapes.Item($idx)
    $prog = ''
    try { $prog = $s.OLEFormat.ProgID } catch {}
    if ($prog -eq 'Excel.Chart.8') {
      $ow = $s.Width; $oh = $s.Height
      $s.OLEFormat.Activate()
      $xlObj = $null
      try {
        $xlObj = $s.OLEFormat.Object
        $xlApp = $xlObj.Application
        $xlApp.DisplayAlerts = $false
        if ($xlApps -notcontains $xlApp) { $xlApps += $xlApp }
      } catch {}
      if ($xlObj -ne $null) {
        try { [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($xlObj) } catch {}
        $xlObj = $null
      }
      $d.Range(0, 0).Select()
      $s.LockAspectRatio = 0
      $s.Width = $ow; $s.Height = $oh
      $upgraded = $true
    }
  }
  if ($upgraded) {
    $d.Save()
  }
  $b = Measure-Targets $d $targets
  $pb = $d.ComputeStatistics(2)
  $d.ExportAsFixedFormat($pdf, 17)
  $d.Close(0)
  $json = @{ docxPages = $pa; docxHits = $a; docPages = $pb; docHits = $b } | ConvertTo-Json -Compress -Depth 4
  [System.IO.File]::WriteAllText($out, $json, (New-Object System.Text.UTF8Encoding $false))
} finally {
  foreach ($xa in $xlApps) {
    try { $xa.Quit() } catch {}
    try { [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($xa) } catch {}
  }
  Close-Word $w
  [GC]::Collect()
  [GC]::WaitForPendingFinalizers()
  [GC]::Collect()
}
`

const psToDocx = psWordHead + `
$w = $null
try {
  $w = Start-Word
  $d = Open-Doc $w $args[0]
  $splits = @()
  $pCnt = $d.Paragraphs.Count
  for ($pi = 1; $pi -le $pCnt; $pi++) {
    $p = $d.Paragraphs.Item($pi)
    $txt = $p.Range.Text.Replace([string][char]12, '').TrimEnd([char]13, [char]7).Trim()
    if ($txt -match '^表 \d+\.\d+  ' -and -not $txt.Contains([string][char]9)) {
      $capPg = [int]$p.Range.Information(1)
      $after = $d.Range($p.Range.End, $d.Content.End)
      if ($after.Tables.Count -gt 0) {
        $tbl = $after.Tables.Item(1)
        $rc = $tbl.Rows.Count
        $rowStarts = New-Object 'System.Collections.Generic.SortedDictionary[int,int]'
        foreach ($c in $tbl.Range.Cells) {
          $ri = [int]$c.RowIndex
          if (-not $rowStarts.ContainsKey($ri) -or $c.Range.Start -lt $rowStarts[$ri]) {
            $rowStarts[$ri] = [int]$c.Range.Start
          }
        }
        for ($ri = 1; $ri -le $rc; $ri++) {
          if ($rowStarts.ContainsKey($ri)) {
            $cs = $rowStarts[$ri]
            $rPg = [int]$d.Range($cs, $cs).Information(1)
            if ($rPg -ne $capPg) {
              $splits += ,("$txt (row $ri on page $rPg != caption page $capPg)")
              break
            }
          }
        }
      }
    }
  }
  if ($args.Count -ge 3 -and $args[2]) {
    [System.IO.File]::WriteAllText($args[2], ($splits | ConvertTo-Json -Compress), (New-Object System.Text.UTF8Encoding $false))
  }
  $d.SaveAs2($args[1], 16)
  $d.Close(0)
} finally { Close-Word $w }
`

const psVisioEMF = `$ErrorActionPreference = 'Stop'
$v = New-Object -ComObject Visio.InvisibleApp
try {
  $v.AlertResponse = 7
  $d = $v.Documents.OpenEx($args[0], 2 + 8)
  $d.Pages.Item(1).Export($args[1])
  $d.Close()
} finally { $v.Quit() }
`

// TableHit 記錄單一三線表（或續表分段）在 Word 排版後的標題頁碼與各列頁碼。

func wordMeasure(docx string, targets []string, tracks []tblTrack) (*Hits, error) {
	dir, err := os.MkdirTemp("", "thesisgen-m")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	tf, err := writeTargets(dir, targets)
	if err != nil {
		return nil, err
	}
	tbf, err := writeTblSpecs(dir, tracks)
	if err != nil {
		return nil, err
	}
	out := filepath.Join(dir, "out.json")
	if _, err := runPS(psMeasure, 10*time.Minute, winPath(docx), tf, out, tbf); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	var h Hits
	if err := json.Unmarshal(b, &h); err != nil {
		return nil, fmt.Errorf("measure output: %v: %s", err, b)
	}
	return &h, nil
}

// Finish 是存成 .doc 並匯出 PDF 後，docx 與 doc 兩邊的量測。

func wordFinish(docx, doc, pdf, pdfx string, targets []string) (*Finish, error) {
	dir, err := os.MkdirTemp("", "thesisgen-f")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	tf, err := writeTargets(dir, targets)
	if err != nil {
		return nil, err
	}
	out := filepath.Join(dir, "out.json")
	for _, p := range []string{doc, pdf, pdfx} {
		os.Remove(p)
	}
	if _, err := runPS(psFinish, 15*time.Minute, winPath(docx), winPath(doc), winPath(pdf), tf, out, winPath(pdfx)); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	var f Finish
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("finish output: %v: %s", err, b)
	}
	return &f, nil
}

func wordToDocx(doc, docx string) ([]string, error) {
	spFile := docx + ".splits.json"
	defer os.Remove(spFile)
	if _, err := runPS(psToDocx, 5*time.Minute, winPath(doc), winPath(docx), winPath(spFile)); err != nil {
		return nil, err
	}
	var splits []string
	if b, err := os.ReadFile(spFile); err == nil && len(b) > 0 && string(b) != "null" {
		if b[0] == '"' {
			var one string
			if json.Unmarshal(b, &one) == nil && one != "" {
				splits = []string{one}
			}
		} else {
			_ = json.Unmarshal(b, &splits)
		}
	}
	return splits, nil
}

func visioEMF(vsd, emf string) error {
	_, err := runPS(psVisioEMF, 5*time.Minute, winPath(vsd), winPath(emf))
	return err
}

