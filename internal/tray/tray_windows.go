//go:build windows

// Package tray implements QKMount's native Windows notification-area icon.
package tray

import (
	"fmt"
	"os"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

const (
	wmClose        = 0x0010
	wmDestroy      = 0x0002
	wmLButtonUp    = 0x0202
	wmRButtonUp    = 0x0205
	wmApp          = 0x8000
	trayMessage    = wmApp + 1
	nimAdd         = 0x00000000
	nimModify      = 0x00000001
	nimDelete      = 0x00000002
	nifMessage     = 0x00000001
	nifIcon        = 0x00000002
	nifTip         = 0x00000004
	mfString       = 0x00000000
	mfGray         = 0x00000001
	mfSeparator    = 0x00000800
	tpmRightButton = 0x0002
	tpmReturnCmd    = 0x0100
	idiApplication = 32512
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	shell32              = syscall.NewLazyDLL("shell32.dll")
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procRegisterClassEx  = user32.NewProc("RegisterClassExW")
	procCreateWindowEx   = user32.NewProc("CreateWindowExW")
	procDefWindowProc    = user32.NewProc("DefWindowProcW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procPostMessage      = user32.NewProc("PostMessageW")
	procGetMessage       = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessage  = user32.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procLoadIcon         = user32.NewProc("LoadIconW")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenu       = user32.NewProc("AppendMenuW")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procSetForeground    = user32.NewProc("SetForegroundWindow")
	procShellNotifyIcon  = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")

	windowCallback = syscall.NewCallback(windowProc)
	trays          sync.Map // map[uintptr]*Tray, keyed by HWND
)

// Item is one clickable entry in the tray menu.
type Item struct {
	ID        int32
	Label     string
	Action    string
	Enabled   bool
	Separator bool
}

// Options configures a tray.
type Options struct {
	Title      string
	IconName   string // Kept for API parity; Windows uses a native HICON.
	OnActivate func()
	Items      func() []Item
	OnAction   func(action string)
}

// Tray is a running Windows notification-area icon.
type Tray struct {
	hwnd uintptr
	nid  notifyIconData
	opts Options
	once sync.Once
}

type point struct {
	X int32
	Y int32
}

type message struct {
	HWnd     uintptr
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Pt       point
	LPrivate uint32
}

type windowClassEx struct {
	CbSize        uint32
	Style         uint32
	WndProc       uintptr
	ClsExtra      int32
	WndExtra      int32
	Instance      uintptr
	Icon          uintptr
	Cursor        uintptr
	Background    uintptr
	MenuName      *uint16
	ClassName     *uint16
	IconSm        uintptr
}

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	CallbackMessage  uint32
	HIcon            uintptr
	Tip              [128]uint16
	State            uint32
	StateMask        uint32
	Info             [256]uint16
	TimeoutOrVersion uint32
	InfoTitle        [64]uint16
	InfoFlags        uint32
	GUIDItem         guid
	BalloonIcon      uintptr
}

// Start creates the hidden message window and adds the tray icon.
func Start(opts Options) (*Tray, error) {
	if opts.Items == nil {
		opts.Items = func() []Item { return nil }
	}
	if opts.Title == "" {
		opts.Title = "QKMount"
	}

	ready := make(chan struct {
		tray *Tray
		err  error
	}, 1)
	go runMessageLoop(opts, ready)
	result := <-ready
	return result.tray, result.err
}

func runMessageLoop(opts Options, ready chan<- struct {
	tray *Tray
	err  error
}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	instance, _, _ := procGetModuleHandle.Call(0)
	icon, _, _ := procLoadIcon.Call(0, idiApplication)
	className, _ := syscall.UTF16PtrFromString(fmt.Sprintf("QKMountTray-%d", os.Getpid()))
	title, _ := syscall.UTF16PtrFromString(opts.Title)
	wc := windowClassEx{
		CbSize:    uint32(unsafe.Sizeof(windowClassEx{})),
		WndProc:   windowCallback,
		Instance:  instance,
		Icon:      icon,
		ClassName: className,
		IconSm:    icon,
	}
	if atom, _, callErr := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		ready <- struct {
			tray *Tray
			err  error
		}{err: fmt.Errorf("tray: register window class: %w", callErr)}
		return
	}

	hwnd, _, callErr := procCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		0,
		0, 0, 0, 0,
		0, 0, instance, 0,
	)
	if hwnd == 0 {
		ready <- struct {
			tray *Tray
			err  error
		}{err: fmt.Errorf("tray: create message window: %w", callErr)}
		return
	}

	t := &Tray{hwnd: hwnd, opts: opts}
	t.nid = notifyIconData{
		CbSize:          uint32(unsafe.Sizeof(notifyIconData{})),
		HWnd:            hwnd,
		UID:             1,
		UFlags:          nifMessage | nifIcon | nifTip,
		CallbackMessage: trayMessage,
		HIcon:           icon,
	}
	copyUTF16(t.nid.Tip[:], opts.Title)
	trays.Store(hwnd, t)
	if ok, _, callErr := procShellNotifyIcon.Call(nimAdd, uintptr(unsafe.Pointer(&t.nid))); ok == 0 {
		trays.Delete(hwnd)
		procDestroyWindow.Call(hwnd)
		ready <- struct {
			tray *Tray
			err  error
		}{err: fmt.Errorf("tray: add notification icon: %w", callErr)}
		return
	}

	ready <- struct {
		tray *Tray
		err  error
	}{tray: t}

	var msg message
	for {
		result, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
	procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&t.nid)))
	trays.Delete(hwnd)
}

func windowProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	value, ok := trays.Load(hwnd)
	if ok && msg == trayMessage {
		t := value.(*Tray)
		switch uint32(lParam) {
		case wmLButtonUp:
			if t.opts.OnActivate != nil {
				go t.opts.OnActivate()
			}
		case wmRButtonUp:
			t.showMenu()
		}
		return 0
	}
	if msg == wmDestroy {
		procPostQuitMessage.Call(0)
		return 0
	}
	result, _, _ := procDefWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return result
}

func (t *Tray) showMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	items := t.opts.Items()
	byID := make(map[int32]Item, len(items))
	for _, item := range items {
		if item.Separator {
			procAppendMenu.Call(menu, mfSeparator, 0, 0)
			continue
		}
		flags := uintptr(mfString)
		if !item.Enabled {
			flags |= mfGray
		}
		label, _ := syscall.UTF16PtrFromString(item.Label)
		procAppendMenu.Call(menu, flags, uintptr(uint32(item.ID)), uintptr(unsafe.Pointer(label)))
		byID[item.ID] = item
	}

	var cursor point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
	procSetForeground.Call(t.hwnd)
	selected, _, _ := procTrackPopupMenu.Call(
		menu,
		tpmRightButton|tpmReturnCmd,
		uintptr(cursor.X), uintptr(cursor.Y),
		0, t.hwnd, 0,
	)
	if item, exists := byID[int32(selected)]; exists && item.Action != "" && t.opts.OnAction != nil {
		go t.opts.OnAction(item.Action)
	}
}

// Refresh refreshes the icon metadata. Menu entries are rebuilt whenever the
// user opens the context menu, so their mount state is always current.
func (t *Tray) Refresh() {
	if t == nil || t.hwnd == 0 {
		return
	}
	procShellNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&t.nid)))
}

// Stop removes the icon and closes its hidden message window.
func (t *Tray) Stop() {
	if t == nil {
		return
	}
	t.once.Do(func() {
		procShellNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&t.nid)))
		procPostMessage.Call(t.hwnd, wmClose, 0, 0)
	})
}

func copyUTF16(dst []uint16, value string) {
	encoded, err := syscall.UTF16FromString(value)
	if err != nil {
		return
	}
	if len(encoded) > len(dst) {
		encoded = encoded[:len(dst)]
		encoded[len(encoded)-1] = 0
	}
	copy(dst, encoded)
}

