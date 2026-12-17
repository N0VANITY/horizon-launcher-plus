package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Regresja 1.2.3: log ma istnieć, rotować się i nie rosnąć bez końca.
func TestDiagLogRotationAndLimit(t *testing.T) {
	dir := t.TempDir()
	l, prev := diagInitLimits(dir, 4096, 3)
	if prev {
		t.Fatal("świeży katalog nie powinien zgłaszać awarii")
	}
	for i := 0; i < 300; i++ {
		l.log("INFO", "test", "wpis numer "+strings.Repeat("x", 40))
	}
	l.flush()
	l.close(true)
	for _, name := range []string{"launcher.log", "launcher.log.1", "launcher.log.2"} {
		info, err := os.Stat(filepath.Join(dir, "logs", name))
		if err != nil {
			t.Fatalf("brak pliku %s: %v", name, err)
		}
		if info.Size() > 4096 {
			t.Fatalf("plik %s za duży: %d", name, info.Size())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "logs", "launcher.log.3")); !os.IsNotExist(err) {
		t.Fatal("rotacja powinna trzymać maks. 3 pliki")
	}
	// Czyste zamknięcie usuwa marker.
	if _, err := os.Stat(filepath.Join(dir, "logs", diagMarkerFileName)); !os.IsNotExist(err) {
		t.Fatal("marker powinien zniknąć po czystym zamknięciu")
	}
}

// Regresja z GitHub Actions (Windows): writer nie nadążał za producentem,
// kolejka była pełna przy close(), a drain przy zamykaniu pisał cały backlog
// bez rotacji — launcher.log urósł do 11610 bajtów przy limicie 4096.
// Tu odtwarzamy backlog deterministycznie: kolejka wypełniona przed startem
// writera i done zamknięte od razu.
func TestDiagLogCloseDrainRotatesBacklog(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	l := &diagLogger{
		dir: dir, path: filepath.Join(dir, diagLogFileName),
		maxBytes: 4096, keep: 3,
		queue: make(chan diagEntry, 512), done: make(chan struct{}),
		startedAt: time.Now(),
	}
	line := "2026-12-17 13:28:06.000 [INFO] [test] wpis numer " +
		strings.Repeat("x", 40) + "\n"
	for i := 0; i < 300; i++ {
		l.queue <- diagEntry{line: line}
	}
	close(l.done)
	l.wg.Add(1)
	go l.writer()
	l.wg.Wait()
	for _, name := range []string{"launcher.log", "launcher.log.1", "launcher.log.2"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("brak pliku %s: %v", name, err)
		}
		if info.Size() > 4096 {
			t.Fatalf("plik %s za duży po drainie backlogu: %d", name, info.Size())
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "launcher.log.3")); !os.IsNotExist(err) {
		t.Fatal("rotacja powinna trzymać maks. 3 pliki")
	}
}

// Marker bez czystego zamknięcia = następny start zgłasza awarię.
func TestDiagCrashMarker(t *testing.T) {
	dir := t.TempDir()
	l, _ := diagInit(dir)
	l.log("INFO", "odswiezanie", "etap lokalny: cli=false instancji=0")
	l.log("WARN", "watchdog", "Wątek UI nie odpowiada od 3.941s. Ostatnia operacja: odswiezanie")
	l.close(false) // symulacja wywalenia
	l2, prev := diagInit(dir)
	if !prev {
		t.Fatal("drugi start powinien wykryć nieprawidłowe zamknięcie")
	}
	if l2.prevCause.Kind != "ui-odswiezanie-brak-horizona" {
		t.Fatalf("prevCause=%q, chcę ui-odswiezanie-brak-horizona", l2.prevCause.Kind)
	}
	l2.close(true)
	l3, prev3 := diagInit(dir)
	if prev3 {
		t.Fatal("po czystym zamknięciu nie ma awarii")
	}
	l3.close(true)
}

func TestMaskSecrets(t *testing.T) {
	cases := []struct{ in, banned string }{
		{"token=abc123xyz", "abc123xyz"},
		{"password: tajne-haslo", "tajne-haslo"},
		{"Authorization: Bearer abc.def.ghi", "abc.def.ghi"},
		{"--join KOD12345", "KOD12345"},
		{"kod urządzenia: ABCD-1234 wpisz na microsoft.com/link", "ABCD-1234"},
		{"konto jan.kowalski@example.com zalogowane", "jan.kowalski@example.com"},
		{`C:\Users\Jakub\AppData\Roaming\horizon`, `Users\Jakub`},
		{"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.signaturepart", "eyJhbGci"},
	}
	for _, c := range cases {
		out := maskSecrets(c.in)
		if strings.Contains(out, c.banned) {
			t.Errorf("maskSecrets(%q) = %q, nadal zawiera %q", c.in, out, c.banned)
		}
	}
	// Zwykłe dane diagnostyczne zostają.
	if out := maskSecrets("instancja=Horizon build=26.3"); !strings.Contains(out, "Horizon") {
		t.Errorf("maskowanie nie powinno ruszać zwykłych danych: %q", out)
	}
}

