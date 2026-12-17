package main

// Trwały log diagnostyczny launchera (od 1.2.3, odciążony w 1.3.0).
//
// Cel: po kolejnym „wywaleniu” ma być wiadomo dokładnie, na którym etapie
// i dlaczego. Log ląduje w %APPDATA%\HorizonLauncherPlus\logs\launcher.log,
// jest rotowany, zapisywany asynchronicznie (UI nigdy nie czeka na dysk)
// i maskuje sekrety. Marker sesji pozwala wykryć
// poprzednie nieprawidłowe zamknięcie.

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	diagLogFileName    = "launcher.log"
	diagMarkerFileName = "session.running"
	diagLogMaxBytes    = 1 << 20 // 1 MiB na plik
	diagLogKeepFiles   = 3       // launcher.log + .1 + .2
	diagQueueSize      = 128
	diagTailMaxBytes   = 512 << 10
)

type diagEntry struct {
	line     string
	ack      chan struct{} // nie-nil: czekaj na zapis (błędy krytyczne)
	syncFile bool
}

type diagTiming struct {
	Op   string
	Dur  time.Duration
	Err  string
	When time.Time
}

type diagLogger struct {
	dir        string
	path       string
	markerPath string
	maxBytes   int64
	keep       int

	queue   chan diagEntry
	done    chan struct{}
	wg      sync.WaitGroup
	sendMu  sync.RWMutex // producenci vs zamykanie kolejki w close()
	dropped atomic.Int64
	closed  atomic.Bool

	prevCrash    bool
	prevMarker   string
	prevCause    crashCause
	startedAt    time.Time
	redactPrefix []string

	mu       sync.Mutex // timings + lastErrors
	timings  []diagTiming
	lastErrs []string
	lastOp   atomic.Value // string
}

var diag *diagLogger
var processStartedAt = time.Now()

// ---------- maskowanie sekretów ----------

var (
	// klucz=wartość / klucz: wartość dla wrażliwych nazw
	diagSecretKVRe = regexp.MustCompile(`(?i)\b(token|access_token|refresh_token|id_token|password|haslo|hasło|secret|authorization|auth|credential|api[_-]?key|session|cookie|kod|code|join[_-]?code)\b(\s*[:=]\s*)("[^"]*"|'[^']*'|\S+)`)
	// --join KOD, --token X, --code X
	diagSecretFlagRe = regexp.MustCompile(`(?i)(--(?:join|token|code|password|secret|auth)\s+)(\S+)`)
	diagBearerRe     = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._\-+/=]+`)
	// JWT
	diagJWTRe = regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{4,}\b`)
	// kod urządzenia Microsoft XXXX-XXXX (wielkie litery/cyfry)
	diagDeviceCodeRe = regexp.MustCompile(`\b[A-Z0-9]{4}-[A-Z0-9]{4}\b`)
	diagEmailRe      = regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`)
	// C:\Users\<nazwa>\ -> C:\Users\<użytkownik>\
	diagUserPathRe = regexp.MustCompile(`(?i)([A-Za-z]:\\Users\\)[^\\/:*?"<>|]+`)
	diagHomePathRe = regexp.MustCompile(`(?i)(/home/)[^/\s]+`)
)

// maskSecrets usuwa z tekstu to, czego nigdy nie wolno zapisać do logu ani
// raportu: tokeny, hasła, kody logowania/dołączania, e-maile i nazwę
// użytkownika Windows w ścieżkach. Ścieżki jako takie zostają (są potrzebne
// diagnostycznie), ale bez nazwy konta.
func maskSecrets(s string) string {
	if s == "" {
		return s
	}
	s = diagBearerRe.ReplaceAllString(s, "Bearer ***")
	s = diagJWTRe.ReplaceAllString(s, "***token***")
	s = diagSecretFlagRe.ReplaceAllString(s, "${1}***")
	s = diagSecretKVRe.ReplaceAllString(s, "${1}${2}***")
	s = diagDeviceCodeRe.ReplaceAllString(s, "****-****")
	s = diagEmailRe.ReplaceAllString(s, "***@***")
	s = diagUserPathRe.ReplaceAllString(s, "${1}<użytkownik>")
	s = diagHomePathRe.ReplaceAllString(s, "${1}<użytkownik>")
	if diag != nil {
		for _, prefix := range diag.redactPrefix {
			if prefix != "" {
				s = strings.ReplaceAll(s, prefix, "<katalog użytkownika>")
			}
		}
	}
	return s
}

