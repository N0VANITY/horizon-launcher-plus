package main

// Wbudowany zoom bez limitu (od wersji 1.2.0; stan logarytmiczny od 1.4.1).
//
// Źródło własnego moda zoomu jest osadzone w .exe (go:embed, katalog
// zoommod/). Launcher sam pakuje je do .hmod, instaluje do
// horizon-native-mods/ wybranej instancji i włącza linią
// mod.horizon_plus_zoom:true w horizon-mods.txt. Oficjalny launcher
// Horizona kompiluje ten kod natywny na komputerze gracza (jednorazowa
// zgoda w naszym GUI, potem --trust-native-code). Użytkownik nie pobiera
// żadnego osobnego moda.
//
// W grze: przytrzymaj C i kręć kółkiem myszy — każde kręcenie
// przybliża bardziej, bez limitu 50×/1000×/1 000 000×. Stan zooma
// jest logarytmiczny (f64), więc rośnie po tysiącach kroków bez
// przepełnienia, a odkręcanie działa także z bardzo dużych wartości.
// Opcjonalny limit użytkownik może świadomie ustawić w Ustawieniach
// gry; domyślnie jest wyłączony (0 = bez limitu). Launcher wpisuje
// wybór jako stałą MAX do generowanej paczki moda przed instalacją,
// bez ręcznej edycji plików i bez nowych API w uses.json. Do API
// Horizona trafia skończony factor f32 (techniczny sufit 1e30 chroni
// przed inf/NaN); silnik może wcześniej przycinać skrajne FOV.

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Paczka zawiera też uses.json wygenerowane oficjalnym narzędziem
// cargo-horizon-mod dla przypiętego buildu Horizona: bez niego aktualny
// Horizon uznaje paczkę za zrobioną starszym narzędziem („doesn't say
// what it uses") i pomija zoom na każdym buildzie poza przypiętym.
//
//go:embed zoommod/horizon-mod.toml zoommod/uses.json zoommod/Cargo.toml zoommod/Cargo.lock zoommod/LICENSE zoommod/src/lib.rs zoommod/assets/horizon_plus_zoom/lang/en_us.json zoommod/assets/horizon_plus_zoom/lang/pl_pl.json
var builtinZoomFS embed.FS

const (
	builtinZoomModID    = "horizon_plus_zoom"
	builtinZoomVersion  = "1.4.1"
	builtinZoomKeyLabel = "C"
	builtinZoomStart    = 4.0
	builtinZoomMin      = 1.25
	// Techniczny sufit wartości przekazywanej do API Horizona (f32).
	// To nie limit zoomu: stan logarytmiczny rośnie dalej, a sufit
	// jedynie gwarantuje skończony factor bez inf/NaN.
	builtinZoomTechnicalMax = 1e30
	builtinZoomScrollStep   = 1.25

	defaultZoomMax    = 0 // 0 = bez limitu (domyślnie)
	minZoomMax        = 2
	maxZoomMax        = 1_000_000_000 // tylko opcjonalny limit użytkownika
	unlimitedZoomMax  = 0
	zoomMaxSourceLine = "pub const MAX: f64 = 0.0;"
)

// Presety opcjonalnego limitu; pierwszy (domyślny) to brak limitu.
var zoomMaxPresets = []int{unlimitedZoomMax, 10, 50, 100, 500, 1000, 10000}

func normalizeZoomMax(value int) int {
	if value == unlimitedZoomMax {
		return unlimitedZoomMax
	}
	if value < minZoomMax || value > maxZoomMax {
		return defaultZoomMax
	}
	return value
}

func validZoomMax(value int) bool {
	return value == unlimitedZoomMax ||
		(value >= minZoomMax && value <= maxZoomMax)
}

