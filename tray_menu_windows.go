//go:build windows

package main

import (
	"encoding/binary"
	"log"
	"math"
	"os"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"unsafe"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
)

const (
	wmAppShowPopup = 0x8001 // WM_APP + 1
	wmAppQuitPopup = 0x8002 // WM_APP + 2

	popupClassName = "MeshLauncherTrayPopupWindow"

	// Dimensões lógicas em 96 DPI.
	popupWidthDip        int32 = 272
	popupPadXDip         int32 = 8
	popupPadYDip         int32 = 8
	popupHeaderHDip      int32 = 60
	popupItemHDip        int32 = 38
	popupSepHDip         int32 = 9
	popupItemRadiusDip   int32 = 7
	popupBadgeRadiusDip  int32 = 5
	popupIconBoxDip      int32 = 24
	popupGlyphSizeDip    int32 = 15

	// Paleta (Win32 COLORREF = 0x00BBGGRR).
	clrBg           uint32 = 0x001A1311 // #11131A
	clrHeaderBg     uint32 = 0x00231916 // #161923
	clrBorder       uint32 = 0x00382B26 // #262B38
	clrDivider      uint32 = 0x00362823 // #232836
	clrHoverBg      uint32 = 0x0032221D // #1D2232
	clrDangerHover  uint32 = 0x001B152B // #2B151B
	clrBadgeBg      uint32 = 0x0035221E // #1E2235
	clrCountBg      uint32 = 0x003B2721 // #21273B
	clrTextPrimary  uint32 = 0x00F6F4F3 // #F3F4F6
	clrTextMuted    uint32 = 0x00A7938B // #8B93A7
	clrTextHint     uint32 = 0x0087736B // #6B7387
	clrTextDisabled uint32 = 0x0066524B // #4B5266
	clrAccentText   uint32 = 0x00FCA581 // #81A5FC / índigo claro
	clrAccentSoft   uint32 = 0x00FC8E81 // #818EFC
	clrStatusPlay   uint32 = 0x005EC522 // #22C55E
	clrStatusDown   uint32 = 0x00F8CF81 // #81CFF8 / azul-índigo
	clrStatusPause  uint32 = 0x000B9EF5 // #F59E0B
	clrStatusIdle   uint32 = 0x008B7464 // #64748B
	clrDanger       uint32 = 0x007171F8 // #F87171
	clrDangerSoft   uint32 = 0x007373E5 // #E57373
)

