//go:build windows

package tray

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	wmDrawItem       = 0x002B
	wmMeasureItem    = 0x002C
	odtMenu          = 1
	odsSelected      = 0x0001
	odsGrayed        = 0x0002
	odsDisabled      = 0x0004
	mfOwnerDraw      = 0x00000100
	dtVCenter        = 0x00000004
	dtSingleLine     = 0x00000020
	dtRight          = 0x00000002
	dtEndEllipsis    = 0x00008000
	dtNoPrefix       = 0x00000800
	transparent      = 1
	defaultGUIFont   = 17
	dcBrush          = 18
	dcPen            = 19
	spiGetHighContrast = 0x0042
	hcfHighContrastOn  = 0x00000001
	mimBackground      = 0x00000002
	mimApplyToSubmenus = 0x80000000
)

var (
	gdi32                  = syscall.NewLazyDLL("gdi32.dll")
	procFillRect           = user32.NewProc("FillRect")
	procDrawText           = user32.NewProc("DrawTextW")
	procGetSysColor        = user32.NewProc("GetSysColor")
	procGetDPIForWindow    = user32.NewProc("GetDpiForWindow")
	procSystemParameters   = user32.NewProc("SystemParametersInfoW")
	procCreateSolidBrush   = gdi32.NewProc("CreateSolidBrush")
	procDeleteObject       = gdi32.NewProc("DeleteObject")
	procSetTextColor       = gdi32.NewProc("SetTextColor")
	procSetBackgroundMode  = gdi32.NewProc("SetBkMode")
	procSelectObject       = gdi32.NewProc("SelectObject")
	procGetStockObject     = gdi32.NewProc("GetStockObject")
	procSetDCBrushColor    = gdi32.NewProc("SetDCBrushColor")
	procSetDCPenColor      = gdi32.NewProc("SetDCPenColor")
	procRectangle          = gdi32.NewProc("Rectangle")
	procRoundRect          = gdi32.NewProc("RoundRect")
	procEllipse            = gdi32.NewProc("Ellipse")
	procMoveTo             = gdi32.NewProc("MoveToEx")
	procLineTo             = gdi32.NewProc("LineTo")
	procSetMenuInfo        = user32.NewProc("SetMenuInfo")
)

// menuInfo mirrors MENUINFO (winuser.h).
type menuInfo struct {
	Size          uint32
	Mask          uint32
	Style         uint32
	MaxHeight     uint32
	BackBrush     uintptr
	ContextHelpID uint32
	MenuData      uintptr
}

type menuEntry struct {
	Item Item
	DPI  uint32
}

type rect struct {
	Left, Top, Right, Bottom int32
}

type measureItemStruct struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemWidth  uint32
	ItemHeight uint32
	ItemData   uintptr
}

type drawItemStruct struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HWndItem   uintptr
	HDC        uintptr
	Rect       rect
	ItemData   uintptr
}

type highContrast struct {
	Size          uint32
	Flags         uint32
	DefaultScheme *uint16
}

type menuPalette struct {
	Background, Text, Secondary, Disabled uint32
	Selected, SelectedText, Divider       uint32
	Accent, Success, Warning, Error       uint32
}

func showOwnerDrawMenu(hwnd uintptr, items []Item) int32 {
	applyMenuDarkMode(hwnd)
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return 0
	}
	// The menu's own background (the margin around the owner-drawn rows) is
	// painted with MENUINFO.hbrBack; without it Windows uses the light
	// default menu color, which shows as a light band around the rows.
	var backBrush uintptr
	if !highContrastEnabled() {
		backBrush, _, _ = procCreateSolidBrush.Call(uintptr(currentMenuPalette().Background))
		if backBrush != 0 {
			info := menuInfo{
				Size:      uint32(unsafe.Sizeof(menuInfo{})),
				Mask:      mimBackground | mimApplyToSubmenus,
				BackBrush: backBrush,
			}
			procSetMenuInfo.Call(menu, uintptr(unsafe.Pointer(&info)))
		}
	}
	defer func() {
		procDestroyMenu.Call(menu)
		if backBrush != 0 {
			procDeleteObject.Call(backBrush)
		}
	}()

	dpi := uint32(96)
	if value, _, _ := procGetDPIForWindow.Call(hwnd); value != 0 {
		dpi = uint32(value)
	}
	entries := make([]menuEntry, len(items))
	for i, item := range items {
		entries[i] = menuEntry{Item: item, DPI: dpi}
		flags := uintptr(mfOwnerDraw)
		if !item.Enabled || item.Header || item.Separator {
			flags |= mfGray
		}
		procAppendMenu.Call(menu, flags, uintptr(uint32(item.ID)), uintptr(unsafe.Pointer(&entries[i])))
	}

	var cursor point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
	procSetForeground.Call(hwnd)
	var selected uintptr
	withDarkPopupHook(func() {
		selected, _, _ = procTrackPopupMenu.Call(
			menu,
			tpmRightButton|tpmReturnCmd,
			uintptr(cursor.X), uintptr(cursor.Y),
			0, hwnd, 0,
		)
	})
	runtime.KeepAlive(entries)
	return int32(selected)
}

