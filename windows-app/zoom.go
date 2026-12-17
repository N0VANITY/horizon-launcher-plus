package main

// Wbudowany, praktycznie nielimitowany zoom (od wersji 1.2.0).
//
// Źródło własnego moda zoomu jest osadzone w .exe (go:embed, katalog
// zoommod/). Launcher sam pakuje je do .hmod, instaluje do
// horizon-native-mods/ wybranej instancji i włącza linią
// mod.horizon_plus_zoom:true w horizon-mods.txt. Oficjalny launcher
// Horizona kompiluje ten kod natywny na komputerze gracza (jednorazowa
// zgoda w naszym GUI, potem --trust-native-code). Użytkownik nie pobiera
// żadnego osobnego moda.
//
// W grze: przytrzymaj C i kręć kółkiem myszy. Scroll mnoży powiększenie
// bez limitu produktowego 10x/50x; jedyny bezpiecznik to 1 000 000x
// (ochrona przed przepełnieniem float). Silnik może przycinać skrajne
// FOV przy projekcji — to ograniczenie renderera, nie ustawienie moda.

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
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
	builtinZoomModID      = "horizon_plus_zoom"
	builtinZoomVersion    = "1.3.0"
	builtinZoomKeyLabel   = "C"
	builtinZoomStart      = 4.0
	builtinZoomMin        = 1.25
	builtinZoomMaxSafety  = 1_000_000.0
	builtinZoomScrollStep = 1.25
)

// zoomFactorAfterScroll — ta sama logika co w zoommod/src/lib.rs.
func zoomFactorAfterScroll(current, steps float64) float64 {
	if math.IsNaN(current) || math.IsInf(current, 0) ||
		math.IsNaN(steps) || math.IsInf(steps, 0) {
		return builtinZoomStart
	}
	z := current * math.Pow(builtinZoomScrollStep, steps)
	if z < builtinZoomMin {
		return builtinZoomMin
	}
	if z > builtinZoomMaxSafety {
		return builtinZoomMaxSafety
	}
	return z
}

// builtinZoomPackage pakuje osadzone źródło moda do deterministycznego .hmod.
func builtinZoomPackage() ([]byte, error) {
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

type BuiltinZoomStatus struct {
	Installed bool
	Enabled   bool
	UpToDate  bool
	Foreign   bool // plik o naszej nazwie, ale nie nasz — nie nadpisujemy
	Path      string
}

func builtinZoomStatus(instance string) BuiltinZoomStatus {
	st := BuiltinZoomStatus{Path: builtinZoomDest(instance)}
	pkg, err := builtinZoomPackage()
	if err != nil {
		return st
	}
	if data, err := os.ReadFile(st.Path); err == nil {
		st.Installed = true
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
	switch {
	case s.Foreign:
		return "Wbudowany zoom: w instancji jest inny plik horizon_plus_zoom.hmod — nie nadpisuję go. Usuń go ręcznie, jeśli chcesz zoom z launchera."
	case s.Installed && s.Enabled && s.UpToDate:
		return "Wbudowany zoom: zainstalowany i włączony. W grze przytrzymaj C i kręć kółkiem myszy — bez limitu 10×/50×."
	case s.Installed && s.Enabled:
		return "Wbudowany zoom: zainstalowany (starsza wersja) i włączony. Zaktualizuje się przy uruchomieniu gry. Klawisz: C + kółko myszy."
	case s.Installed:
		return "Wbudowany zoom: zainstalowany, ale wyłączony. Włączy się przy uruchomieniu gry (klawisz C + kółko myszy)."
	default:
		return "Wbudowany zoom: zainstaluje się sam przy uruchomieniu gry. W grze przytrzymaj C i kręć kółkiem myszy — bez limitu 10×/50×."
	}
}

// installBuiltinZoom instaluje/aktualizuje osadzony mod i włącza go.
// Idempotentne; cudzych plików nie nadpisuje.
func installBuiltinZoom(instance string) (BuiltinZoomStatus, error) {
	if strings.TrimSpace(instance) == "" {
		return BuiltinZoomStatus{}, fmt.Errorf("Brak wybranej instancji — nie mam gdzie zainstalować wbudowanego zoomu.")
	}
	st := builtinZoomStatus(instance)
	diagInfo("zoom", "instalacja: instancja=%s status_przed=%s aktualna=%v obcy_plik=%v",
		instance, st.Describe(), st.UpToDate, st.Foreign)
	if st.Foreign {
		return st, fmt.Errorf("W instancji jest inny plik %s, który nie jest zoomem z tego launchera. Nie nadpisuję cudzych modów — usuń go ręcznie albo zmień nazwę.", st.Path)
	}
	pkg, err := builtinZoomPackage()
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
		return builtinZoomStatus(instance), err
	}
	final := builtinZoomStatus(instance)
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
