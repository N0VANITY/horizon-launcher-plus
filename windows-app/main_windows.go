//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	wmCreate        = 0x0001
	wmEraseBkgnd    = 0x0014
	wmGetMinMaxInfo = 0x0024
	lbnSelChange    = 1
	odsSelected     = 0x0001
	odsDisabled     = 0x0004
	odsFocus        = 0x0010
	dtCenter        = 0x0001
	dtVCenter       = 0x0004
	dtWordBreak     = 0x0010
	dtSingleLine    = 0x0020
	dtLeft          = 0x0000
	dtEndEllipsis   = 0x8000
)

type minMaxInfo struct {
	Reserved     point
	MaxSize      point
	MaxPosition  point
	MinTrackSize point
	MaxTrackSize point
}

func defWndProc(hwnd uintptr, message uint32, wparam, lparam uintptr) uintptr {
	r, _, _ := proc(user32, "DefWindowProcW").Call(hwnd, uintptr(message), wparam, lparam)
	return r
}

func colorRGB(color uintptr) (int, int, int) {
	return int(color & 0xFF), int((color >> 8) & 0xFF), int((color >> 16) & 0xFF)
}

func mixColor(a, b uintptr, t float64) uintptr {
	ar, ag, ab := colorRGB(a)
	br, bg, bb := colorRGB(b)
	r := int(float64(ar) + float64(br-ar)*t)
	g := int(float64(ag) + float64(bg-ag)*t)
	bl := int(float64(ab) + float64(bb-ab)*t)
	return uintptr(r | g<<8 | bl<<16)
}

// Cache zasobów GDI: wcześniej każdy pasek gradientu i każda karta
// tworzyły i usuwały pędzel/pióro przy każdym odmalowaniu.
var brushCache = map[uintptr]uintptr{}
var penCache = map[[3]uintptr]uintptr{}

func cachedBrush(color uintptr) uintptr {
	if brush, ok := brushCache[color]; ok {
		return brush
	}
	brush := makeBrush(color)
	brushCache[color] = brush
	return brush
}

func cachedPen(style, width, color uintptr) uintptr {
	key := [3]uintptr{style, width, color}
	if pen, ok := penCache[key]; ok {
		return pen
	}
	pen, _, _ := proc(gdi32, "CreatePen").Call(style, width, color)
	penCache[key] = pen
	return pen
}

func fillRectColor(hdc uintptr, rc rect, color uintptr) {
	proc(user32, "FillRect").Call(hdc, uintptr(unsafe.Pointer(&rc)), cachedBrush(color))
}

func roundRectPath(hdc uintptr, rc rect, radius int32, fill, border uintptr, borderWidth int32) {
	pen := cachedPen(0, uintptr(borderWidth), border)
	brush := cachedBrush(fill)
	oldPen, _, _ := proc(gdi32, "SelectObject").Call(hdc, pen)
	oldBrush, _, _ := proc(gdi32, "SelectObject").Call(hdc, brush)
	proc(gdi32, "RoundRect").Call(hdc,
		uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right), uintptr(rc.Bottom),
		uintptr(radius), uintptr(radius))
	proc(gdi32, "SelectObject").Call(hdc, oldPen)
	proc(gdi32, "SelectObject").Call(hdc, oldBrush)
}

func gradientRoundRect(hdc uintptr, rc rect, radius int32, from, to uintptr) {
	region, _, _ := proc(gdi32, "CreateRoundRectRgn").Call(
		uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right+1), uintptr(rc.Bottom+1),
		uintptr(radius), uintptr(radius))
	proc(gdi32, "SelectClipRgn").Call(hdc, region)
	width := rc.Right - rc.Left
	if width < 1 {
		width = 1
	}
	steps := int(width / 24)
	if steps < 6 {
		steps = 6
	}
	if steps > 16 {
		steps = 16
	}
	for i := 0; i < steps; i++ {
		x0 := rc.Left + int32(float64(width)*float64(i)/float64(steps))
		x1 := rc.Left + int32(float64(width)*float64(i+1)/float64(steps)) + 1
		fillRectColor(hdc, rect{x0, rc.Top, x1, rc.Bottom},
			mixColor(from, to, float64(i)/float64(steps-1)))
	}
	proc(gdi32, "SelectClipRgn").Call(hdc, 0)
	proc(gdi32, "DeleteObject").Call(region)
}

