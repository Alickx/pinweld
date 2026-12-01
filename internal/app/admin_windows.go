//go:build windows

package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	adminWaitMS                = 15000
	adminTaskTimeout           = 10 * time.Second
	adminSWShow                = 1
	adminCreateNoWindow        = 0x08000000
	adminSeeMaskNoCloseProcess = 0x00000040
)

var (
	procAdminShellExecuteExW = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	errAdminCanceled         = errors.New("administrator elevation canceled")
)

func adminSupported() bool { return true }

func isElevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

// adminAccount reports whether the user can elevate at all: an elevated
// token, or the limited token of an administrator under UAC. A standard
// user sees no administrator option.
func adminAccount() bool {
	token := windows.GetCurrentProcessToken()
	if token.IsElevated() {
		return true
	}
	const (
		elevationTypeDefault = 1
		elevationTypeFull    = 2
		elevationTypeLimited = 3
	)
	var kind uint32
	var n uint32
	err := windows.GetTokenInformation(token, windows.TokenElevationType,
		(*byte)(unsafe.Pointer(&kind)), uint32(unsafe.Sizeof(kind)), &n)
	if err != nil {
		return false
	}
	return kind == elevationTypeFull || kind == elevationTypeLimited
}

// relaunchElevated starts this executable with administrator rights and
// adds --wait-for-pid so the new copy waits for this one to exit before it
// takes the single-instance lock.
func relaunchElevated() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := append([]string{}, os.Args[1:]...)
	args = append(args, adminWaitFlag, strconv.Itoa(os.Getpid()))
	parts := make([]string, len(args))
	for i, arg := range args {
		parts[i] = syscall.EscapeArg(arg)
	}
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params, err := windows.UTF16PtrFromString(strings.Join(parts, " "))
	if err != nil {
		return err
	}
	info := adminShellExecuteInfo{
		cbSize:       uint32(unsafe.Sizeof(adminShellExecuteInfo{})),
		fMask:        adminSeeMaskNoCloseProcess,
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: params,
		nShow:        adminSWShow,
	}
	r, _, callErr := procAdminShellExecuteExW.Call(uintptr(unsafe.Pointer(&info)))
	if r == 0 {
		if errors.Is(callErr, windows.ERROR_CANCELLED) {
			return errAdminCanceled
		}
		return fmt.Errorf("runas: %w", callErr)
	}
	if info.hProcess != 0 {
		windows.CloseHandle(info.hProcess)
	}
	return nil
}

// waitForRelaunchParent waits for the process that started this elevated
// copy to exit before the single-instance lock is taken.
func waitForRelaunchParent() {
	pid := adminWaitPID()
	if pid <= 0 {
		return
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	windows.WaitForSingleObject(h, adminWaitMS)
}

func adminWaitPID() int {
	return adminWaitPIDArg(os.Args[1:])
}

func adminSchtasks() string {
	if root := os.Getenv("SystemRoot"); root != "" {
		return filepath.Join(root, "System32", "schtasks.exe")
	}
	return "schtasks.exe"
}

func adminTaskExists() bool {
	ctx, cancel := context.WithTimeout(context.Background(), adminTaskTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, adminSchtasks(), adminTaskQueryArgs()...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: adminCreateNoWindow}
	return cmd.Run() == nil
}

func createAdminTask() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), adminTaskTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, adminSchtasks(), adminTaskCreateArgs(exe)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: adminCreateNoWindow}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("schtasks create: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func deleteAdminTask() error {
	ctx, cancel := context.WithTimeout(context.Background(), adminTaskTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, adminSchtasks(), adminTaskDeleteArgs()...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: adminCreateNoWindow}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("schtasks delete: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

type adminShellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         windows.Handle
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     windows.Handle
	lpIDList     unsafe.Pointer
	lpClass      *uint16
	hkeyClass    windows.Handle
	dwHotKey     uint32
	hIcon        windows.Handle
	hProcess     windows.Handle
}
