//go:build windows

// Horizon Launcher Plus — pełny polski launcher Windows (Win32, bez CGO).
// Główny punkt wejścia do gry: Start/Graj, instalacja i aktualizacje,
// instancje, wersje, mody i paczki, ustawienia gry, serwery, logi oraz
// ustawienia launchera. Silnik, logowanie Microsoft i aktualizacje deleguje
// do oficjalnego launchera Horizona przez jego udokumentowane CLI.
package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")
)

const (
	wsOverlappedWindow = 0x00CF0000
	wsChild            = 0x40000000
	wsVisible          = 0x10000000
	wsBorder           = 0x00800000
	wsVScroll          = 0x00200000
	wsHScroll          = 0x00100000
	wsTabStop          = 0x00010000
	wsClipSiblings     = 0x04000000
	wsClipChildren     = 0x02000000
	wsExClientEdge     = 0x00000200

	bsPushButton      = 0x00000000
	bsDefPushButton   = 0x00000001
	bsAutoCheckbox    = 0x00000003
	bsGroupBox        = 0x00000007
	bsOwnerDraw       = 0x0000000B
	bsLeft            = 0x00000100
	esMultiline       = 0x00000004
	esAutoVScroll     = 0x00000040
	esReadOnly        = 0x00000800
	cbsDropDown       = 0x00000002
	cbsDropDownList   = 0x00000003
	cbsOwnerDrawFixed = 0x00000010
	cbsHasStrings     = 0x00000200
	lbsNotify         = 0x00000001
	lbsOwnerDrawFixed = 0x00000010
	lbsHasStrings     = 0x00000040
	ssLeft            = 0x00000000
	ssOwnerDraw       = 0x0000000D
	ssNotify          = 0x00000100

	wmDestroy         = 0x0002
	wmSize            = 0x0005
	wmClose           = 0x0010
	wmTimer           = 0x0113
	wmDPIChanged      = 0x02E0
	wmCommand         = 0x0111
	wmSetFont         = 0x0030
	wmDropFiles       = 0x0233
	wmCtlColorStatic  = 0x0138
	wmCtlColorEdit    = 0x0133
	wmCtlColorListBox = 0x0134
	wmCtlColorBtn     = 0x0135
	wmDrawItem        = 0x002B
	wmMeasureItem     = 0x002C
	wmApp             = 0x8000
	wmJobDone         = wmApp + 1

	cbSetItemHeight = 0x0153
	cbAddString     = 0x0143
	cbResetContent  = 0x014B
	cbGetCurSel     = 0x0147
	cbSetCurSel     = 0x014E
	cbnSelChange    = 1

	lbSetItemHeight = 0x01A0
	lbAddString     = 0x0180
	lbResetContent  = 0x0184
	lbGetCurSel     = 0x0188
	lbSetCurSel     = 0x0186

	bmGetCheck = 0x00F0
	bmSetCheck = 0x00F1

	mbOK              = 0x00000000
	mbYesNo           = 0x00000004
	mbIconError       = 0x00000010
	mbIconWarning     = 0x00000030
	mbIconInformation = 0x00000040
	idYes             = 6

	swHide = 0
	swShow = 5

	// SetWindowPos: HWND_TOP/HWND_BOTTOM oraz flagi bez ruszania
	// geometrii, aktywacji i repaintu całego okna.
	hwndTop       = 0
	hwndBottom    = 1
	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoActivate = 0x0010
)

// Kolory (COLORREF = BGR) pochodzą z personalizacji. Owner-draw jest
// statyczny: tło/mgławica są cache'owane, przyciski rysują się tylko
// przy własnym WM_DRAWITEM, bez timera hover i repaintu przy myszy.
var (
	currentPalette                                    = paletteForSettings(defaultLauncherSettings())
	brushBG, brushSidebar, brushInput, brushCard      uintptr
	uxtheme                                           = syscall.NewLazyDLL("uxtheme.dll")
	fontNormal, fontBold, fontTitle, fontBig, fontNav uintptr
	fontSmall, fontEyebrow, fontLogo                  uintptr
	appInstance                                       uintptr
	uiScale                                           = 1.0
	userFontScale                                     = 1.0
)

const (
	colorRoleNormal = iota
	colorRoleMuted
	colorRoleAccent
)

const (
	fontRoleNormal = iota
	fontRoleBold
	fontRoleTitle
	fontRoleBig
	fontRoleNav
	fontRoleSmall
	fontRoleEyebrow
	fontRoleLogo
)

var pendingFontRoles = map[uintptr]int{}

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }

type msg struct {
	HWnd    uintptr
	Message uint32
	_       uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	_       uint32
	_       uint32
}

func utf16Ptr(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	}
	return p
}

func utf16z(s string) []uint16 {
	encoded, _ := syscall.UTF16FromString(s)
	return encoded
}

func proc(dll *syscall.LazyDLL, name string) *syscall.LazyProc {
	return dll.NewProc(name)
}

func createWindowEx(exStyle uint32, className, title string, style uint32,
	x, y, w, h int32, parent uintptr, id uintptr) uintptr {
	if style&wsChild != 0 {
		// Dzieci nie malują po sobie nawzajem — koniec mrugania.
		style |= wsClipSiblings
	}
	hwnd, _, _ := proc(user32, "CreateWindowExW").Call(
		uintptr(exStyle), uintptr(unsafe.Pointer(utf16Ptr(className))),
		uintptr(unsafe.Pointer(utf16Ptr(title))),
		uintptr(style), uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent, id, appInstance, 0)
	return hwnd
}

func sendMessage(hwnd uintptr, message uint32, wparam, lparam uintptr) uintptr {
	r, _, _ := proc(user32, "SendMessageW").Call(hwnd, uintptr(message), wparam, lparam)
	return r
}

var lastControlText = map[uintptr]string{}

func setText(hwnd uintptr, text string) {
	if hwnd == 0 || lastControlText[hwnd] == text {
		return
	}
	lastControlText[hwnd] = text
	proc(user32, "SetWindowTextW").Call(hwnd,
		uintptr(unsafe.Pointer(utf16Ptr(text))))
	if app != nil {
		if idx, ok := app.ctlByHwnd[hwnd]; ok && idx < len(app.ctls) {
			c := app.ctls[idx]
			if c.visible && (c.kind == ctlKindLabel || c.kind == ctlKindProfileName) {
				if c.laidOut {
					rc := rect{c.lastX, c.lastY, c.lastX + c.lastW, c.lastY + c.lastH}
					proc(user32, "InvalidateRect").Call(app.hwnd,
						uintptr(unsafe.Pointer(&rc)), 1)
				}
				proc(user32, "InvalidateRect").Call(hwnd, 0, 0)
			}
		}
	}
}

