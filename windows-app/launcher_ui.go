//go:build windows

package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// buildLauncherWindow tworzy tylko sidebar, status i ekran Start.
// Pozostałe sekcje powstają leniwie przy pierwszym wejściu, więc na
// słabym laptopie start nie buduje setek kontrolek. Pierwszy ekran
// pokazuje ostatni znany status z cache; odświeżanie rusza dopiero
// z kolejki komunikatów, po pokazaniu okna.
func buildLauncherWindow(hwnd uintptr) {
	buildStarted := time.Now()
	defer func() { diagTimed("start:budowa-okna", buildStarted, nil) }()
	a := app
	a.hwnd = hwnd
	a.building = true
	defer func() { a.building = false }()

	// Ostatni dobry status od razu, bez CLI/sieci/skanu dysku.
	a.cli = a.settings.HorizonCLIPath
	a.instances, a.cliInstances, a.accounts, a.versions, a.accountKnown =
		statusCacheFromSettings(a.settings)
	a.startupCheck = a.settings.CheckUpdatesOnStart

	// Nagłówek jak na referencji: tytuł po lewej, profil użytkownika
	// zawsze w prawym górnym rogu (nazwa konta + okrągły awatar).
	nextCtlKind = ctlKindLabel
	logo := createWindowEx(0, "STATIC", "HORIZON LAUNCHER", wsChild|wsVisible|ssOwnerDraw,
		28, 26, 560, 40, hwnd, 0)
	setFont(logo, fontLogo)
	a.trackAlways(logo, 28, 26, 560, 40)
	nextCtlKind = ctlKindLabel
	sub := createWindowEx(0, "STATIC", "Launcher Plus "+launcherVersion,
		wsChild|wsVisible|ssOwnerDraw, 30, 74, 300, 22, hwnd, 0)
	setFont(sub, fontSmall)
	a.trackAlways(sub, 30, 74, 300, 22)
	a.setColorRole(sub, colorRoleMuted)

	profile := profileDisplayName(a.accounts, a.settings.SelectedAccount,
		a.settings.CachedAccount, a.accountKnown)
	a.profileName = createWindowEx(0, "BUTTON", profile,
		wsChild|wsVisible|wsTabStop|bsOwnerDraw, 812, 42, 262, 44, hwnd, idProfile)
	setFont(a.profileName, fontBold)
	nextCtlKind = ctlKindProfileName
	nextCtlID = idProfile
	a.trackAlways(a.profileName, 812, 42, 262, 44)
	a.profileAvatar = createWindowEx(0, "BUTTON", profile,
		wsChild|wsVisible|wsTabStop|bsOwnerDraw, 1092, 34, 64, 64, hwnd, idProfileAvatar)
	setFont(a.profileAvatar, fontTitle)
	nextCtlKind = ctlKindAvatar
	nextCtlID = idProfileAvatar
	a.trackAlways(a.profileAvatar, 1092, 34, 64, 64)

	for i, name := range sectionNames {
		btn := createWindowEx(0, "BUTTON", name,
			wsChild|wsVisible|wsTabStop|bsOwnerDraw,
			12, int32(150+i*52), 184, 46, hwnd, uintptr(idNavBase+i))
		setFont(btn, fontNav)
		a.navBtns = append(a.navBtns, btn)
		nextCtlKind = ctlKindNav
		nextCtlID = idNavBase + i
		a.trackAlways(btn, 12, int32(150+i*52), 184, 46)
	}
	nextCtlKind = ctlKindLabel
	ver := createWindowEx(0, "STATIC",
		"Silnik i logowanie:\noficjalny Horizon\n\nMody i konwersja:\ncache przy instalacji",
		wsChild|wsVisible|ssOwnerDraw, 20, 692, 168, 76, hwnd, 0)
	setFont(ver, fontSmall)
	a.trackAlways(ver, 20, 692, 168, 76)
	a.setColorRole(ver, colorRoleMuted)

	nextCtlKind = ctlKindLabel
	a.statusLabel = createWindowEx(0, "STATIC", "Gotowe.",
		wsChild|wsVisible|ssOwnerDraw, 20, 778, 168, 48, hwnd, 0)
	setFont(a.statusLabel, fontSmall)
	a.trackAlways(a.statusLabel, 20, 778, 168, 48)
	a.setColorRole(a.statusLabel, colorRoleMuted)

	buildStartSection(a)
	a.sectionBuilt[secStart] = true

	proc(shell32, "DragAcceptFiles").Call(hwnd, 1)
	a.modsDirty = true
	a.gameDirty = true
	a.refreshGate.ttl = 30 * time.Second
	a.refreshInstanceControls()
	a.refreshPresetControls()
	a.refreshAccountVersionControls()
	a.updateHomeStatus()
	a.updateBusyUI()
	a.setStatus("Gotowe — odświeżam status w tle.")
	a.switchSection(secStart)
	// Dopiero po WM_CREATE/pokazaniu okna: etapowe odświeżanie w tle.
	a.postToUI(func(string, error) { a.refreshAll(true) })
}

// ensureSection buduje sekcję przy pierwszym wejściu i wypełnia ją
// bieżącymi danymi z cache. Kolejne wejścia niczego nie tworzą.
func (a *launcherApp) ensureSection(section int) {
	if section < 0 || section >= secCount || a.sectionBuilt[section] {
		return
	}
	started := time.Now()
	a.building = true
	switch section {
	case secInstall:
		buildInstallSection(a)
	case secInstances:
		buildInstancesSection(a)
	case secVersions:
		buildVersionsSection(a)
	case secMods:
		buildModsSection(a)
	case secGameSettings:
		buildGameSettingsSection(a)
	case secServers:
		buildServersSection(a)
	case secLogs:
		buildLogsSection(a)
	case secLauncherSettings:
		buildLauncherSettingsSection(a)
	default:
		buildStartSection(a)
	}
	a.building = false
	a.sectionBuilt[section] = true
	switch section {
	case secInstall:
		a.updateHomeStatus()
	case secInstances:
		a.refreshInstanceControls()
	case secVersions:
		a.refreshAccountVersionControls()
	case secMods:
		a.renderModsAndPacks()
	case secGameSettings:
		a.refreshPresetControls()
		a.renderGameSettings()
	case secLauncherSettings:
		a.refreshSettingsControls()
		a.refreshPresetControls()
	}
	diagTimed("ui:budowa-sekcji:"+sectionPlainNames[section], started, nil)
}

