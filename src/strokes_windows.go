//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var procWC2MB = syscall.NewLazyDLL("kernel32.dll").NewProc("WideCharToMultiByte")

// strokeKey 把中文姓名轉成 Big5（code page 950）位元組字串；Big5 常用字依筆畫數排列，
// 以位元組比較即近似筆畫序。轉換失敗時退回原字串。
func strokeKey(s string) string {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return s
	}
	buf := make([]byte, len(u)*4+4)
	n, _, _ := procWC2MB.Call(950, 0, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
	if n == 0 {
		return s
	}
	return string(buf[:n])
}