func handleOwnerDrawMenuMessage(msg uint32, lParam uintptr) (uintptr, bool) {
	switch msg {
	case wmMeasureItem:
		mis := (*measureItemStruct)(unsafe.Pointer(lParam))
		if mis == nil || mis.CtlType != odtMenu || mis.ItemData == 0 {
			return 0, false
		}
		entry := (*menuEntry)(unsafe.Pointer(mis.ItemData))
		mis.ItemWidth = uint32(scaleForDPI(288, entry.DPI))
		switch {
		case entry.Item.Separator:
			mis.ItemHeight = uint32(scaleForDPI(7, entry.DPI))
		case entry.Item.Header:
			mis.ItemHeight = uint32(scaleForDPI(24, entry.DPI))
		default:
			mis.ItemHeight = uint32(scaleForDPI(32, entry.DPI))
		}
		return 1, true
	case wmDrawItem:
		dis := (*drawItemStruct)(unsafe.Pointer(lParam))
		if dis == nil || dis.CtlType != odtMenu || dis.ItemData == 0 {
			return 0, false
		}
		drawMenuEntry(dis, (*menuEntry)(unsafe.Pointer(dis.ItemData)))
		return 1, true
	default:
		return 0, false
	}
}

func drawMenuEntry(dis *drawItemStruct, entry *menuEntry) {
	palette := currentMenuPalette()
	item := entry.Item
	if item.Separator {
		fill(dis.HDC, &dis.Rect, palette.Background)
		y := (dis.Rect.Top + dis.Rect.Bottom) / 2
		drawLine(dis.HDC, dis.Rect.Left+scaleForDPI(10, entry.DPI), y, dis.Rect.Right-scaleForDPI(10, entry.DPI), y, palette.Divider)
		return
	}
	selected := dis.ItemState&odsSelected != 0 && item.Enabled && !item.Header
	disabled := dis.ItemState&(odsDisabled|odsGrayed) != 0 && !item.Header
	bg, textColor := palette.Background, palette.Text
	if selected {
		bg, textColor = palette.Selected, palette.SelectedText
	} else if disabled {
		textColor = palette.Disabled
	}
	fill(dis.HDC, &dis.Rect, bg)
	procSetBackgroundMode.Call(dis.HDC, transparent)
	font, _, _ := procGetStockObject.Call(defaultGUIFont)
	procSelectObject.Call(dis.HDC, font)

	pad := scaleForDPI(10, entry.DPI)
	if item.Header {
		left := rect{dis.Rect.Left + pad, dis.Rect.Top, dis.Rect.Right - pad, dis.Rect.Bottom}
		drawLabel(dis.HDC, item.Label, &left, palette.Secondary, dtSingleLine|dtVCenter|dtNoPrefix|dtEndEllipsis)
		if item.Secondary != "" {
			right := left
			drawLabel(dis.HDC, item.Secondary, &right, palette.Success, dtSingleLine|dtVCenter|dtNoPrefix|dtRight)
		}
		return
	}
	iconSize := scaleForDPI(16, entry.DPI)
	iconRect := rect{
		Left:   dis.Rect.Left + pad,
		Top:    dis.Rect.Top + (dis.Rect.Bottom-dis.Rect.Top-iconSize)/2,
		Right:  dis.Rect.Left + pad + iconSize,
		Bottom: dis.Rect.Top + (dis.Rect.Bottom-dis.Rect.Top+iconSize)/2,
	}
	drawMenuIcon(dis.HDC, item.Icon, iconRect, item.Checked, palette, selected)
	textLeft := iconRect.Right + scaleForDPI(9, entry.DPI)
	labelRect := rect{textLeft, dis.Rect.Top, dis.Rect.Right - pad, dis.Rect.Bottom}
	secondaryRect := labelRect
	if item.Secondary != "" {
		labelRect.Right -= scaleForDPI(92, entry.DPI)
	}
	secondaryColor := palette.Secondary
	if selected {
		secondaryColor = palette.SelectedText
	}
	drawLabel(dis.HDC, item.Label, &labelRect, textColor, dtSingleLine|dtVCenter|dtNoPrefix|dtEndEllipsis)
	if item.Secondary != "" {
		drawLabel(dis.HDC, item.Secondary, &secondaryRect, secondaryColor, dtSingleLine|dtVCenter|dtNoPrefix|dtRight)
	}
}