// parseZoomMax accepts a plain integer, optionally with spaces as
// thousand separators and an x/× suffix (for example "1 000×").
func parseZoomMax(text string) (int, error) {
	cleaned := strings.TrimSpace(strings.ToLower(text))
	if cleaned == "bez limitu" || cleaned == "brak limitu" ||
		cleaned == "brak" || cleaned == "inf" || cleaned == "∞" {
		return unlimitedZoomMax, nil
	}
	cleaned = strings.TrimSuffix(cleaned, "×")
	cleaned = strings.TrimSuffix(cleaned, "x")
	cleaned = strings.NewReplacer(" ", "", "\u00a0", "", "_", "").Replace(cleaned)
	if cleaned == "" {
		return unlimitedZoomMax, nil // puste pole = bez limitu
	}
	value, err := strconv.Atoi(cleaned)
	if err != nil || !validZoomMax(value) {
		return 0, fmt.Errorf("Opcjonalny limit musi być liczbą całkowitą od %d× do %s× albo „bez limitu”.",
			minZoomMax, formatZoomMaxNumber(maxZoomMax))
	}
	return value, nil
}

func formatZoomMaxNumber(value int) string {
	digits := strconv.Itoa(value)
	var parts []string
	for len(digits) > 3 {
		parts = append([]string{digits[len(digits)-3:]}, parts...)
		digits = digits[:len(digits)-3]
	}
	parts = append([]string{digits}, parts...)
	return strings.Join(parts, " ")
}

func zoomMaxLabel(value int) string {
	value = normalizeZoomMax(value)
	if value == unlimitedZoomMax {
		return "bez limitu — każde kręcenie przybliża bardziej"
	}
	return "opcjonalny limit maks. " + formatZoomMaxNumber(value) + "×"
}

// zoomMaxEditText: tekst pola edycji — pusty znaczy bez limitu.
func zoomMaxEditText(value int) string {
	if normalizeZoomMax(value) == unlimitedZoomMax {
		return ""
	}
	return formatZoomMaxNumber(value)
}

func zoomMaxPresetLabel(value int) string {
	if value == unlimitedZoomMax {
		return "Bez limitu"
	}
	return formatZoomMaxNumber(value) + "×"
}

// zoomLogAfterScroll — ta sama logika co w zoommod/src/lib.rs.
// Stan to logarytm naturalny powiększenia: każdy krok kółka dodaje
// stałą wartość, więc stan rośnie bez końca (po 10 000 kroków nadal
// rośnie) i nigdy nie przepełnia się do inf. Opcjonalny limit
// (maxZoom > 0) przycina logarytm do ln(maxZoom); 0 = bez limitu.
func zoomLogAfterScroll(currentLog, steps float64, maxZoom int) float64 {
	maxZoom = normalizeZoomMax(maxZoom)
	start := math.Log(builtinZoomStart)
	if maxZoom > 0 && start > math.Log(float64(maxZoom)) {
		start = math.Log(float64(maxZoom))
	}
	if math.IsNaN(currentLog) || math.IsInf(currentLog, 0) ||
		math.IsNaN(steps) || math.IsInf(steps, 0) {
		return start
	}
	z := currentLog + steps*math.Log(builtinZoomScrollStep)
	if min := math.Log(builtinZoomMin); z < min {
		return min
	}
	if maxZoom > 0 {
		if max := math.Log(float64(maxZoom)); z > max {
			return max
		}
	}
	return z
}

// zoomFactorFromLog zamienia stan logarytmiczny na skończony factor
// dla API Horizona. Sufit techniczny 1e30 chroni przed inf w f32;
// sam stan może rosnąć dalej i odkręcać się z dowolnie dużych wartości.
func zoomFactorFromLog(logFactor float64) float64 {
	if math.IsNaN(logFactor) || math.IsInf(logFactor, -1) {
		return builtinZoomMin
	}
	if logFactor >= math.Log(builtinZoomTechnicalMax) {
		return builtinZoomTechnicalMax
	}
	if f := math.Exp(logFactor); f > builtinZoomMin {
		return f
	}
	return builtinZoomMin
}

func zoomFactorAfterScroll(current, steps float64, maxZoom int) float64 {
	if math.IsNaN(current) || math.IsInf(current, 0) || current <= 0 {
		current = builtinZoomStart
	}
	return zoomFactorFromLog(zoomLogAfterScroll(math.Log(current), steps, maxZoom))
}

