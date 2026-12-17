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