func TestDiagnosticReport(t *testing.T) {
	dir := t.TempDir()
	l, _ := diagInit(dir)
	l.log("INFO", "graj", "etap 1/4 token=nie-wolno-pokazac")
	l.log("ERROR", "cli", "polecenie nieudane")
	l.recordTiming("odswiezanie", 123*time.Millisecond, nil)
	l.recordTiming("graj:przygotowanie", time.Second, errors.New("boom"))
	report := buildDiagnosticReport("Oficjalny Horizon: C:\\Users\\Jakub\\horizon-launcher.exe\nInstancja: Horizon")
	for _, want := range []string{"RAPORT DIAGNOSTYCZNY", launcherVersion,
		"Instancja: Horizon", "odswiezanie", "OSTATNIE BŁĘDY", "polecenie nieudane"} {
		if !strings.Contains(report, want) {
			t.Errorf("raport nie zawiera %q", want)
		}
	}
	if strings.Contains(report, "nie-wolno-pokazac") || strings.Contains(report, `Users\Jakub`) {
		t.Error("raport zawiera sekret lub nazwę użytkownika")
	}
	path, err := saveDiagnosticReport("status testowy")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(path) != ".txt" {
		t.Errorf("raport powinien być .txt: %s", path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	l.close(true)
}

func TestGuardRecoversPanic(t *testing.T) {
	dir := t.TempDir()
	l, _ := diagInit(dir)
	err := guard("test", func() error { panic("bum") })
	if err == nil || !strings.Contains(err.Error(), "bum") {
		t.Fatalf("guard powinien zamienić panikę w błąd: %v", err)
	}
	l.flush()
	tail := diagTailLines(50)
	if !strings.Contains(tail, "PANIKA") {
		t.Errorf("panika powinna być w logu:\n%s", tail)
	}
	l.close(true)
}

func TestWatchdogDetectsStuckUI(t *testing.T) {
	w := &uiWatchdog{}
	now := time.Now()
	// Przed wejściem w pętlę komunikatów watchdog nie alarmuje.
	w.lastBeat.Store(now.Add(-30 * time.Second).UnixNano())
	if stuck, _, _ := w.check(now, 3*time.Second); stuck {
		t.Fatal("watchdog alarmuje przed uzbrojeniem (start/modal)")
	}
	w.arm("petla-komunikatow")
	// Podczas modalnego dialogu też nie alarmuje.
	w.beginModal()
	w.lastBeat.Store(now.Add(-30 * time.Second).UnixNano())
	if stuck, _, _ := w.check(now, 3*time.Second); stuck {
		t.Fatal("watchdog alarmuje podczas modalnego dialogu")
	}
	w.endModal()
	w.lastBeat.Store(now.Add(-5 * time.Second).UnixNano())
	w.lastOp.Store("graj:start-procesu")
	stuck, silent, op := w.check(now, 3*time.Second)
	if !stuck || silent < 5*time.Second || op != "graj:start-procesu" {
		t.Fatalf("watchdog: stuck=%v silent=%v op=%q", stuck, silent, op)
	}
	// Drugie sprawdzenie tego samego epizodu nie ostrzega ponownie.
	if stuck2, _, _ := w.check(now.Add(time.Second), 3*time.Second); stuck2 {
		t.Fatal("watchdog powinien ostrzegać raz na epizod")
	}
	w.beat("ui")
	if stuck3, _, _ := w.check(time.Now(), 3*time.Second); stuck3 {
		t.Fatal("po beacie UI nie jest zacięte")
	}
}

func TestCappedBufferAndTail(t *testing.T) {
	buf := newCappedBuffer(1024)
	chunk := strings.Repeat("a", 4096)
	for i := 0; i < 10; i++ {
		if _, err := buf.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(buf.String()); got > 1200 {
		t.Fatalf("cappedBuffer za duży: %d", got)
	}
	if buf.dropped == 0 {
		t.Fatal("cappedBuffer powinien liczyć ucięte bajty")
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "big.log")
	var sb strings.Builder
	for i := 0; i < 5000; i++ {
		sb.WriteString("linia logu gry numer kolejny\n")
	}
	sb.WriteString("OSTATNIA LINIA\n")
	if err := os.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	tail, err := tailFile(path, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tail, "OSTATNIA LINIA") {
		t.Error("tailFile powinien zawierać koniec pliku")
	}
	if len(tail) > 4096 {
		t.Errorf("tailFile za duży: %d", len(tail))
	}
}

// CLI z limitem czasu: wiszące polecenie kończy się błędem timeoutu,
// a nie zawiesza launchera.
func TestCLITimeout(t *testing.T) {
	// `sleep` na Linuksie / brak na Windows — test tylko tam, gdzie istnieje.
	if _, err := os.Stat("/bin/sleep"); err != nil {
		t.Skip("brak /bin/sleep")
	}
	started := time.Now()
	res := runHorizonCLI("/bin/sleep", 200*time.Millisecond, "5")
	if res.Err == nil || !strings.Contains(res.Err.Error(), "limit czasu") {
		t.Fatalf("oczekiwano błędu limitu czasu: %+v", res)
	}
	if time.Since(started) > 3*time.Second {
		t.Fatal("timeout CLI trwał za długo")
	}
}