func customizeBuiltinZoomFile(name string, data []byte, maxZoom int) ([]byte, error) {
	maxZoom = normalizeZoomMax(maxZoom)
	switch name {
	case "src/lib.rs":
		text := string(data)
		if !strings.Contains(text, zoomMaxSourceLine) {
			return nil, fmt.Errorf("źródło zoomu nie zawiera stałej MAX do ustawienia")
		}
		replacement := fmt.Sprintf("pub const MAX: f64 = %d.0;", maxZoom)
		return []byte(strings.Replace(text, zoomMaxSourceLine, replacement, 1)), nil
	case "horizon-mod.toml":
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			if strings.HasPrefix(strings.TrimSpace(line), "description = ") {
				lines[i] = fmt.Sprintf("description = \"Wbudowany zoom Horizon Launcher Plus: przytrzymaj C i kręć kółkiem myszy — każde kręcenie przybliża bardziej. Ustawienie launchera: %s.\"",
					zoomMaxLabel(maxZoom))
			}
		}
		return []byte(strings.Join(lines, "\n")), nil
	case "assets/horizon_plus_zoom/lang/pl_pl.json":
		return []byte(fmt.Sprintf("{\"key.horizon_plus_zoom.zoom\":\"Zoom (Horizon Plus, przytrzymaj + kółko, %s)\"}",
			zoomMaxLabel(maxZoom))), nil
	case "assets/horizon_plus_zoom/lang/en_us.json":
		var label string
		if maxZoom == unlimitedZoomMax {
			label = "no limit, every scroll zooms further"
		} else {
			label = "optional max " + formatZoomMaxNumber(maxZoom) + "x"
		}
		return []byte(fmt.Sprintf("{\"key.horizon_plus_zoom.zoom\":\"Zoom (Horizon Plus, hold + scroll, %s)\"}", label)), nil
	default:
		return data, nil
	}
}

// builtinZoomPackage pakuje osadzone źródło moda do deterministycznego .hmod
// z opcjonalnym limitem (0 = bez limitu) wpisanym do źródła Rust.
func builtinZoomPackage(maxZoom int) ([]byte, error) {
	maxZoom = normalizeZoomMax(maxZoom)
	var files []string
	err := fs.WalkDir(builtinZoomFS, "zoommod", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, path := range files {
		data, err := builtinZoomFS.ReadFile(path)
		if err != nil {
			return nil, err
		}
		name := strings.TrimPrefix(path, "zoommod/")
		data, err = customizeBuiltinZoomFile(name, data, maxZoom)
		if err != nil {
			return nil, err
		}
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		hdr.Modified = time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func builtinZoomDest(instance string) string {
	return filepath.Join(instance, "horizon-native-mods", builtinZoomModID+".hmod")
}

// isOurZoomPackage sprawdza, czy istniejący plik to nasz mod (manifest
// z naszym id i nazwą), a nie cudzy mod o tej samej nazwie pliku.
func isOurZoomPackage(data []byte) bool {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	for _, f := range zr.File {
		if f.Name != "horizon-mod.toml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return false
		}
		raw := make([]byte, 8192)
		n, _ := rc.Read(raw)
		rc.Close()
		text := string(raw[:n])
		return strings.Contains(text, `id = "`+builtinZoomModID+`"`) &&
			strings.Contains(text, "Horizon Plus Zoom")
	}
	return false
}

// builtinZoomPackageMax zwraca limit zapisany w paczce (0 = bez
// limitu) oraz czy udało się go odczytać. Stare paczki sprzed 1.4.1
// miały tylko bezpiecznik 1 000 000× — raportujemy go jako ich limit,
// żeby status wykrył aktualizację do trybu bez limitu.
func builtinZoomPackageMax(data []byte) (int, bool) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, false
	}
	for _, f := range zr.File {
		if f.Name != "src/lib.rs" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return 0, false
		}
		raw, err := io.ReadAll(io.LimitReader(rc, 256<<10))
		rc.Close()
		if err != nil {
			return 0, false
		}
		for _, line := range strings.Split(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "pub const MAX: f64 = ") {
				valueText := strings.TrimSuffix(strings.TrimPrefix(line, "pub const MAX: f64 = "), ";")
				valueText = strings.TrimSuffix(strings.TrimSpace(valueText), ".0")
				valueText = strings.ReplaceAll(valueText, "_", "")
				if value, err := strconv.Atoi(valueText); err == nil && validZoomMax(value) {
					return value, true
				}
			}
			// Paczki sprzed 1.4.1 nie miały MAX; zatrzymywały się
			// na bezpieczniku 1 000 000×.
			if strings.HasPrefix(line, "pub const MAX_SAFETY: f32 = 1_000_000") {
				return 1_000_000, true
			}
		}
	}
	return 0, false
}

