//go:build !windows

package main

// strokeKey 在非 Windows 平台退回 Unicode 順序。
func strokeKey(s string) string { return s }
