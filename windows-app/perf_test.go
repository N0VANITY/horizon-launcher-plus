package main

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// Regresja wydajności 1.4.0: statyczne owner-draw i cache tła są
// dozwolone, ale GUI nie może wrócić do hover, timera myszy ani pełnego
// RedrawWindow. Start buduje tylko Start; alpha to opcja użytkownika.
func TestLightweightGUIPath(t *testing.T) {
	files := []string{"main_windows.go", "launcher_windows.go", "launcher_ui.go", "theme_windows.go"}
	var all strings.Builder
	for _, name := range files {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		all.Write(raw)
	}
	src := all.String()
	for _, forbidden := range []string{
		"GetCursorPos", "WindowFromPoint", "hoveredBtn", "focusedBtn",
		"TrackMouseEvent", "wmMouseMove",
	} {
		if strings.Contains(src, forbidden) {
			t.Errorf("ścieżka GUI zawiera zakazany mechanizm %q", forbidden)
		}
	}
	if strings.Count(src, `"RedrawWindow"`) != 1 {
		t.Error("RedrawWindow ma być tylko jednorazowym czyszczeniem duchów przy zmianie sekcji")
	}
	for _, required := range []string{
		"bsOwnerDraw", "cardClassName", "ensureBackgroundCache",
		"invalidateBackgroundCache", "drawNavIcon", "updateProfile",
		"wsClipChildren", "wsClipSiblings", "ensureSection", "sectionBuilt",
		"applyPersonalization", "SetLayeredWindowAttributes",
		"HORIZON LAUNCHER", "1. Status gotowości", "2. Wybór gry i konto",
		"3. Widok i gra ze znajomymi", "Personalizacja wyglądu",
	} {
		if !strings.Contains(src, required) {
			t.Errorf("ścieżka GUI nie zawiera %q", required)
		}
	}
	ui, err := os.ReadFile("launcher_ui.go")
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(string(ui), "func buildLauncherWindow")
	end := strings.Index(string(ui), "func (a *launcherApp) ensureSection")
	if start < 0 || end < 0 || end <= start {
		t.Fatal("nie znaleziono buildLauncherWindow/ensureSection")
	}
	build := string(ui)[start:end]
	if !strings.Contains(build, "buildStartSection(a)") {
		t.Error("start nie buduje ekranu Start")
	}
	for _, lazy := range []string{
		"buildInstallSection(a)", "buildInstancesSection(a)",
		"buildVersionsSection(a)", "buildModsSection(a)",
		"buildGameSettingsSection(a)", "buildServersSection(a)",
		"buildLogsSection(a)", "buildLauncherSettingsSection(a)",
	} {
		if strings.Contains(build, lazy) {
			t.Errorf("start buduje leniwą sekcję %s", lazy)
		}
	}
	if strings.Contains(string(ui), "sync.WaitGroup") {
		t.Error("odświeżanie nadal używa równoległego WaitGroup")
	}
	main, err := os.ReadFile("main_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(main), `"SetTimer").Call(hwnd, 1, 1000, 0)`) {
		t.Error("timer UI nie jest ograniczony do heartbeat 1000 ms")
	}
	// Regresja 1.4.1 (log Jakuba): główna goroutine musi być przypięta do
	// wątku OS przed callbackami/oknem, inaczej kolejka komunikatów
	// okna jest martwa i watchdog zgłasza zawis UI po starcie.
	mainSrc := string(main)
	if idx := strings.Index(mainSrc, "func main() {"); idx >= 0 {
		mainSrc = mainSrc[idx:]
	}
	lockIdx := strings.Index(mainSrc, "runtime.LockOSThread()")
	createIdx := strings.Index(mainSrc, "createWindowEx(0, className")
	callbackIdx := strings.Index(mainSrc, "syscall.NewCallback(wndProc)")
	if lockIdx < 0 || createIdx < 0 || callbackIdx < 0 ||
		lockIdx > createIdx || lockIdx > callbackIdx {
		t.Error("brak runtime.LockOSThread przed utworzeniem okna/callbackiem")
	}
	if !strings.Contains(mainSrc, "watchdog.arm(") {
		t.Error("watchdog nie jest uzbrajany dopiero przy pętli komunikatów")
	}
	if strings.Contains(mainSrc, "Poprzednia awaria launchera") {
		t.Error("poprzednia awaria nadal pokazuje modalne okno przed pętlą")
	}
	if !strings.Contains(src, "showCrashBanner") ||
		!strings.Contains(src, "Pokaż przyczynę") {
		t.Error("brak banera przyczyny poprzedniej sesji")
	}
}

// Etapowa publikacja: nieaktualna generacja jest ignorowana, a błąd
// etapu zachowuje ostatni dobry status; sukces może wyczyścić listę.
func TestStagedRefreshPreservesLastGood(t *testing.T) {
	if !refreshResultCurrent(3, 3) || refreshResultCurrent(2, 3) ||
		refreshResultCurrent(0, 0) {
		t.Fatal("generacje odświeżania działają źle")
	}
	old := []AccountInfo{{Name: "Jakub", Selected: true}}
	if got := preserveLastGood(old, nil, false); len(got) != 1 {
		t.Fatalf("błąd etapu skasował konto: %v", got)
	}
	if got := preserveLastGood(old, nil, true); len(got) != 0 {
		t.Fatalf("sukces z pustą listą powinien wyczyścić konto: %v", got)
	}
	versions := preserveLastGood([]string{"v1"}, []string{"v2"}, true)
	if len(versions) != 1 || versions[0] != "v2" {
		t.Fatalf("wersje po sukcesie: %v", versions)
	}
}