func buildStartSection(a *launcherApp) {
	s := secStart
	title := a.labelRaw(s, "Start", contentX, 156, 320, 44, true)
	setFont(title, fontTitle)
	a.ctls[len(a.ctls)-1].fontRole = fontRoleTitle
	intro := a.labelRaw(s, "Wybierz instancję i kliknij GRAJ. Konto i silnik gry obsługuje oficjalny Horizon.",
		contentX, 204, 760, 24, false)
	a.setColorRole(intro, colorRoleMuted)
	badge := createWindowEx(0, "BUTTON", "LOD 1024",
		wsChild|bsOwnerDraw, 1048, 166, 132, 36, a.hwnd, 4903)
	setFont(badge, fontBold)
	nextCtlKind = ctlKindBadge
	nextCtlID = 4903
	nextCtlRaw = true
	a.startBadge = a.register(badge, s, 1048, 166, 132, 36)

	// 1. Status gotowości — karta jak na referencji.
	a.groupRaw(s, "1. Status gotowości", contentX, 240, contentW, 164)
	a.fieldFrame(s, contentX+24, 282, contentW-48, 104, true)
	a.homeStatus = a.labelRaw(s, "", contentX+24, 282, contentW-48, 104, false)

	// 2. Wybór gry i konto — trzy pola, ogromny fioletowy GRAJ,
	// po prawej logowanie i odświeżanie.
	a.groupRaw(s, "2. Wybór gry i konto", contentX, 420, contentW, 244)
	a.labelRaw(s, "Instancja", contentX+24, 458, 292, 22, true)
	a.homeInstanceCombo = a.comboRaw(s, contentX+24, 484, 292, idHomeInstanceCombo)
	a.labelRaw(s, "Build / wersja", contentX+332, 458, 292, 22, true)
	a.homeVersionCombo = a.comboRaw(s, contentX+332, 484, 292, idHomeVersionCombo)
	a.labelRaw(s, "Konto Microsoft", contentX+640, 458, 292, 22, true)
	a.homeAccountCombo = a.comboRaw(s, contentX+640, 484, 292, idHomeAccountCombo)

	play := a.buttonRaw(s, "GRAJ", contentX+24, 536, 548, 92, idPlay)
	a.playBtn = play
	setFont(play, fontBig)
	a.ctls[len(a.ctls)-1].fontRole = fontRoleBig
	a.buttonRaw(s, "Zaloguj konto Microsoft", contentX+588, 536, 344, 42, idSignIn)
	a.refreshBtn = a.buttonRaw(s, "Odśwież status", contentX+588, 586, 344, 42, idRefreshStatus)

	// 3. Dodatkowe funkcje pod widoczną kompozycją referencji:
	// preset, kod zaproszenia i akcje konta w jednej karcie.
	a.groupRaw(s, "3. Widok, konto i gra ze znajomymi", contentX, 680, contentW, 146)
	a.labelRaw(s, "Preset widoku:", contentX+24, 712, 190, 20, true)
	a.homePresetCombo = a.comboRaw(s, contentX+24, 736, 190, idHomePresetCombo)
	a.buttonRaw(s, "Zastosuj", contentX+222, 736, 86, 36, idHomeApplyPreset)
	a.labelRaw(s, "Kod zaproszenia:", contentX+324, 712, 150, 20, true)
	a.joinCodeEdit = a.editRaw(s, contentX+324, 736, 190, 36, false, false)
	a.buttonRaw(s, "Dołącz", contentX+522, 736, 86, 36, idJoinCode)
	a.labelRaw(s, "Konto:", contentX+624, 712, 120, 20, true)
	a.buttonRaw(s, "Wybierz", contentX+624, 736, 150, 36, idAccountSelect)
	a.buttonRaw(s, "Odśwież", contentX+782, 736, 150, 36, idAccountRefresh)
	a.gameStatus = a.labelRaw(s, "Status gry: nieuruchomiona z tego launchera.",
		contentX+24, 782, 284, 36, true)
	a.homeZoomHint = a.labelRaw(s, "Zoom bez limitu: przytrzymaj C i kręć kółkiem — każde kręcenie przybliża bardziej.",
		contentX+324, 782, 284, 36, false)
	a.setColorRole(a.homeZoomHint, colorRoleMuted)
	a.buttonRaw(s, "Wyloguj", contentX+624, 782, 150, 36, idAccountSignOut)
	a.buttonRaw(s, "Oficjalny", contentX+782, 782, 150, 36, idOpenOfficial)
	a.lastPlayed = a.labelRaw(s, "", contentX+474, 712, 134, 20, false)
	a.setColorRole(a.lastPlayed, colorRoleMuted)

	// Baner poprzedniej awarii: ukryty przy czystym starcie, pokazywany
	// raz z kolejki UI po wejściu w pętlę komunikatów. Zastępuje modalne
	// okno przed pętlą i od razu pokazuje przyczynę po polsku.
	bannerCard := a.groupRaw(s, "Poprzednia sesja nie zamknęła się czysto",
		contentX, 680, contentW, 146)
	a.markCrashBanner(bannerCard, idCrashCauseShow)
	a.crashBannerText = a.labelRaw(s, "", contentX+24, 716, 568, 96, false)
	a.markCrashBanner(a.crashBannerText, idCrashCauseShow)
	a.markCrashBanner(a.buttonRaw(s, "Pokaż przyczynę", contentX+624, 706, 296, 34, idCrashCauseShow), idCrashCauseShow)
	a.markCrashBanner(a.buttonRaw(s, "Otwórz logi", contentX+624, 746, 296, 34, idCrashCauseLogs), idCrashCauseLogs)
	a.markCrashBanner(a.buttonRaw(s, "Ukryj", contentX+624, 786, 296, 34, idCrashCauseHide), idCrashCauseHide)
}

func isCrashBannerID(id int) bool {
	return id == idCrashCauseShow || id == idCrashCauseLogs || id == idCrashCauseHide
}

func (a *launcherApp) markCrashBanner(hwnd uintptr, id int) {
	if idx, ok := a.ctlByHwnd[hwnd]; ok && idx < len(a.ctls) {
		a.ctls[idx].id = id
		a.ctls[idx].visible = false
	}
}

func (a *launcherApp) setCrashBannerVisible(visible bool) {
	a.crashBanner = visible
	for i := range a.ctls {
		c := &a.ctls[i]
		if !isCrashBannerID(c.id) {
			continue
		}
		want := visible && a.section == secStart
		if c.visible != want {
			c.visible = want
			showWindow(c.hwnd, want)
			if want {
				proc(user32, "InvalidateRect").Call(c.hwnd, 0, 0)
			}
		}
	}
	if visible && a.layoutW > 0 && a.layoutH > 0 {
		a.layoutControls(a.layoutW, a.layoutH)
	}
}

func (a *launcherApp) showCrashBanner() {
	if !a.prevCrash {
		return
	}
	cause := a.prevCause
	if cause.Title == "" {
		cause = classifyCrashCause("")
		a.prevCause = cause
	}
	setText(a.crashBannerText, cause.Title+"\n"+cause.What+"\n"+cause.Action)
	a.setStatus(cause.Short())
	a.setCrashBannerVisible(true)
	diagInfo("start", "pokazano baner przyczyny poprzedniej sesji: %s", cause.Kind)
}

func (a *launcherApp) hideCrashBanner() {
	a.setCrashBannerVisible(false)
	a.setStatus("Gotowe.")
}

func buildInstallSection(a *launcherApp) {
	s := secInstall
	a.title(s, "Instalacja i aktualizacje")
	a.label(s, "Oficjalny Horizon pobieramy wyłącznie z oficjalnych źródeł "+
		"(playhorizon.dev / wydania horizon-rust/horizon na GitHubie) i weryfikujemy rozmiar oraz SHA-256, "+
		"jeśli wydanie go podaje. Aktualizacje wykonuje sam Horizon.",
		contentX, 66, contentW, 34, false)
	a.installStatus = a.edit(s, contentX, 116, contentW, 162, true, true)

	a.button(s, "Pobierz i zainstaluj Horizon (oficjalny)", contentX, 316, 440, 48, idInstallHorizon)
	a.button(s, "Otwórz stronę pobierania", contentX+460, 316, 300, 48, idOpenDownloadPage)
	a.button(s, "Sprawdź aktualizacje", contentX, 378, 300, 42, idCheckUpdates)
	a.button(s, "Aktualizuj Horizon", contentX+320, 378, 300, 42, idDoUpdate)
	a.button(s, "Napraw / zweryfikuj instalację", contentX+640, 378, 300, 42, idRepair)
	a.button(s, "Przygotuj grę z mojej kopii Minecrafta", contentX, 434, 460, 42, idPrepare)
	a.button(s, "Pobierz z Mojanga i przygotuj (właściciel gry)", contentX+480, 434, 460, 42, idPrepareDownload)
	a.button(s, "Notatki do najnowszego wydania", contentX, 486, 360, 36, idReleaseNotes)
	a.label(s, "„Przygotuj” buduje zasoby Horizona z Twojej legalnej kopii Minecraft: Java Edition. "+
		"Pobieranie z Mojanga działa tylko dla zalogowanego konta, które posiada grę. "+
		"Ten launcher nie zawiera plików ani assetów Mojanga.",
		contentX, 548, contentW, 48, false)
}

