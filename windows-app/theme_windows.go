//go:build windows

package main

import (
	"strings"
	"syscall"
	"unsafe"
)

// Statyczne rysowanie 1.4.0: tło z mgławicą jest generowane raz do
// bitmapy cache dla rozmiaru/motywu, karty i przyciski rysują się tylko
// przy własnym komunikacie paint/drawitem. Brak timera hover, animacji
// i odmalowywania przy ruchu myszy.

const cardClassName = "HorizonLauncherPlusCard"

const (
	wmPaint       = 0x000F
	dtLeft        = 0x00000000
	dtCenter      = 0x00000001
	dtRight       = 0x00000002
	dtVCenter     = 0x00000004
	dtWordBreak   = 0x00000010
	dtSingleLine  = 0x00000020
	dtNoPrefix    = 0x00000800
	dtCalcRect    = 0x00000400
	dtEndEllipsis = 0x00008000

	odsSelected     = 0x0001
	odsFocus        = 0x0010
	odsDisabled     = 0x0004
	odsComboBoxEdit = 0x1000

	cbGetLBTextLen = 0x0149
	cbGetLBText    = 0x0148
	lbGetTextLen   = 0x018A
	lbGetText      = 0x0189
)

type paintStruct struct {
	HDC       uintptr
	Erase     int32
	Paint     rect
	Restore   int32
	IncUpdate int32
	Reserved  [32]byte
}

type drawItemStruct struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HwndItem   uintptr
	HDC        uintptr
	RcItem     rect
	ItemData   uintptr
}

func gdiSelect(hdc, obj uintptr) uintptr {
	r, _, _ := proc(gdi32, "SelectObject").Call(hdc, obj)
	return r
}

func gdiDelete(obj uintptr) {
	if obj != 0 {
		proc(gdi32, "DeleteObject").Call(obj)
	}
}

func mixColor(a, b uint32, t float64) uint32 {
	ar, ag, ab := colorRGB(a)
	br, bg, bb := colorRGB(b)
	r := uint32(float64(ar) + (float64(br)-float64(ar))*t + 0.5)
	g := uint32(float64(ag) + (float64(bg)-float64(ag))*t + 0.5)
	bl := uint32(float64(ab) + (float64(bb)-float64(ab))*t + 0.5)
	return colorRef(r, g, bl)
}

func fillRectBrush(hdc uintptr, rc rect, color uint32) {
	fillRectColor(hdc, rc, uintptr(color))
}

func gradientRect(hdc uintptr, rc rect, top, bottom uint32) {
	h := rc.Bottom - rc.Top
	if h <= 0 {
		return
	}
	bands := int32(40)
	if h < bands {
		bands = h
	}
	for i := int32(0); i < bands; i++ {
		y0 := rc.Top + h*i/bands
		y1 := rc.Top + h*(i+1)/bands
		if y1 <= y0 {
			y1 = y0 + 1
		}
		t := float64(i) / float64(maxInt32(1, bands-1))
		fillRectBrush(hdc, rect{rc.Left, y0, rc.Right, y1}, mixColor(top, bottom, t))
	}
}

func maxInt32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func drawText(hdc uintptr, text string, rc rect, format uint32) {
	if text == "" {
		return
	}
	proc(gdi32, "SetBkMode").Call(hdc, 1) // TRANSPARENT
	proc(user32, "DrawTextW").Call(hdc,
		uintptr(unsafe.Pointer(utf16Ptr(text))), ^uintptr(0),
		uintptr(unsafe.Pointer(&rc)), uintptr(format))
}

// drawTextVCentered centruje tekst wielowierszowy pionowo przez pomiar
// DT_CALCRECT. Samo DT_VCENTER działa pewnie tylko z DT_SINGLELINE;
// połączenie DT_VCENTER|DT_WORDBREAK przycinało m.in. „Start / Graj”
// w sidebarze na zrzucie Jakuba z 1.4.2.
func drawTextVCentered(hdc uintptr, text string, rc rect, format uint32) {
	if text == "" {
		return
	}
	format &^= dtVCenter
	measure := rect{Left: rc.Left, Top: 0, Right: rc.Right, Bottom: 0}
	proc(gdi32, "SetBkMode").Call(hdc, 1) // TRANSPARENT
	height, _, _ := proc(user32, "DrawTextW").Call(hdc,
		uintptr(unsafe.Pointer(utf16Ptr(text))), ^uintptr(0),
		uintptr(unsafe.Pointer(&measure)), uintptr(format|dtCalcRect))
	textH := int32(height)
	if textH <= 0 {
		textH = measure.Bottom - measure.Top
	}
	if avail := rc.Bottom - rc.Top; textH > 0 && textH < avail {
		rc.Top += (avail - textH) / 2
	}
	drawText(hdc, text, rc, format)
}

func setTextColor(hdc uintptr, color uint32) {
	proc(gdi32, "SetTextColor").Call(hdc, uintptr(color))
}