func truncateForLog(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	// Zachowaj początek i koniec — błąd zwykle jest na końcu.
	head := max / 3
	tail := max - head
	return s[:head] + "\n…[ucięto " + fmt.Sprint(len(s)-max) + " znaków]…\n" + s[len(s)-tail:]
}

// ---------- inicjalizacja / marker sesji ----------

func diagLogsDir(dataDir string) string {
	return filepath.Join(dataDir, "logs")
}

// diagInit otwiera log w dataDir/logs. Zwraca logger i informację, czy
// poprzednia sesja zakończyła się nieprawidłowo (marker bez czystego
// zamknięcia). Błąd otwarcia logu nie może blokować startu launchera.
func diagInit(dataDir string, redactPrefixes ...string) (*diagLogger, bool) {
	return diagInitLimits(dataDir, diagLogMaxBytes, diagLogKeepFiles, redactPrefixes...)
}

func diagInitLimits(dataDir string, maxBytes int64, keep int,
	redactPrefixes ...string) (*diagLogger, bool) {
	dir := diagLogsDir(dataDir)
	l := &diagLogger{
		dir: dir, path: filepath.Join(dir, diagLogFileName),
		markerPath: filepath.Join(dir, diagMarkerFileName),
		maxBytes:   maxBytes, keep: keep,
		queue: make(chan diagEntry, diagQueueSize), done: make(chan struct{}),
		startedAt: time.Now(),
	}
	for _, p := range redactPrefixes {
		if strings.TrimSpace(p) != "" {
			l.redactPrefix = append(l.redactPrefix, p)
		}
	}
	// Najdłuższe prefiksy najpierw, żeby podmiana była jednoznaczna.
	sort.Slice(l.redactPrefix, func(i, j int) bool {
		return len(l.redactPrefix[i]) > len(l.redactPrefix[j])
	})
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return l, false
	}
	if raw, err := os.ReadFile(l.markerPath); err == nil && len(raw) > 0 {
		l.prevCrash = true
		l.prevMarker = strings.TrimSpace(string(raw))
		// Klasyfikuj poprzednią sesję PRZED dopisaniem nagłówka bieżącego
		// startu, inaczej ogon logu miesza dwie sesje.
		if tail, err := readFileTail(l.path, diagTailMaxBytes); err == nil {
			l.prevCause = classifyCrashCause(previousSessionLog(tail))
		} else {
			l.prevCause = classifyCrashCause("")
		}
	}
	marker := fmt.Sprintf("pid=%d start=%s wersja=%s",
		os.Getpid(), l.startedAt.Format(time.RFC3339), launcherVersion)
	_ = os.WriteFile(l.markerPath, []byte(marker+"\n"), 0o644)

	diag = l
	l.wg.Add(1)
	go l.writer()
	l.log("INFO", "start", fmt.Sprintf(
		"=== %s %s start === system=%s/%s go=%s pid=%d poprzednie_zamkniecie=%s",
		launcherName, launcherVersion, runtime.GOOS, runtime.GOARCH,
		runtime.Version(), os.Getpid(),
		map[bool]string{true: "NIEPRAWIDŁOWE (" + l.prevMarker + ")", false: "czyste/brak"}[l.prevCrash]))
	if l.prevCrash {
		l.log("WARN", "start",
			"Wykryto poprzednie nieprawidłowe zamknięcie launchera. Ostatnie wpisy poprzedniej sesji są powyżej w tym pliku.")
	}
	return l, l.prevCrash
}