func buildInstancesSection(a *launcherApp) {
	s := secInstances
	a.title(s, "Instancje")
	a.label(s, "Każda instancja ma osobne światy, mody, paczki i ustawienia.",
		contentX, 66, contentW, 28, false)
	a.instList = a.list(s, contentX, 104, 560, 300, idInstList)
	a.instInfo = a.edit(s, contentX+580, 104, 360, 300, true, true)
	a.label(s, "Nazwa nowej / nowej nazwy instancji:", contentX, 418, 460, 22, true)
	a.instNameEdit = a.edit(s, contentX, 442, 460, 32, false, false)
	a.button(s, "Utwórz", contentX+480, 440, 140, 36, idInstCreate)
	a.button(s, "Klonuj wybraną", contentX+640, 440, 150, 36, idInstClone)
	a.button(s, "Zmień nazwę", contentX+810, 440, 130, 36, idInstRename)
	a.button(s, "Wybierz jako aktywną", contentX, 490, 220, 40, idInstSelect)
	a.button(s, "Otwórz folder", contentX+240, 490, 180, 40, idInstOpenFolder)
	a.button(s, "Eksportuj (zip)", contentX+440, 490, 180, 40, idInstExport)
	a.button(s, "Importuj…", contentX+640, 490, 150, 40, idInstImport)
	a.button(s, "Usuń…", contentX+810, 490, 130, 40, idInstDelete)
	a.button(s, "Odśwież listę", contentX, 544, 180, 38, idInstRefresh)
	a.button(s, "Wybierz folder ręcznie…", contentX+200, 544, 260, 38, idInstPickFolder)
	a.label(s, "Usuwanie wymaga potwierdzenia. Oficjalny launcher przenosi instancję do kosza; "+
		"tryb lokalny przenosi ją do kopii zapasowej. Eksport nie zawiera logów, sesji ani danych konta.",
		contentX, 596, contentW, 40, false)
}

func buildVersionsSection(a *launcherApp) {
	s := secVersions
	a.title(s, "Wersje / buildy Horizona")
	a.label(s, "Podpisane buildy obsługuje oficjalny launcher. Możesz przypiąć build do instancji.",
		contentX, 66, contentW, 28, false)
	a.verList = a.list(s, contentX, 104, 560, 360, idVerList)
	a.verInfo = a.edit(s, contentX+580, 104, 360, 360, true, true)
	a.button(s, "Zainstalowane", contentX, 480, 180, 42, idVerRefreshInst)
	a.button(s, "Dostępne (internet)", contentX+200, 480, 220, 42, idVerRefreshAvail)
	a.button(s, "Zainstaluj wybraną / latest", contentX+440, 480, 260, 42, idVerInstall)
	a.button(s, "Usuń wybraną…", contentX+720, 480, 220, 42, idVerRemove)
	a.button(s, "Ustaw dla aktywnej instancji", contentX, 536, 320, 42, idVerSetInstance)
	a.button(s, "Przygotuj wybraną wersję", contentX+340, 536, 300, 42, idVerPrepare)
}

func buildModsSection(a *launcherApp) {
	s := secMods
	a.title(s, "Mody i paczki")
	a.label(s, "Przeciągnij .jar, .mrpack, .hmod albo .zip — raport zgodności zobaczysz przed instalacją.",
		contentX, 66, contentW, 20, false)
	a.modFileEdit = a.edit(s, contentX, 92, 720, 30, false, true)
	a.button(s, "Wybierz plik…", contentX+740, 90, 200, 34, idModPickFile)
	a.modVerdict = a.label(s, "Werdykt pojawi się po wyborze pliku.", contentX, 128, contentW, 26, true)
	a.modReport = a.edit(s, contentX, 156, 600, 190, true, true)
	a.label(s, "Zainstalowane mody aktywnej instancji:", contentX+620, 156, 320, 22, true)
	a.modsList = a.list(s, contentX+620, 180, 320, 130, idModsList)
	a.button(s, "Włącz", contentX+620, 318, 100, 30, idModEnable)
	a.button(s, "Wyłącz", contentX+730, 318, 100, 30, idModDisable)
	a.button(s, "Odśwież", contentX+840, 318, 100, 30, idModsRefresh)

	a.modForceCheck = a.check(s, "Mimo to wyciągnij dane (mody „niepotrzebne”)",
		contentX, 354, 420, idModForce)
	a.button(s, "Zainstaluj", contentX+440, 348, 180, 40, idModInstall)

	a.label(s, "Szukaj w rejestrze Horizona / Modrinth (nazwa lub id projektu):",
		contentX, 400, 520, 22, true)
	a.modSearchEdit = a.edit(s, contentX, 424, 420, 32, false, false)
	a.button(s, "Szukaj", contentX+440, 422, 120, 36, idModSearch)
	a.button(s, "Zainstaluj projekt", contentX+580, 422, 180, 36, idModInstallProj)
	a.button(s, "Aktualizacje modów", contentX+780, 422, 160, 36, idModsUpdateCheck)

	a.label(s, "Paczki:", contentX, 470, 80, 22, true)
	a.packKindCombo = a.combo(s, contentX+80, 466, 220, idPackKindCombo)
	fillCombo(a.packKindCombo, []string{"Resource packi", "Shader packi"}, 0)
	a.packsList = a.list(s, contentX, 500, 420, 110, idPacksList)
	a.button(s, "Dodaj paczkę…", contentX+440, 500, 170, 34, idPackAdd)
	a.button(s, "Włącz paczkę", contentX+440, 542, 170, 34, idPackOn)
	a.button(s, "Wyłącz paczkę", contentX+440, 584, 170, 34, idPackOff)
	a.button(s, "Usuń paczkę", contentX+440, 626, 170, 34, idPackRemove)

	a.label(s, "Data packi świata:", contentX+640, 470, 180, 22, true)
	a.worldCombo = a.combo(s, contentX+640, 494, 300, idWorldCombo)
	a.datapacksList = a.list(s, contentX+640, 532, 300, 78, idDatapacksList)
	a.button(s, "Dodaj data pack…", contentX+640, 618, 145, 34, idDatapackAdd)
	a.button(s, "Usuń data pack", contentX+795, 618, 145, 34, idDatapackRemove)
	a.button(s, "Aktualizuj mody", contentX, 626, 200, 34, idModsUpdate)
	a.button(s, "Odśwież paczki", contentX+220, 626, 200, 34, idPacksRefresh)
}