// backgroundAt zwraca kolor tła pod kontrolką (sidebar/karta/status),
// żeby etykiety i zaokrąglone rogi przycisków nie zostawiały prostokątów.
func backgroundAt(hwnd uintptr) (uintptr, uintptr) {
	if app == nil || hwnd == 0 {
		return colBG, brushBG
	}
	// Współrzędne projektowe znamy z rejestru kontrolek — bez wywołań
	// GetWindowRect/ScreenToClient w ścieżce rysowania.
	var x, y int32
	if idx, ok := app.ctlByHwnd[hwnd]; ok && idx < len(app.ctls) {
		c := app.ctls[idx]
		x, y = c.x+c.w/2, c.y+c.h/2
	} else {
		var rc rect
		proc(user32, "GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		center := point{(rc.Left + rc.Right) / 2, (rc.Top + rc.Bottom) / 2}
		proc(user32, "ScreenToClient").Call(app.hwnd, uintptr(unsafe.Pointer(&center)))
		x, y = app.designPoint(center.X, center.Y)
	}
	if x < 208 {
		if y >= 606 && y <= 722 {
			return colPanel, brushPanel
		}
		return colSidebar, brushSidebar
	}
	if y >= 744 && y <= 800 {
		return colPanel, brushPanel
	}
	for _, card := range app.cards {
		if card.section == app.section &&
			x >= card.x && x < card.x+card.w && y >= card.y && y < card.y+card.h {
			return colPanel, brushPanel
		}
	}
	return colBG, brushBG
}

func drawOwnerButton(dis *drawItemStruct) {
	id := int(dis.CtlID)
	text := getText(dis.HwndItem)
	isNav := id >= idNavBase && id < idNavBase+secCount
	selected := isNav && app != nil && app.section == id-idNavBase
	disabled := dis.ItemState&odsDisabled != 0
	pressed := dis.ItemState&odsSelected != 0
	focused := dis.ItemState&odsFocus != 0 ||
		(app != nil && app.focusedBtn == dis.HwndItem)
	hovered := app != nil && app.hoveredBtn == dis.HwndItem && !disabled

	// Najpierw wyczyść narożniki kolorem otoczenia.
	bgColor, _ := backgroundAt(dis.HwndItem)
	fillRectColor(dis.HDC, dis.RcItem, bgColor)

	rc := dis.RcItem
	radius := int32(14)
	if rc.Bottom-rc.Top < 36 {
		radius = 10
	}
	textColor := uintptr(colText)
	switch {
	case disabled:
		roundRectPath(dis.HDC, rc, radius, colPanel, colBorder, 1)
		textColor = colFaint
	case id == idPlay:
		from, to := uintptr(colMint), uintptr(colAccent2)
		if hovered {
			from, to = mixColor(from, 0xFFFFFF, 0.12), mixColor(to, 0xFFFFFF, 0.10)
		}
		if pressed {
			from, to = mixColor(from, 0x000000, 0.14), mixColor(to, 0x000000, 0.14)
		}
		gradientRoundRect(dis.HDC, rc, 18, from, to)
		textColor = 0x20140A // RGB(10,20,32)
	case primaryButtons[id] || selected:
		from, to := uintptr(colAccent), uintptr(colAccent2)
		if hovered {
			from, to = mixColor(from, 0xFFFFFF, 0.13), mixColor(to, 0xFFFFFF, 0.10)
		}
		if pressed {
			from, to = mixColor(from, 0x000000, 0.16), mixColor(to, 0x000000, 0.16)
		}
		gradientRoundRect(dis.HDC, rc, radius, from, to)
	case isNav:
		if hovered {
			roundRectPath(dis.HDC, rc, radius, colPanel2, colBorder, 1)
		}
		textColor = colMuted
		if hovered {
			textColor = colText
		}
	default:
		fill := uintptr(colPanel2)
		if hovered {
			fill = colPanelHi
		}
		if pressed {
			fill = colPanel
		}
		roundRectPath(dis.HDC, rc, radius, fill, colBorder, 1)
	}

	if isNav && !disabled {
		dotColor := uintptr(colFaint)
		if selected {
			dotColor = 0xFFFFFF
		} else if hovered {
			dotColor = colAccent2
		}
		cy := (rc.Top + rc.Bottom) / 2
		dot := rect{rc.Left + 14, cy - 4, rc.Left + 22, cy + 4}
		roundRectPath(dis.HDC, dot, 4, dotColor, dotColor, 1)
	}
	if selected {
		indicator := rect{rc.Left + 5, rc.Top + 10, rc.Left + 9, rc.Bottom - 10}
		roundRectPath(dis.HDC, indicator, 4, 0xFFFFFF, 0xFFFFFF, 1)
	}
	if focused && !disabled {
		focusRc := rect{rc.Left + 3, rc.Top + 3, rc.Right - 3, rc.Bottom - 3}
		pen := cachedPen(2, 1, uintptr(colAccent2)) // PS_DOT
		oldPen, _, _ := proc(gdi32, "SelectObject").Call(dis.HDC, pen)
		oldBrush, _, _ := proc(gdi32, "SelectObject").Call(dis.HDC,
			mustStockObject(5)) // NULL_BRUSH
		proc(gdi32, "RoundRect").Call(dis.HDC,
			uintptr(focusRc.Left), uintptr(focusRc.Top),
			uintptr(focusRc.Right), uintptr(focusRc.Bottom), 12, 12)
		proc(gdi32, "SelectObject").Call(dis.HDC, oldPen)
		proc(gdi32, "SelectObject").Call(dis.HDC, oldBrush)
	}

	proc(gdi32, "SetBkMode").Call(dis.HDC, 1)
	proc(gdi32, "SetTextColor").Call(dis.HDC, textColor)
	font := sendMessage(dis.HwndItem, 0x0031, 0, 0) // WM_GETFONT
	if font != 0 {
		proc(gdi32, "SelectObject").Call(dis.HDC, font)
	}
	textRc := rc
	textRc.Left += 14
	textRc.Right -= 10
	if pressed {
		textRc.Top++
		textRc.Bottom++
	}
	flags := uintptr(dtWordBreak | dtEndEllipsis)
	if isNav {
		flags |= dtLeft
		textRc.Left += 24
	} else {
		flags |= dtCenter
	}
	// DT_VCENTER działa tylko z DT_SINGLELINE; dla zawijanych etykiet
	// mierzymy wysokość tekstu i centrujemy ręcznie.
	measure := textRc
	proc(user32, "DrawTextW").Call(dis.HDC,
		uintptr(unsafe.Pointer(utf16Ptr(text))), uintptr(^uint(0)),
		uintptr(unsafe.Pointer(&measure)), flags|0x0400) // DT_CALCRECT
	textH := measure.Bottom - measure.Top
	availH := textRc.Bottom - textRc.Top
	if textH < availH {
		textRc.Top += (availH - textH) / 2
	}
	proc(user32, "DrawTextW").Call(dis.HDC,
		uintptr(unsafe.Pointer(utf16Ptr(text))), uintptr(^uint(0)),
		uintptr(unsafe.Pointer(&textRc)), flags)
}

func mustStockObject(index uintptr) uintptr {
	obj, _, _ := proc(gdi32, "GetStockObject").Call(index)
	return obj
}

func ctlColor(hdc, hwnd uintptr, message uint32) uintptr {
	proc(gdi32, "SetBkMode").Call(hdc, 1)
	proc(gdi32, "SetTextColor").Call(hdc, uintptr(colText))
	if message == wmCtlColorEdit || message == wmCtlColorListBox {
		proc(gdi32, "SetBkColor").Call(hdc, uintptr(colInput))
		return brushInput
	}
	// Etykiety nad kartami/sidebarem oraz checkboxy: tło otoczenia.
	// Eyebrow rozpoznajemy po fontcie i kolorujemy akcentem.
	if hwnd != 0 && sendMessage(hwnd, 0x0031, 0, 0) == fontEyebrow {
		proc(gdi32, "SetTextColor").Call(hdc, uintptr(colAccent2))
	}
	color, brush := backgroundAt(hwnd)
	proc(gdi32, "SetBkColor").Call(hdc, color)
	return brush
}

// drawBackground maluje sidebar, karty, status i dyskretny motyw horyzontu.
func drawBackground(hdc uintptr, client rect) {
	fillRectColor(hdc, client, colBG)
	if app == nil {
		return
	}
	scale := app.layoutScale
	if scale <= 0 {
		scale = uiScale
	}
	// Delikatny pionowy gradient tła treści.
	for i := 0; i < 6; i++ {
		y0 := client.Top + int32(float64(client.Bottom-client.Top)*float64(i)/6)
		y1 := client.Top + int32(float64(client.Bottom-client.Top)*float64(i+1)/6) + 1
		fillRectColor(hdc, rect{client.Left, y0, client.Right, y1},
			mixColor(colBG, 0x24150E, float64(i)/5*0.55))
	}
	// Sidebar.
	side := app.scaledRect(0, 0, 208, designH)
	fillRectColor(hdc, side, colSidebar)
	edge := app.scaledRect(207, 0, 1, designH)
	fillRectColor(hdc, edge, colBorder)
	// Znak graficzny: gradientowy kafelek z linią horyzontu.
	logo := app.scaledRect(22, 20, 42, 42)
	gradientRoundRect(hdc, logo, int32(13*scale+0.5), colAccent, colAccent2)
	pen := cachedPen(0, uintptr(int32(3*scale+0.5)), uintptr(0xFFFFFF))
	oldPen, _, _ := proc(gdi32, "SelectObject").Call(hdc, pen)
	horizonY := logo.Top + (logo.Bottom-logo.Top)*58/100
	proc(gdi32, "MoveToEx").Call(hdc, uintptr(logo.Left+int32(9*scale)), uintptr(horizonY), 0)
	proc(gdi32, "LineTo").Call(hdc, uintptr(logo.Right-int32(9*scale)), uintptr(horizonY))
	sun := app.scaledRect(37, 29, 12, 12)
	roundRectPath(hdc, sun, int32(6*scale+0.5), 0xFFFFFF, 0xFFFFFF, 1)
	proc(gdi32, "SelectObject").Call(hdc, oldPen)
	// Karta informacji w sidebarze.
	footer := app.scaledRect(16, 606, 176, 116)
	roundRectPath(hdc, footer, int32(16*scale+0.5), colPanel, colBorder, 1)
	// Karty aktywnej sekcji z miękkim cieniem.
	for _, card := range app.cards {
		if card.section != app.section {
			continue
		}
		rc := app.scaledRect(card.x, card.y, card.w, card.h)
		shadow := rect{rc.Left + 3, rc.Top + 5, rc.Right + 3, rc.Bottom + 5}
		roundRectPath(hdc, shadow, int32(18*scale+0.5), 0x0D0705, 0x0D0705, 1)
		roundRectPath(hdc, rc, int32(18*scale+0.5), colPanel, colBorder, 1)
		if card.accent {
			line := app.scaledRect(card.x+18, card.y, 72, 3)
			gradientRoundRect(hdc, line, 2, colAccent, colAccent2)
		}
	}
	// Pasek statusu jako karta z kropką stanu.
	status := app.scaledRect(cardX, 744, cardW, 52)
	roundRectPath(hdc, status, int32(16*scale+0.5), colPanel, colBorder, 1)
	dot := app.scaledRect(contentX+2, 764, 12, 12)
	roundRectPath(hdc, dot, int32(6*scale+0.5), colMint, colMint, 1)
}

func handleCommand(id, code int) {
	a := app
	if a == nil {
		return
	}
	diagSetOp(fmt.Sprintf("komenda:%d", id))
	if code == 0 { // kliknięcia przycisków; powiadomienia list/combo pomijamy
		diagInfo("ui", "komenda id=%d", id)
	}
	defer func() {
		if r := recover(); r != nil {
			diagLog("CRITICAL", "ui:komenda", "PANIKA przy komendzie id=%d: %v", id, r)
			a.setStatus("Wewnętrzny błąd launchera — szczegóły w Logi i diagnostyka.")
		}
	}()
	if id >= idNavBase && id < idNavBase+secCount {
		a.switchSection(id - idNavBase)
		return
	}
	switch id {
	case idPlay:
		a.play("", "")
	case idSignIn:
		a.signIn()
	case idRefreshStatus:
		a.refreshAll(true)
	case idAccountSelect:
		a.accountAction("account-select")
	case idAccountRefresh:
		a.accountAction("account-refresh")
	case idAccountSignOut:
		a.accountAction("account-sign-out")
	case idOpenOfficial:
		if a.cli == "" {
			a.switchSection(secInstall)
			a.setStatus("Najpierw zainstaluj oficjalny Horizon.")
		} else {
			openPath(a.cli)
			a.setStatus("Otwarto oficjalny launcher Horizona.")
		}
	case idHomeApplyPreset:
		a.applyPresetByIndex(comboSel(a.homePresetCombo))
	case idJoinCode:
		codeText := strings.TrimSpace(getText(a.joinCodeEdit))
		if codeText == "" {
			messageBox(a.hwnd, "Wpisz kod zaproszenia od znajomego.", "Dołącz", mbOK|mbIconInformation)
			return
		}
		a.play("", codeText)
	case idHomeInstanceCombo:
		if code == cbnSelChange {
			idx := comboSel(a.homeInstanceCombo)
			if idx >= 0 && idx < len(a.instances) {
				a.settings.SelectedInstancePath = a.instances[idx].Path
				a.settings.SelectedInstanceName = a.instances[idx].DisplayName()
				a.settings.SelectedInstanceCLI = a.instances[idx].CLIArgName()
				a.saveSettings()
				a.modsDirty = true
				a.gameDirty = true
				a.refreshInstanceControls()
				a.updateHomeStatus()
				a.requestScan()
			}
		}
	case idHomeVersionCombo:
		if code == cbnSelChange {
			idx := comboSel(a.homeVersionCombo)
			if idx <= 0 {
				a.settings.SelectedVersion = ""
			} else if idx-1 < len(a.versions) {
				a.settings.SelectedVersion = a.versions[idx-1]
			}
			a.saveSettings()
			a.updateHomeStatus()
		}
	case idHomeAccountCombo:
		if code == cbnSelChange {
			idx := comboSel(a.homeAccountCombo)
			if idx >= 0 && idx < len(a.accounts) {
				a.settings.SelectedAccount = a.accounts[idx].Name
				a.saveSettings()
			}
		}
	case idInstallHorizon:
		a.installHorizon()
	case idOpenDownloadPage:
		openURL(officialDownloadPage)
	case idCheckUpdates:
		a.checkUpdates(true)
	case idDoUpdate:
		if confirmBox(a.hwnd, "Aktualizować Horizon?",
			"Oficjalny launcher pobierze i zainstaluje aktualizację (podpisane sumy). Kontynuować?") {
			a.cliSimple("Aktualizuję Horizon…", 15*time.Minute,
				horizonCLIArgs("update", nil), "Horizon zaktualizowany.", true)
		}
	case idRepair:
		a.cliSimple("Weryfikuję instalację (prepare)…", 15*time.Minute,
			horizonCLIArgs("prepare", nil), "Instalacja zweryfikowana/przygotowana.", true)
	case idPrepare:
		a.cliSimple("Przygotowuję grę z Twojej kopii Minecrafta…", 15*time.Minute,
			horizonCLIArgs("prepare", nil), "Przygotowano zasoby gry.", true)
	case idPrepareDownload:
		if confirmBox(a.hwnd, "Pobrać pliki gry z Mojanga?",
			"Oficjalny launcher pobierze pliki Minecrafta z Mojanga tylko dla zalogowanego konta posiadającego grę i przygotuje z nich Horizon. Kontynuować?") {
			a.cliSimple("Pobieram z Mojanga i przygotowuję grę…", 20*time.Minute,
				horizonCLIArgs("prepare", map[string]string{"download": "1"}),
				"Pobrano i przygotowano grę.", true)
		}
	case idReleaseNotes:
		a.cliAsync("Pobieram notatki do wydania…", 2*time.Minute,
			horizonCLIArgs("notes", nil), func(output string, err error) {
				if err != nil {
					a.setStatus("Notatki: " + err.Error())
					return
				}
				setText(a.installStatus, crlf(output))
				a.setStatus("Notatki do wydania poniżej.")
			})
	case idInstList:
		if code == lbnSelChange {
			idx := listSel(a.instList)
			if idx >= 0 && idx < len(a.instances) {
				inst := a.instances[idx]
				detail := "Szczegóły pojawią się po odświeżeniu statusu."
				if scan, ok := a.scanCache[normalizeInstancePath(inst.Path)]; ok && scan.Known {
					detail = fmt.Sprintf("%s\n\nMody: %d zainstalowanych\nŚwiaty: %s",
						scan.ValidateMsg, len(scan.Mods), strings.Join(scan.Worlds, ", "))
				}
				setText(a.instInfo, crlf(fmt.Sprintf(
					"Nazwa: %s\nNazwa w oficjalnym CLI: %s\nFolder: %s\nŹródło wykrycia: %s\n\n%s",
					inst.DisplayName(), inst.CLIArgName(), inst.Path, inst.Source, detail)))
			}
		}
	case idInstCreate, idInstClone, idInstRename, idInstDelete, idInstSelect,
		idInstOpenFolder, idInstExport, idInstImport, idInstRefresh, idInstPickFolder:
		a.instanceAction(id)
	case idVerRefreshInst, idVerRefreshAvail, idVerInstall, idVerRemove,
		idVerSetInstance, idVerPrepare:
		a.versionAction(id)
	case idPackKindCombo:
		if code == cbnSelChange {
			a.renderModsAndPacks()
		}
	case idWorldCombo:
		if code == cbnSelChange {
			a.refreshDatapacks()
		}
	case idModPickFile, idModInstall, idModEnable, idModDisable, idModsRefresh,
		idModSearch, idModInstallProj, idModsUpdateCheck, idModsUpdate,
		idPackAdd, idPackOn, idPackOff, idPackRemove, idDatapackAdd,
		idDatapackRemove, idPacksRefresh:
		a.modsAction(id)
	case idGamePresetCombo:
		if code == cbnSelChange {
			idx := comboSel(a.gamePresetCombo)
			if idx >= 0 && idx < len(presets) {
				setText(a.gamePresetDesc, presets[idx].FullDescription())
			}
		}
	case idGameApplyPreset, idGameApplyCustom, idBackupRestore, idGameRefresh, idGameZoomInstall:
		a.gameSettingsAction(id)
	case idSrvAdd, idSrvRemove, idSrvJoin, idSrvRefresh, idHostedCreate,
		idHostedStart, idHostedStop, idHostedStatus, idHostedLogs,
		idHostedForget, idHostedRefresh:
		a.serversAction(id)
	case idLogGame, idLogLauncher, idLogCrash, idLogCopy, idLogOpenDir,
		idSelfTest, idBenchmark, idSystemInfo, idLogOwn, idLogReportCopy,
		idLogReportSave, idLogClear, idLogOpenOwnDir:
		a.logsAction(id)
	case idSetSave, idSetPickCLI, idSetOpenData, idSetOpenHorizon:
		a.launcherSettingsAction(id)
	}
}

func wndProc(hwnd uintptr, message uint32, wparam, lparam uintptr) (result uintptr) {
	defer func() {
		if r := recover(); r != nil {
			diagLog("CRITICAL", "ui:wndproc",
				"PANIKA w obsłudze komunikatu 0x%x: %v", message, r)
			result = 0
		}
	}()
	switch message {
	case wmCreate:
		buildLauncherWindow(hwnd)
		return 0
	case wmClose:
		diagInfo("ui", "zamykanie okna przez użytkownika")
		proc(user32, "DestroyWindow").Call(hwnd)
		return 0
	case wmDestroy:
		proc(user32, "KillTimer").Call(hwnd, 1)
		proc(user32, "PostQuitMessage").Call(0)
		return 0
	case wmSize:
		if app != nil {
			app.layoutControls(int32(lparam&0xFFFF), int32((lparam>>16)&0xFFFF))
		}
		return 0
	case wmDPIChanged:
		suggested := (*rect)(unsafe.Pointer(lparam))
		proc(user32, "SetWindowPos").Call(hwnd, 0,
			uintptr(suggested.Left), uintptr(suggested.Top),
			uintptr(suggested.Right-suggested.Left),
			uintptr(suggested.Bottom-suggested.Top), 0x0014) // NOZORDER|NOACTIVATE
		return 0
	case wmTimer:
		watchdog.beat(diagLastOp())
		if app != nil {
			var pt point
			proc(user32, "GetCursorPos").Call(uintptr(unsafe.Pointer(&pt)))
			focused, _, _ := proc(user32, "GetFocus").Call()
			if pt != app.lastCursor || focused != app.focusedBtn {
				app.lastCursor = pt
				hovered, _, _ := proc(user32, "WindowFromPoint").Call(
					uintptr(uint32(pt.X)) | uintptr(uint32(pt.Y))<<32)
				if !app.buttonSet[hovered] {
					hovered = 0
				}
				if hovered != app.hoveredBtn || focused != app.focusedBtn {
					oldHover, oldFocus := app.hoveredBtn, app.focusedBtn
					app.hoveredBtn, app.focusedBtn = hovered, focused
					seen := map[uintptr]bool{}
					for _, h := range []uintptr{oldHover, hovered, oldFocus, focused} {
						if h != 0 && !seen[h] {
							seen[h] = true
							proc(user32, "InvalidateRect").Call(h, 0, 1)
						}
					}
				}
			}
		}
		return 0
	case wmGetMinMaxInfo:
		info := (*minMaxInfo)(unsafe.Pointer(lparam))
		dpi := windowDPI(hwnd)
		info.MinTrackSize = point{
			int32(float64(designW)*float64(dpi)/96 + 0.5),
			int32(float64(designH)*float64(dpi)/96 + 0.5),
		}
		return 0
	case wmEraseBkgnd:
		var rc rect
		proc(user32, "GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		drawBackground(wparam, rc)
		return 1
	case wmCtlColorStatic, wmCtlColorEdit, wmCtlColorListBox, wmCtlColorBtn:
		return ctlColor(wparam, lparam, message)
	case wmDrawItem:
		drawOwnerButton((*drawItemStruct)(unsafe.Pointer(lparam)))
		return 1
	case wmCommand:
		handleCommand(int(wparam&0xFFFF), int((wparam>>16)&0xFFFF))
		return 0
	case wmJobDone:
		if app != nil {
			app.handleJobs()
		}
		return 0
	case wmDropFiles:
		hDrop := wparam
		count, _, _ := proc(shell32, "DragQueryFileW").Call(hDrop, ^uintptr(0), 0, 0)
		if count > 0 {
			buf := make([]uint16, 32768)
			proc(shell32, "DragQueryFileW").Call(hDrop, 0,
				uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
			path := syscall.UTF16ToString(buf)
			proc(shell32, "DragFinish").Call(hDrop)
			if app != nil && path != "" {
				app.switchSection(secMods)
				app.analyzePath(path)
			}
		} else {
			proc(shell32, "DragFinish").Call(hDrop)
		}
		return 0
	}
	return defWndProc(hwnd, message, wparam, lparam)
}

// ---------- okno benchmarku FPS ----------

type benchField struct {
	key, label string
	edit       uintptr
}

var benchFields []benchField
var benchConfigCombo, benchSceneCombo, benchHwnd uintptr

const (
	idBenchSave  = 2001
	idBenchClose = 2002
)

func benchLabel(parent uintptr, text string, x, y, w, h int32, bold bool) {
	hwnd := createWindowEx(0, "STATIC", text, wsChild|wsVisible|ssLeft, x, y, w, h, parent, 0)
	if bold {
		setFont(hwnd, fontBold)
	} else {
		setFont(hwnd, fontNormal)
	}
}

func benchButton(parent uintptr, text string, x, y, w, h int32, id int) {
	hwnd := createWindowEx(0, "BUTTON", text, wsChild|wsVisible|wsTabStop|bsOwnerDraw,
		x, y, w, h, parent, uintptr(id))
	setFont(hwnd, fontBold)
}

func openBenchmarkWindow(parent uintptr) {
	if benchHwnd != 0 {
		proc(user32, "SetForegroundWindow").Call(benchHwnd)
		return
	}
	className := "HorizonLauncherPlusBenchmark"
	cursor, _, _ := proc(user32, "LoadCursorW").Call(0, 32512)
	wc := wndClassEx{
		Style: 0x0003, WndProc: syscall.NewCallback(benchWndProc),
		Instance: appInstance, Cursor: cursor, Background: brushBG,
		ClassName: utf16Ptr(className),
	}
	wc.Size = uint32(unsafe.Sizeof(wc))
	proc(user32, "RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))
	hwnd := createWindowEx(0, className, "Benchmark FPS — zapis wyniku",
		wsOverlappedWindow, 140, 60, 800, 680, 0, 0)
	benchHwnd = hwnd
	proc(user32, "ShowWindow").Call(hwnd, swShow)
	proc(user32, "UpdateWindow").Call(hwnd)
}

func buildBenchmarkWindow(hwnd uintptr) {
	benchLabel(hwnd, "Zapisz jeden przebieg benchmarku (metodologia A/B/C/D). "+
		"Wyniki dopiszą się do benchmark-wyniki.csv i .json w folderze danych launchera.",
		20, 14, 740, 36, false)
	benchLabel(hwnd, "Konfiguracja:", 20, 56, 160, 22, true)
	benchConfigCombo = createWindowEx(0, "COMBOBOX", "",
		wsChild|wsVisible|wsTabStop|cbsDropDownList|cbsHasStrings,
		190, 54, 540, 160, hwnd, 0)
	setFont(benchConfigCombo, fontNormal)
	for _, key := range []string{"A", "B", "C", "D"} {
		sendMessage(benchConfigCombo, cbAddString, 0,
			uintptr(unsafe.Pointer(utf16Ptr(key+" — "+benchmarkConfigs[key]))))
	}
	sendMessage(benchConfigCombo, cbSetCurSel, 0, 0)
	benchLabel(hwnd, "Scena:", 20, 88, 160, 22, true)
	benchSceneCombo = createWindowEx(0, "COMBOBOX", "",
		wsChild|wsVisible|wsTabStop|cbsDropDown|cbsHasStrings,
		190, 86, 540, 160, hwnd, 0)
	setFont(benchSceneCombo, fontNormal)
	for _, scene := range []string{"wioska", "las-gory", "jaskinia", "start"} {
		sendMessage(benchSceneCombo, cbAddString, 0,
			uintptr(unsafe.Pointer(utf16Ptr(scene))))
	}
	sendMessage(benchSceneCombo, cbSetCurSel, 0, 0)
	fields := []struct{ key, label string }{
		{"fps_srednie", "FPS średnie:"}, {"fps_1_low", "FPS 1% low:"},
		{"fps_01_low", "FPS 0,1% low:"}, {"start_s", "Czas startu gry (s):"},
		{"ladowanie_swiata_s", "Ładowanie świata (s):"}, {"ram_gb", "RAM gry (GB):"},
		{"powtorzenie", "Powtórzenie nr:"}, {"wersja_horizona", "Wersja Horizona:"},
		{"cpu", "CPU:"}, {"gpu", "GPU:"},
		{"ram_calkowity_gb", "RAM komputera (GB):"}, {"rozdzielczosc", "Rozdzielczość:"},
		{"render_distance", "Render distance:"}, {"lod_distance", "LOD distance:"},
		{"mody", "Mody (lista):"}, {"uwagi", "Uwagi:"},
	}
	benchFields = nil
	y := int32(124)
	for i, f := range fields {
		x := int32(20)
		if i%2 == 1 {
			x = 410
		}
		if i%2 == 0 && i > 0 {
			y += 34
		}
		benchLabel(hwnd, f.label, x, y, 180, 22, false)
		edit := createWindowEx(0, "EDIT", "",
			wsChild|wsVisible|wsTabStop, x+185, y-2, 160, 26, hwnd, 0)
		setFont(edit, fontNormal)
		benchFields = append(benchFields, benchField{f.key, f.label, edit})
	}
	benchButton(hwnd, "Zapisz wynik", 20, y+48, 200, 40, idBenchSave)
	benchButton(hwnd, "Zamknij", 240, y+48, 160, 40, idBenchClose)
	benchLabel(hwnd, "Parytet FPS oceniamy dopiero po pomiarach A i B w tych samych scenach "+
		"(kryterium: FPS B/A ≥ 0,97). Formularz niczego nie mierzy — wpisujesz wyniki z gry/overlayu.",
		20, y+100, 740, 36, false)
}

func saveBenchmarkFromWindow(hwnd uintptr) {
	form := map[string]string{}
	configIndex := int(sendMessage(benchConfigCombo, cbGetCurSel, 0, 0))
	configs := []string{"A", "B", "C", "D"}
	if configIndex >= 0 && configIndex < len(configs) {
		form["konfiguracja"] = configs[configIndex]
	}
	form["scena"] = getText(benchSceneCombo)
	for _, f := range benchFields {
		form[f.key] = getText(f.edit)
	}
	entry, err := benchmarkEntryFromForm(form)
	if err != nil {
		messageBox(hwnd, err.Error(), "Sprawdź formularz", mbOK|mbIconWarning)
		return
	}
	csvPath, jsonPath, err := saveBenchmarkEntry(launcherDataDir(app.env, app.home), entry)
	if err != nil {
		messageBox(hwnd, "Nie udało się zapisać wyniku: "+err.Error(), "Błąd zapisu", mbOK|mbIconError)
		return
	}
	messageBox(hwnd, fmt.Sprintf("Zapisano przebieg %s/%s.\n\n%s\n%s",
		entry.Konfiguracja, entry.Scena, csvPath, jsonPath),
		"Benchmark zapisany", mbOK|mbIconInformation)
	app.setStatus("Zapisano wynik benchmarku do " + csvPath)
}

func benchWndProc(hwnd uintptr, message uint32, wparam, lparam uintptr) (result uintptr) {
	defer func() {
		if r := recover(); r != nil {
			diagLog("CRITICAL", "ui:benchmark", "PANIKA: %v", r)
			result = 0
		}
	}()
	switch message {
	case wmCreate:
		buildBenchmarkWindow(hwnd)
		return 0
	case wmClose:
		proc(user32, "DestroyWindow").Call(hwnd)
		return 0
	case wmDestroy:
		benchHwnd = 0
		return 0
	case wmEraseBkgnd:
		var rc rect
		proc(user32, "GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		proc(user32, "FillRect").Call(wparam, uintptr(unsafe.Pointer(&rc)), brushBG)
		return 1
	case wmCtlColorStatic, wmCtlColorEdit, wmCtlColorListBox, wmCtlColorBtn:
		return ctlColor(wparam, lparam, message)
	case wmDrawItem:
		drawOwnerButton((*drawItemStruct)(unsafe.Pointer(lparam)))
		return 1
	case wmCommand:
		switch int(wparam & 0xFFFF) {
		case idBenchSave:
			saveBenchmarkFromWindow(hwnd)
		case idBenchClose:
			proc(user32, "DestroyWindow").Call(hwnd)
		}
		return 0
	}
	return defWndProc(hwnd, message, wparam, lparam)
}

func getClassName(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	buf := make([]uint16, 64)
	proc(user32, "GetClassNameW").Call(hwnd,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return syscall.UTF16ToString(buf)
}

func windowDPI(hwnd uintptr) int32 {
	if dpi, _, _ := proc(user32, "GetDpiForWindow").Call(hwnd); dpi != 0 {
		return int32(dpi)
	}
	if dpi, _, _ := proc(user32, "GetDpiForSystem").Call(); dpi != 0 {
		return int32(dpi)
	}
	return 96
}

func enableModernDPI() {
	// Per-Monitor V2 (-4), z fallbackiem dla starszych Windows/Wine.
	if r, _, _ := proc(user32, "SetProcessDpiAwarenessContext").Call(^uintptr(3)); r == 0 {
		proc(user32, "SetProcessDPIAware").Call()
	}
}

func applyDarkTitleBar(hwnd uintptr) {
	enabled := int32(1)
	proc(dwmapi, "DwmSetWindowAttribute").Call(hwnd, 20,
		uintptr(unsafe.Pointer(&enabled)), 4) // immersive dark mode
	caption := uintptr(colSidebar)
	proc(dwmapi, "DwmSetWindowAttribute").Call(hwnd, 35,
		uintptr(unsafe.Pointer(&caption)), 4)
	text := uintptr(colText)
	proc(dwmapi, "DwmSetWindowAttribute").Call(hwnd, 36,
		uintptr(unsafe.Pointer(&text)), 4)
	round := int32(2)
	proc(dwmapi, "DwmSetWindowAttribute").Call(hwnd, 33,
		uintptr(unsafe.Pointer(&round)), 4) // Windows 11 rounded corners
}

// ---------- start ----------

func main() {
	args := os.Args[1:]
	if len(args) > 0 && (args[0] == "--selftest" || args[0] == "--autotest") {
		report, err := runLauncherSelfTest()
		modsReport, modsErr := runSelfTest()
		full := report + "\n\n" + modsReport + "\n"
		logPath := "horizon-launcher-plus-selftest.txt"
		if len(args) > 1 {
			logPath = args[1]
		} else if exe, exeErr := os.Executable(); exeErr == nil {
			logPath = filepath.Join(filepath.Dir(exe), logPath)
		}
		_ = os.WriteFile(logPath, []byte(full), 0o644)
		if err != nil || modsErr != nil {
			os.Exit(1)
		}
		return
	}
	if len(args) > 0 && args[0] == "--version" {
		if exe, err := os.Executable(); err == nil {
			_ = os.WriteFile(filepath.Join(filepath.Dir(exe),
				"horizon-launcher-plus-version.txt"),
				[]byte(launcherName+" "+launcherVersion+"\n"), 0o644)
		}
		return
	}
	enableModernDPI()
	proc(ole32, "CoInitialize").Call(0)
	appInstance, _, _ = proc(kernel32, "GetModuleHandleW").Call(0)
	uiScale = float64(windowDPI(0)) / 96
	if uiScale <= 0 {
		uiScale = 1
	}
	createFonts()
	brushBG = makeBrush(colBG)
	brushSidebar = makeBrush(colSidebar)
	brushPanel = makeBrush(colPanel)
	brushPanel2 = makeBrush(colPanel2)
	brushPanelHi = makeBrush(colPanelHi)
	brushInput = makeBrush(colInput)
	brushAccent = makeBrush(colAccent)
	brushAccent2 = makeBrush(colAccent2)
	brushMint = makeBrush(colMint)
	env := envMap()
	home, _ := os.UserHomeDir()
	// Log diagnostyczny startuje jako pierwszy — każdy kolejny etap
	// (ustawienia, okno, odświeżanie, GRAJ) zostawia ślad w pliku.
	dataDir := launcherDataDir(env, home)
	_, prevCrash := diagInit(dataDir, home, env["APPDATA"], env["LOCALAPPDATA"])
	diagInfo("start", "katalog danych: %s", dataDir)
	settingsFile := settingsPath(env, home)
	settings, settingsErr := loadLauncherSettings(settingsFile)
	if settingsErr != nil {
		diagWarn("start", "ustawienia: %v", settingsErr)
	} else {
		diagInfo("start", "ustawienia wczytane (preset=%s, instancja=%s)",
			settings.Preset, settings.SelectedInstanceCLI)
	}
	app = &launcherApp{env: env, home: home, settings: settings,
		settingsFile: settingsFile, prevCrash: prevCrash, startedAt: processStartedAt}
	watchdogStop := make(chan struct{})
	startWatchdog(watchdogStop)
	defer close(watchdogStop)
	className := "HorizonLauncherPlusMain"
	cursor, _, _ := proc(user32, "LoadCursorW").Call(0, 32512)
	icon, _, _ := proc(user32, "LoadIconW").Call(appInstance, 1)
	if icon == 0 {
		icon, _, _ = proc(user32, "LoadIconW").Call(0, 32512)
	}
	wc := wndClassEx{
		Style: 0x0003, WndProc: syscall.NewCallback(wndProc),
		Instance: appInstance, Icon: icon, Cursor: cursor,
		Background: brushBG, ClassName: utf16Ptr(className), IconSm: icon,
	}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, _ := proc(user32, "RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		diagLog("CRITICAL", "start", "RegisterClassExW nie powiodło się")
		if diag != nil {
			diag.close(false)
		}
		os.Exit(1)
	}
	winW := int32(float64(designW)*uiScale + 0.5)
	winH := int32(float64(designH)*uiScale + 0.5)
	screenW, _, _ := proc(user32, "GetSystemMetrics").Call(0)
	screenH, _, _ := proc(user32, "GetSystemMetrics").Call(1)
	winX := (int32(screenW) - winW) / 2
	winY := (int32(screenH) - winH) / 2
	if winX < 0 {
		winX = 0
	}
	if winY < 0 {
		winY = 0
	}
	hwnd := createWindowEx(0, className,
		launcherName+" "+launcherVersion+" — launcher Horizona",
		wsOverlappedWindow|wsVisible, winX, winY, winW, winH, 0, 0)
	if hwnd == 0 {
		diagLog("CRITICAL", "start", "CreateWindowEx nie powiodło się")
		if diag != nil {
			diag.close(false)
		}
		os.Exit(1)
	}
	diagInfo("start", "okno główne utworzone w %s od startu procesu",
		time.Since(processStartedAt).Round(time.Millisecond))
	applyDarkTitleBar(hwnd)
	var client rect
	proc(user32, "GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&client)))
	app.layoutControls(client.Right, client.Bottom)
	proc(user32, "SetTimer").Call(hwnd, 1, 120, 0)
	proc(user32, "ShowWindow").Call(hwnd, swShow)
	proc(user32, "UpdateWindow").Call(hwnd)
	diagTimed("start:pierwsze-okno", processStartedAt, nil)
	if prevCrash {
		if messageBox(hwnd,
			"Poprzednie uruchomienie launchera zakończyło się nieprawidłowo (awaria albo zamknięcie siłowe).\n\n"+
				"Log diagnostyczny zapisuje każdy etap, więc przyczyna powinna być w pliku.\n\n"+
				"Otworzyć folder logów? Raport do wysłania znajdziesz też w sekcji „Logi i diagnostyka” → „Zapisz raport”.",
			"Poprzednia awaria launchera", mbYesNo|mbIconWarning) == idYes {
			openPath(diagLogsDir(dataDir))
		}
	}
	if len(args) > 1 && args[0] == "--section" {
		if n, err := strconv.Atoi(args[1]); err == nil && n >= 0 && n < secCount {
			app.switchSection(n)
		}
	} else if len(args) > 0 {
		if _, err := os.Stat(args[0]); err == nil {
			app.switchSection(secMods)
			app.analyzePath(args[0])
		}
	}
	var m msg
	for {
		r, _, _ := proc(user32, "GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		proc(user32, "TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
		proc(user32, "DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
	}
	diagInfo("zamkniecie", "pętla komunikatów zakończona")
	if diag != nil {
		diag.close(true)
	}
}
