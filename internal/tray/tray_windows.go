//go:build windows

// Package tray implements QKMount's native Windows notification-area icon.
package tray

import (
	_ "embed"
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
	whCBT          = 5
	hcbtCreateWnd  = 3
	popupMenuClass = "#32768"
)

//go:embed assets/qkmount-tray.png
var trayPNG []byte

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	shell32              = syscall.NewLazyDLL("shell32.dll")
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	gdiplus              = syscall.NewLazyDLL("gdiplus.dll")
	shlwapi              = syscall.NewLazyDLL("shlwapi.dll")
	uxtheme              = syscall.NewLazyDLL("uxtheme.dll")
	dwmapi               = syscall.NewLazyDLL("dwmapi.dll")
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
	procDestroyIcon      = user32.NewProc("DestroyIcon")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenu       = user32.NewProc("AppendMenuW")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procSetForeground    = user32.NewProc("SetForegroundWindow")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procSetWindowsHookEx    = user32.NewProc("SetWindowsHookExW")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procGetClassName        = user32.NewProc("GetClassNameW")
	procGetCurrentThreadId  = kernel32.NewProc("GetCurrentThreadId")
	cbtHookCallback         = syscall.NewCallback(cbtHookProc)
	procSetWindowLongPtr    = user32.NewProc("SetWindowLongPtrW")
	procSetWindowLong       = user32.NewProc("SetWindowLongW")
	procCallWindowProc      = user32.NewProc("CallWindowProcW")
	procGetWindowDC         = user32.NewProc("GetWindowDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procGetWindowRect       = user32.NewProc("GetWindowRect")
	procGetClientRect       = user32.NewProc("GetClientRect")
	procClientToScreen      = user32.NewProc("ClientToScreen")
	procExcludeClipRect     = gdi32.NewProc("ExcludeClipRect")
	procSaveDC              = gdi32.NewProc("SaveDC")
	procRestoreDC           = gdi32.NewProc("RestoreDC")
	menuFrameCallback       = syscall.NewCallback(menuFrameProc)
	menuFrameMu             sync.Mutex
	menuFrameProcs          = map[uintptr]uintptr{}
	procShellNotifyIcon  = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")
	procGdiplusStartup   = gdiplus.NewProc("GdiplusStartup")
	procGdiplusShutdown  = gdiplus.NewProc("GdiplusShutdown")
	procLoadImageStream  = gdiplus.NewProc("GdipLoadImageFromStream")
	procCreateHICON      = gdiplus.NewProc("GdipCreateHICONFromBitmap")
	procDisposeImage     = gdiplus.NewProc("GdipDisposeImage")
	procCreateBitmap           = gdiplus.NewProc("GdipCreateBitmapFromScan0")
	procGetImageGraphics        = gdiplus.NewProc("GdipGetImageGraphicsContext")
	procSetInterpolationMode    = gdiplus.NewProc("GdipSetInterpolationMode")
	procDrawImageRect           = gdiplus.NewProc("GdipDrawImageRectI")
	procDeleteGraphics          = gdiplus.NewProc("GdipDeleteGraphics")
	procCreateMemStream  = shlwapi.NewProc("SHCreateMemStream")
	procSetWindowTheme   = uxtheme.NewProc("SetWindowTheme")
	// Undocumented ordinal exports (Windows 10 1903+) that opt a window's
	// native-drawn chrome — here, the popup menu's border/shadow — into dark
	// mode so it matches the owner-drawn dark item background instead of
	// showing a light frame around it. Both are guarded with Find() before
	// use since they don't exist on older Windows 10 builds.
	procSetPreferredAppMode           = uxtheme.NewProc("#135")
	procFlushMenuThemes               = uxtheme.NewProc("#136")
	procAllowDarkModeForWindow        = uxtheme.NewProc("#133")
	procRefreshImmersiveColorPolicy   = uxtheme.NewProc("#104")
	procDwmSetWindowAttribute         = dwmapi.NewProc("DwmSetWindowAttribute")

	windowCallback = syscall.NewCallback(windowProc)
	trays          sync.Map // map[uintptr]*Tray, keyed by HWND
)