func buildGameSettingsSection(a *launcherApp) {
	s := secGameSettings
	a.title(s, "Ustawienia gry — widok i zoom")
	a.gameCurrent = a.label(s, "", contentX, 58, contentW, 26, true)
	a.label(s, "Preset:", contentX, 96, 120, 22, true)
	a.gamePresetCombo = a.combo(s, contentX+120, 92, 460, idGamePresetCombo)
	a.gamePresetDesc = a.label(s, "", contentX, 132, 700, 52, false)
	a.button(s, "Zastosuj preset", contentX+720, 92, 220, 44, idGameApplyPreset)

	a.label(s, "Własne ustawienia (tylko zweryfikowane klucze Horizona):",
		contentX, 204, 600, 22, true)
	a.label(s, "Render distance (chunki 2–64):", contentX, 236, 280, 22, false)
	a.renderEdit = a.edit(s, contentX+300, 232, 100, 32, false, false)
	a.label(s, "Daleki teren LOD:", contentX+430, 236, 180, 22, false)
	a.lodCombo = a.combo(s, contentX+620, 232, 160, idLODCombo)
	fillCombo(a.lodCombo, []string{"0", "64", "128", "256", "512", "1024"}, 3)
	a.button(s, "Zastosuj własne", contentX+800, 230, 140, 36, idGameApplyCustom)

	// Karta zoomu: domyślnie BEZ LIMITU — każde kręcenie przybliża
	// bardziej. Opcjonalny limit tylko po świadomym wyborze.
	a.group(s, "Zoom bez limitu (C + kółko myszy)", contentX, 278, contentW, 168)
	a.zoomStatus = a.label(s, "Zoom bez limitu: przytrzymaj C i kręć kółkiem — każde kręcenie przybliża bardziej. "+
		"Instaluje się sam przy uruchomieniu gry.",
		contentX+20, 312, 900, 40, false)
	a.label(s, "Opcjonalny limit (×):", contentX+20, 362, 190, 22, true)
	a.zoomMaxEdit = a.edit(s, contentX+214, 356, 130, 34, false, false)
	setText(a.zoomMaxEdit, zoomMaxEditText(a.settings.ZoomMax))
	a.button(s, "Zastosuj zoom", contentX+356, 354, 170, 38, idGameZoomApply)
	a.button(s, "Zainstaluj / włącz zoom", contentX+540, 354, 240, 38, idGameZoomInstall)
	presetX := int32(contentX + 20)
	for i, preset := range zoomMaxPresets {
		w := int32(104)
		if preset == unlimitedZoomMax {
			w = 150
		}
		a.button(s, zoomMaxPresetLabel(preset), presetX, 402, w, 34, idGameZoomPreset0+i)
		presetX += w + 10
	}

	a.label(s, "Kopie zapasowe konfiguracji aktywnej instancji:", contentX, 462, 520, 22, true)
	a.backupsList = a.list(s, contentX, 488, 520, 118, idBackupsList)
	a.button(s, "Przywróć wybraną kopię", contentX+540, 488, 280, 42, idBackupRestore)
	a.button(s, "Odśwież ustawienia", contentX+540, 540, 280, 40, idGameRefresh)
	a.label(s, "Przed każdą zmianą zapisuję kopię options.txt i horizon-graphics.txt. "+
		"Przywracanie też najpierw kopiuje bieżące ustawienia, więc jest odwracalne.",
		contentX, 618, contentW, 40, false)
}

func buildServersSection(a *launcherApp) {
	s := secServers
	a.title(s, "Serwery")
	a.label(s, "Serwery multiplayer aktywnej instancji i serwery dedykowane Horizon.",
		contentX, 66, contentW, 24, false)

	a.label(s, "Serwery multiplayer:", contentX, 100, 440, 22, true)
	a.srvList = a.list(s, contentX, 124, 440, 190, idSrvList)
	a.label(s, "Nazwa:", contentX, 324, 80, 22, false)
	a.srvNameEdit = a.edit(s, contentX+80, 320, 360, 32, false, false)
	a.label(s, "Adres:", contentX, 362, 80, 22, false)
	a.srvAddrEdit = a.edit(s, contentX+80, 358, 360, 32, false, false)
	a.button(s, "Dodaj serwer", contentX, 402, 140, 38, idSrvAdd)
	a.button(s, "Usuń serwer", contentX+155, 402, 140, 38, idSrvRemove)
	a.button(s, "Dołącz", contentX+310, 402, 130, 38, idSrvJoin)
	a.button(s, "Odśwież listę", contentX, 452, 180, 36, idSrvRefresh)

	a.label(s, "Moje serwery dedykowane (hosting Horizon):", contentX+500, 100, 440, 22, true)
	a.hostedList = a.list(s, contentX+500, 124, 440, 190, idHostedList)
	a.label(s, "Nazwa nowego serwera:", contentX+500, 324, 200, 22, false)
	a.hostedNameEdit = a.edit(s, contentX+500, 348, 440, 32, false, false)
	a.button(s, "Utwórz serwer…", contentX+500, 392, 210, 40, idHostedCreate)
	a.button(s, "Odśwież serwery", contentX+730, 392, 210, 40, idHostedRefresh)
	a.button(s, "Start", contentX+500, 444, 100, 38, idHostedStart)
	a.button(s, "Stop", contentX+612, 444, 100, 38, idHostedStop)
	a.button(s, "Status", contentX+724, 444, 100, 38, idHostedStatus)
	a.button(s, "Logi", contentX+836, 444, 104, 38, idHostedLogs)
	a.button(s, "Zapomnij serwer…", contentX+500, 494, 220, 36, idHostedForget)

	a.srvInfo = a.edit(s, contentX, 532, contentW, 158, true, true)
	setText(a.srvInfo, crlf("Uwaga: pełny panel serwerów (gracze, TPS/RAM, konsola, backupy, "+
		"zaproszenia Tailscale) jest w oficjalnym launcherze Horizona. Tutaj masz tworzenie, "+
		"start/stop, status i logi przez udokumentowane CLI."))
}

func buildLogsSection(a *launcherApp) {
	s := secLogs
	a.title(s, "Logi i diagnostyka")
	a.button(s, "Log tego launchera", contentX, 60, 220, 40, idLogOwn)
	a.button(s, "Log gry", contentX+240, 60, 150, 40, idLogGame)
	a.button(s, "Log oficjalnego", contentX+410, 60, 200, 40, idLogLauncher)
	a.button(s, "Raport crasha gry", contentX+630, 60, 220, 40, idLogCrash)
	a.button(s, "Kopiuj raport diagnostyczny", contentX, 108, 320, 40, idLogReportCopy)
	a.button(s, "Zapisz raport do wysłania", contentX+340, 108, 300, 40, idLogReportSave)
	a.button(s, "Otwórz folder logów", contentX+660, 108, 280, 40, idLogOpenOwnDir)
	a.button(s, "Autotest launchera", contentX, 156, 220, 40, idSelfTest)
	a.button(s, "Benchmark FPS…", contentX+240, 156, 220, 40, idBenchmark)
	a.button(s, "Informacje o systemie", contentX+480, 156, 260, 40, idSystemInfo)
	a.button(s, "Wyczyść logi", contentX+760, 156, 180, 40, idLogClear)
	a.logEdit = a.edit(s, contentX, 222, contentW, 480, true, true)
	setText(a.logEdit, crlf("Log tego launchera zapisuje każdy etap: start, odświeżanie, "+
		"polecenia oficjalnego Horizona, instalację zoomu i GRAJ krok po kroku.\n\n"+
		"Po błędzie kliknij „Zapisz raport do wysłania” i wyślij powstały plik .txt — "+
		"albo „Kopiuj raport diagnostyczny” i wklej go w czacie. "+
		"Raport nie zawiera tokenów, haseł ani kodów logowania. Logi nie są nigdzie wysyłane automatycznie."))
}

// refreshOwnLog pokazuje ostatnie wpisy logu tego launchera (odczyt w tle).
func (a *launcherApp) refreshOwnLog() {
	if a.logEdit == 0 {
		return
	}
	guardGo("logi:podglad", func() {
		text := diagTailLines(200)
		if a.prevCrash {
			text = "PRAWDOPODOBNA PRZYCZYNA POPRZEDNIEJ SESJI\n" +
				a.prevCause.Text() + "\n\n--- SUROWY LOG ---\n" + text
		}
		a.postToUI(func(string, error) {
			if a.section == secLogs {
				setText(a.logEdit, crlf(text))
			}
		})
	}, nil)
}

