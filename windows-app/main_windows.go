//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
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

// Tło 1.4.0 jest cache'owane w theme_windows.go. WS_CLIPCHILDREN
// sprawia, że rodzic nie maluje pod kontrolkami, więc ruch myszy
// niczego nie odmalowuje.
var brushCache = map[uintptr]uintptr{}

func cachedBrush(color uintptr) uintptr {
	if brush, ok := brushCache[color]; ok {
		return brush
	}
	brush := makeBrush(color)
	brushCache[color] = brush
	return brush
}

func fillRectColor(hdc uintptr, rc rect, color uintptr) {
	proc(user32, "FillRect").Call(hdc, uintptr(unsafe.Pointer(&rc)), cachedBrush(color))
}

func ctlColor(hdc, hwnd uintptr, message uint32) uintptr {
	// Read-only EDIT (logi, statusy, raporty) wysyła do rodzica
	// WM_CTLCOLORSTATIC zamiast WM_CTLCOLOREDIT. Bez rozpoznania go
	// po klasie dostawał przezroczyste tło etykiet (NULL_BRUSH), więc
	// przy przewijaniu stary tekst zostawał w miejscu i nakładał się
	// na nowy — rozmazywanie zgłoszone w 1.4.4.
	isEdit := message == wmCtlColorEdit ||
		(message == wmCtlColorStatic && strings.EqualFold(getClassName(hwnd), "Edit"))
	if isEdit || message == wmCtlColorListBox {
		// OPAQUE: przezroczyste tło edita zostawiało gwiazdki mgławicy
		// i duchy poprzednich sekcji wewnątrz pól.
		proc(gdi32, "SetBkMode").Call(hdc, 2) // OPAQUE
		proc(gdi32, "SetTextColor").Call(hdc, uintptr(currentPalette.Text))
		proc(gdi32, "SetBkColor").Call(hdc, uintptr(currentPalette.Input))
		return brushInput
	}
	proc(gdi32, "SetBkMode").Call(hdc, 1) // TRANSPARENT dla etykiet
	role := colorRoleNormal
	inSidebar := false
	if c, ok := ctlFor(hwnd); ok {
		role = c.colorRole
		inSidebar = c.x < sidebarW && c.y >= headerH
	}
	text := currentPalette.Text
	if inSidebar {
		text = currentPalette.SidebarText
	}
	switch role {
	case colorRoleAccent:
		text = currentPalette.Accent2
	case colorRoleMuted:
		text = currentPalette.Muted
		if inSidebar {
			text = currentPalette.SidebarMuted
		}
	}
	proc(gdi32, "SetTextColor").Call(hdc, uintptr(text))
	// Przezroczyste tło etykiet/checkboxów: pod spodem jest cache
	// mgławicy albo karta, więc nie ma jasnych prostokątów.
	hollow, _, _ := proc(gdi32, "GetStockObject").Call(5) // NULL_BRUSH
	return hollow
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
	if id == idProfile || id == idProfileAvatar {
		if len(a.accounts) == 0 {
			a.signIn()
		} else {
			a.switchSection(secLauncherSettings)
		}
		return
	}
	if id == idModForce || id == idSetCheckUpd {
		var hwnd uintptr
		if id == idModForce {
			hwnd = a.modForceCheck
		} else {
			hwnd = a.setCheckUpd
		}
		if hwnd != 0 {
			checked := sendMessage(hwnd, bmGetCheck, 0, 0) != 0
			var next uintptr
			if !checked {
				next = 1
			}
			sendMessage(hwnd, bmSetCheck, next, 0)
			proc(user32, "InvalidateRect").Call(hwnd, 0, 0)
		}
		return
	}
	switch id {
	case idCrashCauseShow:
		if a.prevCrash {
			messageBox(a.hwnd, a.prevCause.Text(), "Przyczyna poprzedniej awarii",
				mbOK|mbIconInformation)
		}
	case idCrashCauseLogs:
		a.switchSection(secLogs)
	case idCrashCauseHide:
		a.hideCrashBanner()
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
	case idGameApplyPreset, idGameApplyCustom, idBackupRestore, idGameRefresh, idGameZoomInstall, idGameZoomApply,
		idGameZoomPreset0, idGameZoomPreset0 + 1, idGameZoomPreset0 + 2, idGameZoomPreset0 + 3,
		idGameZoomPreset0 + 4, idGameZoomPreset0 + 5, idGameZoomPreset0 + 6:
		a.gameSettingsAction(id)
	case idSrvAdd, idSrvRemove, idSrvJoin, idSrvRefresh, idHostedCreate,
		idHostedStart, idHostedStop, idHostedStatus, idHostedLogs,
		idHostedForget, idHostedRefresh:
		a.serversAction(id)
	case idLogGame, idLogLauncher, idLogCrash, idLogCopy, idLogOpenDir,
		idSelfTest, idBenchmark, idSystemInfo, idLogOwn, idLogReportCopy,
		idLogReportSave, idLogClear, idLogOpenOwnDir:
		a.logsAction(id)
	case idSetThemeCombo, idSetAccentCombo, idSetFontCombo, idSetOpacityCombo:
		if code == cbnSelChange {
			a.applyPersonalizationFromControls()
		}
	case idSetSave, idSetPickCLI, idSetOpenData, idSetOpenHorizon,
		idSetApplyPersonalization, idSetResetPersonalization:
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
		if app != nil {
			app.flushSettingsSave()
		}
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
		// Tylko heartbeat watchdoga raz na sekundę. Żadnego sprawdzania
		// kursora/hover i żadnego odmalowania przy ruchu myszy.
		watchdog.beat(diagLastOp())
		return 0
	case wmGetMinMaxInfo:
		info := (*minMaxInfo)(unsafe.Pointer(lparam))
		dpi := windowDPI(hwnd)
		// Nie wymuszamy pełnych 1220×840: na słabszym laptopie z
		// ekranem 1366×768 okno wychodziłoby poza ekran. Layout
		// skaluje się do ok. 980×675 bez utraty kontrolek.
		info.MinTrackSize = point{
			int32(1040*float64(dpi)/96 + 0.5),
			int32(700*float64(dpi)/96 + 0.5),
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
		return handleDrawItem(lparam)
	case wmMeasureItem:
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
	hwnd := createWindowEx(0, "STATIC", text, wsChild|wsVisible|ssOwnerDraw, x, y, w, h, parent, 0)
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
		wsOverlappedWindow|wsClipChildren, 140, 60, 800, 680, 0, 0)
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
		return handleDrawItem(lparam)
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

func applyTitleBarTheme(hwnd uintptr) {
	dark := int32(0)
	if currentPalette.Dark {
		dark = 1
	}
	proc(dwmapi, "DwmSetWindowAttribute").Call(hwnd, 20,
		uintptr(unsafe.Pointer(&dark)), 4)
	caption := uintptr(currentPalette.Sidebar)
	proc(dwmapi, "DwmSetWindowAttribute").Call(hwnd, 35,
		uintptr(unsafe.Pointer(&caption)), 4)
	text := uintptr(currentPalette.SidebarText)
	proc(dwmapi, "DwmSetWindowAttribute").Call(hwnd, 36,
		uintptr(unsafe.Pointer(&text)), 4)
}

// applyWindowOpacity włącza layered alpha tylko dla <100%. Domyślne
// 100% usuwa styl layered, więc słaby komputer nie płaci za efekt,
// którego użytkownik nie wybrał. Bez timerów i ciągłego odmalowywania.
func applyWindowOpacity(hwnd uintptr, settings LauncherSettings) {
	if hwnd == 0 {
		return
	}
	const (
		wsExLayered = 0x00080000
		lwaAlpha    = 0x00000002
	)
	gwlExStyle := ^uintptr(19) // -20
	style, _, _ := proc(user32, "GetWindowLongPtrW").Call(hwnd, gwlExStyle)
	if settings.WindowOpacity < 100 {
		if style&wsExLayered == 0 {
			proc(user32, "SetWindowLongPtrW").Call(hwnd, gwlExStyle,
				style|wsExLayered)
		}
		proc(user32, "SetLayeredWindowAttributes").Call(hwnd, 0,
			uintptr(windowOpacityAlpha(settings)), lwaAlpha)
		return
	}
	if style&wsExLayered != 0 {
		proc(user32, "SetLayeredWindowAttributes").Call(hwnd, 0, 255, lwaAlpha)
		proc(user32, "SetWindowLongPtrW").Call(hwnd, gwlExStyle,
			style&^wsExLayered)
		// SWP_NOSIZE|SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_FRAMECHANGED
		proc(user32, "SetWindowPos").Call(hwnd, 0, 0, 0, 0, 0, 0x0037)
	}
}

// applyPersonalization stosuje motyw/akcent/font/alpha od razu, bez
// restartu. Odmalowanie jest jednorazowe po zmianie ustawienia.
func (a *launcherApp) applyPersonalization() {
	normalizePersonalization(&a.settings)
	currentPalette = paletteForSettings(a.settings)
	invalidateBackgroundCache()
	brushBG = cachedBrush(uintptr(currentPalette.BG))
	brushSidebar = cachedBrush(uintptr(currentPalette.Sidebar))
	brushInput = cachedBrush(uintptr(currentPalette.Input))
	brushCard = cachedBrush(uintptr(currentPalette.Card))
	userFontScale = fontScaleForSettings(a.settings)
	if fontNormal != 0 {
		oldFonts := []uintptr{fontNormal, fontBold, fontTitle, fontBig,
			fontNav, fontSmall, fontEyebrow, fontLogo}
		createFonts()
		for _, c := range a.ctls {
			sendMessage(c.hwnd, wmSetFont, fontForRole(c.fontRole), 0)
		}
		for _, old := range oldFonts {
			if old != 0 {
				proc(gdi32, "DeleteObject").Call(old)
			}
		}
	}
	if a.hwnd != 0 {
		applyTitleBarTheme(a.hwnd)
		applyWindowOpacity(a.hwnd, a.settings)
		a.applyZOrder()
		proc(user32, "InvalidateRect").Call(a.hwnd, 0, 1)
		for _, c := range a.ctls {
			applyDarkControlTheme(c.hwnd)
			if c.visible {
				proc(user32, "InvalidateRect").Call(c.hwnd, 0, 0)
			}
		}
	}
}

// ---------- start ----------

func main() {
	// Win32: kolejka komunikatów należy do wątku, który utworzył okno.
	// Bez przypięcia Go może przenieść główną goroutine na inny wątek OS
	// między CreateWindowEx a GetMessageW; okno wtedy otwiera się, ale
	// timer/kliknięcia/postToUI trafiają do martwej kolejki i watchdog
	// zgłasza zawis UI (log Jakuba z 1.4.1). Przypinamy od samego początku,
	// przed callbackami i tworzeniem okna.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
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
	app = &launcherApp{env: env, home: home, settings: settings, dpiScale: uiScale,
		settingsFile: settingsFile, prevCrash: prevCrash, startedAt: processStartedAt}
	if diag != nil {
		app.prevCause = diag.prevCause
	}
	// Personalizacja przed pierwszym oknem: motyw, akcent i czcionka
	// obowiązują od razu, bez przebudowy kontrolek po starcie.
	currentPalette = paletteForSettings(settings)
	userFontScale = fontScaleForSettings(settings)
	createFonts()
	brushBG = cachedBrush(uintptr(currentPalette.BG))
	brushSidebar = cachedBrush(uintptr(currentPalette.Sidebar))
	brushInput = cachedBrush(uintptr(currentPalette.Input))
	brushCard = cachedBrush(uintptr(currentPalette.Card))
	registerCardClass()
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
	// Dopasuj startowe okno do obszaru roboczego (bez paska zadań),
	// zachowując proporcje. Inaczej na ekranie 1366×768 dolna karta
	// Startu lądowała poza ekranem.
	work := rect{0, 0, designW, designH}
	if r, _, _ := proc(user32, "SystemParametersInfoW").Call(0x0030, 0,
		uintptr(unsafe.Pointer(&work)), 0); r == 0 {
		screenW, _, _ := proc(user32, "GetSystemMetrics").Call(0)
		screenH, _, _ := proc(user32, "GetSystemMetrics").Call(1)
		work = rect{0, 0, int32(screenW), int32(screenH)}
	}
	workW, workH := work.Right-work.Left, work.Bottom-work.Top
	if workW > 0 && workH > 0 && (winW > workW || winH > workH) {
		fit := float64(workW) / float64(winW)
		if hFit := float64(workH) / float64(winH); hFit < fit {
			fit = hFit
		}
		winW = int32(float64(winW)*fit + 0.5)
		winH = int32(float64(winH)*fit + 0.5)
	}
	winX := work.Left + (workW-winW)/2
	winY := work.Top + (workH-winH)/2
	if winX < work.Left {
		winX = work.Left
	}
	if winY < work.Top {
		winY = work.Top
	}
	hwnd := createWindowEx(0, className,
		launcherName+" "+launcherVersion+" — launcher Horizona",
		wsOverlappedWindow|wsVisible|wsClipChildren, winX, winY, winW, winH, 0, 0)
	if hwnd == 0 {
		diagLog("CRITICAL", "start", "CreateWindowEx nie powiodło się")
		if diag != nil {
			diag.close(false)
		}
		os.Exit(1)
	}
	diagInfo("start", "okno główne utworzone w %s od startu procesu",
		time.Since(processStartedAt).Round(time.Millisecond))
	applyTitleBarTheme(hwnd)
	applyWindowOpacity(hwnd, settings)
	var client rect
	proc(user32, "GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&client)))
	app.layoutControls(client.Right, client.Bottom)
	proc(user32, "SetTimer").Call(hwnd, 1, 1000, 0)
	proc(user32, "ShowWindow").Call(hwnd, swShow)
	proc(user32, "UpdateWindow").Call(hwnd)
	diagTimed("start:pierwsze-okno", processStartedAt, nil)
	if prevCrash {
		// Bez modalnego okna przed pętlą komunikatów: baner z przyczyną
		// pokaże się z kolejki UI po starcie pętli, a watchdog nie zgłosi
		// fałszywego zawisu podczas dialogu.
		app.postToUI(func(string, error) { app.showCrashBanner() })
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
	watchdog.arm("petla-komunikatow")
	diagInfo("start", "pętla komunikatów uruchomiona")
	for {
		r, _, _ := proc(user32, "GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		if m.Message == 0x0100 && m.WParam == 0x09 && app != nil { // WM_KEYDOWN, VK_TAB
			shift, _, _ := proc(user32, "GetKeyState").Call(0x10) // VK_SHIFT
			if app.focusNextControl(int16(shift) < 0) {
				continue
			}
		}
		proc(user32, "TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
		proc(user32, "DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
	}
	diagInfo("zamkniecie", "pętla komunikatów zakończona")
	if diag != nil {
		diag.close(true)
	}
}