func roundRectFill(hdc uintptr, rc rect, radius int32, fill, border uint32, borderWidth int32) {
	brush := makeBrush(uintptr(fill))
	pen, _, _ := proc(gdi32, "CreatePen").Call(0, uintptr(borderWidth), uintptr(border))
	oldBrush := gdiSelect(hdc, brush)
	oldPen := gdiSelect(hdc, pen)
	proc(gdi32, "RoundRect").Call(hdc,
		uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right), uintptr(rc.Bottom),
		uintptr(radius*2), uintptr(radius*2))
	gdiSelect(hdc, oldBrush)
	gdiSelect(hdc, oldPen)
	gdiDelete(brush)
	gdiDelete(pen)
}

func ellipseFill(hdc uintptr, rc rect, fill uint32) {
	brush := makeBrush(uintptr(fill))
	pen, _, _ := proc(gdi32, "CreatePen").Call(5, 1, uintptr(fill)) // PS_NULL
	oldBrush := gdiSelect(hdc, brush)
	oldPen := gdiSelect(hdc, pen)
	proc(gdi32, "Ellipse").Call(hdc,
		uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right), uintptr(rc.Bottom))
	gdiSelect(hdc, oldBrush)
	gdiSelect(hdc, oldPen)
	gdiDelete(brush)
	gdiDelete(pen)
}

func line(hdc uintptr, x0, y0, x1, y1 int32, color uint32, width int32) {
	pen, _, _ := proc(gdi32, "CreatePen").Call(0, uintptr(width), uintptr(color))
	old := gdiSelect(hdc, pen)
	proc(gdi32, "MoveToEx").Call(hdc, uintptr(x0), uintptr(y0), 0)
	proc(gdi32, "LineTo").Call(hdc, uintptr(x1), uintptr(y1))
	gdiSelect(hdc, old)
	gdiDelete(pen)
}

func polyline(hdc uintptr, pts []point, color uint32, width int32, close bool) {
	for i := 0; i+1 < len(pts); i++ {
		line(hdc, pts[i].X, pts[i].Y, pts[i+1].X, pts[i+1].Y, color, width)
	}
	if close && len(pts) > 2 {
		line(hdc, pts[len(pts)-1].X, pts[len(pts)-1].Y, pts[0].X, pts[0].Y, color, width)
	}
}

func circleOutline(hdc uintptr, rc rect, color uint32, width int32) {
	brush, _, _ := proc(gdi32, "GetStockObject").Call(5) // NULL_BRUSH
	pen, _, _ := proc(gdi32, "CreatePen").Call(0, uintptr(width), uintptr(color))
	oldBrush := gdiSelect(hdc, brush)
	oldPen := gdiSelect(hdc, pen)
	proc(gdi32, "Ellipse").Call(hdc,
		uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right), uintptr(rc.Bottom))
	gdiSelect(hdc, oldBrush)
	gdiSelect(hdc, oldPen)
	gdiDelete(pen)
}

func rectOutline(hdc uintptr, rc rect, color uint32, width int32) {
	polyline(hdc, []point{
		{rc.Left, rc.Top}, {rc.Right, rc.Top}, {rc.Right, rc.Bottom}, {rc.Left, rc.Bottom},
	}, color, width, true)
}

// ---------- cache tła z mgławicą ----------

var (
	bgCacheDC     uintptr
	bgCacheBitmap uintptr
	bgCacheW      int32
	bgCacheH      int32
	bgCacheKey    string
)

func paletteKey() string {
	p := currentPalette
	key := string(rune(p.BG)) + string(rune(p.BG2)) + string(rune(p.Header)) +
		string(rune(p.Sidebar)) + string(rune(p.Accent)) + string(rune(p.Border))
	if app != nil {
		key += string(rune(app.metrics.SidebarW)) + string(rune(app.metrics.HeaderH)) +
			string(rune(app.metrics.ContentX)) + string(rune(app.metrics.ContentW))
	}
	return key
}

func invalidateBackgroundCache() {
	if bgCacheDC != 0 {
		proc(gdi32, "DeleteDC").Call(bgCacheDC)
		bgCacheDC = 0
	}
	gdiDelete(bgCacheBitmap)
	bgCacheBitmap = 0
	bgCacheW, bgCacheH, bgCacheKey = 0, 0, ""
}