var (
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modGdi32    = windows.NewLazySystemDLL("gdi32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	modDwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	procGetModuleHandleW        = modKernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW        = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW         = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW          = modUser32.NewProc("DefWindowProcW")
	procDestroyWindow           = modUser32.NewProc("DestroyWindow")
	procShowWindow              = modUser32.NewProc("ShowWindow")
	procSetWindowPos            = modUser32.NewProc("SetWindowPos")
	procSetForegroundWindow     = modUser32.NewProc("SetForegroundWindow")
	procAllowSetForegroundWin   = modUser32.NewProc("AllowSetForegroundWindow")
	procGetCursorPos            = modUser32.NewProc("GetCursorPos")
	procMonitorFromPoint        = modUser32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW         = modUser32.NewProc("GetMonitorInfoW")
	procBeginPaint              = modUser32.NewProc("BeginPaint")
	procEndPaint                = modUser32.NewProc("EndPaint")
	procInvalidateRect          = modUser32.NewProc("InvalidateRect")
	procFillRect                = modUser32.NewProc("FillRect")
	procDrawTextW               = modUser32.NewProc("DrawTextW")
	procDrawIconEx              = modUser32.NewProc("DrawIconEx")
	procCreateIconFromResEx     = modUser32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon             = modUser32.NewProc("DestroyIcon")
	procLoadCursorW             = modUser32.NewProc("LoadCursorW")
	procSetCursor               = modUser32.NewProc("SetCursor")
	procTrackMouseEvent         = modUser32.NewProc("TrackMouseEvent")
	procGetMessageW             = modUser32.NewProc("GetMessageW")
	procTranslateMessage        = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW        = modUser32.NewProc("DispatchMessageW")
	procPostMessageW            = modUser32.NewProc("PostMessageW")
	procPostQuitMessage         = modUser32.NewProc("PostQuitMessage")
	procGetDpiForWindow         = modUser32.NewProc("GetDpiForWindow")
	procDwmSetWindowAttribute   = modDwmapi.NewProc("DwmSetWindowAttribute")
	procCreateCompatibleDC      = modGdi32.NewProc("CreateCompatibleDC")
	procDeleteDC                = modGdi32.NewProc("DeleteDC")
	procCreateCompatibleBitmap  = modGdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject            = modGdi32.NewProc("SelectObject")
	procDeleteObject            = modGdi32.NewProc("DeleteObject")
	procGetStockObject          = modGdi32.NewProc("GetStockObject")
	procBitBlt                  = modGdi32.NewProc("BitBlt")
	procCreateSolidBrush        = modGdi32.NewProc("CreateSolidBrush")
	procCreatePen               = modGdi32.NewProc("CreatePen")
	procCreateFontW             = modGdi32.NewProc("CreateFontW")
	procSetBkMode               = modGdi32.NewProc("SetBkMode")
	procSetTextColor            = modGdi32.NewProc("SetTextColor")
	procRoundRect               = modGdi32.NewProc("RoundRect")
	procEllipse                 = modGdi32.NewProc("Ellipse")
	procPolygon                 = modGdi32.NewProc("Polygon")
	procMoveToEx                = modGdi32.NewProc("MoveToEx")
	procLineTo                  = modGdi32.NewProc("LineTo")
	procArc                     = modGdi32.NewProc("Arc")
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type winPoint struct {
	X int32
	Y int32
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type monitorInfo struct {
	cbSize    uint32
	rcMonitor winRect
	rcWork    winRect
	dwFlags   uint32
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     winRect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      winPoint
}

type trackMouseEvent struct {
	cbSize      uint32
	dwFlags     uint32
	hwndTrack   uintptr
	dwHoverTime uint32
}

type trayItemAction int

const (
	actionOpen trayItemAction = iota
	actionPauseAll
	actionResumeAll
	actionQuit
)

type trayPopupItem struct {
	action  trayItemAction
	label   string
	hint    string
	badge   string
	enabled bool
	danger  bool
	rect    winRect
}

type winTrayPopup struct {
	mu            sync.Mutex
	app           *App
	hwnd          uintptr
	hInstance     uintptr
	hIcon         uintptr
	cursorArrow   uintptr
	cursorHand    uintptr
	ready         chan struct{}
	closed        bool
	status        trayStatus
	items         []trayPopupItem
	hoverIdx      int
	selectedIdx   int
	trackingMouse bool
	dpi           int32
}

var (
	winPopupMu sync.Mutex
	winPopup   *winTrayPopup
)

func initPlatformTray(app *App, dbl *doubleClickDetector) {
	popup := newWinTrayPopup(app)

	winPopupMu.Lock()
	winPopup = popup
	winPopupMu.Unlock()

	systray.SetOnTapped(func() {
		if dbl != nil && dbl.Tap() {
			go app.showFromTray()
		}
	})
	systray.SetOnSecondaryTapped(func() {
		go popup.requestShow()
	})
}

func closePlatformTray() {
	winPopupMu.Lock()
	popup := winPopup
	winPopup = nil
	winPopupMu.Unlock()

	if popup != nil {
		popup.close()
	}
}

func newWinTrayPopup(app *App) *winTrayPopup {
	p := &winTrayPopup{
		app:         app,
		ready:       make(chan struct{}),
		hoverIdx:    -1,
		selectedIdx: -1,
		dpi:         96,
	}
	go p.runMessageLoop()
	return p
}

func (p *winTrayPopup) close() {
	<-p.ready
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	hwnd := p.hwnd
	p.mu.Unlock()

	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmAppQuitPopup, 0, 0)
	}
}

func (p *winTrayPopup) requestShow() {
	<-p.ready

	status := trayStatus{Version: formattedLauncherVersion()}
	if p.app != nil {
		status = p.app.buildTrayStatus()
	}

	p.mu.Lock()
	if p.closed || p.hwnd == 0 {
		p.mu.Unlock()
		return
	}
	p.status = status
	p.hoverIdx = -1
	p.selectedIdx = -1
	p.rebuildItemsLocked()
	hwnd := p.hwnd
	p.mu.Unlock()

	// Autoriza nosso próprio processo a assumir foco ao exibir o menu da bandeja.
	_, _, _ = procAllowSetForegroundWin.Call(uintptr(os.Getpid()))
	procPostMessageW.Call(hwnd, wmAppShowPopup, 0, 0)
}

func (p *winTrayPopup) rebuildItemsLocked() {
	pauseBadge := ""
	if p.status.ActiveDownloads > 0 {
		pauseBadge = strconv.Itoa(p.status.ActiveDownloads)
	}
	resumeBadge := ""
	if p.status.PausedDownloads > 0 {
		resumeBadge = strconv.Itoa(p.status.PausedDownloads)
	}

	p.items = []trayPopupItem{
		{
			action:  actionOpen,
			label:   "Abrir Mesh",
			hint:    "2× clique",
			enabled: true,
		},
		{
			action:  actionPauseAll,
			label:   "Pausar downloads",
			badge:   pauseBadge,
			enabled: p.status.ActiveDownloads > 0,
		},
		{
			action:  actionResumeAll,
			label:   "Retomar downloads",
			badge:   resumeBadge,
			enabled: p.status.PausedDownloads > 0,
		},
		{
			action:  actionQuit,
			label:   "Sair do Mesh",
			enabled: true,
			danger:  true,
		},
	}
}

func (p *winTrayPopup) runMessageLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const (
		wsPopup        = 0x80000000
		wsClipSiblings = 0x04000000
		wsExToolWindow = 0x00000080
		wsExTopmost    = 0x00000008
		idcArrow       = 32512
		idcHand        = 32649
	)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	arrow, _, _ := procLoadCursorW.Call(0, idcArrow)
	hand, _, _ := procLoadCursorW.Call(0, idcHand)

	className, _ := windows.UTF16PtrFromString(popupClassName)
	wndProcCb := syscall.NewCallback(p.wndProc)

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		style:         0x0003, // CS_VREDRAW | CS_HREDRAW
		lpfnWndProc:   wndProcCb,
		hInstance:     hInst,
		hCursor:       arrow,
		lpszClassName: className,
	}
	atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		log.Printf("mesh-launcher: RegisterClassExW do menu da bandeja falhou: %v", err)
		close(p.ready)
		return
	}

	titlePtr, _ := windows.UTF16PtrFromString("Mesh Tray Menu")
	hwnd, _, err := procCreateWindowExW.Call(
		wsExToolWindow|wsExTopmost,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(titlePtr)),
		wsPopup|wsClipSiblings,
		0, 0, uintptr(popupWidthDip), 240,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		log.Printf("mesh-launcher: CreateWindowExW do menu da bandeja falhou: %v", err)
		close(p.ready)
		return
	}

	applyDwmPopupStyle(hwnd)

	dpi := queryWindowDPI(hwnd)
	hIcon := loadTrayPopupIcon(trayIconBytes, scaleDip(popupIconBoxDip, dpi))

	p.mu.Lock()
	p.hwnd = hwnd
	p.hInstance = hInst
	p.hIcon = hIcon
	p.cursorArrow = arrow
	p.cursorHand = hand
	p.dpi = dpi
	p.rebuildItemsLocked()
	p.mu.Unlock()

	close(p.ready)

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	p.mu.Lock()
	iconToFree := p.hIcon
	p.hIcon = 0
	p.hwnd = 0
	p.mu.Unlock()

	if iconToFree != 0 {
		procDestroyIcon.Call(iconToFree)
	}
}

