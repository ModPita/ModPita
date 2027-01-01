package core

import (
	"errors"
	"os/exec"
	"syscall"
	"unsafe"
)

// DownloadsDir は、場所を変えている場合も含めて本当のダウンロードフォルダーを返します。
func DownloadsDir() (string, error) {
	id := syscall.GUID{Data1: 0x374DE290, Data2: 0x123F, Data3: 0x4565, Data4: [8]byte{0x91, 0x64, 0x39, 0xC4, 0x92, 0x5E, 0x46, 0x7B}}
	var p *uint16
	r, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("SHGetKnownFolderPath").Call(uintptr(unsafe.Pointer(&id)), 0, 0, uintptr(unsafe.Pointer(&p)))
	if p != nil {
		defer syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree").Call(uintptr(unsafe.Pointer(p)))
	}
	if r != 0 || p == nil {
		return "", errors.New("ダウンロードフォルダーが見つかりません")
	}
	return syscall.UTF16ToString(unsafe.Slice(p, strlen16(p))), nil
}

func strlen16(p *uint16) int {
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(p), n*2)) != 0 {
		n++
	}
	return n
}

func openURL(u string) error {
	return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", u).Start()
}