func drawBackgroundDirect(hdc uintptr, client rect) {
	p := currentPalette
	gradientRect(hdc, client, p.BG2, p.BG)
	if app == nil {
		return
	}
	m := app.metrics
	if m.ClientW <= 0 {
		m = computeLayoutMetrics(client.Right-client.Left, client.Bottom-client.Top, 1, 1)
	}
	// Mgławica tylko jako subtelne tło strefy treści po prawej; karty
	// i pola są nieprzezroczyste, więc gwiazdki nie wchodzą do editów.
	if p.Dark {
		nebula := []struct {
			x, y, w, h int32
			color      uint32
		}{
			{m.ContentX + m.ContentW*55/100, m.HeaderH - 30, m.ContentW * 55 / 100, 260, mixColor(p.BG, p.Accent, 0.13)},
			{m.ContentX + m.ContentW*68/100, m.HeaderH + 40, m.ContentW * 42 / 100, 220, mixColor(p.BG, p.Accent, 0.18)},
			{m.ContentX + m.ContentW*78/100, m.HeaderH - 10, m.ContentW * 30 / 100, 180, mixColor(p.BG, p.Accent2, 0.14)},
		}
		for _, n := range nebula {
			ellipseFill(hdc, rect{n.x, n.y, n.x + n.w, n.y + n.h}, n.color)
		}
		seed := uint32(0x9E3779B9)
		for i := 0; i < 90; i++ {
			seed = seed*1664525 + 1013904223
			x := m.ContentX + int32(seed%uint32(maxInt32(1, m.ContentW)))
			seed = seed*1664525 + 1013904223
			y := m.HeaderH + int32(seed%uint32(maxInt32(1, m.ClientH-m.HeaderH)))
			fillRectBrush(hdc, rect{x, y, x + 2, y + 2}, mixColor(p.BG, p.Text, 0.42))
		}
	}
	// Nagłówek i sidebar wypełniają krawędzie okna także po
	// maksymalizacji — bez letterboxu i przypadkowych pasów.
	header := rect{client.Left, client.Top, client.Right, m.HeaderH}
	gradientRect(hdc, header, mixColor(p.Header, p.Accent, 0.04), p.Header)
	side := rect{client.Left, m.HeaderH, m.SidebarW, client.Bottom}
	gradientRect(hdc, side, p.Sidebar, mixColor(p.Sidebar, p.BG, 0.35))
	fillRectBrush(hdc, rect{client.Left, m.HeaderH - 1, client.Right, m.HeaderH}, p.Border)
	fillRectBrush(hdc, rect{m.SidebarW - 1, m.HeaderH, m.SidebarW, client.Bottom}, p.Border)
}

func ensureBackgroundCache(client rect) bool {
	w, h := client.Right-client.Left, client.Bottom-client.Top
	if w <= 0 || h <= 0 {
		return false
	}
	key := paletteKey()
	if bgCacheDC != 0 && bgCacheW == w && bgCacheH == h && bgCacheKey == key {
		return true
	}
	invalidateBackgroundCache()
	screenDC, _, _ := proc(user32, "GetDC").Call(0)
	if screenDC == 0 {
		return false
	}
	memDC, _, _ := proc(gdi32, "CreateCompatibleDC").Call(screenDC)
	bitmap, _, _ := proc(gdi32, "CreateCompatibleBitmap").Call(screenDC, uintptr(w), uintptr(h))
	proc(user32, "ReleaseDC").Call(0, screenDC)
	if memDC == 0 || bitmap == 0 {
		if memDC != 0 {
			proc(gdi32, "DeleteDC").Call(memDC)
		}
		gdiDelete(bitmap)
		return false
	}
	old := gdiSelect(memDC, bitmap)
	drawBackgroundDirect(memDC, rect{0, 0, w, h})
	_ = old
	bgCacheDC, bgCacheBitmap, bgCacheW, bgCacheH, bgCacheKey = memDC, bitmap, w, h, key
	return true
}

func drawBackground(hdc uintptr, client rect) {
	if ensureBackgroundCache(client) {
		proc(gdi32, "BitBlt").Call(hdc,
			uintptr(client.Left), uintptr(client.Top),
			uintptr(client.Right-client.Left), uintptr(client.Bottom-client.Top),
			bgCacheDC, 0, 0, 0x00CC0020) // SRCCOPY
		return
	}
	drawBackgroundDirect(hdc, client)
}

// paintBackgroundSlice kopiuje odpowiedni fragment cache tła pod
// kontrolkę, żeby zaokrąglone rogi kart/przycisków nie miały jasnych
// kwadratowych narożników.
func paintBackgroundSlice(hdc uintptr, c ctl, rc rect) {
	if app != nil && c.laidOut {
		var client rect
		proc(user32, "GetClientRect").Call(app.hwnd, uintptr(unsafe.Pointer(&client)))
		if ensureBackgroundCache(client) {
			proc(gdi32, "BitBlt").Call(hdc,
				uintptr(rc.Left), uintptr(rc.Top),
				uintptr(rc.Right-rc.Left), uintptr(rc.Bottom-rc.Top),
				bgCacheDC, uintptr(c.lastX+rc.Left), uintptr(c.lastY+rc.Top),
				0x00CC0020)
			return
		}
	}
	fillRectBrush(hdc, rc, currentPalette.BG)
}

func ctlFor(hwnd uintptr) (ctl, bool) {
	if app == nil {
		return ctl{}, false
	}
	idx, ok := app.ctlByHwnd[hwnd]
	if !ok || idx < 0 || idx >= len(app.ctls) {
		return ctl{}, false
	}
	return app.ctls[idx], true
}

// ---------- karty ----------

