package main

import (
	"archive/zip"
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestZoomScrollNeverHitsAWall(t *testing.T) {
	// Domyślnie bez limitu: 10 000 kroków, każdy przybliża bardziej.
	logZ := math.Log(builtinZoomStart)
	for i := 0; i < 10000; i++ {
		next := zoomLogAfterScroll(logZ, 1, defaultZoomMax)
		if !(next > logZ) || math.IsInf(next, 0) || math.IsNaN(next) {
			t.Fatalf("krok %d: log %v -> %v", i, logZ, next)
		}
		logZ = next
	}
	if logZ <= math.Log(1_000_000) {
		t.Fatalf("po 10000 kroków ma być daleko za 1 000 000x, log=%v", logZ)
	}
	if f := zoomFactorFromLog(logZ); math.IsInf(f, 0) || math.IsNaN(f) || f <= 1_000_000 {
		t.Fatalf("factor ma być skończony i ogromny: %v", f)
	}
	// Odkręcanie z bardzo dużych wartości wraca krok po kroku.
	for i := 0; i < 10000; i++ {
		next := zoomLogAfterScroll(logZ, -1, defaultZoomMax)
		if !(next < logZ) {
			t.Fatalf("odkręcanie krok %d: %v -> %v", i, logZ, next)
		}
		logZ = next
	}
	if math.Abs(logZ-math.Log(builtinZoomStart)) > 1e-9 {
		t.Fatalf("powrót do startu: log=%v", logZ)
	}
	if got := zoomFactorAfterScroll(builtinZoomMin, -100, 0); got != builtinZoomMin {
		t.Fatalf("minimum: %v", got)
	}
	// Za 50x i 1000x bez zatrzymywania się.
	z := builtinZoomStart
	for i := 0; i < 200; i++ {
		z = zoomFactorAfterScroll(z, 1, 0)
	}
	if z <= 1000 {
		t.Fatalf("po 200 krokach zoom ma być za 1000x, jest %v", z)
	}
}

func TestZoomOptionalLimitOnlyWhenChosen(t *testing.T) {
	if got := zoomLogAfterScroll(math.Log(builtinZoomStart), 10000, 50); got != math.Log(50) {
		t.Fatalf("opcjonalny limit 50x: log=%v", got)
	}
	if got := zoomLogAfterScroll(math.Log(builtinZoomStart), 10000, 1000); got != math.Log(1000) {
		t.Fatalf("opcjonalny limit 1000x: log=%v", got)
	}
	// Start nie przekracza limitu poniżej 4x; błędny stan wraca do startu.
	if got := zoomLogAfterScroll(math.NaN(), 1, 2); got != math.Log(2) {
		t.Fatalf("start przy limicie 2x: log=%v", got)
	}
	if defaultZoomMax != 0 || normalizeZoomMax(0) != 0 || normalizeZoomMax(-5) != 0 ||
		normalizeZoomMax(1) != 0 || normalizeZoomMax(50) != 50 ||
		normalizeZoomMax(1000) != 1000 {
		t.Fatal("domyślnie bez limitu, błędne wartości wracają do bez limitu")
	}
	for text, want := range map[string]int{
		"": 0, "bez limitu": 0, "0": 0, "50": 50, "1000": 1000,
		"1 000×": 1000, "10000x": 10000,
	} {
		got, err := parseZoomMax(text)
		if err != nil || got != want {
			t.Fatalf("parseZoomMax(%q) = %d, %v; chcę %d", text, got, err, want)
		}
	}
	for _, text := range []string{"abc", "1", "-50", "2.5", "999999999999"} {
		if _, err := parseZoomMax(text); err == nil {
			t.Fatalf("parseZoomMax(%q) ma odrzucić wartość", text)
		}
	}
	if !strings.Contains(zoomMaxLabel(0), "bez limitu") ||
		!strings.Contains(zoomMaxLabel(0), "każde kręcenie przybliża bardziej") {
		t.Fatalf("etykieta bez limitu: %q", zoomMaxLabel(0))
	}
}

func TestBuiltinZoomPackageContents(t *testing.T) {
	pkg, err := builtinZoomPackage(defaultZoomMax)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(pkg), int64(len(pkg)))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, want := range []string{
		"horizon-mod.toml", "Cargo.toml", "src/lib.rs",
		"assets/horizon_plus_zoom/lang/pl_pl.json",
	} {
		if !names[want] {
			t.Fatalf("brak %s w pakiecie zoomu: %v", want, names)
		}
	}
	if !isOurZoomPackage(pkg) {
		t.Fatal("pakiet ma być rozpoznany jako nasz")
	}
	// Deterministyczny: drugi pakiet identyczny bajt w bajt.
	pkg2, _ := builtinZoomPackage(defaultZoomMax)
	if !bytes.Equal(pkg, pkg2) {
		t.Fatal("pakiet zoomu ma być deterministyczny")
	}
	// Źródło moda: klawisz C, brak limitu 10/50 w logice.
	src, err := builtinZoomFS.ReadFile("zoommod/src/lib.rs")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "key.keyboard.c") ||
		!strings.Contains(string(src), "pub const MAX: f64 = 0.0;") ||
		strings.Contains(string(src), "MAX_SAFETY") {
		t.Fatal("źródło zoomu: ma być klawisz C, MAX=0 (bez limitu) i brak capu 1_000_000")
	}
	// Linia konstrukcji Zoom zgodna z uses.json (built_at).
	lines := strings.Split(string(src), "\n")
	if len(lines) < 68 || !strings.Contains(lines[67], "mod_api::Zoom {") {
		t.Fatalf("linia 68 źródła zoomu: %q", lines[67])
	}
}