func getText(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	length, _, _ := proc(user32, "GetWindowTextLengthW").Call(hwnd)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	proc(user32, "GetWindowTextW").Call(hwnd,
		uintptr(unsafe.Pointer(&buf[0])), length+1)
	return syscall.UTF16ToString(buf)
}

func setFont(hwnd, font uintptr) {
	sendMessage(hwnd, wmSetFont, font, 0)
	switch font {
	case fontBold:
		pendingFontRoles[hwnd] = fontRoleBold
	case fontTitle:
		pendingFontRoles[hwnd] = fontRoleTitle
	case fontBig:
		pendingFontRoles[hwnd] = fontRoleBig
	case fontNav:
		pendingFontRoles[hwnd] = fontRoleNav
	case fontSmall:
		pendingFontRoles[hwnd] = fontRoleSmall
	case fontEyebrow:
		pendingFontRoles[hwnd] = fontRoleEyebrow
	case fontLogo:
		pendingFontRoles[hwnd] = fontRoleLogo
	default:
		pendingFontRoles[hwnd] = fontRoleNormal
	}
}

func fontForRole(role int) uintptr {
	switch role {
	case fontRoleBold:
		return fontBold
	case fontRoleTitle:
		return fontTitle
	case fontRoleBig:
		return fontBig
	case fontRoleNav:
		return fontNav
	case fontRoleSmall:
		return fontSmall
	case fontRoleEyebrow:
		return fontEyebrow
	case fontRoleLogo:
		return fontLogo
	default:
		return fontNormal
	}
}

var lastEnabledState = map[uintptr]bool{}

func enableWindow(hwnd uintptr, enabled bool) {
	if hwnd == 0 {
		return
	}
	if prev, ok := lastEnabledState[hwnd]; ok && prev == enabled {
		return
	}
	lastEnabledState[hwnd] = enabled
	var flag uintptr
	if enabled {
		flag = 1
	}
	proc(user32, "EnableWindow").Call(hwnd, flag)
}

func showWindow(hwnd uintptr, show bool) {
	cmd := uintptr(swHide)
	if show {
		cmd = swShow
	}
	proc(user32, "ShowWindow").Call(hwnd, cmd)
}

func messageBox(parent uintptr, text, title string, flags uint32) int {
	// Modalny dialog ma własną pętlę komunikatów; timer heartbeat okna
	// głównego może wtedy nie bić, więc watchdog jest wstrzymany.
	watchdog.beginModal()
	defer watchdog.endModal()
	r, _, _ := proc(user32, "MessageBoxW").Call(parent,
		uintptr(unsafe.Pointer(utf16Ptr(text))),
		uintptr(unsafe.Pointer(utf16Ptr(title))), uintptr(flags))
	return int(r)
}

func confirmBox(parent uintptr, title, body string) bool {
	return messageBox(parent, body, title, mbYesNo|mbIconWarning) == idYes
}

func makeFont(height int32, bold bool) uintptr {
	weight := int32(400)
	if bold {
		weight = 650
	}
	return makeFontWeight(height, weight)
}

func makeFontWeight(height, weight int32) uintptr {
	font, _, _ := proc(gdi32, "CreateFontW").Call(
		uintptr(height), 0, 0, 0, uintptr(weight), 0, 0, 0,
		1, 0, 0, 5, 0, uintptr(unsafe.Pointer(utf16Ptr("Segoe UI"))))
	return font
}

func scaledFontSize(size float64) int32 {
	h := int32(size*uiScale*userFontScale + 0.5)
	if h < 9 {
		h = 9
	}
	return -h
}

// createFonts (re)tworzy zestaw fontów dla bieżącej skali UI/DPI.
func createFonts() {
	fontNormal = makeFontWeight(scaledFontSize(14), 400)
	fontBold = makeFontWeight(scaledFontSize(14), 650)
	fontTitle = makeFontWeight(scaledFontSize(30), 750)
	fontBig = makeFontWeight(scaledFontSize(28), 800)
	fontNav = makeFontWeight(scaledFontSize(13), 600)
	fontSmall = makeFontWeight(scaledFontSize(11), 400)
	fontEyebrow = makeFontWeight(scaledFontSize(10), 700)
	fontLogo = makeFontWeight(scaledFontSize(25), 800)
}

func makeBrush(color uintptr) uintptr {
	brush, _, _ := proc(gdi32, "CreateSolidBrush").Call(color)
	return brush
}

func envMap() map[string]string {
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if idx := strings.Index(kv, "="); idx > 0 {
			env[kv[:idx]] = kv[idx+1:]
		}
	}
	return env
}

// ---------- sekcje i identyfikatory ----------

const (
	secStart = iota
	secInstall
	secInstances
	secVersions
	secMods
	secGameSettings
	secServers
	secLogs
	secLauncherSettings
	secCount
)

var sectionPlainNames = []string{
	"Start / Graj", "Instalacja i aktualizacje", "Instancje", "Wersje / buildy",
	"Mody i paczki", "Ustawienia gry", "Serwery", "Logi i diagnostyka",
	"Ustawienia launchera",
}

var sectionEyebrows = []string{
	"HORIZON  •  GOTOWY DO GRY",
	"OFICJALNY HORIZON  •  AKTUALIZACJE",
	"ŚWIATY  •  MODY  •  USTAWIENIA",
	"BUILDY  •  PODPISANE WYDANIA",
	"KONWERSJA  •  CACHE  •  PACZKI",
	"RENDER  •  LOD  •  ZOOM",
	"MULTIPLAYER  •  HOSTING",
	"DIAGNOSTYKA  •  BENCHMARK FPS",
	"PREFERENCJE  •  DANE LOKALNE",
}

var sectionNames = []string{
	"Start / Graj",
	"Instalacja i aktualizacje",
	"Instancje",
	"Wersje / buildy",
	"Mody i paczki",
	"Ustawienia gry",
	"Serwery",
	"Logi i diagnostyka",
	"Ustawienia launchera",
}