func (l *diagLogger) writer() {
	defer l.wg.Done()
	var file *os.File
	var w *bufio.Writer
	var size int64
	open := func() {
		f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			file, w = nil, nil
			return
		}
		file = f
		w = bufio.NewWriterSize(f, 8<<10)
		if info, err := f.Stat(); err == nil {
			size = info.Size()
		}
	}
	open()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	flush := func(syncFile bool) {
		if w != nil {
			_ = w.Flush()
		}
		if syncFile && file != nil {
			_ = file.Sync()
		}
	}
	rotate := func() {
		flush(false)
		if file != nil {
			_ = file.Close()
			file, w = nil, nil
		}
		// keep = łączna liczba plików (bieżący + zrotowane .1 … .(keep-1)).
		if l.keep > 1 {
			_ = os.Remove(fmt.Sprintf("%s.%d", l.path, l.keep-1))
			for i := l.keep - 2; i >= 1; i-- {
				_ = os.Rename(fmt.Sprintf("%s.%d", l.path, i),
					fmt.Sprintf("%s.%d", l.path, i+1))
			}
		}
		if l.keep > 1 {
			_ = os.Rename(l.path, l.path+".1")
		} else {
			_ = os.Remove(l.path)
		}
		size = 0
		open()
	}
	// writeEntry jest jedyną ścieżką zapisu — także przy opróżnianiu
	// kolejki w close(). Wcześniej drain przy zamykaniu pisał bez rotacji,
	// więc na wolniejszym Windowsie cały backlog kolejki (128 wpisów)
	// lądował w jednym pliku ponad limit, co wykrył test w GitHub Actions.
	writeEntry := func(e diagEntry) {
		if e.line != "" {
			if w == nil {
				open()
			}
			line := e.line
			// Zwykły wpis rotujemy w całości przed zapisem, żeby nie
			// ciąć linii; wpis dłuższy niż cały limit dzielimy na kawałki
			// mieszczące się w kolejnych plikach.
			if w != nil && l.maxBytes > 0 && size > 0 &&
				size+int64(len(line)) > l.maxBytes &&
				int64(len(line)) <= l.maxBytes {
				rotate()
			}
			for w != nil && len(line) > 0 {
				if l.maxBytes > 0 && size >= l.maxBytes {
					rotate()
					continue
				}
				chunk := line
				if l.maxBytes > 0 {
					if remaining := l.maxBytes - size; int64(len(chunk)) > remaining {
						chunk = chunk[:remaining]
					}
				}
				n, _ := w.WriteString(chunk)
				size += int64(n)
				if n == 0 {
					break
				}
				line = line[n:]
			}
		}
		if e.ack != nil {
			flush(e.syncFile)
			close(e.ack)
		}
	}
	for {
		select {
		case e, ok := <-l.queue:
			if !ok {
				flush(true)
				if file != nil {
					_ = file.Close()
				}
				return
			}
			writeEntry(e)
		case <-ticker.C:
			flush(false)
		case <-l.done:
			// Opróżnij kolejkę (z rotacją!) i zamknij.
			for {
				select {
				case e := <-l.queue:
					writeEntry(e)
				default:
					flush(true)
					if file != nil {
						_ = file.Close()
					}
					return
				}
			}
		}
	}
}

// log zapisuje wpis asynchronicznie i nigdy nie blokuje wywołującego —
// także dla ERROR/CRITICAL i także z wątku UI. Wcześniejszy fsync z ack
// potrafił przycinać okno na wolnym dysku. Przy pełnej kolejce wpis jest
// porzucany i liczony; flush/close nadal domykają plik przy raporcie
// i zamykaniu.
func (l *diagLogger) log(level, op, msg string) {
	l.logInternal(level, op, msg, false)
}

