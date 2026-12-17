//go:build windows

package main

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// buildLauncherWindow tworzy sidebar i wszystkie sekcje launchera.
func buildLauncherWindow(hwnd uintptr) {
	a := app
	a.hwnd = hwnd
	a.building = true
	defer func() { a.building = false }()

	// Karty grupujące treść każdej sekcji (rysowane w tle okna).
	a.addCard(secStart, cardX, 88, cardW, 148, true)
	a.addCard(secStart, cardX, 248, cardW, 164, false)
	a.addCard(secStart, cardX, 428, cardW, 196, false)
	a.addCard(secInstall, cardX, 104, cardW, 186, true)
	a.addCard(secInstall, cardX, 304, cardW, 218, false)
	a.addCard(secInstall, cardX, 536, cardW, 72, false)
	a.addCard(secInstances, cardX, 96, cardW, 320, true)
	a.addCard(secInstances, cardX, 428, cardW, 170, false)
	a.addCard(secInstances, cardX, 610, cardW, 56, false)
	a.addCard(secVersions, cardX, 96, cardW, 376, true)
	a.addCard(secVersions, cardX, 486, cardW, 104, false)
	a.addCard(secMods, cardX, 82, cardW, 284, true)
	a.addCard(secMods, cardX, 380, cardW, 84, false)
	a.addCard(secMods, cardX, 476, cardW, 196, false)
	a.addCard(secGameSettings, cardX, 84, cardW, 112, true)
	a.addCard(secGameSettings, cardX, 208, cardW, 72, false)
	a.addCard(secGameSettings, cardX, 292, cardW, 58, false)
	a.addCard(secGameSettings, cardX, 362, cardW, 292, false)
	a.addCard(secServers, cardX, 92, cardW, 414, true)
	a.addCard(secServers, cardX, 520, cardW, 182, false)
	a.addCard(secLogs, cardX, 56, cardW, 104, true)
	a.addCard(secLogs, cardX, 172, cardW, 530, false)
	a.addCard(secLauncherSettings, cardX, 56, cardW, 292, true)
	a.addCard(secLauncherSettings, cardX, 362, cardW, 300, false)

	// Sidebar (zawsze widoczny). Znak graficzny rysuje tło okna.
	logo := createWindowEx(0, "STATIC", "HORIZON", wsChild|wsVisible|ssLeft,
		76, 22, 132, 32, hwnd, 0)
	setFont(logo, fontLogo)
	a.trackAlways(logo)
	sub := createWindowEx(0, "STATIC", "Launcher Plus "+launcherVersion,
		wsChild|wsVisible|ssLeft, 77, 56, 132, 20, hwnd, 0)
	setFont(sub, fontSmall)
	a.trackAlways(sub)
	for i, name := range sectionNames {
		btn := createWindowEx(0, "BUTTON", name,
			wsChild|wsVisible|wsTabStop|bsOwnerDraw,
			10, int32(104+i*54), 188, 46, hwnd, uintptr(idNavBase+i))
		setFont(btn, fontNav)
		a.navBtns = append(a.navBtns, btn)
		a.trackAlways(btn)
	}
	ver := createWindowEx(0, "STATIC",
		"Silnik i logowanie\nOficjalny Horizon\n\nMody i konwersja\nCache przy instalacji",
		wsChild|wsVisible|ssLeft, 30, 618, 150, 92, hwnd, 0)
	setFont(ver, fontSmall)
	a.trackAlways(ver)

	a.statusLabel = createWindowEx(0, "STATIC", "Gotowe.",
		wsChild|wsVisible|ssLeft, contentX+28, 758, contentW-36, 28, hwnd, 0)
	setFont(a.statusLabel, fontSmall)
	a.trackAlways(a.statusLabel)

	buildStartSection(a)
	buildInstallSection(a)
	buildInstancesSection(a)
	buildVersionsSection(a)
	buildModsSection(a)
	buildGameSettingsSection(a)
	buildServersSection(a)
	buildLogsSection(a)
	buildLauncherSettingsSection(a)

	proc(shell32, "DragAcceptFiles").Call(hwnd, 1)
	a.refreshAll(true)
	a.switchSection(secStart)
	if a.settings.CheckUpdatesOnStart && a.cli != "" {
		a.checkUpdates(false)
	}
}