func (p *winTrayPopup) wndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	const (
		wmDestroy     = 0x0002
		wmPaint       = 0x000F
		wmClose       = 0x0010
		wmEraseBkgnd  = 0x0014
		wmActivate    = 0x0006
		wmSetCursor   = 0x0020
		wmDpiChanged  = 0x02E0
		wmKeyDown     = 0x0100
		wmMouseMove   = 0x0200
		wmLButtonUp   = 0x0202
		wmMouseLeave  = 0x02A3
		waInactive    = 0
		swHide        = 0
		vkReturn      = 0x0D
		vkEscape      = 0x1B
		vkUp          = 0x26
		vkDown        = 0x28
	)

	switch msg {
	case wmEraseBkgnd:
		return 1

	case wmAppShowPopup:
		p.showAtCursor(hwnd)
		return 0

	case wmAppQuitPopup, wmClose:
		procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0

	case wmActivate:
		if uint16(wParam&0xffff) == waInactive {
			p.hidePopup(hwnd)
		}
		return 0

	case wmDpiChanged:
		newDpi := int32(uint16(wParam & 0xffff))
		if newDpi >= 96 {
			p.mu.Lock()
			p.dpi = newDpi
			oldIcon := p.hIcon
			p.hIcon = loadTrayPopupIcon(trayIconBytes, scaleDip(popupIconBoxDip, newDpi))
			p.mu.Unlock()
			if oldIcon != 0 {
				procDestroyIcon.Call(oldIcon)
			}
			procInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0

	case wmMouseMove:
		x := int32(int16(uint16(lParam & 0xffff)))
		y := int32(int16(uint16(lParam >> 16)))
		p.handleMouseMove(hwnd, x, y)
		return 0

	case wmMouseLeave:
		p.mu.Lock()
		p.trackingMouse = false
		changed := p.hoverIdx != -1
		p.hoverIdx = -1
		p.mu.Unlock()
		if changed {
			procInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0

	case wmSetCursor:
		p.mu.Lock()
		idx := p.hoverIdx
		hand := p.cursorHand
		arrow := p.cursorArrow
		isEnabled := idx >= 0 && idx < len(p.items) && p.items[idx].enabled
		p.mu.Unlock()
		if isEnabled && hand != 0 {
			procSetCursor.Call(hand)
			return 1
		}
		if arrow != 0 {
			procSetCursor.Call(arrow)
			return 1
		}

	case wmLButtonUp:
		x := int32(int16(uint16(lParam & 0xffff)))
		y := int32(int16(uint16(lParam >> 16)))
		p.handleClick(hwnd, x, y)
		return 0

	case wmKeyDown:
		switch wParam {
		case vkEscape:
			p.hidePopup(hwnd)
			return 0
		case vkDown:
			p.moveSelection(hwnd, 1)
			return 0
		case vkUp:
			p.moveSelection(hwnd, -1)
			return 0
		case vkReturn:
			p.triggerSelected(hwnd)
			return 0
		}

	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			p.paint(hwnd, hdc)
			procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

func (p *winTrayPopup) showAtCursor(hwnd uintptr) {
	const (
		hwndTopmost      = ^uintptr(0) // HWND_TOPMOST (-1)
		swpShowWindow    = 0x0040
		monitorDefaultNr = 0x00000002
	)

	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))

	// Empacota POINT em uint64 (x no low dword, y no high dword) na ABI amd64/arm64.
	packedPt := uintptr(uint32(pt.X)) | (uintptr(uint32(pt.Y)) << 32)
	hMon, _, _ := procMonitorFromPoint.Call(packedPt, monitorDefaultNr)

	mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	if hMon != 0 {
		procGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi)))
	} else {
		mi.rcWork = winRect{Left: 0, Top: 0, Right: 1920, Bottom: 1040}
	}

	dpi := queryWindowDPI(hwnd)
	p.mu.Lock()
	if dpi != p.dpi {
		p.dpi = dpi
		oldIcon := p.hIcon
		p.hIcon = loadTrayPopupIcon(trayIconBytes, scaleDip(popupIconBoxDip, dpi))
		if oldIcon != 0 {
			procDestroyIcon.Call(oldIcon)
		}
	}
	w, h := p.layoutMetricsLocked(dpi)
	p.trackingMouse = false
	p.mu.Unlock()

	x, y := computePopupRect(
		pt.X, pt.Y, w, h,
		mi.rcWork.Left, mi.rcWork.Top, mi.rcWork.Right, mi.rcWork.Bottom,
	)

	procSetWindowPos.Call(
		hwnd,
		hwndTopmost,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		swpShowWindow,
	)
	procSetForegroundWindow.Call(hwnd)
	procInvalidateRect.Call(hwnd, 0, 0)
}