// logInternal z force=true służy wyłącznie ostatniemu wpisowi w close(),
// gdy logger jest już oznaczony jako zamykany.
func (l *diagLogger) logInternal(level, op, msg string, force bool) {
	if l == nil {
		return
	}
	l.sendMu.RLock()
	defer l.sendMu.RUnlock()
	if l.closed.Load() && !force {
		return
	}
	if op != "" {
		l.lastOp.Store(op)
	}
	line := fmt.Sprintf("%s [%s] [%s] %s\n",
		time.Now().Format("2006-01-02 15:04:05.000"), level, op,
		maskSecrets(strings.ReplaceAll(msg, "\r\n", "\n")))
	if level == "ERROR" || level == "CRITICAL" {
		l.mu.Lock()
		l.lastErrs = append(l.lastErrs, strings.TrimSpace(line))
		if len(l.lastErrs) > 20 {
			l.lastErrs = l.lastErrs[len(l.lastErrs)-20:]
		}
		l.mu.Unlock()
	}
	select {
	case l.queue <- diagEntry{line: line}:
	default:
		l.dropped.Add(1)
	}
}

func (l *diagLogger) flush() {
	l.flushInternal(false)
}

func (l *diagLogger) flushInternal(force bool) {
	if l == nil {
		return
	}
	ack := make(chan struct{})
	l.sendMu.RLock()
	if l.closed.Load() && !force {
		l.sendMu.RUnlock()
		return
	}
	select {
	case l.queue <- diagEntry{ack: ack}:
		l.sendMu.RUnlock()
		select {
		case <-ack:
		case <-time.After(300 * time.Millisecond):
		}
	default:
		l.sendMu.RUnlock()
	}
}

// close kończy sesję. clean=true usuwa marker (czyste zamknięcie);
// clean=false zostawia go, więc następny start zgłosi awarię.
func (l *diagLogger) close(clean bool) {
	if l == nil || !l.closed.CompareAndSwap(false, true) {
		return
	}
	// Ostatni wpis zapisujemy jeszcze przed zamknięciem kolejki. Logger
	// zostaje oznaczony jako zamknięty, więc równolegli producenci nie
	// dorzucą wpisów po rozpoczęciu opróżniania kolejki przez writera.
	if clean {
		l.logInternal("INFO", "zamkniecie", fmt.Sprintf(
			"=== czyste zamknięcie launchera (sesja %s, porzucone wpisy logu: %d) ===",
			time.Since(l.startedAt).Round(time.Millisecond), l.dropped.Load()), true)
	} else {
		l.logInternal("CRITICAL", "zamkniecie", "=== sesja zakończona nieprawidłowo (marker zostaje) ===", true)
	}
	l.flushInternal(true)
	// Poczekaj na producentów, którzy zdążyli wejść do log() przed
	// zamknięciem, i dopiero wtedy sygnalizuj writerowi drain + koniec.
	l.sendMu.Lock()
	close(l.done)
	l.sendMu.Unlock()
	l.wg.Wait()
	if clean {
		_ = os.Remove(l.markerPath)
	}
	if diag == l {
		diag = nil
	}
}

func (l *diagLogger) recordTiming(op string, dur time.Duration, err error) {
	if l == nil {
		return
	}
	t := diagTiming{Op: op, Dur: dur, When: time.Now()}
	if err != nil {
		t.Err = err.Error()
	}
	l.mu.Lock()
	l.timings = append(l.timings, t)
	if len(l.timings) > 40 {
		l.timings = l.timings[len(l.timings)-40:]
	}
	l.mu.Unlock()
}

// ---------- globalne pomocnicze ----------