// drawMenuIcon draws a small glyph for one menu row. All geometry is derived
// from r's own width/height (already DPI-scaled by the caller) rather than
// fixed pixel offsets, so icons stay proportional at any display scale.
func drawMenuIcon(hdc uintptr, kind string, r rect, checked bool, p menuPalette, selected bool) {
	w := r.Right - r.Left
	h := r.Bottom - r.Top
	color := p.Secondary
	if selected {
		color = p.SelectedText
	}
	bg := p.Background
	if selected {
		bg = p.Selected
	}
	switch kind {
	case "open":
		// A window glyph (frame + title bar) for "open the app".
		setPenBrush(hdc, color, bg)
		procRoundRect.Call(hdc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), uintptr(w/3), uintptr(w/3))
		setPenBrush(hdc, color, color)
		procRectangle.Call(hdc, uintptr(r.Left+1), uintptr(r.Top+1), uintptr(r.Right-1), uintptr(r.Top+h*3/8))

	case "drive-mounted", "drive-mounting", "drive-error", "drive-off":
		// Shape, not just color, carries the state so it reads at a glance:
		// a solid disc is mounted, a plain ring is stopped, a ring with an
		// inner dot is connecting, and a solid disc with a mark is an error.
		state := p.Secondary
		switch kind {
		case "drive-mounted":
			state = p.Success
		case "drive-mounting":
			state = p.Warning
		case "drive-error":
			state = p.Error
		}
		switch kind {
		case "drive-off":
			setPenBrush(hdc, state, bg)
			procEllipse.Call(hdc, uintptr(r.Left+1), uintptr(r.Top+1), uintptr(r.Right-1), uintptr(r.Bottom-1))
		case "drive-mounting":
			setPenBrush(hdc, state, bg)
			procEllipse.Call(hdc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
			inset := w / 4
			setPenBrush(hdc, state, state)
			procEllipse.Call(hdc, uintptr(r.Left+inset), uintptr(r.Top+inset), uintptr(r.Right-inset), uintptr(r.Bottom-inset))
		case "drive-error":
			setPenBrush(hdc, state, state)
			procEllipse.Call(hdc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
			mark := rgb(255, 255, 255)
			inset := w/4 + 1
			drawLine(hdc, r.Left+inset, r.Top+inset, r.Right-inset, r.Bottom-inset, mark)
			drawLine(hdc, r.Right-inset, r.Top+inset, r.Left+inset, r.Bottom-inset, mark)
		default: // drive-mounted
			setPenBrush(hdc, state, state)
			procEllipse.Call(hdc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
		}

	case "startup":
		// A toggle switch: a filled pill with the knob on the right when on,
		// an outlined pill with the knob on the left when off.
		pillTop := r.Top + h/4
		pillBottom := r.Bottom - h/4
		knob := pillBottom - pillTop
		radius := uintptr(knob)
		if checked {
			setPenBrush(hdc, p.Success, p.Success)
			procRoundRect.Call(hdc, uintptr(r.Left), uintptr(pillTop), uintptr(r.Right), uintptr(pillBottom), radius, radius)
			setPenBrush(hdc, p.Background, p.Background)
			procEllipse.Call(hdc, uintptr(r.Right-knob), uintptr(pillTop), uintptr(r.Right), uintptr(pillBottom))
		} else {
			setPenBrush(hdc, color, bg)
			procRoundRect.Call(hdc, uintptr(r.Left), uintptr(pillTop), uintptr(r.Right), uintptr(pillBottom), radius, radius)
			setPenBrush(hdc, color, color)
			procEllipse.Call(hdc, uintptr(r.Left), uintptr(pillTop), uintptr(r.Left+knob), uintptr(pillBottom))
		}

	case "logs":
		// A document glyph with a couple of text lines.
		setPenBrush(hdc, color, bg)
		procRoundRect.Call(hdc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), 2, 2)
		for i := int32(1); i <= 2; i++ {
			y := r.Top + h*i/3
			drawLine(hdc, r.Left+w/5, y, r.Right-w/5, y, color)
		}

	case "quit":
		// A power glyph: a ring with a gap at the top and a stem through it.
		setPenBrush(hdc, color, bg)
		procEllipse.Call(hdc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
		midX := (r.Left + r.Right) / 2
		notchHalf := w / 6
		if notchHalf < 1 {
			notchHalf = 1
		}
		setPenBrush(hdc, bg, bg)
		procRectangle.Call(hdc, uintptr(midX-notchHalf), uintptr(r.Top), uintptr(midX+notchHalf), uintptr(r.Top+h/3))
		drawLine(hdc, midX, r.Top-1, midX, r.Top+h/2, color)
	}
}

func currentMenuPalette() menuPalette {
	if highContrastEnabled() {
		return menuPalette{
			Background: sysColor(4), Text: sysColor(7), Secondary: sysColor(17), Disabled: sysColor(17),
			Selected: sysColor(13), SelectedText: sysColor(14), Divider: sysColor(17),
			Accent: sysColor(13), Success: sysColor(13), Warning: sysColor(13), Error: sysColor(13),
		}
	}
	if systemUsesDarkApps() {
		return menuPalette{
			Background: rgb(32, 32, 32), Text: rgb(244, 244, 244), Secondary: rgb(174, 174, 174), Disabled: rgb(112, 112, 112),
			Selected: rgb(58, 58, 58), SelectedText: rgb(255, 255, 255), Divider: rgb(70, 70, 70),
			Accent: rgb(58, 150, 255), Success: rgb(67, 190, 105), Warning: rgb(240, 177, 55), Error: rgb(240, 87, 87),
		}
	}
	return menuPalette{
		Background: rgb(250, 250, 250), Text: rgb(30, 30, 30), Secondary: rgb(100, 100, 100), Disabled: rgb(155, 155, 155),
		Selected: rgb(225, 238, 252), SelectedText: rgb(15, 45, 75), Divider: rgb(220, 220, 220),
		Accent: rgb(0, 103, 192), Success: rgb(22, 145, 68), Warning: rgb(190, 116, 0), Error: rgb(196, 43, 43),
	}
}

func systemUsesDarkApps() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	value, _, err := key.GetIntegerValue("AppsUseLightTheme")
	return err == nil && value == 0
}

func highContrastEnabled() bool {
	value := highContrast{Size: uint32(unsafe.Sizeof(highContrast{}))}
	ok, _, _ := procSystemParameters.Call(spiGetHighContrast, uintptr(value.Size), uintptr(unsafe.Pointer(&value)), 0)
	return ok != 0 && value.Flags&hcfHighContrastOn != 0
}

func fill(hdc uintptr, r *rect, color uint32) {
	brush, _, _ := procCreateSolidBrush.Call(uintptr(color))
	if brush == 0 {
		return
	}
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(r)), brush)
	procDeleteObject.Call(brush)
}