type BuiltinZoomStatus struct {
	Installed      bool
	Enabled        bool
	UpToDate       bool
	Foreign        bool // plik o naszej nazwie, ale nie nasz — nie nadpisujemy
	Path           string
	MaxZoom        int  // opcjonalny limit wybrany w launcherze (0 = bez limitu)
	InstalledMax   int  // limit zapisany w paczce w instancji (0 = bez limitu)
	InstalledKnown bool // czy InstalledMax udało się odczytać z paczki
}

func builtinZoomStatus(instance string, maxZoom int) BuiltinZoomStatus {
	maxZoom = normalizeZoomMax(maxZoom)
	st := BuiltinZoomStatus{Path: builtinZoomDest(instance), MaxZoom: maxZoom}
	pkg, err := builtinZoomPackage(maxZoom)
	if err != nil {
		return st
	}
	if data, err := os.ReadFile(st.Path); err == nil {
		st.Installed = true
		st.InstalledMax, st.InstalledKnown = builtinZoomPackageMax(data)
		sum := sha256.Sum256(data)
		ours := sha256.Sum256(pkg)
		st.UpToDate = hex.EncodeToString(sum[:]) == hex.EncodeToString(ours[:])
		st.Foreign = !st.UpToDate && !isOurZoomPackage(data)
	}
	if data, err := os.ReadFile(filepath.Join(instance, "horizon-mods.txt")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if m := modsTxtLineRe.FindStringSubmatch(strings.TrimSpace(line)); m != nil &&
				m[1] == builtinZoomModID {
				st.Enabled = m[2] == "true"
			}
		}
	}
	return st
}

func (s BuiltinZoomStatus) Describe() string {
	maxLabel := zoomMaxLabel(s.MaxZoom)
	switch {
	case s.Foreign:
		return "Wbudowany zoom: w instancji jest inny plik horizon_plus_zoom.hmod — nie nadpisuję go. Usuń go ręcznie, jeśli chcesz zoom z launchera."
	case s.Installed && s.Enabled && s.UpToDate:
		return fmt.Sprintf("Wbudowany zoom: zainstalowany i włączony (%s). W grze przytrzymaj C i kręć kółkiem myszy.", maxLabel)
	case s.Installed && s.Enabled && s.InstalledKnown && s.InstalledMax != normalizeZoomMax(s.MaxZoom):
		return fmt.Sprintf("Wbudowany zoom: w instancji jest jeszcze ustawienie „%s”, a wybrane jest „%s”. Paczka zaktualizuje się po kliknięciu „Zastosuj zoom” albo przy uruchomieniu gry.",
			zoomMaxLabel(s.InstalledMax), maxLabel)
	case s.Installed && s.Enabled:
		return fmt.Sprintf("Wbudowany zoom: zainstalowany (starsza wersja) i włączony. Zaktualizuje się do %s przy uruchomieniu gry. Klawisz: C + kółko myszy.", maxLabel)
	case s.Installed:
		return fmt.Sprintf("Wbudowany zoom: zainstalowany, ale wyłączony (%s). Włączy się przy uruchomieniu gry (klawisz C + kółko myszy).", maxLabel)
	default:
		return fmt.Sprintf("Wbudowany zoom: zainstaluje się sam przy uruchomieniu gry (%s). W grze przytrzymaj C i kręć kółkiem myszy.", maxLabel)
	}
}