// Cache statusu: pierwsze okno zna instancję/konto/wersje bez CLI,
// a zapis następuje tylko przy zmianie.
func TestStatusCacheRoundTrip(t *testing.T) {
	settings := defaultLauncherSettings()
	settings.SelectedInstanceCLI = "Horizon"
	instances := []InstanceCandidate{{
		Path: `C:\Users\Jakub\AppData\Roaming\horizon`, Name: "Horizon (główna)",
		CLIName: "Horizon", CLISelected: true, IsMain: true,
	}}
	accounts := []AccountInfo{{Name: "Jakub", Selected: true}}
	if !updateStatusCache(&settings, instances, accounts, []string{"v1", "v2"}) {
		t.Fatal("pierwszy zapis cache powinien zgłosić zmianę")
	}
	if updateStatusCache(&settings, instances, accounts, []string{"v1", "v2"}) {
		t.Fatal("niezmieniony cache nie powinien powodować zapisu")
	}
	gotInst, gotCLI, gotAcc, gotVer, known := statusCacheFromSettings(settings)
	if len(gotInst) != 1 || gotInst[0].CLIArgName() != "Horizon" ||
		len(gotCLI) != 1 || len(gotAcc) != 1 || gotAcc[0].Name != "Jakub" ||
		len(gotVer) != 2 || !known {
		t.Fatalf("cache: inst=%v cli=%v acc=%v ver=%v known=%v",
			gotInst, gotCLI, gotAcc, gotVer, known)
	}
	status := formatHomeStatus(homeStatusData{
		CLIFound: true, Loading: true, InstanceName: "Horizon (główna)",
		AccountName: "Jakub", AccountKnown: true,
	})
	if !strings.Contains(status, "Instancja: Horizon") ||
		!strings.Contains(status, "Konto Microsoft: Jakub") ||
		!strings.Contains(status, "Odświeżam status w tle") {
		t.Fatalf("status z cache podczas odświeżania:\n%s", status)
	}
}

// Osobne bufory stdout/stderr, WaitDelay i bezpieczeństwo współbieżne.
func TestCLICommandBuffersAndWaitDelay(t *testing.T) {
	cmd := exec.Command("horizon-launcher", "instance", "list")
	stdout, stderr := configureCLICommand(cmd)
	if stdout == stderr {
		t.Fatal("stdout i stderr współdzielą bufor")
	}
	if cmd.WaitDelay != cliWaitDelay || cliWaitDelay <= 0 ||
		cliWaitDelay > 5*time.Second {
		t.Fatalf("WaitDelay = %s", cmd.WaitDelay)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_, _ = stdout.Write([]byte("stdout-line\n"))
				_, _ = stderr.Write([]byte("stderr-line\n"))
				_ = stdout.String()
			}
		}()
	}
	wg.Wait()
	if got := combineCLIOutput(" out ", " err "); got != "out\nerr" {
		t.Fatalf("combineCLIOutput = %q", got)
	}
}

// Proces potomny dziedziczący pipe nie może zawiesić wywołania CLI
// znacznie poza timeout + WaitDelay.
func TestRunHorizonCLIChildHoldingPipe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test wymaga sh")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("brak sh")
	}
	started := time.Now()
	res := runHorizonCLI("sh", 10*time.Second, "-c",
		"sleep 10 >&2 & echo gotowe")
	elapsed := time.Since(started)
	if elapsed > 6*time.Second {
		t.Fatalf("wywołanie wisiało %s mimo WaitDelay", elapsed)
	}
	if !strings.Contains(res.Output, "gotowe") {
		t.Fatalf("brak wyjścia: %q err=%v", res.Output, res.Err)
	}
}

// Log błędów nigdy nie blokuje wywołującego, nawet przy pełnej kolejce.
func TestDiagErrorLogNeverBlocks(t *testing.T) {
	logger := &diagLogger{queue: make(chan diagEntry, 1)}
	logger.queue <- diagEntry{line: "pełna kolejka\n"}
	done := make(chan struct{})
	go func() {
		logger.log("ERROR", "test", "błąd przy pełnej kolejce")
		logger.log("CRITICAL", "test", "krytyczny przy pełnej kolejce")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("log ERROR/CRITICAL zablokował wywołującego")
	}
	if logger.dropped.Load() != 2 {
		t.Fatalf("porzucone wpisy = %d, chcę 2", logger.dropped.Load())
	}
	if diagQueueSize > 256 || diagLogMaxBytes > 1<<20 {
		t.Fatalf("log za ciężki: kolejka=%d plik=%d", diagQueueSize, diagLogMaxBytes)
	}
}