// Item is one clickable entry in the tray menu.
type Item struct {
	ID        int32
	Label     string
	Secondary string
	Icon      string
	Action    string
	Enabled   bool
	Checked   bool
	Header    bool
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

type gdiplusStartupInput struct {
	Version                  uint32
	DebugEventCallback       uintptr
	SuppressBackgroundThread int32
	SuppressExternalCodecs   int32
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
	icon, iconErr := loadEmbeddedTrayIcon()
	ownedIcon := iconErr == nil && icon != 0
	if !ownedIcon {
		fmt.Fprintf(os.Stderr, "qkmount: load embedded tray icon: %v\n", iconErr)
		icon, _, _ = procLoadIcon.Call(0, idiApplication)
	}
	destroyOwnedIcon := func() {
		if ownedIcon && icon != 0 {
			procDestroyIcon.Call(icon)
			ownedIcon = false
		}
	}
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
		destroyOwnedIcon()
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
		destroyOwnedIcon()
		ready <- struct {
			tray *Tray
			err  error
		}{err: fmt.Errorf("tray: create message window: %w", callErr)}
		return
	}

	applyMenuDarkMode(hwnd)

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
		destroyOwnedIcon()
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
	destroyOwnedIcon()
}

// loadEmbeddedTrayIcon decodes the exact embedded PNG with the Windows GDI+
// codec and returns an HICON. The source asset is embedded unchanged.
func loadEmbeddedTrayIcon() (uintptr, error) {
	if len(trayPNG) == 0 {
		return 0, fmt.Errorf("embedded PNG is empty")
	}
	input := gdiplusStartupInput{Version: 1}
	var token uintptr
	if status, _, _ := procGdiplusStartup.Call(
		uintptr(unsafe.Pointer(&token)),
		uintptr(unsafe.Pointer(&input)),
		0,
	); status != 0 {
		return 0, fmt.Errorf("GDI+ startup status %d", status)
	}
	defer procGdiplusShutdown.Call(token)

	stream, _, _ := procCreateMemStream.Call(
		uintptr(unsafe.Pointer(&trayPNG[0])),
		uintptr(len(trayPNG)),
	)
	if stream == 0 {
		return 0, fmt.Errorf("create PNG memory stream")
	}
	defer releaseCOM(stream)
	runtime.KeepAlive(trayPNG)

	var image uintptr
	if status, _, _ := procLoadImageStream.Call(stream, uintptr(unsafe.Pointer(&image))); status != 0 || image == 0 {
		return 0, fmt.Errorf("decode PNG status %d", status)
	}
	defer procDisposeImage.Call(image)

	// Scale to the system's actual small-icon size ourselves: creating the
	// HICON straight from the embedded PNG's own (much larger) pixel size
	// leaves Windows to shrink it for the tray, which visibly thins it out
	// next to other apps' icons that are pre-rendered at this exact size.
	size := smallIconSize()
	scaled, err := scaleGdiplusImage(image, size)
	if err != nil {
		scaled = image // fall back to the unscaled source rather than failing outright
	} else {
		defer procDisposeImage.Call(scaled)
	}

	var icon uintptr
	if status, _, _ := procCreateHICON.Call(scaled, uintptr(unsafe.Pointer(&icon))); status != 0 || icon == 0 {
		return 0, fmt.Errorf("create HICON status %d", status)
	}
	return icon, nil
}

// smallIconSize returns the pixel size Windows actually uses for a
// notification-area icon on this system (DPI-aware).
func smallIconSize() int32 {
	const smCxSmIcon = 49
	if v, _, _ := procGetSystemMetrics.Call(smCxSmIcon); v > 0 {
		return int32(v)
	}
	return 16
}

// scaleGdiplusImage draws src into a new square ARGB bitmap of size x size,
// so the result is sized exactly, not left to whatever downscaling Windows
// applies when consuming an oversized icon.
func scaleGdiplusImage(src uintptr, size int32) (uintptr, error) {
	const pixelFormat32bppARGB = 0x26200A
	const interpolationModeHighQualityBicubic = 7

	var bitmap uintptr
	if status, _, _ := procCreateBitmap.Call(
		uintptr(size), uintptr(size), 0, uintptr(pixelFormat32bppARGB), 0,
		uintptr(unsafe.Pointer(&bitmap)),
	); status != 0 || bitmap == 0 {
		return 0, fmt.Errorf("create scaled bitmap status %d", status)
	}

	var graphics uintptr
	if status, _, _ := procGetImageGraphics.Call(bitmap, uintptr(unsafe.Pointer(&graphics))); status != 0 || graphics == 0 {
		procDisposeImage.Call(bitmap)
		return 0, fmt.Errorf("get graphics context status %d", status)
	}
	defer procDeleteGraphics.Call(graphics)

	procSetInterpolationMode.Call(graphics, interpolationModeHighQualityBicubic)
	if status, _, _ := procDrawImageRect.Call(graphics, src, 0, 0, uintptr(size), uintptr(size)); status != 0 {
		procDisposeImage.Call(bitmap)
		return 0, fmt.Errorf("draw scaled image status %d", status)
	}
	return bitmap, nil
}