func diagLog(level, op, format string, args ...interface{}) {
	if diag != nil {
		diag.log(level, op, fmt.Sprintf(format, args...))
	}
}
func diagInfo(op, format string, args ...interface{})  { diagLog("INFO", op, format, args...) }
func diagWarn(op, format string, args ...interface{})  { diagLog("WARN", op, format, args...) }
func diagError(op, format string, args ...interface{}) { diagLog("ERROR", op, format, args...) }

// diagTimed loguje czas operacji i zapisuje go do raportu.
func diagTimed(op string, start time.Time, err error) {
	dur := time.Since(start)
	if diag != nil {
		diag.recordTiming(op, dur, err)
	}
	if err != nil {
		diagError(op, "zakończono błędem po %s: %v", dur.Round(time.Millisecond), err)
	} else {
		diagInfo(op, "zakończono w %s", dur.Round(time.Millisecond))
	}
}

func diagSetOp(op string) {
	if diag != nil && op != "" {
		diag.lastOp.Store(op)
	}
}

func diagLastOp() string {
	if diag == nil {
		return ""
	}
	if v := diag.lastOp.Load(); v != nil {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func diagFlush() {
	if diag != nil {
		diag.flush()
	}
}

// guard wykonuje fn z recover: panika zamienia się w zalogowany błąd zamiast
// wywalać cały launcher bez śladu.
func guard(op string, fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			stack := truncateForLog(string(debug.Stack()), 3000)
			diagLog("CRITICAL", op, "PANIKA: %v\n%s", r, stack)
			err = fmt.Errorf("wewnętrzny błąd launchera (%s): %v — szczegóły w logu diagnostycznym", op, r)
		}
	}()
	if fn == nil {
		return nil
	}
	return fn()
}

// guardGo uruchamia goroutine z recover i opcjonalnym callbackiem błędu.
func guardGo(op string, fn func(), onPanic func(err error)) {
	go func() {
		if err := guard(op, func() error { fn(); return nil }); err != nil && onPanic != nil {
			onPanic(err)
		}
	}()
}

// ---------- watchdog zacięć UI ----------

type uiWatchdog struct {
	lastBeat   atomic.Int64 // UnixNano
	lastOp     atomic.Value // string
	warned     atomic.Bool
	armed      atomic.Bool // dopiero po wejściu w pętlę komunikatów
	modalDepth atomic.Int32
}

func (w *uiWatchdog) beat(op string) {
	w.lastBeat.Store(time.Now().UnixNano())
	if op != "" {
		w.lastOp.Store(op)
	}
	w.warned.Store(false)
}

// arm włącza watchdog dopiero, gdy główny wątek wszedł w pętlę
// komunikatów. Wcześniej (budowa okna, dialogi startowe) brak beatu nie
// oznacza zawisu.
func (w *uiWatchdog) arm(op string) {
	w.beat(op)
	w.armed.Store(true)
}

func (w *uiWatchdog) beginModal() {
	w.modalDepth.Add(1)
	w.beat(diagLastOp())
}

func (w *uiWatchdog) endModal() {
	for {
		depth := w.modalDepth.Load()
		if depth <= 0 || w.modalDepth.CompareAndSwap(depth, depth-1) {
			break
		}
	}
	// Po modalnym dialogu timer UI mógł nie bić; zacznij liczyć od nowa.
	w.beat(diagLastOp())
}

// check zwraca (czy_zacięcie, jak_długo, ostatnia_operacja). Ostrzega raz
// na epizod zacięcia; kolejny beat resetuje ostrzeżenie.
func (w *uiWatchdog) check(now time.Time, threshold time.Duration) (bool, time.Duration, string) {
	if !w.armed.Load() || w.modalDepth.Load() > 0 {
		return false, 0, ""
	}
	last := w.lastBeat.Load()
	if last == 0 {
		return false, 0, ""
	}
	silent := now.Sub(time.Unix(0, last))
	if silent < threshold {
		return false, silent, ""
	}
	if !w.warned.CompareAndSwap(false, true) {
		return false, silent, ""
	}
	op := ""
	if v := w.lastOp.Load(); v != nil {
		op, _ = v.(string)
	}
	return true, silent, op
}