func drawLabel(hdc uintptr, value string, r *rect, color uint32, flags uint32) {
	text, err := syscall.UTF16FromString(value)
	if err != nil {
		return
	}
	procSetTextColor.Call(hdc, uintptr(color))
	procDrawText.Call(hdc, uintptr(unsafe.Pointer(&text[0])), ^uintptr(0), uintptr(unsafe.Pointer(r)), uintptr(flags))
}

func setPenBrush(hdc uintptr, pen, brush uint32) {
	penObject, _, _ := procGetStockObject.Call(dcPen)
	brushObject, _, _ := procGetStockObject.Call(dcBrush)
	procSelectObject.Call(hdc, penObject)
	procSelectObject.Call(hdc, brushObject)
	procSetDCPenColor.Call(hdc, uintptr(pen))
	procSetDCBrushColor.Call(hdc, uintptr(brush))
}

func drawLine(hdc uintptr, x1, y1, x2, y2 int32, color uint32) {
	penObject, _, _ := procGetStockObject.Call(dcPen)
	procSelectObject.Call(hdc, penObject)
	procSetDCPenColor.Call(hdc, uintptr(color))
	procMoveTo.Call(hdc, uintptr(x1), uintptr(y1), 0)
	procLineTo.Call(hdc, uintptr(x2), uintptr(y2))
}

func scaleForDPI(value int32, dpi uint32) int32 {
	return int32(int64(value) * int64(dpi) / 96)
}

func rgb(r, g, b uint8) uint32 { return uint32(r) | uint32(g)<<8 | uint32(b)<<16 }

func sysColor(index uintptr) uint32 {
	value, _, _ := procGetSysColor.Call(index)
	return uint32(value)
}