func releaseCOM(object uintptr) {
	if object == 0 {
		return
	}
	vtable := *(*uintptr)(unsafe.Pointer(object))
	if vtable == 0 {
		return
	}
	release := *(*uintptr)(unsafe.Pointer(vtable + 2*unsafe.Sizeof(uintptr(0))))
	if release != 0 {
		syscall.SyscallN(release, object)
	}
}

// applyMenuDarkMode opts the given window's native-drawn chrome into dark
// mode so the popup menu's own border/shadow matches the owner-drawn item
// colors instead of showing a light frame in dark mode. Safe to call
// repeatedly (e.g. before every menu popup) since the system theme can
// change while QKMount is running.
// dwmwaUseImmersiveDarkMode is DWMWA_USE_IMMERSIVE_DARK_MODE. Windows 11 and
// later Windows 10 builds (20H1+) use attribute 20; earlier Windows 10
// builds that already supported the undocumented dark title bar used 19.
const (
	dwmwaUseImmersiveDarkMode    = 20
	dwmwaUseImmersiveDarkModeOld = 19
)

// withDarkPopupHook installs a thread-local WH_CBT hook for the duration of
// fn (which must call TrackPopupMenu). TrackPopupMenu's frame is drawn in a
// separate system-owned window of class "#32768" — not the owner HWND we
// control — so AllowDarkModeForWindow on the owner alone never reaches it.
// The hook intercepts that window's creation and darkens it directly.
func withDarkPopupHook(fn func()) {
	if highContrastEnabled() {
		fn()
		return
	}
	tid, _, _ := procGetCurrentThreadId.Call()
	hook, _, _ := procSetWindowsHookEx.Call(whCBT, cbtHookCallback, 0, tid)
	defer func() {
		if hook != 0 {
			procUnhookWindowsHookEx.Call(hook)
		}
	}()
	fn()
}

func cbtHookProc(nCode int32, wParam, lParam uintptr) uintptr {
	if nCode == hcbtCreateWnd {
		var class [16]uint16
		if n, _, _ := procGetClassName.Call(wParam, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class))); n > 0 {
			if syscall.UTF16ToString(class[:n]) == popupMenuClass {
				darkenPopupWindow(wParam)
			}
		}
	}
	ret, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return ret
}

// darkenPopupWindow opts the system's own TrackPopupMenu frame window into
// dark mode. See withDarkPopupHook for why this targets that window instead
// of our owner window.
func darkenPopupWindow(hwnd uintptr) {
	dark := systemUsesDarkApps()
	if err := procAllowDarkModeForWindow.Find(); err == nil {
		darkArg := uintptr(0)
		if dark {
			darkArg = 1
		}
		procAllowDarkModeForWindow.Call(hwnd, darkArg)
	}
	theme := "Explorer"
	if dark {
		theme = "DarkMode_Explorer"
	}
	if themePtr, err := syscall.UTF16PtrFromString(theme); err == nil {
		procSetWindowTheme.Call(hwnd, uintptr(unsafe.Pointer(themePtr)), 0)
	}
	if !dark {
		return
	}
	// The uxtheme calls above do not change the menu window's non-client
	// strip: Windows 10 always paints it light grey in WM_NCPAINT. Subclass
	// the #32768 window and repaint that strip ourselves after the system
	// has drawn it (the same approach used by capri-syn's owner-drawn tray
	// menu). On Windows 11 DWM draws the outer border, so set its color too;
	// that attribute is not supported on Windows 10 and the error is ignored.
	subclassPopupFrame(hwnd)
	border := menuFrameColor
	procDwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&border)), unsafe.Sizeof(border))
}

const (
	wmNCDestroy      = 0x0082
	wmNCPaint        = 0x0085
	wmPrint          = 0x0317
	prfNonClient     = 0x00000002
	gwlpWndProc      = ^uintptr(3) // GWLP_WNDPROC (-4)
	dwmwaBorderColor = 34
)

// menuFrameColor is the 1px outline Windows itself uses around dark menus.
var menuFrameColor = rgb(62, 62, 62)

