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
	uxtheme  = syscall.NewLazyDLL("uxtheme.dll")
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
	wsExClientEdge     = 0x00000200

	bsPushButton    = 0x00000000
	bsAutoCheckbox  = 0x00000003
	bsOwnerDraw     = 0x0000000B
	esMultiline     = 0x00000004
	esAutoVScroll   = 0x00000040
	esReadOnly      = 0x00000800
	cbsDropDown     = 0x00000002
	cbsDropDownList = 0x00000003
	cbsHasStrings   = 0x00000200
	lbsNotify       = 0x00000001
	ssLeft          = 0x00000000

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
	wmApp             = 0x8000
	wmJobDone         = wmApp + 1

	cbAddString    = 0x0143
	cbResetContent = 0x014B
	cbGetCurSel    = 0x0147
	cbSetCurSel    = 0x014E
	cbnSelChange   = 1

	lbAddString    = 0x0180
	lbResetContent = 0x0184
	lbGetCurSel    = 0x0188
	lbSetCurSel    = 0x0186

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
)

// Kolory (COLORREF = BGR). Nowoczesna, głęboka paleta granatowa
// z gradientowym akcentem fiolet -> cyjan i miętowym przyciskiem GRAJ.
const (
	colBG      = 0x160D0A // RGB(10,13,22)
	colSidebar = 0x1D110D // RGB(13,17,29)
	colPanel   = 0x2A1A14 // RGB(20,26,42)
	colPanel2  = 0x37231B // RGB(27,35,55)
	colPanelHi = 0x4A3226 // RGB(38,50,74)
	colInput   = 0x22140F // RGB(15,20,34)
	colBorder  = 0x52392D // RGB(45,57,82)
	colAccent  = 0xFF5C7C // RGB(124,92,255)
	colAccent2 = 0xF4C738 // RGB(56,199,244)
	colMint    = 0x99D334 // RGB(52,211,153)
	colText    = 0xF9F5F1 // RGB(241,245,249)
	colMuted   = 0xB8A394 // RGB(148,163,184)
	colFaint   = 0x8A7464 // RGB(100,116,138)
	colGreen   = 0x99D334
	colOrange  = 0x0B9EF5 // RGB(245,158,11)
	colRed     = 0x6868F8 // RGB(248,104,104)
)