var watchdog = &uiWatchdog{}

// startWatchdog pilnuje wątku UI z osobnej goroutine. Beat ustawia timer UI,
// ale alarmy są uzbrojone dopiero przez watchdog.arm po wejściu w pętlę
// komunikatów; modalne dialogi wstrzymują watchdog przez begin/endModal.
func startWatchdog(stop <-chan struct{}) {
	watchdog.beat("start")
	guardGo("watchdog", func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-ticker.C:
				if stuck, silent, op := watchdog.check(now, 3*time.Second); stuck {
					diagWarn("watchdog",
						"Wątek UI nie odpowiada od %s. Ostatnia operacja: %s",
						silent.Round(time.Millisecond), firstNonEmpty(op, diagLastOp()))
				}
			}
		}
	}, nil)
}

// ---------- odczyt ogona logu i raport ----------

// readFileTail czyta co najwyżej maxBytes z końca pliku (log gry potrafi
// mieć setki MB — czytanie całości wywalało launcher).
func readFileTail(path string, maxBytes int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	start := info.Size() - maxBytes
	truncated := false
	if start < 0 {
		start = 0
	} else if start > 0 {
		truncated = true
	}
	if _, err := f.Seek(start, 0); err != nil {
		return "", err
	}
	data := make([]byte, info.Size()-start)
	n, _ := f.Read(data)
	text := string(data[:n])
	if truncated {
		if idx := strings.Index(text, "\n"); idx >= 0 {
			text = text[idx+1:]
		}
		text = "…[początek pliku ucięto — pokazuję koniec]…\n" + text
	}
	return text, nil
}

func diagTailLines(maxLines int) string {
	if diag == nil {
		return "(log diagnostyczny niedostępny)"
	}
	diag.flush()
	text, err := readFileTail(diag.path, diagTailMaxBytes)
	if err != nil {
		return "(nie udało się odczytać logu: " + err.Error() + ")"
	}
	lines := strings.Split(strings.TrimRight(
		strings.ReplaceAll(text, "\r\n", "\n"), "\n"), "\n")
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return maskSecrets(strings.Join(lines, "\n"))
}

// buildDiagnosticReport składa jeden tekstowy raport gotowy do wysłania.
// status dostarcza UI (Horizon/instancja/build/konto — bez sekretów).
func buildDiagnosticReport(status string) string {
	var b strings.Builder
	b.WriteString("RAPORT DIAGNOSTYCZNY — " + launcherName + " " + launcherVersion + "\n")
	b.WriteString("Wygenerowano: " + time.Now().Format("2006-01-02 15:04:05") + "\n")
	fmt.Fprintf(&b, "System: %s/%s, Go %s, procesory logiczne: %d\n",
		runtime.GOOS, runtime.GOARCH, runtime.Version(), runtime.NumCPU())
	if diag != nil {
		fmt.Fprintf(&b, "Sesja launchera od: %s (%.0f s), poprzednie zamknięcie: %s\n",
			diag.startedAt.Format("2006-01-02 15:04:05"),
			time.Since(diag.startedAt).Seconds(),
			map[bool]string{true: "NIEPRAWIDŁOWE", false: "czyste"}[diag.prevCrash])
		b.WriteString("Plik logu: " + maskSecrets(diag.path) + "\n")
	}
	if diag != nil && diag.prevCrash {
		b.WriteString("\n--- PRAWDOPODOBNA PRZYCZYNA POPRZEDNIEJ SESJI ---\n")
		b.WriteString(maskSecrets(diag.prevCause.Text()) + "\n")
	}
	b.WriteString("\n--- STATUS ---\n")
	b.WriteString(maskSecrets(strings.TrimSpace(status)) + "\n")
	if diag != nil {
		diag.mu.Lock()
		timings := append([]diagTiming(nil), diag.timings...)
		errs := append([]string(nil), diag.lastErrs...)
		diag.mu.Unlock()
		b.WriteString("\n--- CZASY OSTATNICH OPERACJI ---\n")
		if len(timings) == 0 {
			b.WriteString("(brak pomiarów)\n")
		}
		for _, t := range timings {
			line := fmt.Sprintf("%s  %-28s %s", t.When.Format("15:04:05"), t.Op,
				t.Dur.Round(time.Millisecond))
			if t.Err != "" {
				line += "  BŁĄD: " + t.Err
			}
			b.WriteString(maskSecrets(line) + "\n")
		}
		b.WriteString("\n--- OSTATNIE BŁĘDY ---\n")
		if len(errs) == 0 {
			b.WriteString("(brak błędów w tej sesji)\n")
		}
		for _, e := range errs {
			b.WriteString(maskSecrets(e) + "\n")
		}
	}
	b.WriteString("\n--- OSTATNIE WPISY LOGU (200 linii) ---\n")
	b.WriteString(diagTailLines(200) + "\n")
	b.WriteString("\nRaport nie zawiera tokenów, haseł ani kodów logowania (są maskowane).\n")
	return b.String()
}