const (
	idNavBase = 3000

	idHomeInstanceCombo = 4001
	idHomeVersionCombo  = 4002
	idHomeAccountCombo  = 4003
	idPlay              = 4004
	idSignIn            = 4005
	idRefreshStatus     = 4006
	idAccountSelect     = 4007
	idAccountRefresh    = 4008
	idAccountSignOut    = 4009
	idHomePresetCombo   = 4010
	idHomeApplyPreset   = 4011
	idJoinCode          = 4012
	idOpenOfficial      = 4013

	idInstallHorizon   = 4101
	idOpenDownloadPage = 4102
	idCheckUpdates     = 4103
	idDoUpdate         = 4104
	idPrepare          = 4105
	idPrepareDownload  = 4106
	idRepair           = 4107
	idReleaseNotes     = 4108

	idInstList       = 4201
	idInstCreate     = 4202
	idInstClone      = 4203
	idInstRename     = 4204
	idInstDelete     = 4205
	idInstSelect     = 4206
	idInstOpenFolder = 4207
	idInstExport     = 4208
	idInstImport     = 4209
	idInstRefresh    = 4210
	idInstPickFolder = 4211

	idVerList         = 4301
	idVerRefreshInst  = 4302
	idVerRefreshAvail = 4303
	idVerInstall      = 4304
	idVerRemove       = 4305
	idVerSetInstance  = 4306
	idVerPrepare      = 4307

	idModPickFile     = 4401
	idModInstall      = 4402
	idModForce        = 4403
	idModsList        = 4404
	idModEnable       = 4405
	idModDisable      = 4406
	idModsRefresh     = 4407
	idModSearch       = 4408
	idModInstallProj  = 4409
	idModsUpdateCheck = 4410
	idModsUpdate      = 4411
	idPackKindCombo   = 4412
	idPacksList       = 4413
	idPackAdd         = 4414
	idPackOn          = 4415
	idPackOff         = 4416
	idPackRemove      = 4417
	idWorldCombo      = 4418
	idDatapacksList   = 4419
	idDatapackAdd     = 4420
	idDatapackRemove  = 4421
	idPacksRefresh    = 4422

	idGamePresetCombo = 4501
	idGameApplyPreset = 4502
	idGameApplyCustom = 4503
	idBackupsList     = 4504
	idBackupRestore   = 4505
	idGameRefresh     = 4506
	idLODCombo        = 4507
	idGameZoomInstall = 4508
	idGameZoomApply   = 4509
	idGameZoomPreset0 = 4510 // + indeks presetu zoomu (0..6)

	idSrvList       = 4601
	idSrvAdd        = 4602
	idSrvRemove     = 4603
	idSrvJoin       = 4604
	idSrvRefresh    = 4605
	idHostedList    = 4606
	idHostedCreate  = 4607
	idHostedStart   = 4608
	idHostedStop    = 4609
	idHostedStatus  = 4610
	idHostedLogs    = 4611
	idHostedForget  = 4612
	idHostedRefresh = 4613

	idLogGame       = 4701
	idLogLauncher   = 4702
	idLogCrash      = 4703
	idLogCopy       = 4704
	idLogOpenDir    = 4705
	idSelfTest      = 4706
	idBenchmark     = 4707
	idSystemInfo    = 4708
	idLogOwn        = 4709
	idLogReportCopy = 4710
	idLogReportSave = 4711
	idLogClear      = 4712
	idLogOpenOwnDir = 4713

	idSetSave                 = 4801
	idSetPickCLI              = 4802
	idSetOpenData             = 4803
	idSetOpenHorizon          = 4804
	idSetWhileCombo           = 4805
	idSetCheckUpd             = 4806
	idSetPresetCombo          = 4807
	idSetThemeCombo           = 4808
	idSetAccentCombo          = 4809
	idSetFontCombo            = 4810
	idSetOpacityCombo         = 4811
	idSetApplyPersonalization = 4812
	idSetResetPersonalization = 4813
	idProfile                 = 4901
	idProfileAvatar           = 4902
	idCrashBannerCard         = 4903
	idCrashCauseShow          = 4904
	idCrashCauseLogs          = 4905
	idCrashCauseHide          = 4906
	idStartBadge              = 4907
)

// ---------- stan aplikacji ----------

const (
	ctlKindNormal = iota
	ctlKindLabel
	ctlKindButton
	ctlKindNav
	ctlKindCard
	ctlKindField
	ctlKindBadge
	ctlKindProfileName
	ctlKindAvatar
	ctlKindCombo
	ctlKindEdit
	ctlKindList
	ctlKindCheck
	ctlKindGroup
)

type ctl struct {
	hwnd      uintptr
	section   int // -1 = zawsze widoczna (nagłówek/sidebar/status)
	x, y      int32
	w, h      int32
	fontRole  int
	colorRole int
	kind      int
	id        int
	visible   bool
	// Ostatni zastosowany prostokąt — layout pomija niezmienione kontrolki.
	lastX, lastY, lastW, lastH int32
	laidOut                    bool
}

type jobDone struct {
	msg          string
	err          error
	after        func(msg string, err error)
	releasesBusy bool
}

type launcherApp struct {
	hwnd         uintptr
	section      int
	ctls         []ctl
	navBtns      []uintptr
	sectionBuilt [secCount]bool

	building     bool
	ctlByHwnd    map[uintptr]int
	prevCrash    bool
	prevCause    crashCause
	crashBanner  bool
	startedAt    time.Time
	layoutScale  float64
	layoutOffX   int32
	layoutOffY   int32
	metrics      layoutMetrics
	dpiScale     float64
	layoutW      int32
	layoutH      int32
	refreshGen   uint64
	startupCheck bool

	env          map[string]string
	home         string
	settings     LauncherSettings
	settingsFile string
	cli          string

	instances    []InstanceCandidate
	cliInstances []CLIInstance
	accounts     []AccountInfo
	versions     []string
	accountKnown bool
	homeScan     instanceScan
	scanCache    map[string]instanceScan
	modsDirty    bool
	gameDirty    bool
	refreshGate  refreshGate
	scanGate     refreshGate
	serversGate  refreshGate
	loading      bool
	updateCheck  bool
	mods         []InstalledMod
	packs        []PackInfo
	datapacks    []PackInfo
	worlds       []string
	servers      []Server
	hosted       []string
	backups      []string

	analysis    *FileAnalysis
	currentFile string
	packKind    string // dla .zip resource/shader/datapack
	busy        bool
	gameRunning bool

	statusLabel     uintptr
	profileName     uintptr
	profileAvatar   uintptr
	startBadge      uintptr
	homeStatus      uintptr
	crashBannerText uintptr
	gameStatus      uintptr
	lastPlayed      uintptr
	playBtn         uintptr
	refreshBtn      uintptr

	homeInstanceCombo, homeVersionCombo, homeAccountCombo uintptr
	homePresetCombo, joinCodeEdit, homeZoomHint           uintptr

	installStatus uintptr

	instList, instNameEdit, instInfo uintptr

	verList, verInfo uintptr

	modFileEdit, modVerdict, modReport, modForceCheck uintptr
	modsList, modSearchEdit                           uintptr
	packKindCombo, packsList                          uintptr
	worldCombo, datapacksList                         uintptr

	gamePresetCombo, gamePresetDesc, gameCurrent uintptr
	zoomStatus, zoomMaxEdit, zoomHint            uintptr
	renderEdit, lodCombo, backupsList            uintptr

	srvList, srvNameEdit, srvAddrEdit   uintptr
	hostedList, hostedNameEdit, srvInfo uintptr

	logEdit uintptr

	setCLIEdit, setWhileCombo, setCheckUpd, setPresetCombo, aboutEdit uintptr
	setThemeCombo, setAccentCombo, setFontCombo, setOpacityCombo      uintptr

	mu      sync.Mutex
	pending []jobDone

	settingsSaveMu      sync.Mutex
	settingsSavePending *LauncherSettings
	settingsSaving      bool
}