func subclassPopupFrame(hwnd uintptr) {
	set := procSetWindowLongPtr
	if set.Find() != nil {
		set = procSetWindowLong // 32-bit user32 has no SetWindowLongPtrW export
	}
	old, _, _ := set.Call(hwnd, gwlpWndProc, menuFrameCallback)
	if old == 0 {
		return
	}
	menuFrameMu.Lock()
	menuFrameProcs[hwnd] = old
	menuFrameMu.Unlock()
}

func menuFrameProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	menuFrameMu.Lock()
	old := menuFrameProcs[hwnd]
	if msg == wmNCDestroy {
		delete(menuFrameProcs, hwnd)
	}
	menuFrameMu.Unlock()
	if old == 0 {
		ret, _, _ := procDefWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	}
	// Let the system draw first, then paint over its light frame.
	ret, _, _ := procCallWindowProc.Call(old, hwnd, uintptr(msg), wParam, lParam)
	switch msg {
	case wmNCPaint:
		if dc, _, _ := procGetWindowDC.Call(hwnd); dc != 0 {
			paintPopupFrame(hwnd, dc)
			procReleaseDC.Call(hwnd, dc)
		}
	case wmPrint:
		// The menu's open animation renders through WM_PRINT.
		if lParam&prfNonClient != 0 && wParam != 0 {
			paintPopupFrame(hwnd, wParam)
		}
	}
	return ret
}

// paintPopupFrame fills the menu window's non-client strip with the menu
// background and draws a 1px outline, leaving the client area (the
// owner-drawn rows) untouched.
func paintPopupFrame(hwnd, dc uintptr) {
	var window, client rect
	var origin point
	if r, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&window))); r == 0 {
		return
	}
	if r, _, _ := procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&client))); r == 0 {
		return
	}
	procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin)))
	saved, _, _ := procSaveDC.Call(dc)
	cx := origin.X - window.Left
	cy := origin.Y - window.Top
	procExcludeClipRect.Call(dc, uintptr(cx), uintptr(cy), uintptr(cx+client.Right), uintptr(cy+client.Bottom))
	full := rect{0, 0, window.Right - window.Left, window.Bottom - window.Top}
	fill(dc, &full, menuFrameColor)
	inner := rect{1, 1, full.Right - 1, full.Bottom - 1}
	fill(dc, &inner, currentMenuPalette().Background)
	if saved != 0 {
		procRestoreDC.Call(dc, saved)
	}
}

func applyMenuDarkMode(hwnd uintptr) {
	if highContrastEnabled() {
		return
	}
	dark := systemUsesDarkApps()

	// This sequence follows the reverse-engineered order documented in
	// ysc3839/win32-darkmode: set the app-wide preference, refresh the
	// immersive color policy, then opt the specific window in. Ordinal 133
	// (AllowDarkModeForWindow) is the one that actually darkens a window's
	// own context menu — SetWindowTheme/DWM alone were not enough.
	if err := procSetPreferredAppMode.Find(); err == nil {
		procSetPreferredAppMode.Call(1) // AllowDark
	}
	if err := procRefreshImmersiveColorPolicy.Find(); err == nil {
		procRefreshImmersiveColorPolicy.Call()
	}
	if err := procAllowDarkModeForWindow.Find(); err == nil {
		darkArg := uintptr(0)
		if dark {
			darkArg = 1
		}
		procAllowDarkModeForWindow.Call(hwnd, darkArg)
	}

	theme := "Explorer"
	if dark {
		theme = "DarkMode_Explorer"
	}
	if themePtr, err := syscall.UTF16PtrFromString(theme); err == nil {
		procSetWindowTheme.Call(hwnd, uintptr(unsafe.Pointer(themePtr)), 0)
	}
	// Also darken the owner window's own frame (title bar), belt-and-braces;
	// doesn't affect the popup menu border but is cheap and harmless.
	value := int32(0)
	if dark {
		value = 1
	}
	if r1, _, _ := procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&value)), unsafe.Sizeof(value)); r1 != 0 {
		procDwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkModeOld, uintptr(unsafe.Pointer(&value)), unsafe.Sizeof(value))
	}
	if err := procFlushMenuThemes.Find(); err == nil {
		procFlushMenuThemes.Call()
	}
}

func windowProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if result, handled := handleOwnerDrawMenuMessage(msg, lParam); handled {
		return result
	}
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
	items := t.opts.Items()
	byID := make(map[int32]Item, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	selected := showOwnerDrawMenu(t.hwnd, items)
	if item, exists := byID[selected]; exists && item.Action != "" && t.opts.OnAction != nil {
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

