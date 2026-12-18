//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

var shell32 = syscall.NewLazyDLL("shell32.dll")
var ole32 = syscall.NewLazyDLL("ole32.dll")

func utf(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func showFailure(s string) {
	syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(utf(s))), uintptr(unsafe.Pointer(utf("Goon Studio"))), 0x10)
}
func openApp(url string) error {
	for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LocalAppData")} {
		if !filepath.IsAbs(root) {
			continue
		}
		p := filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe")
		if st, e := os.Stat(p); e == nil && st.Mode().IsRegular() {
			if e = launch(exec.Command(p, "--app="+url)); e == nil {
				return nil
			}
		}
	}
	// Direct ShellExecute would inherit the complete Studio environment.
	// Delegate only this locally generated URL to the system browser handler.
	root := os.Getenv("SystemRoot")
	if !filepath.IsAbs(root) {
		return errors.New("no browser launcher")
	}
	return launch(exec.Command(filepath.Join(root, "System32", "rundll32.exe"), "url.dll,FileProtocolHandler", url))
}

type browseInfo struct {
	Owner, Root     uintptr
	Display, Title  *uint16
	Flags           uint32
	Callback, Param uintptr
	Image           int32
}

func chooseFolder() (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := ole32.NewProc("OleInitialize").Call(0)
	if int32(hr) < 0 {
		return "", errors.New("Không mở được hộp chọn thư mục. Hãy nhập đường dẫn.")
	}
	defer ole32.NewProc("OleUninitialize").Call()
	var name [260]uint16
	bi := browseInfo{Display: &name[0], Title: utf("Goon Studio · Chọn thư mục dự án"), Flags: 0x41}
	pidl, _, _ := shell32.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return "", nil
	}
	defer ole32.NewProc("CoTaskMemFree").Call(pidl)
	var path [260]uint16
	ok, _, _ := shell32.NewProc("SHGetPathFromIDListW").Call(pidl, uintptr(unsafe.Pointer(&path[0])))
	if ok == 0 {
		return "", errors.New("Hãy nhập trực tiếp đường dẫn của thư mục này.")
	}
	return syscall.UTF16ToString(path[:]), nil
}
func prepareChild(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true} }

func localDrive(path string) bool {
	if !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 {
		return false
	}
	drive := filepath.VolumeName(path) + string(filepath.Separator)
	k, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW").Call(uintptr(unsafe.Pointer(utf(drive))))
	return k == 2 || k == 3 || k == 5 || k == 6
}