func buildStartSection(a *launcherApp) {
	s := secStart
	a.title(s, "Start — graj w Horizona")
	a.label(s, "Wybierz instancję, build i konto, a potem kliknij GRAJ. Logowanie obsługuje oficjalny Horizon.",
		contentX, 66, contentW, 22, false)
	a.homeStatus = a.edit(s, contentX, 100, contentW, 124, true, true)

	a.label(s, "Instancja:", contentX, 260, 300, 22, true)
	a.homeInstanceCombo = a.combo(s, contentX, 284, 440, idHomeInstanceCombo)
	a.label(s, "Build / wersja:", contentX+460, 260, 220, 22, true)
	a.homeVersionCombo = a.combo(s, contentX+460, 284, 220, idHomeVersionCombo)
	a.label(s, "Konto Microsoft:", contentX+700, 260, 240, 22, true)
	a.homeAccountCombo = a.combo(s, contentX+700, 284, 240, idHomeAccountCombo)

	play := a.button(s, "GRAJ", contentX, 326, 320, 72, idPlay)
	setFont(play, fontBig)
	a.ctls[len(a.ctls)-1].fontRole = fontRoleBig
	a.button(s, "Zaloguj się (Microsoft)", contentX+340, 326, 280, 44, idSignIn)
	a.button(s, "Odśwież status", contentX+640, 326, 300, 44, idRefreshStatus)
	a.button(s, "Wybierz konto", contentX+340, 378, 140, 32, idAccountSelect)
	a.button(s, "Odśwież konto", contentX+490, 378, 140, 32, idAccountRefresh)
	a.button(s, "Wyloguj konto", contentX+640, 378, 140, 32, idAccountSignOut)
	a.button(s, "Oficjalny", contentX+790, 378, 150, 32, idOpenOfficial)

	a.gameStatus = a.label(s, "Status gry: nieuruchomiona z tego launchera.",
		contentX, 440, 620, 24, true)
	a.lastPlayed = a.label(s, "", contentX+640, 440, 300, 24, false)

	a.label(s, "Szybki preset widoku (render + LOD + zoom):", contentX, 474, 460, 22, true)
	a.homePresetCombo = a.combo(s, contentX, 498, 460, idHomePresetCombo)
	a.button(s, "Zastosuj preset", contentX+480, 496, 200, 36, idHomeApplyPreset)

	a.label(s, "Wbudowany zoom: w grze przytrzymaj C i kręć kółkiem myszy (bez limitu).", contentX, 532, 700, 20, false)
	a.label(s, "Dołącz do znajomych kodem zaproszenia:", contentX, 548, 460, 22, true)
	a.joinCodeEdit = a.edit(s, contentX, 572, 460, 34, false, false)
	a.button(s, "Dołącz kodem", contentX+480, 570, 200, 38, idJoinCode)
	a.label(s, "Kod pochodzi z gry znajomego. Hostowanie odbywa się w grze.",
		contentX+700, 548, 244, 62, false)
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

	a.zoomStatus = a.label(s, "Wbudowany zoom: przytrzymaj C i kręć kółkiem myszy — bez limitu 10×/50×. "+
		"Instaluje się sam przy uruchomieniu gry. Zoom powiększa tylko rysowany teren — daleki widok daje LOD (do 1024 chunków). "+
		"Na serwerach obowiązują zasady serwera.",
		contentX, 286, 700, 52, false)
	a.button(s, "Zainstaluj / włącz zoom", contentX+720, 286, 220, 44, idGameZoomInstall)

	a.label(s, "Kopie zapasowe konfiguracji aktywnej instancji:", contentX, 356, 520, 22, true)
	a.backupsList = a.list(s, contentX, 382, 520, 220, idBackupsList)
	a.button(s, "Przywróć wybraną kopię", contentX+540, 382, 280, 44, idBackupRestore)
	a.button(s, "Odśwież ustawienia", contentX+540, 440, 280, 40, idGameRefresh)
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
	a.button(s, "Log gry", contentX, 64, 150, 40, idLogGame)
	a.button(s, "Log launchera", contentX+165, 64, 180, 40, idLogLauncher)
	a.button(s, "Raport crasha", contentX+360, 64, 180, 40, idLogCrash)
	a.button(s, "Kopiuj log", contentX+555, 64, 150, 40, idLogCopy)
	a.button(s, "Folder logów", contentX+720, 64, 220, 40, idLogOpenDir)
	a.button(s, "Autotest launchera", contentX, 116, 220, 40, idSelfTest)
	a.button(s, "Benchmark FPS…", contentX+240, 116, 220, 40, idBenchmark)
	a.button(s, "Informacje o systemie", contentX+480, 116, 260, 40, idSystemInfo)
	a.logEdit = a.edit(s, contentX, 172, contentW, 530, true, true)
	setText(a.logEdit, crlf("Wybierz rodzaj logu powyżej. Logi nie są nigdzie wysyłane — "+
		"kopiowanie i udostępnianie robisz sam."))
}