// saveDiagnosticReport zapisuje raport jako jeden plik .txt w logs/ i
// zwraca jego ścieżkę.
func saveDiagnosticReport(status string) (string, error) {
	dir := ""
	if diag != nil {
		dir = diag.dir
	} else {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := "raport-diagnostyczny-" + time.Now().Format("20060102-150405") + ".txt"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(buildDiagnosticReport(status)), 0o644); err != nil {
		return "", err
	}
	diagInfo("raport", "Zapisano raport diagnostyczny: %s", path)
	return path, nil
}

// clearDiagLogs usuwa zrotowane logi i czyści bieżący (zostawia marker sesji).
func clearDiagLogs() error {
	if diag == nil {
		return fmt.Errorf("log diagnostyczny niedostępny")
	}
	diag.flush()
	for i := 1; i <= diag.keep; i++ {
		_ = os.Remove(fmt.Sprintf("%s.%d", diag.path, i))
	}
	// Bieżący plik trzyma writer; dopisujemy znacznik czyszczenia zamiast
	// usuwać plik spod otwartego uchwytu (Windows by to zablokował).
	diagInfo("logi", "Logi wyczyszczone przez użytkownika (poprzednie pliki usunięte).")
	diag.flush()
	return nil
}

// cappedBuffer ogranicza rozmiar przechwytywanego wyjścia CLI, zachowując
// początek i koniec. Bez limitu gadatliwy proces mógł zjeść całą pamięć.
type cappedBuffer struct {
	mu      sync.Mutex
	head    []byte
	tail    []byte
	limit   int
	dropped int64
}

func newCappedBuffer(limit int) *cappedBuffer {
	if limit <= 0 {
		limit = 256 << 10
	}
	return &cappedBuffer{limit: limit}
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := len(p)
	headCap := c.limit / 4
	if len(c.head) < headCap {
		take := headCap - len(c.head)
		if take > len(p) {
			take = len(p)
		}
		c.head = append(c.head, p[:take]...)
		p = p[take:]
	}
	if len(p) > 0 {
		c.tail = append(c.tail, p...)
		tailCap := c.limit - headCap
		if len(c.tail) > tailCap {
			drop := len(c.tail) - tailCap
			c.dropped += int64(drop)
			c.tail = append([]byte(nil), c.tail[drop:]...)
		}
	}
	return n, nil
}

func (c *cappedBuffer) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dropped == 0 {
		return string(c.head) + string(c.tail)
	}
	return string(c.head) + fmt.Sprintf("\n…[ucięto %d bajtów wyjścia]…\n", c.dropped) + string(c.tail)
}