func registerCardClass() {
	cursor, _, _ := proc(user32, "LoadCursorW").Call(0, 32512)
	wc := wndClassEx{
		Style: 0x0003, WndProc: syscall.NewCallback(cardWndProc),
		Instance: appInstance, Cursor: cursor,
		ClassName: utf16Ptr(cardClassName),
	}
	wc.Size = uint32(unsafe.Sizeof(wc))
	proc(user32, "RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
}

func cardWndProc(hwnd uintptr, message uint32, wparam, lparam uintptr) (result uintptr) {
	defer func() {
		if r := recover(); r != nil {
			diagLog("CRITICAL", "ui:karta", "PANIKA w karcie 0x%x: %v", message, r)
			result = 0
		}
	}()
	switch message {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := proc(user32, "BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			paintCard(hwnd, hdc)
			proc(user32, "EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		}
		return 0
	case wmSetFont:
		proc(user32, "InvalidateRect").Call(hwnd, 0, 0)
		return 0
	}
	return defWndProc(hwnd, message, wparam, lparam)
}

func paintCard(hwnd, hdc uintptr) {
	var rc rect
	proc(user32, "GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	c, _ := ctlFor(hwnd)
	paintBackgroundSlice(hdc, c, rc)
	p := currentPalette
	scale := uiScale
	if scale <= 0 {
		scale = 1
	}
	if c.kind == ctlKindField {
		roundRectFill(hdc, rc, int32(10*scale+0.5), p.Input, p.Border, 1)
		return
	}
	inner := rect{rc.Left + 1, rc.Top + 1, rc.Right - 1, rc.Bottom - 1}
	// Delikatny pionowy gradient karty, przycięty do zaokrąglenia.
	region, _, _ := proc(gdi32, "CreateRoundRectRgn").Call(
		uintptr(inner.Left), uintptr(inner.Top), uintptr(inner.Right), uintptr(inner.Bottom),
		uintptr(28*scale), uintptr(28*scale))
	if region != 0 {
		proc(gdi32, "SelectClipRgn").Call(hdc, region)
		gradientRect(hdc, inner, p.Card2, p.Card)
		proc(gdi32, "SelectClipRgn").Call(hdc, 0)
		gdiDelete(region)
	} else {
		roundRectFill(hdc, inner, int32(14*scale+0.5), p.Card, p.Card, 1)
	}
	// Obramowanie na wierzchu gradientu.
	brush, _, _ := proc(gdi32, "GetStockObject").Call(5)
	pen, _, _ := proc(gdi32, "CreatePen").Call(0, 1, uintptr(p.Border))
	oldBrush := gdiSelect(hdc, brush)
	oldPen := gdiSelect(hdc, pen)
	proc(gdi32, "RoundRect").Call(hdc,
		uintptr(inner.Left), uintptr(inner.Top), uintptr(inner.Right), uintptr(inner.Bottom),
		uintptr(28*scale), uintptr(28*scale))
	gdiSelect(hdc, oldBrush)
	gdiSelect(hdc, oldPen)
	gdiDelete(pen)

	title := getText(hwnd)
	if title != "" {
		oldFont := gdiSelect(hdc, fontBold)
		setTextColor(hdc, p.Text)
		pad := int32(24 * scale)
		drawText(hdc, title,
			rect{rc.Left + pad, rc.Top + int32(8*scale), rc.Right - pad, rc.Top + int32(34*scale)},
			dtLeft|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipsis)
		gdiSelect(hdc, oldFont)
	}
}

// ---------- ikony sidebaru (rysowane liniowo, własne) ----------

func drawNavIcon(hdc uintptr, index int, cx, cy, size int32, color uint32) {
	s := size / 2
	w := int32(2)
	if size > 24 {
		w = 3
	}
	switch index {
	case 0: // dom
		polyline(hdc, []point{{cx - s, cy}, {cx, cy - s}, {cx + s, cy}}, color, w, false)
		polyline(hdc, []point{{cx - s + 3, cy - 2}, {cx - s + 3, cy + s}, {cx + s - 3, cy + s}, {cx + s - 3, cy - 2}}, color, w, false)
		rectOutline(hdc, rect{cx - 3, cy + 2, cx + 3, cy + s}, color, w)
	case 1: // pobieranie
		line(hdc, cx, cy-s, cx, cy+3, color, w)
		polyline(hdc, []point{{cx - 6, cy - 2}, {cx, cy + 5}, {cx + 6, cy - 2}}, color, w, false)
		polyline(hdc, []point{{cx - s, cy + s - 4}, {cx - s, cy + s}, {cx + s, cy + s}, {cx + s, cy + s - 4}}, color, w, false)
	case 2: // kostka
		polyline(hdc, []point{{cx, cy - s}, {cx + s, cy - s/2}, {cx + s, cy + s/2}, {cx, cy + s}, {cx - s, cy + s/2}, {cx - s, cy - s/2}}, color, w, true)
		line(hdc, cx-s, cy-s/2, cx, cy, color, w)
		line(hdc, cx+s, cy-s/2, cx, cy, color, w)
		line(hdc, cx, cy, cx, cy+s, color, w)
	case 3: // narzędzie / klucz
		circleOutline(hdc, rect{cx - s, cy - s, cx - 1, cy - 1}, color, w)
		line(hdc, cx-3, cy-3, cx+s, cy+s, color, w+1)
		line(hdc, cx+s-6, cy+s, cx+s, cy+s-6, color, w)
	case 4: // folder
		polyline(hdc, []point{{cx - s, cy - s + 3}, {cx - 3, cy - s + 3}, {cx, cy - s + 7}, {cx + s, cy - s + 7}, {cx + s, cy + s}, {cx - s, cy + s}}, color, w, true)
	case 5: // suwaki
		for i, y := range []int32{cy - 7, cy, cy + 7} {
			line(hdc, cx-s, y, cx+s, y, color, w)
			knob := cx - 4 + int32(i)*5
			circleOutline(hdc, rect{knob - 3, y - 3, knob + 3, y + 3}, color, w)
		}
	case 6: // serwer
		rectOutline(hdc, rect{cx - s, cy - s, cx + s, cy - 2}, color, w)
		rectOutline(hdc, rect{cx - s, cy + 2, cx + s, cy + s}, color, w)
		ellipseFill(hdc, rect{cx - s + 4, cy - 6, cx - s + 8, cy - 2}, color)
		ellipseFill(hdc, rect{cx - s + 4, cy + 6, cx - s + 8, cy + 10}, color)
	case 7: // dokument
		polyline(hdc, []point{{cx - 7, cy - s}, {cx + 3, cy - s}, {cx + 8, cy - s + 5}, {cx + 8, cy + s}, {cx - 7, cy + s}}, color, w, true)
		line(hdc, cx-3, cy-2, cx+4, cy-2, color, w)
		line(hdc, cx-3, cy+3, cx+4, cy+3, color, w)
		line(hdc, cx-3, cy+8, cx+2, cy+8, color, w)
	default: // koło zębate
		circleOutline(hdc, rect{cx - 7, cy - 7, cx + 7, cy + 7}, color, w)
		circleOutline(hdc, rect{cx - 3, cy - 3, cx + 3, cy + 3}, color, w)
		for _, d := range [][2]int32{{0, -1}, {1, 0}, {0, 1}, {-1, 0}, {1, -1}, {1, 1}, {-1, 1}, {-1, -1}} {
			line(hdc, cx+d[0]*8, cy+d[1]*8, cx+d[0]*s, cy+d[1]*s, color, w)
		}
	}
}

func drawSmallIcon(hdc uintptr, id int, cx, cy int32, color uint32) {
	switch id {
	case idSignIn: // osoba
		circleOutline(hdc, rect{cx - 5, cy - 10, cx + 5, cy}, color, 2)
		polyline(hdc, []point{{cx - 9, cy + 10}, {cx - 6, cy + 3}, {cx + 6, cy + 3}, {cx + 9, cy + 10}}, color, 2, false)
	case idRefreshStatus: // odśwież
		proc(gdi32, "Arc").Call(hdc,
			uintptr(cx-9), uintptr(cy-9), uintptr(cx+9), uintptr(cy+9),
			uintptr(cx+9), uintptr(cy-3), uintptr(cx-6), uintptr(cy-7))
		polyline(hdc, []point{{cx + 3, cy - 11}, {cx + 10, cy - 8}, {cx + 6, cy - 2}}, color, 2, false)
	}
}

// ---------- owner-draw: przyciski, profil, badge, combo/list ----------

func drawButtonItem(item *drawItemStruct) {
	hdc := item.HDC
	rc := item.RcItem
	c, _ := ctlFor(item.HwndItem)
	paintBackgroundSlice(hdc, c, rc)
	p := currentPalette
	scale := uiScale
	if scale <= 0 {
		scale = 1
	}
	pressed := item.ItemState&odsSelected != 0
	disabled := item.ItemState&odsDisabled != 0
	focused := item.ItemState&odsFocus != 0
	text := getText(item.HwndItem)
	radius := int32(10 * scale)
	if radius < 6 {
		radius = 6
	}

	// Profil: nazwa wyrównana do prawej, bez ramki.
	if c.kind == ctlKindProfileName {
		name, ok := validAccountName(text)
		if !ok {
			name = "Profil"
		}
		oldFont := gdiSelect(hdc, fontBold)
		setTextColor(hdc, p.Text)
		// Nazwa kończy się przed awatarem z marginesem; awatar jest
		// osobnym oknem po prawej i nie może jej przykrywać.
		nameRc := rect{rc.Left, rc.Top, rc.Right - int32(14*scale), rc.Bottom}
		drawText(hdc, name, nameRc, dtRight|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipsis)
		gdiSelect(hdc, oldFont)
		return
	}
	// Awatar: fioletowy pierścień, gradientowe koło, inicjał.
	if c.kind == ctlKindAvatar {
		inner := rect{rc.Left + 2, rc.Top + 2, rc.Right - 2, rc.Bottom - 2}
		ellipseFill(hdc, inner, mixColor(p.Play, p.Play2, 0.45))
		circleOutline(hdc, inner, p.Accent2, 3)
		circleOutline(hdc, rect{inner.Left + 5, inner.Top + 5, inner.Right - 5, inner.Bottom - 5},
			mixColor(p.Accent2, p.Text, 0.35), 1)
		oldFont := gdiSelect(hdc, fontTitle)
		setTextColor(hdc, colorRef(255, 255, 255))
		drawText(hdc, profileInitial(text), rc, dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
		gdiSelect(hdc, oldFont)
		return
	}
	// Badge: mała fioletowa pigułka jak na referencji.
	if c.kind == ctlKindBadge {
		roundRectFill(hdc, rc, (rc.Bottom-rc.Top)/2,
			mixColor(p.Card, p.Accent, 0.22), p.Accent, 1)
		oldFont := gdiSelect(hdc, fontBold)
		setTextColor(hdc, p.Accent2)
		drawText(hdc, text, rc, dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
		gdiSelect(hdc, oldFont)
		return
	}

	if c.kind == ctlKindCheck {
		checked := sendMessage(item.HwndItem, bmGetCheck, 0, 0) != 0
		boxSize := int32(20 * scale)
		box := rect{rc.Left + 2, (rc.Top+rc.Bottom)/2 - boxSize/2,
			rc.Left + 2 + boxSize, (rc.Top+rc.Bottom)/2 + boxSize/2}
		fill := p.Input
		if checked {
			fill = mixColor(p.Play, p.Play2, 0.5)
		}
		roundRectFill(hdc, box, int32(5*scale), fill, p.Border, 1)
		if checked {
			oldFont := gdiSelect(hdc, fontBold)
			setTextColor(hdc, colorRef(255, 255, 255))
			drawText(hdc, "✓", box, dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
			gdiSelect(hdc, oldFont)
		}
		oldFont := gdiSelect(hdc, fontNormal)
		setTextColor(hdc, p.Text)
		drawTextVCentered(hdc, text,
			rect{box.Right + int32(10*scale), rc.Top, rc.Right, rc.Bottom},
			dtLeft|dtWordBreak|dtNoPrefix)
		gdiSelect(hdc, oldFont)
		return
	}

	fillTop, fillBottom := p.Button2, p.Button
	border := p.Border
	textColor := p.Text
	if c.kind == ctlKindNav {
		index := c.id - idNavBase
		selected := app != nil && index == app.section
		if selected {
			fillTop, fillBottom = mixColor(p.Card2, p.Accent, 0.18), mixColor(p.Card, p.Accent, 0.10)
			border = mixColor(p.Border, p.Accent, 0.45)
		} else {
			fillTop, fillBottom = p.Sidebar, p.Sidebar
			border = p.Sidebar
			textColor = p.SidebarText
		}
		if pressed {
			fillTop, fillBottom = mixColor(fillTop, p.Accent, 0.22), mixColor(fillBottom, p.Accent, 0.22)
		}
		inner := rect{rc.Left + 1, rc.Top + 1, rc.Right - 1, rc.Bottom - 1}
		region, _, _ := proc(gdi32, "CreateRoundRectRgn").Call(
			uintptr(inner.Left), uintptr(inner.Top), uintptr(inner.Right), uintptr(inner.Bottom),
			uintptr(radius*2), uintptr(radius*2))
		if region != 0 {
			proc(gdi32, "SelectClipRgn").Call(hdc, region)
			gradientRect(hdc, inner, fillTop, fillBottom)
			proc(gdi32, "SelectClipRgn").Call(hdc, 0)
			gdiDelete(region)
		}
		if selected {
			fillRectBrush(hdc, rect{rc.Left, rc.Top + 6, rc.Left + 4, rc.Bottom - 6}, p.Accent)
		}
		iconColor := textColor
		if selected {
			iconColor = p.Accent2
		}
		drawNavIcon(hdc, index, rc.Left+int32(24*scale), (rc.Top+rc.Bottom)/2,
			int32(22*scale), iconColor)
		oldFont := gdiSelect(hdc, fontNav)
		setTextColor(hdc, textColor)
		drawTextVCentered(hdc, text,
			rect{rc.Left + int32(46*scale), rc.Top + int32(3*scale),
				rc.Right - int32(8*scale), rc.Bottom - int32(3*scale)},
			dtLeft|dtWordBreak|dtNoPrefix)
		gdiSelect(hdc, oldFont)
		if focused {
			proc(user32, "DrawFocusRect").Call(hdc,
				uintptr(unsafe.Pointer(&rect{rc.Left + 3, rc.Top + 3, rc.Right - 3, rc.Bottom - 3})))
		}
		return
	}

	isPlay := c.id == idPlay
	if isPlay {
		fillTop, fillBottom = p.Play2, p.Play
		border = p.Accent2
		textColor = colorRef(255, 255, 255)
		radius = int32(14 * scale)
	}
	if pressed {
		fillTop, fillBottom = mixColor(fillTop, p.Accent, 0.25), mixColor(fillBottom, p.Accent, 0.25)
	}
	if disabled {
		fillTop, fillBottom = mixColor(fillTop, p.BG, 0.45), mixColor(fillBottom, p.BG, 0.45)
		textColor = p.Muted
	}
	inner := rect{rc.Left + 1, rc.Top + 1, rc.Right - 1, rc.Bottom - 1}
	region, _, _ := proc(gdi32, "CreateRoundRectRgn").Call(
		uintptr(inner.Left), uintptr(inner.Top), uintptr(inner.Right), uintptr(inner.Bottom),
		uintptr(radius*2), uintptr(radius*2))
	if region != 0 {
		proc(gdi32, "SelectClipRgn").Call(hdc, region)
		gradientRect(hdc, inner, fillTop, fillBottom)
		if isPlay {
			// Poświata u góry przycisku GRAJ jak na referencji.
			ellipseFill(hdc, rect{inner.Left + (inner.Right-inner.Left)/4, inner.Top - (inner.Bottom-inner.Top)/2,
				inner.Right - (inner.Right-inner.Left)/5, inner.Top + (inner.Bottom-inner.Top)/2},
				mixColor(p.Play2, p.Accent2, 0.35))
		}
		proc(gdi32, "SelectClipRgn").Call(hdc, 0)
		gdiDelete(region)
	}
	brush, _, _ := proc(gdi32, "GetStockObject").Call(5)
	borderWidth := int32(1)
	if isPlay || focused {
		borderWidth = 2
	}
	pen, _, _ := proc(gdi32, "CreatePen").Call(0, uintptr(borderWidth), uintptr(border))
	oldBrush := gdiSelect(hdc, brush)
	oldPen := gdiSelect(hdc, pen)
	proc(gdi32, "RoundRect").Call(hdc,
		uintptr(inner.Left), uintptr(inner.Top), uintptr(inner.Right), uintptr(inner.Bottom),
		uintptr(radius*2), uintptr(radius*2))
	gdiSelect(hdc, oldBrush)
	gdiSelect(hdc, oldPen)
	gdiDelete(pen)

	if isPlay && text == "GRAJ" {
		oldFont := gdiSelect(hdc, fontBig)
		setTextColor(hdc, textColor)
		drawText(hdc, "▶  GRAJ",
			rect{rc.Left, rc.Top + int32(8*scale), rc.Right, rc.Bottom - int32(24*scale)},
			dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
		gdiSelect(hdc, fontSmall)
		setTextColor(hdc, mixColor(textColor, p.Play, 0.25))
		drawText(hdc, "Uruchom grę",
			rect{rc.Left, rc.Bottom - int32(30*scale), rc.Right, rc.Bottom - int32(6*scale)},
			dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
		gdiSelect(hdc, oldFont)
		return
	}
	font := fontForRole(c.fontRole)
	if isPlay {
		font = fontBig
	}
	oldFont := gdiSelect(hdc, font)
	setTextColor(hdc, textColor)
	textRc := rect{rc.Left + int32(10*scale), rc.Top, rc.Right - int32(10*scale), rc.Bottom}
	if c.id == idSignIn || c.id == idRefreshStatus {
		drawSmallIcon(hdc, c.id, rc.Left+int32(28*scale), (rc.Top+rc.Bottom)/2, textColor)
		textRc.Left += int32(28 * scale)
	}
	drawTextVCentered(hdc, text, textRc, dtCenter|dtWordBreak|dtNoPrefix)
	gdiSelect(hdc, oldFont)
	if focused {
		proc(user32, "DrawFocusRect").Call(hdc,
			uintptr(unsafe.Pointer(&rect{rc.Left + 3, rc.Top + 3, rc.Right - 3, rc.Bottom - 3})))
	}
}

func itemText(hwnd uintptr, itemID uint32, combo bool) string {
	if itemID == ^uint32(0) {
		return ""
	}
	lenMsg, getMsg := uint32(lbGetTextLen), uint32(lbGetText)
	if combo {
		lenMsg, getMsg = cbGetLBTextLen, cbGetLBText
	}
	length := int32(sendMessage(hwnd, lenMsg, uintptr(itemID), 0))
	if length <= 0 || length > 4096 {
		return ""
	}
	buf := make([]uint16, length+1)
	sendMessage(hwnd, getMsg, uintptr(itemID), uintptr(unsafe.Pointer(&buf[0])))
	return syscall.UTF16ToString(buf)
}

func drawListItem(item *drawItemStruct, combo bool) {
	hdc, rc := item.HDC, item.RcItem
	p := currentPalette
	selected := item.ItemState&odsSelected != 0
	isEditPart := item.ItemState&odsComboBoxEdit != 0
	bg := p.Input
	fg := p.Text
	if selected && !isEditPart {
		bg = mixColor(p.Card, p.Accent, 0.30)
	}
	fillRectBrush(hdc, rc, bg)
	text := itemText(item.HwndItem, item.ItemID, combo)
	if combo && isEditPart && text == "" {
		text = getText(item.HwndItem)
	}
	oldFont := gdiSelect(hdc, fontNormal)
	setTextColor(hdc, fg)
	pad := int32(14 * uiScale)
	right := rc.Right - pad
	if combo && isEditPart {
		right -= int32(24 * uiScale)
	}
	drawText(hdc, text, rect{rc.Left + pad, rc.Top, right, rc.Bottom},
		dtLeft|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipsis)
	if combo && isEditPart {
		setTextColor(hdc, p.Muted)
		drawText(hdc, "⌄",
			rect{rc.Right - int32(30*uiScale), rc.Top, rc.Right - int32(6*uiScale), rc.Bottom},
			dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
	}
	gdiSelect(hdc, oldFont)
	if item.ItemState&odsFocus != 0 && !isEditPart {
		proc(user32, "DrawFocusRect").Call(hdc, uintptr(unsafe.Pointer(&rc)))
	}
}

func drawLabelItem(item *drawItemStruct) {
	hdc, rc := item.HDC, item.RcItem
	c, ok := ctlFor(item.HwndItem)
	p := currentPalette
	// Najmniejsza karta pod etykietą (grupa w karcie treści) albo tło.
	var under *ctl
	if ok && app != nil {
		cx, cy := c.x+c.w/2, c.y+c.h/2
		best := int64(1) << 62
		for i := range app.ctls {
			o := &app.ctls[i]
			if o.kind != ctlKindCard || o.hwnd == item.HwndItem {
				continue
			}
			if o.section != -1 && o.section != c.section {
				continue
			}
			if cx >= o.x && cx < o.x+o.w && cy >= o.y && cy < o.y+o.h {
				area := int64(o.w) * int64(o.h)
				if area < best {
					best, under = area, o
				}
			}
		}
	}
	if under != nil {
		t := 0.0
		if under.h > 0 {
			t = float64(c.y-under.y) / float64(under.h)
		}
		fillRectBrush(hdc, rc, mixColor(p.Card2, p.Card, t))
	} else {
		paintBackgroundSlice(hdc, c, rc)
	}
	textColor := p.Text
	if ok && c.x < sidebarW && c.y >= headerH {
		textColor = p.SidebarText
	}
	if ok {
		switch c.colorRole {
		case colorRoleAccent:
			textColor = p.Accent2
		case colorRoleMuted:
			textColor = p.Muted
			if c.x < sidebarW && c.y >= headerH {
				textColor = p.SidebarMuted
			}
		}
	}
	// Status Startu: zielone ptaszki i fioletowy punkt jak na obrazie.
	if app != nil && item.HwndItem == app.homeStatus {
		fillRectBrush(hdc, rc, p.Input)
		oldFont := gdiSelect(hdc, fontNormal)
		lines := strings.Split(strings.ReplaceAll(getText(item.HwndItem), "\r\n", "\n"), "\n")
		lineH := int32(23 * uiScale * userFontScale)
		if len(lines) > 0 {
			if fit := (rc.Bottom - rc.Top - int32(12*uiScale)) / int32(len(lines)); fit > 0 && fit < lineH {
				lineH = fit
			}
		}
		if lineH < 14 {
			lineH = 14
		}
		y := rc.Top + int32(6*uiScale)
		for _, lineText := range lines {
			color := p.Text
			if strings.HasPrefix(lineText, "✓") {
				color = p.Success
			} else if strings.HasPrefix(lineText, "•") {
				color = p.Accent2
			} else if strings.HasPrefix(lineText, "!") {
				color = colorRef(251, 191, 36)
			}
			setTextColor(hdc, color)
			drawText(hdc, lineText,
				rect{rc.Left + int32(18*uiScale), y, rc.Right - int32(12*uiScale), y + lineH},
				dtLeft|dtVCenter|dtSingleLine|dtNoPrefix|dtEndEllipsis)
			y += lineH
		}
		gdiSelect(hdc, oldFont)
		return
	}
	font := fontNormal
	if ok {
		font = fontForRole(c.fontRole)
	}
	oldFont := gdiSelect(hdc, font)
	setTextColor(hdc, textColor)
	format := uint32(dtLeft | dtWordBreak | dtNoPrefix)
	if rc.Bottom-rc.Top <= int32(30*uiScale) {
		drawTextVCentered(hdc, getText(item.HwndItem), rc, format)
	} else {
		drawText(hdc, getText(item.HwndItem), rc, format)
	}
	gdiSelect(hdc, oldFont)
}

func handleDrawItem(lparam uintptr) uintptr {
	item := (*drawItemStruct)(unsafe.Pointer(lparam))
	if item == nil || item.HDC == 0 {
		return 0
	}
	class := getClassName(item.HwndItem)
	switch {
	case strings.EqualFold(class, "STATIC"):
		drawLabelItem(item)
	case strings.EqualFold(class, "BUTTON"):
		drawButtonItem(item)
	case strings.EqualFold(class, "COMBOBOX"):
		drawListItem(item, true)
	case strings.EqualFold(class, "LISTBOX"):
		drawListItem(item, false)
	default:
		return 0
	}
	return 1
}