func (p *winTrayPopup) hidePopup(hwnd uintptr) {
	const swHide = 0
	p.mu.Lock()
	p.hoverIdx = -1
	p.selectedIdx = -1
	p.trackingMouse = false
	p.mu.Unlock()
	procShowWindow.Call(hwnd, swHide)
}

func (p *winTrayPopup) handleMouseMove(hwnd uintptr, x, y int32) {
	const tmeLeave = 0x00000002

	p.mu.Lock()
	needTrack := !p.trackingMouse
	if needTrack {
		p.trackingMouse = true
	}
	hit := p.hitTestLocked(x, y)
	changed := p.hoverIdx != hit
	p.hoverIdx = hit
	if hit >= 0 {
		p.selectedIdx = hit
	}
	p.mu.Unlock()

	if needTrack {
		tme := trackMouseEvent{
			cbSize:    uint32(unsafe.Sizeof(trackMouseEvent{})),
			dwFlags:   tmeLeave,
			hwndTrack: hwnd,
		}
		procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
	}
	if changed {
		procInvalidateRect.Call(hwnd, 0, 0)
	}
}

func (p *winTrayPopup) handleClick(hwnd uintptr, x, y int32) {
	p.mu.Lock()
	hit := p.hitTestLocked(x, y)
	var chosen *trayPopupItem
	if hit >= 0 && hit < len(p.items) && p.items[hit].enabled {
		item := p.items[hit]
		chosen = &item
	}
	p.mu.Unlock()

	if chosen == nil {
		return
	}
	p.hidePopup(hwnd)
	p.runAction(chosen.action)
}

func (p *winTrayPopup) moveSelection(hwnd uintptr, delta int) {
	p.mu.Lock()
	n := len(p.items)
	if n == 0 {
		p.mu.Unlock()
		return
	}
	cur := p.selectedIdx
	if cur < 0 || cur >= n {
		if delta > 0 {
			cur = -1
		} else {
			cur = n
		}
	}
	next := -1
	for step := 1; step <= n; step++ {
		idx := (cur + delta*step + n*2) % n
		if p.items[idx].enabled {
			next = idx
			break
		}
	}
	if next != -1 {
		p.selectedIdx = next
		p.hoverIdx = next
	}
	p.mu.Unlock()

	if next != -1 {
		procInvalidateRect.Call(hwnd, 0, 0)
	}
}

func (p *winTrayPopup) triggerSelected(hwnd uintptr) {
	p.mu.Lock()
	idx := p.selectedIdx
	if idx < 0 || idx >= len(p.items) || !p.items[idx].enabled {
		idx = p.hoverIdx
	}
	var chosen *trayPopupItem
	if idx >= 0 && idx < len(p.items) && p.items[idx].enabled {
		item := p.items[idx]
		chosen = &item
	}
	p.mu.Unlock()

	if chosen == nil {
		return
	}
	p.hidePopup(hwnd)
	p.runAction(chosen.action)
}

func (p *winTrayPopup) runAction(act trayItemAction) {
	if p.app == nil {
		return
	}
	switch act {
	case actionOpen:
		go p.app.showFromTray()
	case actionPauseAll:
		go func() { _ = p.app.PauseAllDownloads() }()
	case actionResumeAll:
		go func() { _ = p.app.ResumeAllDownloads() }()
	case actionQuit:
		go p.app.QuitApp()
	}
}