// diagnosticStatus składa status do raportu (bez sekretów; maskowanie
// robi dodatkowo buildDiagnosticReport).
func (a *launcherApp) diagnosticStatus() string {
	inst, hasInst := a.selectedInstance()
	account := "(brak)"
	for _, acc := range a.accounts {
		if acc.Selected || acc.Name == a.settings.SelectedAccount {
			account = acc.Name
			break
		}
	}
	zoom := "(nieznany)"
	mods := 0
	render, lod := 0, 0
	if scan, ok := a.cachedScan(); ok {
		zoom = scan.ZoomText
		mods = len(scan.Mods)
		render, lod = scan.Render, scan.LOD
	}
	instText := "(brak instancji)"
	if hasInst {
		instText = fmt.Sprintf("%s (CLI: %s) folder: %s",
			inst.DisplayName(), inst.CLIArgName(), inst.Path)
	}
	return fmt.Sprintf(
		"Oficjalny Horizon: %s\nInstancja: %s\nInstancje wg CLI: %s\n"+
			"Build/wersja: %s\nKonto: %s (kont znanych: %d)\n"+
			"Preset: %s, render: %d, LOD: %d, modów: %d\nZoom: %s\n"+
			"Ostatnia operacja: %s\nPoprzednie zamknięcie nieprawidłowe: %v",
		firstNonEmpty(a.cli, "(nie znaleziono)"), instText,
		strings.Join(cliInstanceNames(a.cliInstances), ", "),
		firstNonEmpty(a.settings.SelectedVersion, "latest (auto)"),
		account, len(a.accounts), a.settings.Preset, render, lod, mods,
		zoom, diagLastOp(), a.prevCrash)
}

func buildLauncherSettingsSection(a *launcherApp) {
	s := secLauncherSettings
	a.title(s, "Ustawienia launchera")

	// Podstawowe ustawienia w jednej ramce, z wyrównanymi kolumnami.
	a.group(s, "Podstawowe", contentX, 64, contentW, 286)
	a.label(s, "Ścieżka oficjalnego launchera Horizona (horizon-launcher.exe):",
		contentX+16, 92, 700, 22, true)
	a.setCLIEdit = a.edit(s, contentX+16, 116, 700, 32, false, false)
	a.button(s, "Wybierz plik…", contentX+728, 114, 200, 36, idSetPickCLI)

	a.label(s, "Zachowanie okna podczas gry:", contentX+16, 164, 300, 22, true)
	a.setWhileCombo = a.combo(s, contentX+332, 160, 260, idSetWhileCombo)
	fillCombo(a.setWhileCombo,
		[]string{"Zostaje otwarte", "Minimalizuje się"}, 0)

	a.label(s, "Domyślny preset widoku:", contentX+16, 208, 300, 22, true)
	a.setPresetCombo = a.combo(s, contentX+332, 204, 340, idSetPresetCombo)

	a.setCheckUpd = a.check(s, "Sprawdzaj aktualizacje Horizona przy starcie",
		contentX+16, 248, 520, idSetCheckUpd)

	a.button(s, "Zapisz ustawienia", contentX+16, 282, 260, 42, idSetSave)
	a.button(s, "Folder danych tego launchera", contentX+292, 282, 320, 42, idSetOpenData)
	a.button(s, "Folder danych Horizona", contentX+628, 282, 300, 42, idSetOpenHorizon)

	// Personalizacja: zmiany działają od razu po wyborze, bez restartu.
	a.group(s, "Personalizacja wyglądu", contentX, 366, contentW, 250)
	columns := []struct {
		label string
		x     int32
	}{
		{"Motyw:", contentX + 16},
		{"Kolor akcentu:", contentX + 248},
		{"Rozmiar czcionki:", contentX + 480},
		{"Przejrzystość okna:", contentX + 712},
	}
	for _, column := range columns {
		a.label(s, column.label, column.x, 394, 216, 22, true)
	}
	a.setThemeCombo = a.combo(s, contentX+16, 418, 216, idSetThemeCombo)
	a.setAccentCombo = a.combo(s, contentX+248, 418, 216, idSetAccentCombo)
	a.setFontCombo = a.combo(s, contentX+480, 418, 216, idSetFontCombo)
	a.setOpacityCombo = a.combo(s, contentX+712, 418, 216, idSetOpacityCombo)
	a.refreshPersonalizationControls()

	warning := a.label(s, "Przejrzystość poniżej 100% może obciążać słaby komputer — "+
		"zostaw 100%, jeśli okno zacznie się przycinać. Motyw, akcent i czcionka "+
		"działają od razu po wyborze i zapisują się automatycznie.",
		contentX+16, 466, contentW-32, 36, false)
	a.setColorRole(warning, colorRoleMuted)

	a.button(s, "Zastosuj personalizację", contentX+16, 514, 280, 42,
		idSetApplyPersonalization)
	a.button(s, "Resetuj personalizację", contentX+312, 514, 280, 42,
		idSetResetPersonalization)
	note := a.label(s, "Reset wraca do ciemnego fioletu Horizon, normalnej czcionki i 100%.",
		contentX+608, 514, 320, 42, false)
	a.setColorRole(note, colorRoleMuted)

	a.aboutEdit = a.edit(s, contentX, 632, contentW, 92, true, true)
	setText(a.aboutEdit, crlf(fmt.Sprintf(
		"%s %s — pełny polski launcher na bazie Horizon Launcher.\n\n"+
			"Jak to działa: ten program jest głównym interfejsem użytkownika. Silnik gry, logowanie Microsoft, "+
			"weryfikację własności Minecraft: Java Edition, pobieranie plików z Mojanga i podpisane aktualizacje "+
			"wykonuje oficjalny launcher Horizona, którym sterujemy przez jego udokumentowane CLI. "+
			"Nie wyciągamy tokenów ani danych logowania i nie używamy rejestracji Azure Horizona.\n\n"+
			"Dodatkowo: prosta instalacja modów z polskim raportem zgodności i konwersją danych/assetów Java do .hmod "+
			"(cache SHA-256 przy instalacji, zero kosztu w trakcie gry), presety LOD do 1024 chunków i zoom.\n\n"+
			"Projekt nieoficjalny, niepowiązany z Mojang/Microsoft. Gra wymaga własnego konta Microsoft "+
			"z Minecraft: Java Edition. Parytet FPS wymaga pomiaru na Twoim komputerze (Benchmark FPS).",
		launcherName, launcherVersion)))
}

// ---------- odświeżanie stanu (asynchroniczne, z cache) ----------

func pickInstance(instances []InstanceCandidate, settings LauncherSettings) (InstanceCandidate, bool) {
	for _, inst := range instances {
		if inst.Path != "" && sameInstancePath(inst.Path, settings.SelectedInstancePath) {
			return inst, true
		}
	}
	wanted := sanitizeCLIInstanceName(settings.SelectedInstanceCLI)
	if wanted == "" {
		wanted = sanitizeCLIInstanceName(settings.SelectedInstanceName)
	}
	if wanted != "" {
		for _, inst := range instances {
			if strings.EqualFold(inst.CLIArgName(), wanted) {
				return inst, true
			}
		}
	}
	for _, inst := range instances {
		if inst.CLISelected {
			return inst, true
		}
	}
	if len(instances) > 0 {
		return instances[0], true
	}
	return InstanceCandidate{}, false
}

