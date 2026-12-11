//go:build !windows

package main

func doctorTier2() ([]DoctorCheck, bool) {
	return []DoctorCheck{
		{
			Tier:   "tier2",
			Name:   "Windows Office COM",
			Status: "skipped",
			Detail: "Windows-only (Word/Excel/Visio/MathType); use --no-word --no-mathtype on this platform",
		},
	}, false
}