func (p *winTrayPopup) hitTestLocked(x, y int32) int {
	for i, it := range p.items {
		if x >= it.rect.Left && x < it.rect.Right && y >= it.rect.Top && y < it.rect.Bottom {
			return i
		}
	}
	return -1
}

// layoutMetricsLocked calcula dimensões do popup em pixels e preenche os
// retângulos clicáveis de cada item.
func (p *winTrayPopup) layoutMetricsLocked(dpi int32) (width, height int32) {
	width = scaleDip(popupWidthDip, dpi)
	padX := scaleDip(popupPadXDip, dpi)
	padY := scaleDip(popupPadYDip, dpi)
	headerH := scaleDip(popupHeaderHDip, dpi)
	itemH := scaleDip(popupItemHDip, dpi)
	sepH := scaleDip(popupSepHDip, dpi)

	y := headerH + padY
	for i := range p.items {
		if i == len(p.items)-1 {
			y += sepH
		}
		p.items[i].rect = winRect{
			Left:   padX,
			Top:    y,
			Right:  width - padX,
			Bottom: y + itemH,
		}
		y += itemH
	}
	height = y + padY
	return width, height
}

func (p *winTrayPopup) paint(hwnd, hdc uintptr) {
	const (
		transparentBk = 1
		nullPen       = 8
		srccopy       = 0x00CC0020
	)

	p.mu.Lock()
	dpi := p.dpi
	status := p.status
	hoverIdx := p.hoverIdx
	selectedIdx := p.selectedIdx
	hIcon := p.hIcon
	w, h := p.layoutMetricsLocked(dpi)
	items := make([]trayPopupItem, len(p.items))
	copy(items, p.items)
	p.mu.Unlock()

	memDC, _, _ := procCreateCompatibleDC.Call(hdc)
	if memDC == 0 {
		return
	}
	defer procDeleteDC.Call(memDC)

	bmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	if bmp == 0 {
		return
	}
	defer procDeleteObject.Call(bmp)

	oldBmp, _, _ := procSelectObject.Call(memDC, bmp)
	defer procSelectObject.Call(memDC, oldBmp)

	procSetBkMode.Call(memDC, transparentBk)
	nullPenObj, _, _ := procGetStockObject.Call(nullPen)

	// Fundo principal + faixa do cabeçalho.
	fillSolidRect(memDC, winRect{0, 0, w, h}, clrBg)
	headerH := scaleDip(popupHeaderHDip, dpi)
	fillSolidRect(memDC, winRect{0, 0, w, headerH}, clrHeaderBg)
	fillSolidRect(memDC, winRect{0, headerH - 1, w, headerH}, clrDivider)

	// Fontes em Segoe UI escaladas por DPI.
	fontTitle := createSegoeFont(dpi, 13, 600)
	defer procDeleteObject.Call(fontTitle)
	fontBody := createSegoeFont(dpi, 13, 500)
	defer procDeleteObject.Call(fontBody)
	fontSmall := createSegoeFont(dpi, 11, 500)
	defer procDeleteObject.Call(fontSmall)
	fontTiny := createSegoeFont(dpi, 10, 600)
	defer procDeleteObject.Call(fontTiny)

	// --- Cabeçalho: ícone, título, badge de versão e status ao vivo ---
	padH := scaleDip(14, dpi)
	iconSize := scaleDip(popupIconBoxDip, dpi)
	iconX := padH
	iconY := (headerH - iconSize) / 2
	if hIcon != 0 {
		procDrawIconEx.Call(memDC, uintptr(iconX), uintptr(iconY), hIcon, uintptr(iconSize), uintptr(iconSize), 0, 0, 0x0003)
	} else {
		fillRoundedRect(memDC, nullPenObj, winRect{iconX, iconY, iconX + iconSize, iconY + iconSize}, scaleDip(6, dpi), clrAccentSoft)
	}

	textLeft := iconX + iconSize + scaleDip(10, dpi)

	// Pill da versão no canto superior direito.
	verText := status.Version
	if verText == "" {
		verText = formattedLauncherVersion()
	}
	badgeW := scaleDip(int32(len(verText)*6+14), dpi)
	if badgeW < scaleDip(46, dpi) {
		badgeW = scaleDip(46, dpi)
	}
	badgeH := scaleDip(18, dpi)
	badgeR := winRect{
		Left:   w - padH - badgeW,
		Top:    scaleDip(11, dpi),
		Right:  w - padH,
		Bottom: scaleDip(11, dpi) + badgeH,
	}
	fillRoundedRect(memDC, nullPenObj, badgeR, scaleDip(popupBadgeRadiusDip, dpi), clrBadgeBg)
	drawAlignedText(memDC, fontTiny, clrAccentText, verText, badgeR, dtCenter|dtVCenter|dtSingleLine)

	titleRect := winRect{
		Left:   textLeft,
		Top:    scaleDip(10, dpi),
		Right:  badgeR.Left - scaleDip(6, dpi),
		Bottom: scaleDip(30, dpi),
	}
	drawAlignedText(memDC, fontTitle, clrTextPrimary, "Mesh Launcher", titleRect, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

	statusStr, statusKind := formatTrayStatus(status)
	dotClr := clrStatusIdle
	switch statusKind {
	case trayStatusPlaying:
		dotClr = clrStatusPlay
	case trayStatusDownloading:
		dotClr = clrStatusDown
	case trayStatusPaused:
		dotClr = clrStatusPause
	}
	dotSize := scaleDip(7, dpi)
	dotY := scaleDip(38, dpi)
	fillCircle(memDC, nullPenObj, textLeft, dotY, dotSize, dotClr)

	statusRect := winRect{
		Left:   textLeft + dotSize + scaleDip(6, dpi),
		Top:    scaleDip(32, dpi),
		Right:  w - padH,
		Bottom: scaleDip(50, dpi),
	}
	drawAlignedText(memDC, fontSmall, clrTextMuted, statusStr, statusRect, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)

	// --- Itens do menu ---
	itemRadius := scaleDip(popupItemRadiusDip, dpi)
	glyphSize := scaleDip(popupGlyphSizeDip, dpi)
	sepH := scaleDip(popupSepHDip, dpi)

	for i, it := range items {
		if i == len(items)-1 {
			divY := it.rect.Top - sepH/2
			fillSolidRect(memDC, winRect{scaleDip(12, dpi), divY, w - scaleDip(12, dpi), divY + 1}, clrDivider)
		}

		active := it.enabled && (i == hoverIdx || i == selectedIdx)
		if active {
			bg := clrHoverBg
			if it.danger {
				bg = clrDangerHover
			}
			fillRoundedRect(memDC, nullPenObj, it.rect, itemRadius, bg)
		}

		fg := clrTextPrimary
		iconClr := clrTextMuted
		if !it.enabled {
			fg = clrTextDisabled
			iconClr = clrTextDisabled
		} else if it.danger {
			fg = clrDangerSoft
			iconClr = clrDangerSoft
			if active {
				fg = clrDanger
				iconClr = clrDanger
			}
		} else if active {
			iconClr = clrAccentText
		}

		gx := it.rect.Left + scaleDip(10, dpi)
		gy := it.rect.Top + ((it.rect.Bottom-it.rect.Top)-glyphSize)/2
		drawMenuGlyph(memDC, it.action, gx, gy, glyphSize, iconClr, dpi)

		rightEdge := it.rect.Right - scaleDip(10, dpi)
		if it.badge != "" && it.enabled {
			cw := scaleDip(22, dpi)
			if len(it.badge) > 1 {
				cw = scaleDip(28, dpi)
			}
			ch := scaleDip(18, dpi)
			cy := it.rect.Top + ((it.rect.Bottom-it.rect.Top)-ch)/2
			cr := winRect{rightEdge - cw, cy, rightEdge, cy + ch}
			fillRoundedRect(memDC, nullPenObj, cr, scaleDip(5, dpi), clrCountBg)
			drawAlignedText(memDC, fontTiny, clrAccentText, it.badge, cr, dtCenter|dtVCenter|dtSingleLine)
			rightEdge = cr.Left - scaleDip(8, dpi)
		} else if it.hint != "" {
			hw := scaleDip(54, dpi)
			hr := winRect{rightEdge - hw, it.rect.Top, rightEdge, it.rect.Bottom}
			drawAlignedText(memDC, fontTiny, clrTextHint, it.hint, hr, dtRight|dtVCenter|dtSingleLine)
			rightEdge = hr.Left - scaleDip(6, dpi)
		}

		lblRect := winRect{
			Left:   gx + glyphSize + scaleDip(10, dpi),
			Top:    it.rect.Top,
			Right:  rightEdge,
			Bottom: it.rect.Bottom,
		}
		drawAlignedText(memDC, fontBody, fg, it.label, lblRect, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis)
	}

	// Borda sutil 1px caso o sistema não aplique DWM_BORDER_COLOR (ex.: Windows 10).
	drawRectOutline(memDC, winRect{0, 0, w, h}, clrBorder)

	procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), memDC, 0, 0, srccopy)
}

