package app

import (
	"context"
	"hash/fnv"
	"log"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	trayUser32                = windows.NewLazySystemDLL("user32.dll")
	procTrayFindWindowEx      = trayUser32.NewProc("FindWindowExW")
	procTrayRegisterMessage   = trayUser32.NewProc("RegisterWindowMessageW")
	procTraySendMessage       = trayUser32.NewProc("SendMessageW")
	procTrayNotifyIconGetRect = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconGetRect")
)

// trayIconIdentifier is the Win32 NOTIFYICONIDENTIFIER. MyGo v0.11.1
// registers a named icon on its hidden MyGoApp window using the FNV-1a
// hash of TrayOptions.ID with the high bit set (internal/windows/tray.go).
type trayIconIdentifier struct {
	size uint32
	wnd  windows.HWND
	id   uint32
	guid windows.GUID
}

func trayOwnerWindow() windows.HWND {
	class, _ := windows.UTF16PtrFromString("MyGoApp")
	var hwnd uintptr
	for {
		hwnd, _, _ = procTrayFindWindowEx.Call(0, hwnd, uintptr(unsafe.Pointer(class)), 0)
		if hwnd == 0 {
			return 0
		}
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid); err == nil && pid == windows.GetCurrentProcessId() {
			return windows.HWND(hwnd)
		}
	}
}

func startWindowsTrayRecovery() {
	owner := trayOwnerWindow()
	if owner == 0 {
		log.Print("tray recovery: could not find the application's tray window")
		return
	}
	name, _ := windows.UTF16PtrFromString("TaskbarCreated")
	message, _, err := procTrayRegisterMessage.Call(uintptr(unsafe.Pointer(name)))
	if message == 0 {
		log.Printf("tray recovery: register TaskbarCreated: %v", err)
		return
	}
	hash := fnv.New32a()
	hash.Write([]byte(mainTrayID))
	icon := trayIconIdentifier{wnd: owner, id: hash.Sum32() | 1<<31}
	icon.size = uint32(unsafe.Sizeof(icon))

	ctx, cancel := context.WithCancel(context.Background())
	mygo.App.OnQuit(cancel)
	go watchTrayRegistration(ctx, func() int32 {
		var rect windows.Rect
		hr, _, _ := procTrayNotifyIconGetRect.Call(uintptr(unsafe.Pointer(&icon)), uintptr(unsafe.Pointer(&rect)))
		return int32(hr)
	}, func() {
		// Run MyGo's existing re-add handler with the live icon and menu. Only
		// this process's tray owner receives the message, including when elevated.
		mygo.RunOnMain(func() {
			if ctx.Err() == nil {
				procTraySendMessage.Call(uintptr(owner), message, 0, 0)
			}
		})
	})
}