func TestInstallBuiltinZoomIdempotentAndEnabled(t *testing.T) {
	inst := t.TempDir()
	st, err := installBuiltinZoom(inst, defaultZoomMax)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Installed || !st.Enabled || !st.UpToDate || st.Foreign {
		t.Fatalf("status po instalacji: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(inst, "horizon-native-mods", "horizon_plus_zoom.hmod")); err != nil {
		t.Fatal(err)
	}
	mods, _ := os.ReadFile(filepath.Join(inst, "horizon-mods.txt"))
	if !strings.Contains(string(mods), "mod.horizon_plus_zoom:true") {
		t.Fatalf("horizon-mods.txt: %s", mods)
	}
	// Idempotencja: druga instalacja bez błędu, status bez zmian.
	st2, err := installBuiltinZoom(inst, defaultZoomMax)
	if err != nil {
		t.Fatal(err)
	}
	if st2 != st {
		t.Fatalf("idempotencja: %+v vs %+v", st, st2)
	}
	// Wyłączenie ręczne -> ponowna instalacja włącza z powrotem.
	if err := setModEnabled(inst, builtinZoomModID, false); err != nil {
		t.Fatal(err)
	}
	if builtinZoomStatus(inst, defaultZoomMax).Enabled {
		t.Fatal("zoom powinien być wyłączony")
	}
	if _, err := installBuiltinZoom(inst, defaultZoomMax); err != nil {
		t.Fatal(err)
	}
	if !builtinZoomStatus(inst, defaultZoomMax).Enabled {
		t.Fatal("zoom powinien być znów włączony")
	}
}

func TestInstallBuiltinZoomRefusesForeignFile(t *testing.T) {
	inst := t.TempDir()
	dest := builtinZoomDest(inst)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("cudzy mod, nie ruszać"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := installBuiltinZoom(inst, defaultZoomMax); err == nil {
		t.Fatal("instalacja ma odmówić nadpisania cudzego pliku")
	}
	data, _ := os.ReadFile(dest)
	if string(data) != "cudzy mod, nie ruszać" {
		t.Fatal("cudzy plik został nadpisany")
	}
	if !builtinZoomStatus(inst, defaultZoomMax).Foreign {
		t.Fatal("status ma oznaczyć obcy plik")
	}
}

func TestNativeBuildCLIArgs(t *testing.T) {
	args := horizonCLIArgs("native-build", map[string]string{"instance": "Moja"})
	joined := strings.Join(args, " ")
	if joined != "native-build --instance Moja --trust-native-code" {
		t.Fatalf("args: %s", joined)
	}
}

// Regresja 1.2.2: paczka zoomu 1.2.1 nie miała uses.json, więc aktualny
// Horizon odrzucał ją komunikatem „doesn't say what it uses”.
func TestBuiltinZoomPackageHasUsesTable(t *testing.T) {
	pkg, err := builtinZoomPackage(defaultZoomMax)
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(pkg), int64(len(pkg)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if _, err := buf.ReadFrom(rc); err != nil {
			t.Fatal(err)
		}
		rc.Close()
		files[f.Name] = buf.Bytes()
	}
	uses, ok := files["uses.json"]
	if !ok {
		t.Fatalf("brak uses.json w pakiecie zoomu: %v", files)
	}
	manifest := string(files["horizon-mod.toml"])
	if !strings.Contains(manifest, `version = "`+builtinZoomVersion+`"`) {
		t.Fatalf("manifest bez wersji %s:\n%s", builtinZoomVersion, manifest)
	}
	// Pin buildu w manifeście i made_for w uses.json muszą być zgodne.
	var pin string
	for _, line := range strings.Split(manifest, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "horizon = ") {
			pin = strings.Trim(strings.TrimSpace(strings.TrimPrefix(
				strings.TrimSpace(line), "horizon = ")), `"`)
		}
	}
	if len(pin) != 40 {
		t.Fatalf("pin buildu w manifeście: %q", pin)
	}
	if !strings.Contains(string(uses), pin) {
		t.Fatalf("uses.json nie wskazuje przypiętego buildu %s", pin)
	}
	if !strings.Contains(string(uses), `"schema"`) ||
		!strings.Contains(string(uses), `"entries"`) {
		t.Fatalf("uses.json bez schema/entries: %.200s", uses)
	}
}

// Stara wadliwa paczka 1.2.1 (bez uses.json) u użytkownika ma zostać
// rozpoznana jako nasza, zastąpiona nową i zachowana w kopii zapasowej.
func TestInstallBuiltinZoomMigratesOldPackage(t *testing.T) {
	inst := t.TempDir()
	dest := builtinZoomDest(inst)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	var old bytes.Buffer
	zw := zip.NewWriter(&old)
	w, _ := zw.Create("horizon-mod.toml")
	w.Write([]byte("id = \"horizon_plus_zoom\"\nname = \"Horizon Plus Zoom (wbudowany)\"\nversion = \"1.2.1\"\n"))
	zw.Close()
	if err := os.WriteFile(dest, old.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inst, "horizon-mods.txt"),
		[]byte("mod.horizon_plus_zoom:true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := installBuiltinZoom(inst, defaultZoomMax)
	if err != nil {
		t.Fatal(err)
	}
	if !st.UpToDate || !st.Enabled || st.Foreign {
		t.Fatalf("status po migracji: %+v", st)
	}
	data, _ := os.ReadFile(dest)
	if bytes.Equal(data, old.Bytes()) || !isOurZoomPackage(data) {
		t.Fatal("stara paczka nie została zastąpiona nową")
	}
	// Kopia zapasowa starej paczki istnieje pod katalogiem kopii.
	found := false
	filepath.Walk(inst, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(path, "horizon_plus_zoom.hmod") &&
			path != dest {
			if b, e := os.ReadFile(path); e == nil && bytes.Equal(b, old.Bytes()) {
				found = true
			}
		}
		return nil
	})
	if !found {
		t.Fatal("brak kopii zapasowej starej paczki zoomu")
	}
}

func TestZoomLeftOutMessageIsShortPolish(t *testing.T) {
	log := "Checking 1 mod\n" +
		"horizon_plus_zoom was left out of this build: horizon_plus_zoom's package was made by an older tool and doesn't say what it uses, so it works on another Horizon version only. Its author can rebuild it with the current mod tools.\n" +
		"error: horizon_plus_zoom was left out of this build: horizon_plus_zoom's package was made by an older tool and doesn't say what it uses\n" +
		"The game will be built without horizon_plus_zoom, which stays installed."
	if !isZoomLeftOut(log) {
		t.Fatal("komunikat pominięcia zoomu ma być rozpoznany")
	}
	msg := zoomBuildFailureMessage(log)
	if strings.Contains(msg, "doesn't say what it uses") ||
		strings.Count(msg, "left out") > 0 || len(msg) > 220 {
		t.Fatalf("komunikat ma być krótki i po polsku: %q", msg)
	}
	if isZoomLeftOut("error: No instance Horizon") {
		t.Fatal("błąd instancji to nie pominięcie zoomu")
	}
	other := zoomBuildFailureMessage("error: boom\nerror: boom\nerror: boom")
	if strings.Count(other, "error: boom") != 1 {
		t.Fatalf("powtórzone linie logu mają być deduplikowane: %q", other)
	}
}

func TestBuiltinZoomPackageUnlimitedAndOptionalLimit(t *testing.T) {
	pkg, err := builtinZoomPackage(0)
	if err != nil {
		t.Fatal(err)
	}
	if max, known := builtinZoomPackageMax(pkg); !known || max != 0 {
		t.Fatalf("paczka domyślna ma być bez limitu: max=%d known=%v", max, known)
	}
	pkg50, err := builtinZoomPackage(50)
	if err != nil {
		t.Fatal(err)
	}
	if max, known := builtinZoomPackageMax(pkg50); !known || max != 50 {
		t.Fatalf("paczka z limitem 50: max=%d known=%v", max, known)
	}
	if bytes.Equal(pkg, pkg50) {
		t.Fatal("zmiana limitu ma zmieniać paczkę (hash/status)")
	}
	// uses.json identyczne niezależnie od limitu (te same API).
	readUses := func(data []byte) []byte {
		zr, _ := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		for _, f := range zr.File {
			if f.Name == "uses.json" {
				rc, _ := f.Open()
				var buf bytes.Buffer
				buf.ReadFrom(rc)
				rc.Close()
				return buf.Bytes()
			}
		}
		return nil
	}
	if !bytes.Equal(readUses(pkg), readUses(pkg50)) {
		t.Fatal("uses.json nie może zależeć od limitu zoomu")
	}
}

func TestInstallBuiltinZoomUpdatesOldCappedPackage(t *testing.T) {
	inst := t.TempDir()
	// Stara paczka z capem 1 000 000x (sprzed 1.4.1) jako nasza.
	if _, err := installBuiltinZoom(inst, 1000); err != nil {
		t.Fatal(err)
	}
	st := builtinZoomStatus(inst, 0)
	if st.UpToDate || !st.InstalledKnown || st.InstalledMax != 1000 {
		t.Fatalf("status ma wykryć inny limit w instancji: %+v", st)
	}
	if !strings.Contains(st.Describe(), "bez limitu") {
		t.Fatalf("opis statusu: %q", st.Describe())
	}
	st2, err := installBuiltinZoom(inst, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !st2.UpToDate || st2.InstalledMax != 0 || !st2.InstalledKnown {
		t.Fatalf("po aktualizacji do bez limitu: %+v", st2)
	}
}

func TestZoomSettingsDefaultUnlimitedAndMigration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	// Stare ustawienia bez pola zoom_max -> bez limitu.
	if err := os.WriteFile(path, []byte(`{"preset":"zbalansowany"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	settings, err := loadLauncherSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if settings.ZoomMax != 0 {
		t.Fatalf("stare ustawienia: ZoomMax=%d, chcę 0 (bez limitu)", settings.ZoomMax)
	}
	// Zapis/odczyt opcjonalnego limitu i powrotu do bez limitu.
	settings.ZoomMax = 1000
	if err := saveLauncherSettings(path, settings); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadLauncherSettings(path)
	if err != nil || loaded.ZoomMax != 1000 {
		t.Fatalf("odczyt limitu 1000: %+v %v", loaded.ZoomMax, err)
	}
	loaded.ZoomMax = 0
	if err := saveLauncherSettings(path, loaded); err != nil {
		t.Fatal(err)
	}
	loaded, err = loadLauncherSettings(path)
	if err != nil || loaded.ZoomMax != 0 {
		t.Fatalf("powrót do bez limitu: %+v %v", loaded.ZoomMax, err)
	}
	// Błędna wartość w pliku naprawiana do bez limitu.
	if err := os.WriteFile(path, []byte(`{"zoom_max":-50}`), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err = loadLauncherSettings(path)
	if err != nil || loaded.ZoomMax != 0 {
		t.Fatalf("błędny zoom_max: %+v %v", loaded.ZoomMax, err)
	}
}