const (
	dtLeft        = 0x00000000
	dtCenter      = 0x00000001
	dtRight       = 0x00000002
	dtVCenter     = 0x00000004
	dtSingleLine  = 0x00000020
	dtEndEllipsis = 0x00008000
)

func createSegoeFont(dpi, pxHeight, weight int32) uintptr {
	scaledH := -scaleDip(pxHeight, dpi)
	face, _ := windows.UTF16PtrFromString("Segoe UI")
	// nHeight, nWidth, nEscapement, nOrientation, fnWeight, fdwItalic, fdwUnderline,
	// fdwStrikeOut, fdwCharSet, fdwOutputPrecision, fdwClipPrecision, fdwQuality, fdwPitchAndFamily, lpszFace
	hFont, _, _ := procCreateFontW.Call(
		uintptr(scaledH), 0, 0, 0, uintptr(weight),
		0, 0, 0,
		1, // DEFAULT_CHARSET
		0, 0,
		5, // CLEARTYPE_QUALITY
		0,
		uintptr(unsafe.Pointer(face)),
	)
	return hFont
}

func drawAlignedText(hdc, hFont uintptr, color uint32, text string, rect winRect, flags uint32) {
	u16, err := windows.UTF16FromString(text)
	if err != nil || len(u16) <= 1 {
		return
	}
	oldFont, _, _ := procSelectObject.Call(hdc, hFont)
	procSetTextColor.Call(hdc, uintptr(color))
	procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1), uintptr(unsafe.Pointer(&rect)), uintptr(flags))
	procSelectObject.Call(hdc, oldFont)
}