// installBuiltinZoom instaluje/aktualizuje osadzony mod i włącza go.
// Idempotentne; cudzych plików nie nadpisuje.
func installBuiltinZoom(instance string, maxZoom int) (BuiltinZoomStatus, error) {
	maxZoom = normalizeZoomMax(maxZoom)
	if strings.TrimSpace(instance) == "" {
		return BuiltinZoomStatus{MaxZoom: maxZoom}, fmt.Errorf("Brak wybranej instancji — nie mam gdzie zainstalować wbudowanego zoomu.")
	}
	st := builtinZoomStatus(instance, maxZoom)
	diagInfo("zoom", "instalacja: instancja=%s maks=%d zainstalowane_maks=%d status_przed=%s aktualna=%v obcy_plik=%v",
		instance, maxZoom, st.InstalledMax, st.Describe(), st.UpToDate, st.Foreign)
	if st.Foreign {
		return st, fmt.Errorf("W instancji jest inny plik %s, który nie jest zoomem z tego launchera. Nie nadpisuję cudzych modów — usuń go ręcznie albo zmień nazwę.", st.Path)
	}
	pkg, err := builtinZoomPackage(maxZoom)
	if err != nil {
		return st, err
	}
	if !st.UpToDate {
		if err := os.MkdirAll(filepath.Dir(st.Path), 0o755); err != nil {
			return st, err
		}
		if _, err := backupConfigFiles(instance,
			[]string{"horizon-mods.txt", filepath.Join("horizon-native-mods", builtinZoomModID+".hmod")},
			time.Now()); err != nil {
			return st, err
		}
		tmp := st.Path + ".tmp"
		if err := os.WriteFile(tmp, pkg, 0o644); err != nil {
			return st, err
		}
		if err := os.Rename(tmp, st.Path); err != nil {
			return st, err
		}
	}
	if err := setModEnabledBackup(instance, builtinZoomModID, true, false); err != nil {
		diagError("zoom", "włączenie zoomu nieudane: %v", err)
		return builtinZoomStatus(instance, maxZoom), err
	}
	final := builtinZoomStatus(instance, maxZoom)
	diagInfo("zoom", "instalacja zakończona: %s", final.Describe())
	return final, nil
}

// isZoomLeftOut rozpoznaje komunikat oficjalnego Horizona, że wbudowany
// zoom został pominięty w tym buildzie gry (np. paczka bez uses.json:
// „doesn't say what it uses"). Taki błąd nie powinien blokować całej gry
// bez jasnej opcji — użytkownik może świadomie grać bez zoomu.
func isZoomLeftOut(output string) bool {
	low := strings.ToLower(output)
	if !strings.Contains(low, builtinZoomModID) {
		return false
	}
	for _, marker := range []string{
		"left out of this build",
		"doesn't say what it uses",
		"does not say what it uses",
		"made by an older tool",
		"works on another horizon version only",
		"works on another version only",
		"will be built without " + builtinZoomModID,
	} {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}

// zoomBuildFailureMessage zamienia surowy log native-build na krótki
// polski komunikat. Oficjalny Horizon powtarza ten sam angielski błąd
// kilka razy — nie pokazujemy go w całości.
func zoomBuildFailureMessage(output string) string {
	if isZoomLeftOut(output) {
		return "Oficjalny Horizon pominął wbudowany zoom w tej wersji gry " +
			"(paczka zoomu nie pasuje do tego buildu Horizona)."
	}
	seen := map[string]bool{}
	var lines []string
	for _, line := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || seen[line] {
			continue
		}
		seen[line] = true
		lines = append(lines, line)
	}
	if len(lines) > 6 {
		lines = lines[len(lines)-6:]
	}
	detail := strings.Join(lines, "\n")
	if len(detail) > 700 {
		detail = detail[len(detail)-700:]
	}
	if detail == "" {
		return "Oficjalny launcher nie zbudował wbudowanego zoomu."
	}
	return "Oficjalny launcher nie zbudował wbudowanego zoomu.\n\nSzczegóły (skrót):\n" + detail
}