// refreshAll odświeża status sekwencyjnie i etapami, nigdy równolegle:
// lokalne wykrywanie -> instancje z CLI -> konto -> wersje. Każdy etap
// publikuje wynik od razu, więc wiszące konto/wersje nie blokują
// instancji. Błąd etapu zachowuje ostatni dobry status. Skan instancji
// (mody/paczki) nie należy do odświeżania statusu — rusza dopiero przy
// wejściu w Mody/Ustawienia gry.
func (a *launcherApp) refreshAll(fetchRemote bool) {
	if a.refreshGate.ttl == 0 {
		a.refreshGate.ttl = 30 * time.Second
	}
	if !a.refreshGate.begin(time.Now(), fetchRemote, true) {
		diagInfo("odswiezanie", "połączono z trwającym odświeżaniem (coalescing)")
		return
	}
	a.refreshGen++
	gen := a.refreshGen
	diagInfo("odswiezanie", "start etapowy (pełne=%v, generacja=%d)", fetchRemote, gen)
	refreshStarted := time.Now()
	a.loading = true
	a.updateBusyUI()
	a.setStatus("Odświeżam status w tle…")
	a.updateHomeStatus()

	settings := a.settings
	env := a.env
	knownCLI := a.cli
	accountKnown := a.accountKnown
	guardGo("odswiezanie", func() {
		defer diagTimed("odswiezanie", refreshStarted, nil)
		home, _ := os.UserHomeDir()
		cli := knownCLI
		if settings.HorizonCLIPath != "" {
			if _, err := os.Stat(settings.HorizonCLIPath); err == nil {
				cli = settings.HorizonCLIPath
			} else if cli == settings.HorizonCLIPath {
				cli = ""
			}
		}
		if cli == "" {
			cli = findHorizonCLI(env, nil)
		}
		local := discoverInstances(env, home)
		diagInfo("odswiezanie", "etap lokalny: cli=%v instancji=%d", cli != "", len(local))
		a.postToUI(func(string, error) {
			a.applyLocalStage(gen, home, cli, local)
		})
		if cli == "" {
			a.postToUI(func(string, error) { a.finishRefresh(gen, false) })
			return
		}
		partial := false

		// Etap 1: prawdziwe instancje z oficjalnego CLI.
		res := runHorizonCLI(cli, 12*time.Second,
			horizonCLIArgs("instance-list", nil)...)
		cliInstances := parseCLIInstances(res.Output)
		success := res.Err == nil || len(cliInstances) > 0
		if !success && needsInstanceListFallback(res.Output) {
			res = runHorizonCLI(cli, 8*time.Second, "instance", "list")
			cliInstances = parseCLIInstances(res.Output)
			success = res.Err == nil || len(cliInstances) > 0
		}
		if !success {
			partial = true
		}
		a.postToUI(func(string, error) {
			a.applyCLIInstancesStage(gen, cliInstances, success)
		})

		// Etap 2: konto (niezależnie od wersji).
		if fetchRemote || !accountKnown {
			res = runHorizonCLI(cli, 12*time.Second,
				horizonCLIArgs("account-list", nil)...)
			accounts := parseAccounts(res.Output)
			success = res.Err == nil
			if !success {
				partial = true
			}
			a.postToUI(func(string, error) {
				a.applyAccountStage(gen, accounts, success)
			})
		}

		// Etap 3: zainstalowane wersje.
		if fetchRemote || !accountKnown {
			res = runHorizonCLI(cli, 12*time.Second,
				horizonCLIArgs("versions-installed", nil)...)
			versions := parseVersions(res.Output)
			success = res.Err == nil
			if !success {
				partial = true
			}
			a.postToUI(func(string, error) {
				a.applyVersionsStage(gen, versions, success)
			})
		}
		a.postToUI(func(string, error) { a.finishRefresh(gen, partial) })
	}, func(err error) {
		a.postToUI(func(string, error) {
			if !refreshResultCurrent(gen, a.refreshGen) {
				return
			}
			a.loading = false
			a.updateBusyUI()
			a.setStatus("Błąd odświeżania: " + err.Error())
			if again, full := a.refreshGate.finish(time.Now()); again {
				a.refreshAll(full)
			}
		})
	})
}

// needsInstanceListFallback: starsze buildy mogą nie znać --json dla
// instance list. Drugie wywołanie tylko wtedy, gdy wyjście na to
// wskazuje — nie po każdym timeoucie na słabym komputerze.
func needsInstanceListFallback(output string) bool {
	lower := strings.ToLower(output)
	return strings.Contains(lower, "--json") ||
		strings.Contains(lower, "unknown") ||
		strings.Contains(lower, "unexpected") ||
		strings.Contains(lower, "unrecognized")
}

func (a *launcherApp) applyLocalStage(gen uint64, home, cli string,
	local []InstanceCandidate) {
	if !refreshResultCurrent(gen, a.refreshGen) {
		return
	}
	a.home = home
	a.cli = cli
	if len(local) > 0 {
		a.instances = reconcileInstances(local, a.cliInstances)
	}
	// Pusty wynik lokalny nie kasuje cache — rozstrzygnie etap CLI.
	a.syncSelectedInstance()
	a.refreshInstanceControls()
	a.updateHomeStatus()
}

func (a *launcherApp) applyCLIInstancesStage(gen uint64,
	cliInstances []CLIInstance, success bool) {
	if !refreshResultCurrent(gen, a.refreshGen) {
		return
	}
	a.cliInstances = preserveLastGood(a.cliInstances, cliInstances, success)
	if success && len(cliInstances) > 0 {
		a.instances = reconcileInstances(a.instances, cliInstances)
	}
	a.syncSelectedInstance()
	a.refreshInstanceControls()
	a.updateHomeStatus()
}

func (a *launcherApp) applyAccountStage(gen uint64,
	accounts []AccountInfo, success bool) {
	if !refreshResultCurrent(gen, a.refreshGen) {
		return
	}
	a.accounts = preserveLastGood(a.accounts, accounts, success)
	if success {
		a.accountKnown = true
	}
	a.refreshAccountVersionControls()
	a.updateHomeStatus()
	a.persistStatusCache()
}

func (a *launcherApp) applyVersionsStage(gen uint64,
	versions []string, success bool) {
	if !refreshResultCurrent(gen, a.refreshGen) {
		return
	}
	a.versions = preserveLastGood(a.versions, versions, success)
	a.refreshAccountVersionControls()
	a.persistStatusCache()
}

func (a *launcherApp) finishRefresh(gen uint64, partial bool) {
	if !refreshResultCurrent(gen, a.refreshGen) {
		return
	}
	a.loading = false
	a.modsDirty = true
	a.gameDirty = true
	a.updateBusyUI()
	a.updateHomeStatus()
	a.persistStatusCache()
	if a.cli == "" {
		a.setStatus("Nie znaleziono oficjalnego Horizona — zainstaluj go w sekcji Instalacja.")
	} else if partial {
		a.setStatus("Status częściowy — pokazuję ostatnie znane dane.")
	} else {
		a.setStatus("Gotowe.")
	}
	if again, full := a.refreshGate.finish(time.Now()); again {
		a.refreshAll(full)
		return
	}
	if a.section == secMods || a.section == secGameSettings {
		a.requestScan()
	}
	// Sprawdzanie aktualizacji dopiero po statusie, nigdy równolegle
	// z zapytaniami CLI o instancje/konto/wersje.
	if a.startupCheck && a.cli != "" {
		a.startupCheck = false
		a.checkUpdates(false)
	}
}

// syncSelectedInstance aktualizuje wybraną instancję tylko przy zmianie.
func (a *launcherApp) syncSelectedInstance() {
	inst, ok := a.selectedInstance()
	if !ok {
		return
	}
	if a.settings.SelectedInstancePath != inst.Path ||
		a.settings.SelectedInstanceName != inst.DisplayName() ||
		a.settings.SelectedInstanceCLI != inst.CLIArgName() {
		a.settings.SelectedInstancePath = inst.Path
		a.settings.SelectedInstanceName = inst.DisplayName()
		a.settings.SelectedInstanceCLI = inst.CLIArgName()
		a.saveSettings()
	}
}