func fillSolidRect(hdc uintptr, rect winRect, color uint32) {
	brush, _, _ := procCreateSolidBrush.Call(uintptr(color))
	if brush == 0 {
		return
	}
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rect)), brush)
	procDeleteObject.Call(brush)
}

func drawRectOutline(hdc uintptr, rect winRect, color uint32) {
	pen, _, _ := procCreatePen.Call(0 /*PS_SOLID*/, 1, uintptr(color))
	if pen == 0 {
		return
	}
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	procMoveToEx.Call(hdc, uintptr(rect.Left), uintptr(rect.Top), 0)
	procLineTo.Call(hdc, uintptr(rect.Right-1), uintptr(rect.Top))
	procLineTo.Call(hdc, uintptr(rect.Right-1), uintptr(rect.Bottom-1))
	procLineTo.Call(hdc, uintptr(rect.Left), uintptr(rect.Bottom-1))
	procLineTo.Call(hdc, uintptr(rect.Left), uintptr(rect.Top))
	procSelectObject.Call(hdc, oldPen)
	procDeleteObject.Call(pen)
}

func fillRoundedRect(hdc, nullPen uintptr, rect winRect, radius int32, color uint32) {
	brush, _, _ := procCreateSolidBrush.Call(uintptr(color))
	if brush == 0 {
		return
	}
	oldBrush, _, _ := procSelectObject.Call(hdc, brush)
	oldPen, _, _ := procSelectObject.Call(hdc, nullPen)
	// RoundRect inclui +1 na extremidade quando usado com NULL_PEN.
	procRoundRect.Call(hdc, uintptr(rect.Left), uintptr(rect.Top), uintptr(rect.Right+1), uintptr(rect.Bottom+1), uintptr(radius*2), uintptr(radius*2))
	procSelectObject.Call(hdc, oldPen)
	procSelectObject.Call(hdc, oldBrush)
	procDeleteObject.Call(brush)
}

func fillCircle(hdc, nullPen uintptr, x, y, size int32, color uint32) {
	brush, _, _ := procCreateSolidBrush.Call(uintptr(color))
	if brush == 0 {
		return
	}
	oldBrush, _, _ := procSelectObject.Call(hdc, brush)
	oldPen, _, _ := procSelectObject.Call(hdc, nullPen)
	procEllipse.Call(hdc, uintptr(x), uintptr(y), uintptr(x+size+1), uintptr(y+size+1))
	procSelectObject.Call(hdc, oldPen)
	procSelectObject.Call(hdc, oldBrush)
	procDeleteObject.Call(brush)
}

