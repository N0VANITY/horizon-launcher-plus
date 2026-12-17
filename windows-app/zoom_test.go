package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestZoomScrollHasNoProductLimit(t *testing.T) {
	z := builtinZoomStart
	for i := 0; i < 60; i++ {
		z = zoomFactorAfterScroll(z, 1)
	}
	if z <= 50 {
		t.Fatalf("po 60 krokach zoom ma być daleko za 50x, jest %v", z)
	}
	if z <= 10000 {
		t.Fatalf("po 60 krokach zoom ma być za 10000x, jest %v", z)
	}
	if got := zoomFactorAfterScroll(builtinZoomMaxSafety, 100); got != builtinZoomMaxSafety {
		t.Fatalf("bezpiecznik: %v", got)
	}
	if got := zoomFactorAfterScroll(builtinZoomMin, -100); got != builtinZoomMin {
		t.Fatalf("minimum: %v", got)
	}
}

func TestBuiltinZoomPackageContents(t *testing.T) {
	pkg, err := builtinZoomPackage()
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
	pkg2, _ := builtinZoomPackage()
	if !bytes.Equal(pkg, pkg2) {
		t.Fatal("pakiet zoomu ma być deterministyczny")
	}
	// Źródło moda: klawisz C, brak limitu 10/50 w logice.
	src, err := builtinZoomFS.ReadFile("zoommod/src/lib.rs")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "key.keyboard.c") ||
		!strings.Contains(string(src), "1_000_000") {
		t.Fatal("źródło zoomu: brak klawisza C albo bezpiecznika 1_000_000")
	}
}

func TestInstallBuiltinZoomIdempotentAndEnabled(t *testing.T) {
	inst := t.TempDir()
	st, err := installBuiltinZoom(inst)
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
	st2, err := installBuiltinZoom(inst)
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
	if builtinZoomStatus(inst).Enabled {
		t.Fatal("zoom powinien być wyłączony")
	}
	if _, err := installBuiltinZoom(inst); err != nil {
		t.Fatal(err)
	}
	if !builtinZoomStatus(inst).Enabled {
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
	if _, err := installBuiltinZoom(inst); err == nil {
		t.Fatal("instalacja ma odmówić nadpisania cudzego pliku")
	}
	data, _ := os.ReadFile(dest)
	if string(data) != "cudzy mod, nie ruszać" {
		t.Fatal("cudzy plik został nadpisany")
	}
	if !builtinZoomStatus(inst).Foreign {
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
	pkg, err := builtinZoomPackage()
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
	st, err := installBuiltinZoom(inst)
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