var (
	brushBG, brushSidebar, brushPanel, brushPanel2, brushPanelHi uintptr
	brushInput, brushAccent, brushAccent2, brushMint             uintptr
	fontNormal, fontBold, fontTitle, fontBig, fontNav            uintptr
	fontSmall, fontEyebrow, fontLogo                             uintptr
	appInstance                                                  uintptr
	uiScale                                                      = 1.0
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
	hwnd, _, _ := proc(user32, "CreateWindowExW").Call(
		uintptr(exStyle), uintptr(unsafe.Pointer(utf16Ptr(className))),
		uintptr(unsafe.Pointer(utf16Ptr(title))),
		uintptr(style), uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent, id, appInstance, 0)
	if hwnd != 0 && (className == "EDIT" || className == "LISTBOX" || className == "COMBOBOX") {
		// Ciemne paski przewijania i ramki tam, gdzie Windows/Wine to wspiera.
		proc(uxtheme, "SetWindowTheme").Call(hwnd,
			uintptr(unsafe.Pointer(utf16Ptr("DarkMode_Explorer"))), 0)
	}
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
	sendMessage(hwnd, wmSetFont, font, 1)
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

func enableWindow(hwnd uintptr, enabled bool) {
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
	h := int32(size*uiScale + 0.5)
	if h < 9 {
		h = 9
	}
	return -h
}

// createFonts (re)tworzy zestaw fontów dla bieżącej skali UI/DPI.
func createFonts() {
	fontNormal = makeFontWeight(scaledFontSize(15), 400)
	fontBold = makeFontWeight(scaledFontSize(15), 650)
	fontTitle = makeFontWeight(scaledFontSize(30), 700)
	fontBig = makeFontWeight(scaledFontSize(34), 800)
	fontNav = makeFontWeight(scaledFontSize(14.5), 600)
	fontSmall = makeFontWeight(scaledFontSize(12.5), 400)
	fontEyebrow = makeFontWeight(scaledFontSize(11), 700)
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

	idSetSave        = 4801
	idSetPickCLI     = 4802
	idSetOpenData    = 4803
	idSetOpenHorizon = 4804
	idSetWhileCombo  = 4805
	idSetCheckUpd    = 4806
	idSetPresetCombo = 4807
)

var primaryButtons = map[int]bool{
	idPlay: true, idInstallHorizon: true, idModInstall: true,
	idGameApplyPreset: true, idSrvJoin: true, idInstCreate: true,
	idVerInstall: true,
}

// ---------- stan aplikacji ----------

type ctl struct {
	hwnd     uintptr
	section  int // -1 = zawsze widoczna (sidebar/status)
	x, y     int32
	w, h     int32
	fontRole int
	visible  bool
	// Ostatni zastosowany prostokąt — layout pomija niezmienione kontrolki.
	lastX, lastY, lastW, lastH int32
	laidOut                    bool
}

type cardSpec struct {
	section int
	x, y    int32
	w, h    int32
	accent  bool
}

type jobDone struct {
	msg          string
	err          error
	after        func(msg string, err error)
	releasesBusy bool
}

type launcherApp struct {
	hwnd    uintptr
	section int
	ctls    []ctl
	navBtns []uintptr
	cards   []cardSpec

	building    bool
	ctlByHwnd   map[uintptr]int
	prevCrash   bool
	startedAt   time.Time
	layoutScale float64
	layoutOffX  int32
	layoutOffY  int32
	hoveredBtn  uintptr
	focusedBtn  uintptr
	buttonSet   map[uintptr]bool
	lastCursor  point
	layoutW     int32
	layoutH     int32
	layoutDirty bool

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
	remoteGate   refreshGate
	scanGate     refreshGate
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

	statusLabel uintptr
	homeStatus  uintptr
	gameStatus  uintptr
	lastPlayed  uintptr
	playBtn     uintptr
	refreshBtn  uintptr

	homeInstanceCombo, homeVersionCombo, homeAccountCombo uintptr
	homePresetCombo, joinCodeEdit                         uintptr

	installStatus uintptr

	instList, instNameEdit, instInfo uintptr

	verList, verInfo uintptr

	modFileEdit, modVerdict, modReport, modForceCheck uintptr
	modsList, modSearchEdit                           uintptr
	packKindCombo, packsList                          uintptr
	worldCombo, datapacksList                         uintptr

	gamePresetCombo, gamePresetDesc, gameCurrent uintptr
	zoomStatus                                   uintptr
	renderEdit, lodCombo, backupsList            uintptr

	srvList, srvNameEdit, srvAddrEdit   uintptr
	hostedList, hostedNameEdit, srvInfo uintptr

	logEdit uintptr

	setCLIEdit, setWhileCombo, setCheckUpd, setPresetCombo, aboutEdit uintptr

	mu      sync.Mutex
	pending []jobDone
}

var app *launcherApp

const (
	designW = 1220
	designH = 840
)

func (a *launcherApp) register(hwnd uintptr, section int) uintptr {
	var rc rect
	proc(user32, "GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	topLeft := point{rc.Left, rc.Top}
	proc(user32, "ScreenToClient").Call(a.hwnd, uintptr(unsafe.Pointer(&topLeft)))
	role := pendingFontRoles[hwnd]
	a.ctls = append(a.ctls, ctl{
		hwnd: hwnd, section: section,
		x: topLeft.X, y: topLeft.Y,
		w: rc.Right - rc.Left, h: rc.Bottom - rc.Top,
		fontRole: role,
	})
	if a.ctlByHwnd == nil {
		a.ctlByHwnd = map[uintptr]int{}
	}
	a.ctlByHwnd[hwnd] = len(a.ctls) - 1
	return hwnd
}

func (a *launcherApp) trackAlways(hwnd uintptr) uintptr {
	a.register(hwnd, -1)
	a.ctls[len(a.ctls)-1].visible = true // sidebar tworzony z wsVisible
	return hwnd
}

func (a *launcherApp) addCard(section int, x, y, w, h int32, accent bool) {
	a.cards = append(a.cards, cardSpec{section, x, y, w, h, accent})
}

// layoutControls skaluje cały układ projektowy do rozmiaru okna.
// Dzięki temu interfejs zachowuje proporcje przy zmianie rozmiaru
// i na monitorach o innym DPI, zamiast przycinać polskie etykiety.
func (a *launcherApp) layoutControls(clientW, clientH int32) {
	if a == nil || a.building || clientW <= 0 || clientH <= 0 {
		return
	}
	if clientW == a.layoutW && clientH == a.layoutH && !a.layoutDirty {
		return
	}
	a.layoutW, a.layoutH = clientW, clientH
	a.layoutDirty = false
	scaleX := float64(clientW) / designW
	scaleY := float64(clientH) / designH
	scale := scaleX
	if scaleY < scale {
		scale = scaleY
	}
	if scale < 0.55 {
		scale = 0.55
	}
	offX := int32((float64(clientW) - designW*scale) / 2)
	offY := int32((float64(clientH) - designH*scale) / 2)
	if offX < 0 {
		offX = 0
	}
	if offY < 0 {
		offY = 0
	}
	fontScaleChanged := a.layoutScale == 0 ||
		scale-a.layoutScale > 0.015 || a.layoutScale-scale > 0.015
	a.layoutScale = scale
	a.layoutOffX = offX
	a.layoutOffY = offY
	if fontScaleChanged {
		oldFonts := []uintptr{fontNormal, fontBold, fontTitle, fontBig,
			fontNav, fontSmall, fontEyebrow, fontLogo}
		uiScale = scale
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
	moved := 0
	for i := range a.ctls {
		c := &a.ctls[i]
		if c.section != -1 && c.section != a.section {
			continue // ukryte sekcje układamy dopiero przy wejściu
		}
		x := offX + int32(float64(c.x)*scale+0.5)
		y := offY + int32(float64(c.y)*scale+0.5)
		w := int32(float64(c.w)*scale + 0.5)
		h := int32(float64(c.h)*scale + 0.5)
		if w < 1 {
			w = 1
		}
		if h < 1 {
			h = 1
		}
		if c.laidOut && c.lastX == x && c.lastY == y && c.lastW == w && c.lastH == h {
			continue // bez zmian — zero wywołań Win32 i repaintów
		}
		c.lastX, c.lastY, c.lastW, c.lastH, c.laidOut = x, y, w, h, true
		// Repaint=0: jedno wspólne odmalowanie na końcu zamiast per kontrolka.
		proc(user32, "MoveWindow").Call(c.hwnd,
			uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0)
		moved++
	}
	if moved > 0 || fontScaleChanged {
		proc(user32, "RedrawWindow").Call(a.hwnd, 0, 0, 0x0185)
	}
}

// designPoint przelicza punkt klienta okna na współrzędne projektowe.
func (a *launcherApp) designPoint(x, y int32) (int32, int32) {
	scale := a.layoutScale
	if scale <= 0 {
		scale = 1
	}
	return int32(float64(x-a.layoutOffX) / scale),
		int32(float64(y-a.layoutOffY) / scale)
}

func (a *launcherApp) scaledRect(x, y, w, h int32) rect {
	scale := a.layoutScale
	if scale <= 0 {
		scale = uiScale
	}
	return rect{
		Left:   a.layoutOffX + int32(float64(x)*scale+0.5),
		Top:    a.layoutOffY + int32(float64(y)*scale+0.5),
		Right:  a.layoutOffX + int32(float64(x+w)*scale+0.5),
		Bottom: a.layoutOffY + int32(float64(y+h)*scale+0.5),
	}
}

func (a *launcherApp) setStatus(text string) { setText(a.statusLabel, text) }

func (a *launcherApp) switchSection(section int) {
	changed := a.section != section
	oldSection := a.section
	a.section = section
	if changed {
		diagInfo("ui", "sekcja: %s", sectionPlainNames[section])
		diagSetOp("sekcja:" + sectionPlainNames[section])
		a.layoutDirty = true
		if a.layoutW > 0 && a.layoutH > 0 {
			a.layoutControls(a.layoutW, a.layoutH)
		}
	}
	// Pokazujemy/ukrywamy tylko kontrolki, których widoczność się zmienia
	// (wcześniej ~150 wywołań ShowWindow przy każdej zmianie sekcji).
	for i := range a.ctls {
		c := &a.ctls[i]
		want := c.section == -1 || c.section == section
		if c.visible != want {
			c.visible = want
			showWindow(c.hwnd, want)
		}
	}
	if changed {
		for _, idx := range []int{oldSection, section} {
			if idx >= 0 && idx < len(a.navBtns) {
				proc(user32, "InvalidateRect").Call(a.navBtns[idx], 0, 1)
			}
		}
	}
	// ERASE + ALLCHILDREN: samo InvalidateRect rodzica potrafi pod Wine
	// zamalować dzieci tłem, jeśli nie zostaną ponownie odmalowane.
	proc(user32, "RedrawWindow").Call(a.hwnd, 0, 0, 0x0185)
	if section == secMods && a.modsDirty {
		a.refreshModsAndPacks()
	}
	if section == secGameSettings && a.gameDirty {
		a.refreshGameSettings()
	}
	if section == secServers {
		a.refreshServers(false)
	}
	if section == secLogs {
		a.refreshOwnLog()
	}
}

func (a *launcherApp) postToUI(after func(msg string, err error)) {
	a.mu.Lock()
	a.pending = append(a.pending, jobDone{after: after})
	a.mu.Unlock()
	proc(user32, "PostMessageW").Call(a.hwnd, wmJobDone, 0, 0)
}

func (a *launcherApp) updateBusyUI() {
	if a.playBtn != 0 {
		if a.gameRunning {
			setText(a.playBtn, "URUCHAMIANIE…")
			enableWindow(a.playBtn, false)
		} else if a.loading || a.busy {
			setText(a.playBtn, "ŁADOWANIE…")
			enableWindow(a.playBtn, false)
		} else {
			setText(a.playBtn, "GRAJ")
			enableWindow(a.playBtn, true)
		}
	}
	if a.refreshBtn != 0 {
		enableWindow(a.refreshBtn, !a.loading && !a.busy && !a.gameRunning)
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
				a.setStatus("Błąd: " + err.Error())
				messageBox(a.hwnd, err.Error(), "Błąd", mbOK|mbIconError)
			}
		} else if job.err != nil {
			a.setStatus("Błąd: " + job.err.Error())
			messageBox(a.hwnd, job.err.Error(), "Błąd", mbOK|mbIconError)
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

func (a *launcherApp) saveSettings() {
	a.settings.HorizonCLIPath = a.cli
	if err := saveLauncherSettings(a.settingsFile, a.settings); err != nil {
		diagError("ustawienia", "zapis ustawień nieudany: %v", err)
	}
}

// ---------- budowanie kontrolek ----------

const contentX = 236
const contentW = 944
const cardX = 224
const cardW = 968

func (a *launcherApp) label(section int, text string, x, y, w, h int32, bold bool) uintptr {
	hwnd := createWindowEx(0, "STATIC", text, wsChild|ssLeft, x, y, w, h, a.hwnd, 0)
	if bold {
		setFont(hwnd, fontBold)
	} else {
		setFont(hwnd, fontNormal)
	}
	return a.register(hwnd, section)
}

func (a *launcherApp) title(section int, text string) {
	eyebrow := a.label(section, sectionEyebrows[section], contentX+2, 10, contentW, 18, true)
	setFont(eyebrow, fontEyebrow)
	// register() odczytało rolę fontu przed podmianą na eyebrow — popraw ją.
	a.ctls[len(a.ctls)-1].fontRole = fontRoleEyebrow
	hwnd := a.label(section, text, contentX, 28, contentW, 38, true)
	setFont(hwnd, fontTitle)
	a.ctls[len(a.ctls)-1].fontRole = fontRoleTitle
}

func (a *launcherApp) button(section int, text string, x, y, w, h int32, id int) uintptr {
	hwnd := createWindowEx(0, "BUTTON", text,
		wsChild|wsTabStop|bsOwnerDraw, x, y, w, h, a.hwnd, uintptr(id))
	setFont(hwnd, fontNav)
	if a.buttonSet == nil {
		a.buttonSet = map[uintptr]bool{}
	}
	a.buttonSet[hwnd] = true
	return a.register(hwnd, section)
}

func (a *launcherApp) edit(section int, x, y, w, h int32, multiline, readonly bool) uintptr {
	style := uint32(wsChild | wsTabStop)
	if multiline {
		style |= esMultiline | esAutoVScroll | wsVScroll
	}
	if readonly {
		style |= esReadOnly
	}
	hwnd := createWindowEx(0, "EDIT", "", style, x, y, w, h, a.hwnd, 0)
	setFont(hwnd, fontNormal)
	return a.register(hwnd, section)
}

func (a *launcherApp) combo(section int, x, y, w int32, id int) uintptr {
	hwnd := createWindowEx(0, "COMBOBOX", "",
		wsChild|wsTabStop|cbsDropDownList|cbsHasStrings,
		x, y, w, 240, a.hwnd, uintptr(id))
	setFont(hwnd, fontNormal)
	return a.register(hwnd, section)
}

func (a *launcherApp) list(section int, x, y, w, h int32, id int) uintptr {
	hwnd := createWindowEx(0, "LISTBOX", "",
		wsChild|wsVScroll|wsTabStop|lbsNotify,
		x, y, w, h, a.hwnd, uintptr(id))
	setFont(hwnd, fontNormal)
	return a.register(hwnd, section)
}

func (a *launcherApp) check(section int, text string, x, y, w int32, id int) uintptr {
	hwnd := createWindowEx(0, "BUTTON", text,
		wsChild|wsTabStop|bsAutoCheckbox, x, y, w, 26, a.hwnd, uintptr(id))
	setFont(hwnd, fontNormal)
	return a.register(hwnd, section)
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
	return int(sendMessage(hwnd, cbGetCurSel, 0, 0))
}

func fillList(hwnd uintptr, items []string) {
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
	return int(sendMessage(hwnd, lbGetCurSel, 0, 0))
}

func crlf(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
}