// drawMenuGlyph desenha ícones vetoriais limpos e alinhados por pixel usando GDI.
func drawMenuGlyph(hdc uintptr, act trayItemAction, x, y, size int32, color uint32, dpi int32) {
	stroke := scaleDip(1, dpi)
	if dpi >= 144 {
		stroke = 2
	}
	pen, _, _ := procCreatePen.Call(0 /*PS_SOLID*/, uintptr(stroke), uintptr(color))
	if pen == 0 {
		return
	}
	oldPen, _, _ := procSelectObject.Call(hdc, pen)
	defer func() {
		procSelectObject.Call(hdc, oldPen)
		procDeleteObject.Call(pen)
	}()

	switch act {
	case actionOpen:
		// Caixa com seta apontando para fora/cima (abrir janela).
		inset := size / 5
		r := x + size - inset
		b := y + size - inset
		l := x + inset/2
		t := y + inset
		midX := x + size/2
		midY := y + size/2

		procMoveToEx.Call(hdc, uintptr(midX), uintptr(t+1), 0)
		procLineTo.Call(hdc, uintptr(l), uintptr(t+1))
		procLineTo.Call(hdc, uintptr(l), uintptr(b))
		procLineTo.Call(hdc, uintptr(r-1), uintptr(b))
		procLineTo.Call(hdc, uintptr(r-1), uintptr(midY))

		// Seta diagonal no canto superior direito.
		procMoveToEx.Call(hdc, uintptr(midX-1), uintptr(midY+1), 0)
		procLineTo.Call(hdc, uintptr(r), uintptr(t))
		procMoveToEx.Call(hdc, uintptr(r-size/3), uintptr(t), 0)
		procLineTo.Call(hdc, uintptr(r), uintptr(t))
		procLineTo.Call(hdc, uintptr(r), uintptr(t+size/3))

	case actionPauseAll:
		barW := size / 4
		if barW < 3 {
			barW = 3
		}
		barH := (size * 3) / 4
		top := y + (size-barH)/2
		gap := size / 5
		if gap < 2 {
			gap = 2
		}
		left1 := x + (size-(barW*2+gap))/2
		left2 := left1 + barW + gap
		fillSolidRect(hdc, winRect{left1, top, left1 + barW, top + barH}, color)
		fillSolidRect(hdc, winRect{left2, top, left2 + barW, top + barH}, color)

	case actionResumeAll:
		// Triângulo Play preenchido.
		pad := size / 6
		pts := [3]winPoint{
			{X: x + pad + 1, Y: y + pad},
			{X: x + size - pad, Y: y + size/2},
			{X: x + pad + 1, Y: y + size - pad},
		}
		brush, _, _ := procCreateSolidBrush.Call(uintptr(color))
		if brush != 0 {
			oldBrush, _, _ := procSelectObject.Call(hdc, brush)
			procPolygon.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), 3)
			procSelectObject.Call(hdc, oldBrush)
			procDeleteObject.Call(brush)
		}

	case actionQuit:
		// Ícone Power (arco aberto no topo + haste vertical).
		cx := x + size/2
		cy := y + size/2 + 1
		r := size/2 - 2
		if r < 4 {
			r = 4
		}
		startX := cx - r/2
		startY := y + 2
		endX := cx + r/2
		endY := y + 2
		procArc.Call(
			hdc,
			uintptr(cx-r), uintptr(cy-r),
			uintptr(cx+r+1), uintptr(cy+r+1),
			uintptr(startX), uintptr(startY),
			uintptr(endX), uintptr(endY),
		)
		procMoveToEx.Call(hdc, uintptr(cx), uintptr(y+1), 0)
		procLineTo.Call(hdc, uintptr(cx), uintptr(cy))
	}
}

func applyDwmPopupStyle(hwnd uintptr) {
	if procDwmSetWindowAttribute.Find() != nil {
		return
	}
	const (
		dwmwaWindowCornerPreference = 33
		dwmwaBorderColor            = 34
		dwmwcpRound                 = uint32(2)
	)
	corner := dwmwcpRound
	procDwmSetWindowAttribute.Call(hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&corner)), unsafe.Sizeof(corner))

	border := clrBorder
	procDwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&border)), unsafe.Sizeof(border))
}

func queryWindowDPI(hwnd uintptr) int32 {
	if hwnd != 0 && procGetDpiForWindow.Find() == nil {
		if dpi, _, _ := procGetDpiForWindow.Call(hwnd); dpi >= 96 {
			return int32(dpi)
		}
	}
	return 96
}

func scaleDip(dip, dpi int32) int32 {
	if dpi <= 0 {
		return dip
	}
	return int32(math.Round(float64(dip) * float64(dpi) / 96.0))
}

// loadTrayPopupIcon extrai a melhor imagem do .ICO embutido via
// CreateIconFromResourceEx para renderização nítida em DrawIconEx.
func loadTrayPopupIcon(icoBytes []byte, desiredPx int32) uintptr {
	if len(icoBytes) < 6 {
		return 0
	}
	if binary.LittleEndian.Uint16(icoBytes[0:2]) != 0 || binary.LittleEndian.Uint16(icoBytes[2:4]) != 1 {
		return 0
	}
	count := int(binary.LittleEndian.Uint16(icoBytes[4:6]))
	if count <= 0 || len(icoBytes) < 6+count*16 {
		return 0
	}

	bestScore := math.MaxInt32
	var bestOffset, bestSize uint32

	for i := 0; i < count; i++ {
		entry := icoBytes[6+i*16 : 6+(i+1)*16]
		w := int(entry[0])
		if w == 0 {
			w = 256
		}
		h := int(entry[1])
		if h == 0 {
			h = 256
		}
		size := binary.LittleEndian.Uint32(entry[8:12])
		offset := binary.LittleEndian.Uint32(entry[12:16])
		if size == 0 || uint64(offset)+uint64(size) > uint64(len(icoBytes)) {
			continue
		}

		diff := w - int(desiredPx)
		score := diff
		if diff < 0 {
			// Prefere reduzir uma imagem maior do que ampliar uma menor.
			score = (-diff) * 4
		}
		if h != w {
			score += 100
		}
		if score < bestScore {
			bestScore = score
			bestOffset = offset
			bestSize = size
		}
	}

	if bestSize == 0 {
		return 0
	}

	img := icoBytes[bestOffset : bestOffset+bestSize]
	hIcon, _, _ := procCreateIconFromResEx.Call(
		uintptr(unsafe.Pointer(&img[0])),
		uintptr(len(img)),
		1,          // fIcon = TRUE
		0x00030000, // ver 3.0
		uintptr(desiredPx),
		uintptr(desiredPx),
		0,
	)
	return hIcon
}