func (a *launcherApp) persistStatusCache() {
	if updateStatusCache(&a.settings, a.instances, a.accounts, a.versions) {
		a.saveSettings()
	}
}

func (a *launcherApp) cachedScan() (instanceScan, bool) {
	inst, ok := a.selectedInstance()
	if !ok {
		return instanceScan{}, false
	}
	if a.scanCache != nil {
		if scan, found := a.scanCache[normalizeInstancePath(inst.Path)]; found && scan.Known {
			return scan, true
		}
	}
	if a.homeScan.Known && sameInstancePath(a.homeScan.Path, inst.Path) {
		return a.homeScan, true
	}
	return instanceScan{}, false
}

// requestScan scans the selected instance in the background (coalesced).
func (a *launcherApp) requestScan() {
	inst, ok := a.selectedInstance()
	if !ok {
		return
	}
	if !a.scanGate.begin(time.Now(), false, true) {
		diagInfo("skan-instancji", "połączono z trwającym skanem (cache/coalescing)")
		return
	}
	guardGo("skan-instancji", func() {
		scanStarted := time.Now()
		scan := scanInstance(inst, a.settings.ZoomMax)
		diagTimed("skan-instancji", scanStarted, nil)
		a.postToUI(func(string, error) {
			if a.scanCache == nil {
				a.scanCache = map[string]instanceScan{}
			}
			a.scanCache[normalizeInstancePath(scan.Path)] = scan
			if current, ok := a.selectedInstance(); ok &&
				sameInstancePath(current.Path, scan.Path) {
				a.homeScan = scan
				a.refreshInstanceControls()
				if a.section == secMods {
					a.renderModsAndPacks()
				}
				if a.section == secGameSettings {
					a.renderGameSettings()
				}
				a.updateHomeStatus()
			}
			if again, _ := a.scanGate.finish(time.Now()); again {
				a.requestScan()
			}
		})
	}, func(err error) {
		a.postToUI(func(string, error) { a.scanGate.finish(time.Now()) })
	})
}

func (a *launcherApp) refreshInstanceControls() {
	var labels []string
	selected := 0
	current, hasCurrent := a.selectedInstance()
	for i, inst := range a.instances {
		labels = append(labels, inst.Label())
		if hasCurrent && inst.CLIArgName() == current.CLIArgName() &&
			(inst.Path == current.Path || sameInstancePath(inst.Path, current.Path)) {
			selected = i
		}
	}
	if len(labels) == 0 {
		labels = []string{"(brak instancji — zainstaluj Horizon)"}
	}
	fillCombo(a.homeInstanceCombo, labels, selected)
	fillList(a.instList, labels)
	if len(a.instances) > 0 && a.instList != 0 {
		sendMessage(a.instList, lbSetCurSel, uintptr(selected), 0)
		inst := a.instances[selected]
		detail := "Ładowanie szczegółów instancji…"
		if scan, ok := a.cachedScan(); ok {
			detail = fmt.Sprintf("%s\n\nMody: %d zainstalowanych\nŚwiaty: %s",
				scan.ValidateMsg, len(scan.Mods), strings.Join(scan.Worlds, ", "))
		}
		setText(a.instInfo, crlf(fmt.Sprintf(
			"Nazwa: %s\nNazwa w oficjalnym CLI: %s\nFolder: %s\nŹródło wykrycia: %s\n\n%s",
			inst.DisplayName(), inst.CLIArgName(), inst.Path, inst.Source, detail)))
	} else {
		setText(a.instInfo, crlf("Nie znaleziono instancji Horizona.\n\n"+
			"Zainstaluj oficjalny launcher w sekcji „Instalacja i aktualizacje”, "+
			"zaloguj się i uruchom grę raz — albo utwórz instancję lokalnie poniżej."))
	}
}

func (a *launcherApp) refreshPresetControls() {
	var labels []string
	selected := 1
	for i, p := range presets {
		labels = append(labels, p.Label)
		if p.Key == a.settings.Preset {
			selected = i
		}
	}
	fillCombo(a.homePresetCombo, labels, selected)
	fillCombo(a.gamePresetCombo, labels, selected)
	fillCombo(a.setPresetCombo, labels, selected)
	if selected >= 0 && selected < len(presets) {
		setText(a.gamePresetDesc, presets[selected].FullDescription())
	}
}

func (a *launcherApp) refreshPersonalizationControls() {
	normalizePersonalization(&a.settings)
	fillCombo(a.setThemeCombo, personalizationLabels(themeOptions),
		personalizationOptionIndex(themeOptions, a.settings.Theme))
	fillCombo(a.setAccentCombo, personalizationLabels(accentOptions),
		personalizationOptionIndex(accentOptions, a.settings.Accent))
	fillCombo(a.setFontCombo, personalizationLabels(fontSizeOptions),
		personalizationOptionIndex(fontSizeOptions, a.settings.FontSize))
	opacityLabels := make([]string, len(windowOpacityOptions))
	for i, opacity := range windowOpacityOptions {
		opacityLabels[i] = fmt.Sprintf("%d%%", opacity)
		if opacity == 100 {
			opacityLabels[i] = "100% (zalecane)"
		}
	}
	fillCombo(a.setOpacityCombo, opacityLabels,
		windowOpacityIndex(a.settings.WindowOpacity))
}

func (a *launcherApp) refreshSettingsControls() {
	setText(a.setCLIEdit, a.cli)
	whileSel := 0
	if a.settings.WhilePlaying == "minimize" {
		whileSel = 1
	}
	if a.setWhileCombo != 0 {
		sendMessage(a.setWhileCombo, cbSetCurSel, uintptr(whileSel), 0)
	}
	check := uintptr(0)
	if a.settings.CheckUpdatesOnStart {
		check = 1
	}
	if a.setCheckUpd != 0 {
		sendMessage(a.setCheckUpd, bmSetCheck, check, 0)
	}
	if a.settings.LastPlayed != "" {
		setText(a.lastPlayed, "Ostatnie uruchomienie: "+a.settings.LastPlayed)
	}
	a.refreshPersonalizationControls()
}

// updateProfile odświeża nazwę i awatar w prawym górnym rogu.
func (a *launcherApp) updateProfile() {
	name := profileDisplayName(a.accounts, a.settings.SelectedAccount,
		a.settings.CachedAccount, a.accountKnown)
	setText(a.profileName, name)
	setText(a.profileAvatar, name)
	if a.profileAvatar != 0 {
		proc(user32, "InvalidateRect").Call(a.profileAvatar, 0, 0)
	}
	if a.profileName != 0 {
		proc(user32, "InvalidateRect").Call(a.profileName, 0, 0)
	}
}