var app *launcherApp

// register zapisuje projektowe współrzędne kontrolki podane przy
// tworzeniu — bez GetWindowRect/ScreenToClient na każdą kontrolkę.
var nextCtlKind, nextCtlID int
var nextCtlRaw bool

// register zapisuje współrzędne projektowe siatki 1.4.4 bez żadnej
// ukrytej transformacji. Start i pozostałe sekcje używają tego samego
// układu: treść x 236..1180, y 148..768.
func (a *launcherApp) register(hwnd uintptr, section int, x, y, w, h int32) uintptr {
	role := pendingFontRoles[hwnd]
	kind, id := nextCtlKind, nextCtlID
	nextCtlKind, nextCtlID, nextCtlRaw = ctlKindNormal, 0, false
	a.ctls = append(a.ctls, ctl{
		hwnd: hwnd, section: section, x: x, y: y, w: w, h: h,
		fontRole: role, kind: kind, id: id,
	})
	if a.ctlByHwnd == nil {
		a.ctlByHwnd = map[uintptr]int{}
	}
	a.ctlByHwnd[hwnd] = len(a.ctls) - 1
	if isBackgroundCtlKind(kind) {
		setWindowZOrder(hwnd, hwndBottom)
	}
	return hwnd
}

func isBackgroundCtlKind(kind int) bool {
	return kind == ctlKindCard || kind == ctlKindField || kind == ctlKindGroup
}

func isCrashBannerID(id int) bool {
	return id == idCrashBannerCard || id == idCrashCauseShow ||
		id == idCrashCauseLogs || id == idCrashCauseHide
}

func setWindowZOrder(hwnd uintptr, insertAfter uintptr) {
	if hwnd == 0 {
		return
	}
	proc(user32, "SetWindowPos").Call(hwnd, insertAfter, 0, 0, 0, 0,
		swpNoSize|swpNoMove|swpNoActivate)
}

// applyZOrder naprawia przyczynę pustych kart z 1.4.2. Karty i ramki
// pól są osobnymi oknami dziecięcymi z nieprzezroczystym tłem; bez
// jawnej kolejności Z wcześniej utworzona karta potrafiła przykryć
// etykiety, combo i przyciski utworzone po niej.
//
// Kolejność od wierzchu: treść w odwrotnej kolejności tworzenia
// (baner crasha i awatar na górze), potem tła w odwrotnej kolejności
// tworzenia (karta banera nad trzecią kartą, ramki nad kartami,
// ale zawsze pod treścią). Bez repaintu całego okna i bez timera.
func (a *launcherApp) applyZOrder() {
	if a == nil || a.hwnd == 0 {
		return
	}
	for i := len(a.ctls) - 1; i >= 0; i-- {
		if isBackgroundCtlKind(a.ctls[i].kind) {
			setWindowZOrder(a.ctls[i].hwnd, hwndBottom)
		}
	}
	for i := range a.ctls {
		if !isBackgroundCtlKind(a.ctls[i].kind) {
			setWindowZOrder(a.ctls[i].hwnd, hwndTop)
		}
	}
}

// applyVisibility pokazuje dokładnie bieżącą sekcję (i baner tylko na
// Starcie, gdy jest włączony), niezależnie od tego, czy switchSection
// uznał przełączenie za „zmianę”. To naprawia pierwszy Start: kontrolki
// powstają bez WS_VISIBLE, a section/sectionBuilt już wskazywały Start,
// więc stara ścieżka changed=false niczego nie pokazywała.
func (a *launcherApp) applyVisibility() {
	if a == nil {
		return
	}
	for i := range a.ctls {
		c := &a.ctls[i]
		want := c.section == -1 || c.section == a.section
		if isCrashBannerID(c.id) {
			want = a.crashBanner && a.section == secStart
		}
		if c.visible != want {
			c.visible = want
			showWindow(c.hwnd, want)
		}
	}
	a.applyZOrder()
	// Duchy poprzednich sekcji: samo ShowWindow(SW_HIDE) nie zawsze
	// odmalowuje kartę/tło pod ukrytą kontrolką przy WS_CLIPCHILDREN.
	// Jednorazowy RedrawWindow obszaru treści z ERASE+ALLCHILDREN po
	// przełączeniu sekcji usuwa artefakty bez timera i bez repaintu
	// przy ruchu myszy.
	if a.hwnd != 0 && a.layoutW > 0 && a.layoutH > 0 {
		m := a.metrics
		rc := rect{m.SidebarW, m.HeaderH, a.layoutW, a.layoutH}
		proc(user32, "RedrawWindow").Call(a.hwnd,
			uintptr(unsafe.Pointer(&rc)), 0,
			0x0001|0x0004|0x0080|0x0100) // INVALIDATE|ERASE|ALLCHILDREN|UPDATENOW
	}
}

func (a *launcherApp) trackAlways(hwnd uintptr, x, y, w, h int32) uintptr {
	a.register(hwnd, -1, x, y, w, h)
	a.ctls[len(a.ctls)-1].visible = true // sidebar tworzony z wsVisible
	return hwnd
}

func (a *launcherApp) setColorRole(hwnd uintptr, role int) {
	if idx, ok := a.ctlByHwnd[hwnd]; ok && idx < len(a.ctls) {
		a.ctls[idx].colorRole = role
	}
}