func buildLauncherSettingsSection(a *launcherApp) {
	s := secLauncherSettings
	a.title(s, "Ustawienia launchera")
	a.label(s, "Ścieżka oficjalnego launchera Horizona (horizon-launcher.exe):",
		contentX, 64, 700, 22, true)
	a.setCLIEdit = a.edit(s, contentX, 90, 720, 32, false, false)
	a.button(s, "Wybierz plik…", contentX+740, 88, 200, 36, idSetPickCLI)

	a.label(s, "Zachowanie okna podczas gry:", contentX, 144, 340, 22, true)
	a.setWhileCombo = a.combo(s, contentX+360, 140, 260, idSetWhileCombo)
	fillCombo(a.setWhileCombo,
		[]string{"Zostaje otwarte", "Minimalizuje się"}, 0)

	a.label(s, "Domyślny preset widoku:", contentX, 192, 340, 22, true)
	a.setPresetCombo = a.combo(s, contentX+360, 188, 340, idSetPresetCombo)

	a.setCheckUpd = a.check(s, "Sprawdzaj aktualizacje Horizona przy starcie",
		contentX, 240, 520, idSetCheckUpd)

	a.button(s, "Zapisz ustawienia", contentX, 288, 260, 46, idSetSave)
	a.button(s, "Folder danych tego launchera", contentX+280, 288, 320, 46, idSetOpenData)
	a.button(s, "Folder danych Horizona", contentX+620, 288, 320, 46, idSetOpenHorizon)

	a.aboutEdit = a.edit(s, contentX, 374, contentW, 276, true, true)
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

// ---------- odświeżanie stanu ----------

func (a *launcherApp) refreshAll(fetchRemote bool) {
	home, _ := os.UserHomeDir()
	a.home = home
	if a.settings.HorizonCLIPath != "" {
		if _, err := os.Stat(a.settings.HorizonCLIPath); err == nil {
			a.cli = a.settings.HorizonCLIPath
		}
	}
	if a.cli == "" {
		a.cli = findHorizonCLI(a.env, nil)
	}
	a.instances = discoverInstances(a.env, home)
	if len(a.instances) > 0 {
		found := false
		for _, inst := range a.instances {
			if inst.Path == a.settings.SelectedInstancePath {
				found = true
			}
		}
		if !found {
			a.settings.SelectedInstancePath = a.instances[0].Path
			a.settings.SelectedInstanceName = a.instances[0].Name
		}
	}
	a.refreshInstanceControls()
	a.refreshPresetControls()
	a.refreshSettingsControls()
	a.updateHomeStatus()
	a.refreshModsAndPacks()
	a.refreshGameSettings()
	a.refreshAccountVersionControls()
	if a.cli != "" && fetchRemote {
		a.fetchAccountsAndVersions()
	}
}

func (a *launcherApp) refreshInstanceControls() {
	var labels []string
	selected := 0
	for i, inst := range a.instances {
		labels = append(labels, inst.Label())
		if inst.Path == a.settings.SelectedInstancePath {
			selected = i
		}
	}
	if len(labels) == 0 {
		labels = []string{"(brak instancji — zainstaluj Horizon)"}
	}
	fillCombo(a.homeInstanceCombo, labels, selected)
	fillList(a.instList, labels)
	if len(a.instances) > 0 {
		sendMessage(a.instList, lbSetCurSel, uintptr(selected), 0)
		inst := a.instances[selected]
		_, message := validateInstance(inst.Path)
		setText(a.instInfo, crlf(fmt.Sprintf(
			"Nazwa: %s\nFolder: %s\nŹródło wykrycia: %s\n%s\n\nMody: %d zainstalowanych\nŚwiaty: %s",
			inst.Name, inst.Path, inst.Source, message,
			len(listInstalled(inst.Path)),
			strings.Join(listWorlds(inst.Path), ", "))))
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

func (a *launcherApp) refreshSettingsControls() {
	setText(a.setCLIEdit, a.cli)
	whileSel := 0
	if a.settings.WhilePlaying == "minimize" {
		whileSel = 1
	}
	sendMessage(a.setWhileCombo, cbSetCurSel, uintptr(whileSel), 0)
	check := uintptr(0)
	if a.settings.CheckUpdatesOnStart {
		check = 1
	}
	sendMessage(a.setCheckUpd, bmSetCheck, check, 0)
	if a.settings.LastPlayed != "" {
		setText(a.lastPlayed, "Ostatnie uruchomienie: "+a.settings.LastPlayed)
	}
}

func (a *launcherApp) updateHomeStatus() {
	var b strings.Builder
	if a.cli == "" {
		b.WriteString("[!] Oficjalny launcher Horizona: NIE ZNALEZIONO\n")
		b.WriteString("  Przejdź do sekcji „Instalacja i aktualizacje” i zainstaluj go z oficjalnego źródła.\n")
	} else {
		b.WriteString("[OK] Oficjalny launcher Horizona: " + a.cli + "\n")
	}
	if inst, ok := a.selectedInstance(); ok {
		fmt.Fprintf(&b, "[OK] Instancja: %s\n  %s\n", inst.Name, inst.Path)
		if a.zoomStatus != 0 {
			setText(a.zoomStatus, builtinZoomStatus(inst.Path).Describe())
		}
		b.WriteString("  Zoom: wbudowany, przytrzymaj C i kręć kółkiem (bez limitu)\n")
		render, lod, _ := readGameSettings(inst.Path)
		fmt.Fprintf(&b, "  Widok: render %d chunków, LOD %d chunków, modów: %d\n",
			render, lod, len(listInstalled(inst.Path)))
	} else {
		b.WriteString("[!] Instancja: brak (zainstaluj Horizon i uruchom grę raz)\n")
	}
	if a.settings.SelectedVersion != "" {
		b.WriteString("• Build: " + a.settings.SelectedVersion + "\n")
	} else {
		b.WriteString("• Build: najnowszy (auto-aktualizacje Horizona)\n")
	}
	if len(a.accounts) > 0 {
		var names []string
		for _, acc := range a.accounts {
			name := acc.Name
			if acc.Selected {
				name += " (gra)"
			}
			names = append(names, name)
		}
		b.WriteString("[OK] Konta Microsoft: " + strings.Join(names, ", ") + "\n")
	} else if a.cli != "" {
		b.WriteString("• Konto Microsoft: status pobierany z oficjalnego launchera…\n")
	} else {
		b.WriteString("• Konto Microsoft: zalogujesz się po instalacji Horizona\n")
	}
	b.WriteString("\nGRAJ uruchamia grę przez oficjalny launcher (logowanie i owner-check po jego stronie).")
	setText(a.homeStatus, crlf(b.String()))
	setText(a.installStatus, crlf(b.String()))
}

func (a *launcherApp) fetchAccountsAndVersions() {
	cli := a.cli
	a.runAsync("Pobieram status konta i buildów z oficjalnego launchera…",
		func() (string, error) {
			acc := runHorizonCLI(cli, 60*time.Second,
				horizonCLIArgs("account-list", nil)...)
			ver := runHorizonCLI(cli, 60*time.Second,
				horizonCLIArgs("versions-installed", nil)...)
			return acc.Output + "\x00" + ver.Output, nil
		}, func(msg string, err error) {
			parts := strings.SplitN(msg, "\x00", 2)
			if len(parts) == 2 {
				a.accounts = parseAccounts(parts[0])
				a.versions = parseVersions(parts[1])
			}
			a.refreshAccountVersionControls()
			a.updateHomeStatus()
			a.setStatus("Status odświeżony.")
		})
}

func (a *launcherApp) refreshAccountVersionControls() {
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
		accLabels = []string{"(brak zalogowanego konta)"}
	}
	fillCombo(a.homeAccountCombo, accLabels, accSel)

	verLabels := append([]string{"latest (auto-aktualizacje)"}, a.versions...)
	verSel := 0
	for i, v := range a.versions {
		if v == a.settings.SelectedVersion {
			verSel = i + 1
		}
	}
	fillCombo(a.homeVersionCombo, verLabels, verSel)
	if len(a.versions) > 0 {
		fillList(a.verList, a.versions)
		setText(a.verInfo, crlf("Zainstalowane buildy:\n"+strings.Join(a.versions, "\n")+
			"\n\nWybrany build ustawisz dla aktywnej instancji przyciskiem poniżej."))
	}
}

func (a *launcherApp) refreshModsAndPacks() {
	inst, ok := a.selectedInstance()
	if !ok {
		fillList(a.modsList, []string{"(brak instancji)"})
		fillList(a.packsList, []string{"(brak instancji)"})
		fillCombo(a.worldCombo, []string{"(brak światów)"}, 0)
		fillList(a.datapacksList, []string{"(brak data packów)"})
		return
	}
	a.mods = listInstalled(inst.Path)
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
	a.packs = listLocalPacks(inst.Path, kind)
	var packLabels []string
	for _, p := range a.packs {
		packLabels = append(packLabels, p.Name)
	}
	if len(packLabels) == 0 {
		packLabels = []string{"(brak paczek)"}
	}
	fillList(a.packsList, packLabels)

	a.worlds = listWorlds(inst.Path)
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
	inst, ok := a.selectedInstance()
	if !ok || len(a.worlds) == 0 {
		return
	}
	idx := comboSel(a.worldCombo)
	if idx < 0 || idx >= len(a.worlds) {
		idx = 0
	}
	a.datapacks = worldDatapacks(inst.Path, a.worlds[idx])
	var labels []string
	for _, p := range a.datapacks {
		labels = append(labels, p.Name)
	}
	if len(labels) == 0 {
		labels = []string{"(brak data packów)"}
	}
	fillList(a.datapacksList, labels)
}

func (a *launcherApp) refreshGameSettings() {
	inst, ok := a.selectedInstance()
	if !ok {
		setText(a.gameCurrent, "Brak aktywnej instancji.")
		return
	}
	if a.zoomStatus != 0 {
		setText(a.zoomStatus, builtinZoomStatus(inst.Path).Describe())
	}
	render, lod, _ := readGameSettings(inst.Path)
	setText(a.gameCurrent, fmt.Sprintf(
		"Aktywna instancja: %s — render %d chunków, LOD %d chunków.",
		inst.Name, render, lod))
	setText(a.renderEdit, fmt.Sprintf("%d", render))
	lodOptions := []int{0, 64, 128, 256, 512, 1024}
	sel := 3
	for i, v := range lodOptions {
		if v == lod {
			sel = i
		}
	}
	sendMessage(a.lodCombo, cbSetCurSel, uintptr(sel), 0)
	a.backups = listConfigBackups(inst.Path)
	if len(a.backups) == 0 {
		fillList(a.backupsList, []string{"(brak kopii — powstaną przy pierwszej zmianie)"})
	} else {
		fillList(a.backupsList, a.backups)
	}
}