// updateHomeStatus renders only from cache — no disk or CLI access, so it
// can be called freely on the UI thread. Paths live in Install/Instances.
func (a *launcherApp) updateHomeStatus() {
	a.updateProfile()
	data := homeStatusData{
		CLIFound:     a.cli != "",
		Loading:      a.loading,
		Version:      a.settings.SelectedVersion,
		AccountKnown: a.accountKnown,
		ZoomMax:      a.settings.ZoomMax,
	}
	if inst, ok := a.selectedInstance(); ok {
		data.InstanceName = inst.DisplayName()
	}
	for _, acc := range a.accounts {
		if acc.Selected || acc.Name == a.settings.SelectedAccount {
			data.AccountName = acc.Name
			break
		}
	}
	if data.AccountName == "" && len(a.accounts) > 0 {
		data.AccountName = a.accounts[0].Name
	}
	if scan, ok := a.cachedScan(); ok {
		data.ScanKnown = true
		data.Render, data.LOD, data.Mods = scan.Render, scan.LOD, len(scan.Mods)
		if a.zoomStatus != 0 && scan.ZoomText != "" {
			setText(a.zoomStatus, scan.ZoomText)
		}
	}
	setText(a.homeStatus, crlf(formatHomeStatus(data)))
	if a.homeZoomHint != 0 {
		if a.settings.ZoomMax == unlimitedZoomMax {
			setText(a.homeZoomHint, "Zoom bez limitu: przytrzymaj C i kręć kółkiem — każde kręcenie przybliża bardziej.")
		} else {
			setText(a.homeZoomHint, "Zoom: przytrzymaj C i kręć kółkiem ("+zoomMaxLabel(a.settings.ZoomMax)+").")
		}
	}

	var diag strings.Builder
	if a.cli == "" {
		diag.WriteString("Oficjalny launcher Horizona: nie znaleziono.\n" +
			"Zainstaluj go przyciskiem poniżej albo wskaż plik w Ustawieniach launchera.\n")
	} else {
		diag.WriteString("Oficjalny launcher Horizona:\n" + a.cli + "\n")
	}
	if inst, ok := a.selectedInstance(); ok {
		fmt.Fprintf(&diag, "\nInstancja: %s (CLI: %s)\nFolder: %s\n",
			inst.DisplayName(), inst.CLIArgName(), inst.Path)
	}
	if len(a.cliInstances) > 0 {
		diag.WriteString("\nInstancje według oficjalnego launchera: " +
			strings.Join(cliInstanceNames(a.cliInstances), ", ") + "\n")
	}
	diag.WriteString("\nLogowanie Microsoft, silnik gry i aktualizacje obsługuje oficjalny Horizon.")
	setText(a.installStatus, crlf(diag.String()))
}

// fetchAccountsAndVersions odświeża status etapowo (instancje, konto,
// wersje sekwencyjnie) — bez równoległych procesów CLI.
func (a *launcherApp) fetchAccountsAndVersions() {
	a.refreshAll(true)
}

func (a *launcherApp) fetchRemote(force bool) {
	_ = force
	a.refreshAll(true)
}

func (a *launcherApp) refreshAccountVersionControls() {
	a.updateProfile()
	var accLabels []string
	accSel := 0
	for i, acc := range a.accounts {
		label := acc.Name
		if acc.Selected {
			label += " (gra)"
			accSel = i
		}
		if acc.Name == a.settings.SelectedAccount {
			accSel = i
		}
		accLabels = append(accLabels, label)
	}
	if len(accLabels) == 0 {
		if a.accountKnown {
			accLabels = []string{"(brak zalogowanego konta)"}
		} else {
			accLabels = []string{"(sprawdzam konto…)"}
		}
	}
	fillCombo(a.homeAccountCombo, accLabels, accSel)

	verLabels := append([]string{"Najnowsza stabilna"}, a.versions...)
	verSel := 0
	for i, v := range a.versions {
		if v == a.settings.SelectedVersion {
			verSel = i + 1
		}
	}
	fillCombo(a.homeVersionCombo, verLabels, verSel)
	if len(a.versions) == 0 {
		fillList(a.verList, []string{"(brak znanych buildów — odśwież)"})
	}
	if len(a.versions) > 0 {
		fillList(a.verList, a.versions)
		setText(a.verInfo, crlf("Zainstalowane buildy:\n"+strings.Join(a.versions, "\n")+
			"\n\nWybrany build ustawisz dla aktywnej instancji przyciskiem poniżej."))
	}
}

// refreshModsAndPacks forces a background rescan; rendering uses cache.
func (a *launcherApp) refreshModsAndPacks() {
	a.modsDirty = true
	if _, ok := a.cachedScan(); ok && a.section == secMods {
		a.renderModsAndPacks()
	}
	a.requestScan()
}

func (a *launcherApp) renderModsAndPacks() {
	scan, ok := a.cachedScan()
	if !ok {
		fillList(a.modsList, []string{"(ładowanie…)"})
		fillList(a.packsList, []string{"(ładowanie…)"})
		fillCombo(a.worldCombo, []string{"(ładowanie…)"}, 0)
		fillList(a.datapacksList, []string{"(ładowanie…)"})
		return
	}
	a.modsDirty = false
	a.mods = scan.Mods
	var labels []string
	for _, mod := range a.mods {
		mark := "[ ]"
		if mod.Wlaczony {
			mark = "[x]"
		}
		labels = append(labels, fmt.Sprintf("%s %s (%s)", mark, mod.ID, mod.Rodzaj))
	}
	if len(labels) == 0 {
		labels = []string{"(brak modów .hmod)"}
	}
	fillList(a.modsList, labels)

	kind := "resource"
	if comboSel(a.packKindCombo) == 1 {
		kind = "shader"
	}
	if kind == "shader" {
		a.packs = scan.ShaderPacks
	} else {
		a.packs = scan.ResourcePacks
	}
	var packLabels []string
	for _, p := range a.packs {
		packLabels = append(packLabels, p.Name)
	}
	if len(packLabels) == 0 {
		packLabels = []string{"(brak paczek)"}
	}
	fillList(a.packsList, packLabels)

	a.worlds = scan.Worlds
	if len(a.worlds) == 0 {
		fillCombo(a.worldCombo, []string{"(brak światów)"}, 0)
		fillList(a.datapacksList, []string{"(brak data packów)"})
		a.datapacks = nil
		return
	}
	fillCombo(a.worldCombo, a.worlds, 0)
	a.refreshDatapacks()
}

func (a *launcherApp) refreshDatapacks() {
	scan, ok := a.cachedScan()
	if !ok || len(a.worlds) == 0 {
		return
	}
	idx := comboSel(a.worldCombo)
	if idx < 0 || idx >= len(a.worlds) {
		idx = 0
	}
	a.datapacks = scan.Datapacks[a.worlds[idx]]
	var labels []string
	for _, p := range a.datapacks {
		labels = append(labels, p.Name)
	}
	if len(labels) == 0 {
		labels = []string{"(brak data packów)"}
	}
	fillList(a.datapacksList, labels)
}

// refreshGameSettings forces a background rescan; rendering uses cache.
func (a *launcherApp) refreshGameSettings() {
	a.gameDirty = true
	if _, ok := a.cachedScan(); ok && a.section == secGameSettings {
		a.renderGameSettings()
	}
	a.requestScan()
}

func (a *launcherApp) renderGameSettings() {
	inst, ok := a.selectedInstance()
	if !ok {
		setText(a.gameCurrent, "Brak aktywnej instancji.")
		return
	}
	scan, cached := a.cachedScan()
	if !cached {
		setText(a.gameCurrent, "Ładowanie ustawień instancji „"+inst.DisplayName()+"”…")
		return
	}
	a.gameDirty = false
	if a.zoomStatus != 0 && scan.ZoomText != "" {
		setText(a.zoomStatus, scan.ZoomText)
	}
	setText(a.gameCurrent, fmt.Sprintf(
		"Aktywna instancja: %s — render %d chunków, LOD %d chunków.",
		inst.DisplayName(), scan.Render, scan.LOD))
	setText(a.renderEdit, fmt.Sprintf("%d", scan.Render))
	lodOptions := []int{0, 64, 128, 256, 512, 1024}
	sel := 3
	for i, v := range lodOptions {
		if v == scan.LOD {
			sel = i
		}
	}
	sendMessage(a.lodCombo, cbSetCurSel, uintptr(sel), 0)
	a.backups = scan.Backups
	if len(a.backups) == 0 {
		fillList(a.backupsList, []string{"(brak kopii — powstaną przy pierwszej zmianie)"})
	} else {
		fillList(a.backupsList, a.backups)
	}
}