// layoutControls stosuje responsywną siatkę 1.4.4. Sidebar trzyma się
// lewej krawędzi, profil prawej, treść ma płynną szerokość z limitem i
// jest wyśrodkowana w strefie treści. Maksymalizacja nie rozciąga
// przycisków bez sensu ani nie zostawia letterboxu.
func (a *launcherApp) layoutControls(clientW, clientH int32) {
	if a == nil || a.building || clientW <= 0 || clientH <= 0 {
		return
	}
	needsLayout := clientW != a.layoutW || clientH != a.layoutH
	if !needsLayout {
		for i := range a.ctls {
			c := &a.ctls[i]
			if (c.section == -1 || c.section == a.section) && !c.laidOut {
				needsLayout = true
				break
			}
		}
	}
	if !needsLayout {
		return
	}
	sizeChanged := clientW != a.layoutW || clientH != a.layoutH
	a.layoutW, a.layoutH = clientW, clientH
	dpi := a.dpiScale
	if dpi <= 0 {
		dpi = uiScale
	}
	m := computeLayoutMetrics(clientW, clientH, dpi, userFontScale)
	a.metrics = m
	a.layoutScale = m.FontScale
	a.layoutOffX = m.ContentX - contentX
	a.layoutOffY = m.ContentY - contentTop
	if sizeChanged {
		invalidateBackgroundCache()
	}
	fontScaleChanged := uiScale == 0 ||
		m.FontScale-uiScale > 0.015 || uiScale-m.FontScale > 0.015
	if fontScaleChanged {
		oldFonts := []uintptr{fontNormal, fontBold, fontTitle, fontBig,
			fontNav, fontSmall, fontEyebrow, fontLogo}
		uiScale = m.FontScale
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
	for i := range a.ctls {
		c := &a.ctls[i]
		if c.section != -1 && c.section != a.section {
			continue
		}
		x, y, w, h := a.mapControlRect(c, m)
		if c.laidOut && c.lastX == x && c.lastY == y && c.lastW == w && c.lastH == h {
			if fontScaleChanged && c.visible {
				proc(user32, "InvalidateRect").Call(c.hwnd, 0, 0)
			}
			continue
		}
		c.lastX, c.lastY, c.lastW, c.lastH, c.laidOut = x, y, w, h, true
		windowH := h
		if c.kind == ctlKindCombo {
			windowH = h + round32(244*m.FontScale)
			sendMessage(c.hwnd, cbSetItemHeight, ^uintptr(0),
				uintptr(round32(30*m.FontScale)))
			sendMessage(c.hwnd, cbSetItemHeight, 0,
				uintptr(round32(28*m.FontScale)))
			// Długie nazwy instancji/kont mają być czytelne na liście.
			dropped := w
			if minDropped := round32(360 * m.FontScale); dropped < minDropped {
				dropped = minDropped
			}
			sendMessage(c.hwnd, 0x0160, uintptr(dropped), 0) // CB_SETDROPPEDWIDTH
		}
		if c.kind == ctlKindList {
			sendMessage(c.hwnd, lbSetItemHeight, 0,
				uintptr(round32(28*m.FontScale)))
		}
		proc(user32, "MoveWindow").Call(c.hwnd,
			uintptr(x), uintptr(y), uintptr(w), uintptr(windowH), 1)
	}
	a.applyZOrder()
	if sizeChanged && a.hwnd != 0 {
		proc(user32, "InvalidateRect").Call(a.hwnd, 0, 1)
	}
}

// mapControlRect: sekcje mapujemy przez siatkę treści; nagłówek/sidebar
// kotwiczymy do krawędzi okna, żeby po maksymalizacji profil był przy
// prawej krawędzi, a status sidebara przy dolnej.
func (a *launcherApp) mapControlRect(c *ctl, m layoutMetrics) (int32, int32, int32, int32) {
	fs := m.FontScale
	if c.section >= 0 {
		return m.mapContentRect(c.x, c.y, c.w, c.h)
	}
	switch c.kind {
	case ctlKindProfileName:
		w := round32(262 * fs)
		avatar := round32(56 * fs)
		return m.ClientW - round32(28*fs) - avatar - round32(14*fs) - w,
			round32(24 * fs), w, round32(56 * fs)
	case ctlKindAvatar:
		size := round32(56 * fs)
		return m.ClientW - round32(28*fs) - size, round32(24 * fs), size, size
	case ctlKindNav:
		index := c.id - idNavBase
		return round32(12 * fs),
			m.HeaderH + round32(float64(14+index*48)*fs),
			m.SidebarW - round32(24*fs), round32(44 * fs)
	}
	// Logo/podpis u góry, informacje i status przy dole sidebara.
	if c.y >= 650 {
		bottom := m.ClientH - round32(18*fs)
		if c.y >= 740 {
			return round32(20 * fs), bottom - round32(44*fs),
				m.SidebarW - round32(40*fs), round32(44 * fs)
		}
		return round32(20 * fs), bottom - round32(132*fs),
			m.SidebarW - round32(40*fs), round32(76 * fs)
	}
	return round32(float64(c.x) * fs), round32(float64(c.y) * fs),
		round32(float64(c.w) * fs), round32(float64(c.h) * fs)
}

func (a *launcherApp) designPoint(x, y int32) (int32, int32) {
	m := a.metrics
	if m.ScaleX <= 0 || m.ScaleY <= 0 {
		return x, y
	}
	return contentX + round32(float64(x-m.ContentX)/m.ScaleX),
		contentTop + round32(float64(y-m.ContentY)/m.ScaleY)
}

func (a *launcherApp) scaledRect(x, y, w, h int32) rect {
	m := a.metrics
	if m.ScaleX <= 0 {
		m = computeLayoutMetrics(designW, designH, 1, 1)
	}
	px, py, pw, ph := m.mapContentRect(x, y, w, h)
	return rect{px, py, px + pw, py + ph}
}

func (a *launcherApp) setStatus(text string) { setText(a.statusLabel, text) }

func isTabStopKind(kind int) bool {
	switch kind {
	case ctlKindButton, ctlKindNav, ctlKindProfileName, ctlKindCombo,
		ctlKindEdit, ctlKindList, ctlKindCheck:
		return true
	default:
		return false
	}
}

// focusNextControl obsługuje Tab/Shift+Tab bez IsDialogMessage, które
// mogłoby przejmować strzałki list/combo i Enter w edytorach. Focus
// chodzi tylko po widocznych kontrolkach bieżącej sekcji i sidebara.
func (a *launcherApp) focusNextControl(reverse bool) bool {
	if a == nil {
		return false
	}
	var stops []uintptr
	for _, c := range a.ctls {
		if c.visible && isTabStopKind(c.kind) {
			stops = append(stops, c.hwnd)
		}
	}
	if len(stops) == 0 {
		return false
	}
	focus, _, _ := proc(user32, "GetFocus").Call()
	idx := -1
	for i, hwnd := range stops {
		if hwnd == focus {
			idx = i
			break
		}
	}
	if idx < 0 {
		if reverse {
			idx = len(stops) - 1
		} else {
			idx = 0
		}
	} else if reverse {
		idx = (idx - 1 + len(stops)) % len(stops)
	} else {
		idx = (idx + 1) % len(stops)
	}
	proc(user32, "SetFocus").Call(stops[idx])
	return true
}

// switchSection buduje sekcję leniwie przy pierwszym wejściu, układa
// tylko jej kontrolki i zawsze stosuje widoczność oraz kolejność Z.
// Także gdy section już równa się celowi (pierwszy Start po budowie):
// kontrolki powstają ukryte i muszą zostać jawnie pokazane. Bez
// InvalidateRect/RedrawWindow całego okna i bez timera hover.
func (a *launcherApp) switchSection(section int) {
	if section < 0 || section >= secCount {
		return
	}
	changed := a.section != section || !a.sectionBuilt[section]
	a.section = section
	a.ensureSection(section)
	if changed {
		diagInfo("ui", "sekcja: %s", sectionPlainNames[section])
		diagSetOp("sekcja:" + sectionPlainNames[section])
		for _, btn := range a.navBtns {
			proc(user32, "InvalidateRect").Call(btn, 0, 0)
		}
	}
	if a.layoutW > 0 && a.layoutH > 0 {
		a.layoutControls(a.layoutW, a.layoutH)
	}
	a.applyVisibility()
	if focus, _, _ := proc(user32, "GetFocus").Call(); focus != 0 {
		if idx, ok := a.ctlByHwnd[focus]; ok && idx < len(a.ctls) &&
			!a.ctls[idx].visible && section < len(a.navBtns) {
			proc(user32, "SetFocus").Call(a.navBtns[section])
		}
	}
	switch section {
	case secMods:
		if a.modsDirty {
			a.refreshModsAndPacks()
		}
	case secGameSettings:
		if a.gameDirty {
			a.refreshGameSettings()
		}
	case secServers:
		a.refreshServers(false)
	case secLogs:
		a.refreshOwnLog()
	}
}

func (a *launcherApp) postToUI(after func(msg string, err error)) {
	a.mu.Lock()
	a.pending = append(a.pending, jobDone{after: after})
	a.mu.Unlock()
	proc(user32, "PostMessageW").Call(a.hwnd, wmJobDone, 0, 0)
}

// updateBusyUI: samo odświeżanie statusu w tle nigdy nie blokuje GRAJ
// ani przycisku odświeżania — znana instancja z cache ma działać od razu.
func (a *launcherApp) updateBusyUI() {
	if a.playBtn != 0 {
		if a.gameRunning {
			setText(a.playBtn, "URUCHAMIANIE…")
			enableWindow(a.playBtn, false)
		} else if a.busy {
			// Operacja w tle nie zmienia GRAJ w „PRACUJĘ…”: przycisk
			// zostaje czytelny, tylko chwilowo nieaktywny.
			setText(a.playBtn, "GRAJ")
			enableWindow(a.playBtn, false)
		} else {
			setText(a.playBtn, "GRAJ")
			enableWindow(a.playBtn, true)
		}
	}
	if a.refreshBtn != 0 {
		enableWindow(a.refreshBtn, !a.busy && !a.gameRunning)
	}
}

// runAsync wykonuje pracę w tle; after wraca na wątek GUI.
func (a *launcherApp) runAsync(label string,
	work func() (string, error), after func(msg string, err error)) {
	if a.busy {
		diagWarn("zadanie", "odrzucono (poprzednie trwa): %s", label)
		a.setStatus("Poczekaj — poprzednie zadanie jeszcze trwa.")
		return
	}
	a.busy = true
	a.setStatus(label)
	a.updateBusyUI()
	diagInfo("zadanie", "start: %s", label)
	diagSetOp(label)
	started := time.Now()
	guardGo("zadanie:"+label, func() {
		var msg string
		var err error
		if workErr := guard("zadanie:"+label, func() error {
			msg, err = work()
			return nil
		}); workErr != nil {
			err = workErr
		}
		diagTimed("zadanie:"+label, started, err)
		a.mu.Lock()
		a.pending = append(a.pending, jobDone{msg: msg, err: err, after: after, releasesBusy: true})
		a.mu.Unlock()
		proc(user32, "PostMessageW").Call(a.hwnd, wmJobDone, 0, 0)
	}, func(err error) {
		a.postToUI(func(string, error) {
			a.busy = false
			a.updateBusyUI()
			a.setStatus("Błąd: " + err.Error())
			messageBox(a.hwnd, err.Error(), "Błąd", mbOK|mbIconError)
		})
	})
}

func (a *launcherApp) handleJobs() {
	a.mu.Lock()
	jobs := a.pending
	a.pending = nil
	a.mu.Unlock()
	for _, job := range jobs {
		if job.releasesBusy {
			a.busy = false
			a.updateBusyUI()
		}
		if job.after != nil {
			if err := guard("ui:callback", func() error {
				job.after(job.msg, job.err)
				return nil
			}); err != nil {
				cause := classifyCrashCause(err.Error())
				a.setStatus(cause.Short())
				messageBox(a.hwnd, cause.Text()+"\n\nSzczegół techniczny: "+err.Error(),
					cause.Title, mbOK|mbIconError)
			}
		} else if job.err != nil {
			cause := classifyCrashCause(job.err.Error())
			a.setStatus(cause.Short())
			messageBox(a.hwnd, cause.Text()+"\n\nSzczegół techniczny: "+job.err.Error(),
				cause.Title, mbOK|mbIconError)
		} else if job.msg != "" {
			a.setStatus(job.msg)
		}
	}
}

// cliAsync uruchamia polecenie oficjalnego CLI w tle.
func (a *launcherApp) cliAsync(label string, timeout time.Duration,
	args []string, after func(output string, err error)) {
	cli := a.cli
	if cli == "" {
		messageBox(a.hwnd,
			"Nie znaleziono oficjalnego launchera Horizona.\n\nPrzejdź do sekcji „Instalacja i aktualizacje” i zainstaluj go z oficjalnego źródła. Logowanie Microsoft i silnik gry obsługuje oficjalny launcher — ten program nim steruje.",
			"Brak Horizona", mbOK|mbIconWarning)
		a.switchSection(secInstall)
		return
	}
	a.runAsync(label, func() (string, error) {
		result := runHorizonCLI(cli, timeout, args...)
		if result.Err != nil {
			detail := result.Output
			if detail != "" {
				detail = "\n\n" + detail
			}
			return result.Output, fmt.Errorf("%v%s", result.Err, detail)
		}
		return result.Output, nil
	}, after)
}

func (a *launcherApp) selectedInstance() (InstanceCandidate, bool) {
	for _, inst := range a.instances {
		if inst.Path != "" && sameInstancePath(inst.Path, a.settings.SelectedInstancePath) {
			return inst, true
		}
	}
	wanted := sanitizeCLIInstanceName(a.settings.SelectedInstanceCLI)
	if wanted == "" {
		wanted = sanitizeCLIInstanceName(a.settings.SelectedInstanceName)
	}
	if wanted != "" {
		for _, inst := range a.instances {
			if strings.EqualFold(inst.CLIArgName(), wanted) {
				return inst, true
			}
		}
	}
	for _, inst := range a.instances {
		if inst.CLISelected {
			return inst, true
		}
	}
	if len(a.instances) > 0 {
		return a.instances[0], true
	}
	return InstanceCandidate{}, false
}

// saveSettings zapisuje ustawienia asynchronicznie i łączy szybkie
// kolejne zapisy w jeden — wątek UI nie czeka na dysk przy odświeżaniu.
func (a *launcherApp) saveSettings() {
	a.settings.HorizonCLIPath = a.cli
	snapshot := a.settings
	a.settingsSaveMu.Lock()
	a.settingsSavePending = &snapshot
	if a.settingsSaving {
		a.settingsSaveMu.Unlock()
		return
	}
	a.settingsSaving = true
	a.settingsSaveMu.Unlock()
	guardGo("ustawienia:zapis", func() {
		for {
			a.settingsSaveMu.Lock()
			pending := a.settingsSavePending
			a.settingsSavePending = nil
			if pending == nil {
				a.settingsSaving = false
				a.settingsSaveMu.Unlock()
				return
			}
			a.settingsSaveMu.Unlock()
			if err := saveLauncherSettings(a.settingsFile, *pending); err != nil {
				diagError("ustawienia", "zapis ustawień nieudany: %v", err)
			}
		}
	}, nil)
}

// flushSettingsSave domyka zapis przy zamykaniu okna (jeden zapis,
// serializowany z zapisem asynchronicznym przez settingsWriteMu).
func (a *launcherApp) flushSettingsSave() {
	a.settings.HorizonCLIPath = a.cli
	if err := saveLauncherSettings(a.settingsFile, a.settings); err != nil {
		diagError("ustawienia", "końcowy zapis ustawień nieudany: %v", err)
	}
}

// ---------- budowanie kontrolek ----------

func (a *launcherApp) label(section int, text string, x, y, w, h int32, bold bool) uintptr {
	nextCtlKind = ctlKindLabel
	hwnd := createWindowEx(0, "STATIC", text, wsChild|ssOwnerDraw, x, y, w, h, a.hwnd, 0)
	if bold {
		setFont(hwnd, fontBold)
	} else {
		setFont(hwnd, fontNormal)
	}
	return a.register(hwnd, section, x, y, w, h)
}

func (a *launcherApp) title(section int, text string) {
	// Bez mega-karty: tytuł sekcji stoi na tle okna, treść zaczyna się
	// w kartach poniżej. Eyebrow/tytuł mają stałe, równe odstępy i nie
	// nachodzą na opis sekcji (opis builderzy stawiają na y=206).
	eyebrow := a.label(section, sectionEyebrows[section], contentX, contentTop, contentW, 16, true)
	setFont(eyebrow, fontEyebrow)
	a.ctls[len(a.ctls)-1].fontRole = fontRoleEyebrow
	a.setColorRole(eyebrow, colorRoleAccent)
	hwnd := a.label(section, text, contentX, contentTop+18, contentW, 36, true)
	setFont(hwnd, fontTitle)
	a.ctls[len(a.ctls)-1].fontRole = fontRoleTitle
}

// group tworzy zaokrągloną kartę (własna klasa, statyczny WM_PAINT).
// Karta jest tłem: register/applyZOrder trzymają ją pod treścią,
// niezależnie od kolejności tworzenia okien dziecięcych.
func (a *launcherApp) group(section int, text string, x, y, w, h int32) uintptr {
	hwnd := createWindowEx(0, cardClassName, text, wsChild,
		x, y, w, h, a.hwnd, 0)
	setFont(hwnd, fontBold)
	nextCtlKind = ctlKindCard
	a.register(hwnd, section, x, y, w, h)
	a.setColorRole(hwnd, colorRoleAccent)
	return hwnd
}

func (a *launcherApp) groupRaw(section int, text string, x, y, w, h int32) uintptr {
	nextCtlRaw = true
	return a.group(section, text, x, y, w, h)
}

func (a *launcherApp) labelRaw(section int, text string, x, y, w, h int32, bold bool) uintptr {
	nextCtlRaw = true
	return a.label(section, text, x, y, w, h, bold)
}

// button tworzy owner-draw przycisk w stylu referencji. Rysuje się
// tylko przy WM_DRAWITEM (klik/focus/zmiana tekstu), bez hover timera.
func (a *launcherApp) button(section int, text string, x, y, w, h int32, id int) uintptr {
	style := uint32(wsChild | wsTabStop | bsOwnerDraw)
	hwnd := createWindowEx(0, "BUTTON", text, style, x, y, w, h, a.hwnd, uintptr(id))
	setFont(hwnd, fontNav)
	nextCtlKind = ctlKindButton
	nextCtlID = id
	return a.register(hwnd, section, x, y, w, h)
}

func (a *launcherApp) buttonRaw(section int, text string, x, y, w, h int32, id int) uintptr {
	nextCtlRaw = true
	return a.button(section, text, x, y, w, h, id)
}

// fieldFrame rysuje zaokrąglone obramowanie pola; natywna kontrolka
// jest wstawiana 2 px w środku i zachowuje klawiaturę/focus.
func (a *launcherApp) fieldFrame(section int, x, y, w, h int32, raw bool) {
	hwnd := createWindowEx(0, cardClassName, "", wsChild,
		x-2, y-2, w+4, h+4, a.hwnd, 0)
	setFont(hwnd, fontNormal)
	nextCtlKind = ctlKindField
	nextCtlRaw = raw
	a.register(hwnd, section, x-2, y-2, w+4, h+4)
}

func applyDarkControlTheme(hwnd uintptr) {
	if currentPalette.Dark {
		proc(uxtheme, "SetWindowTheme").Call(hwnd,
			uintptr(unsafe.Pointer(utf16Ptr("DarkMode_Explorer"))), 0)
	}
}

func (a *launcherApp) edit(section int, x, y, w, h int32, multiline, readonly bool) uintptr {
	raw := nextCtlRaw
	a.fieldFrame(section, x, y, w, h, raw)
	style := uint32(wsChild | wsTabStop)
	if multiline {
		style |= esMultiline | esAutoVScroll | wsVScroll
	}
	if readonly {
		style |= esReadOnly
	}
	hwnd := createWindowEx(0, "EDIT", "", style, x, y, w, h, a.hwnd, 0)
	setFont(hwnd, fontNormal)
	// EM_SETMARGINS: tekst nie dotyka krawędzi pola.
	sendMessage(hwnd, 0x00D3, 0x0001|0x0002, uintptr(12|(12<<16)))
	applyDarkControlTheme(hwnd)
	nextCtlKind = ctlKindEdit
	nextCtlRaw = raw
	return a.register(hwnd, section, x, y, w, h)
}

func (a *launcherApp) combo(section int, x, y, w int32, id int) uintptr {
	raw := nextCtlRaw
	a.fieldFrame(section, x, y, w, 36, raw)
	hwnd := createWindowEx(0, "COMBOBOX", "",
		wsChild|wsTabStop|cbsDropDownList|cbsHasStrings|cbsOwnerDrawFixed,
		x, y, w, 280, a.hwnd, uintptr(id))
	setFont(hwnd, fontNormal)
	applyDarkControlTheme(hwnd)
	sendMessage(hwnd, cbSetItemHeight, ^uintptr(0), 30)
	sendMessage(hwnd, cbSetItemHeight, 0, 28)
	nextCtlKind = ctlKindCombo
	nextCtlID = id
	nextCtlRaw = raw
	return a.register(hwnd, section, x, y, w, 36)
}

func (a *launcherApp) comboRaw(section int, x, y, w int32, id int) uintptr {
	nextCtlRaw = true
	return a.combo(section, x, y, w, id)
}

func (a *launcherApp) editRaw(section int, x, y, w, h int32, multiline, readonly bool) uintptr {
	nextCtlRaw = true
	return a.edit(section, x, y, w, h, multiline, readonly)
}

func (a *launcherApp) list(section int, x, y, w, h int32, id int) uintptr {
	raw := nextCtlRaw
	a.fieldFrame(section, x, y, w, h, raw)
	hwnd := createWindowEx(0, "LISTBOX", "",
		wsChild|wsVScroll|wsTabStop|lbsNotify|lbsOwnerDrawFixed|lbsHasStrings,
		x, y, w, h, a.hwnd, uintptr(id))
	setFont(hwnd, fontNormal)
	applyDarkControlTheme(hwnd)
	sendMessage(hwnd, lbSetItemHeight, 0, 28)
	nextCtlKind = ctlKindList
	nextCtlID = id
	nextCtlRaw = raw
	return a.register(hwnd, section, x, y, w, h)
}

func (a *launcherApp) check(section int, text string, x, y, w int32, id int) uintptr {
	hwnd := createWindowEx(0, "BUTTON", text,
		wsChild|wsTabStop|bsOwnerDraw, x, y, w, 26, a.hwnd, uintptr(id))
	setFont(hwnd, fontNormal)
	nextCtlKind = ctlKindCheck
	nextCtlID = id
	return a.register(hwnd, section, x, y, w, 26)
}

var lastFillSignature = map[uintptr]uint64{}

// fillSignature: hash FNV zamiast łączenia całej listy w jeden string
// przy każdym odświeżeniu (mniej alokacji przy długich listach modów).
func fillSignature(items []string, selected int) uint64 {
	h := uint64(1469598103934665603)
	mix := func(b byte) { h ^= uint64(b); h *= 1099511628211 }
	for _, item := range items {
		for i := 0; i < len(item); i++ {
			mix(item[i])
		}
		mix(0)
	}
	mix(byte(selected + 1))
	mix(byte((selected + 1) >> 8))
	return h
}

func fillCombo(hwnd uintptr, items []string, selected int) {
	if hwnd == 0 {
		return // sekcja jeszcze niezbudowana (leniwe GUI)
	}
	if len(items) > 300 {
		items = items[:300]
	}
	sig := fillSignature(items, selected) ^ 0xC0B0
	if lastFillSignature[hwnd] == sig {
		return
	}
	lastFillSignature[hwnd] = sig
	sendMessage(hwnd, cbResetContent, 0, 0)
	for _, item := range items {
		sendMessage(hwnd, cbAddString, 0,
			uintptr(unsafe.Pointer(utf16Ptr(item))))
	}
	if len(items) > 0 {
		if selected < 0 || selected >= len(items) {
			selected = 0
		}
		sendMessage(hwnd, cbSetCurSel, uintptr(selected), 0)
	}
}

func comboSel(hwnd uintptr) int {
	if hwnd == 0 {
		return -1
	}
	return int(sendMessage(hwnd, cbGetCurSel, 0, 0))
}

func fillList(hwnd uintptr, items []string) {
	if hwnd == 0 {
		return // sekcja jeszcze niezbudowana (leniwe GUI)
	}
	if len(items) > 500 {
		items = append(append([]string(nil), items[:500]...),
			"(pokazano pierwsze 500 pozycji)")
	}
	sig := fillSignature(items, 0) ^ 0x1157
	if lastFillSignature[hwnd] == sig {
		return
	}
	lastFillSignature[hwnd] = sig
	sendMessage(hwnd, lbResetContent, 0, 0)
	for _, item := range items {
		sendMessage(hwnd, lbAddString, 0,
			uintptr(unsafe.Pointer(utf16Ptr(item))))
	}
	if len(items) > 0 {
		sendMessage(hwnd, lbSetCurSel, 0, 0)
	}
}

func listSel(hwnd uintptr) int {
	if hwnd == 0 {
		return -1
	}
	return int(sendMessage(hwnd, lbGetCurSel, 0, 0))
}

func crlf(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
}
