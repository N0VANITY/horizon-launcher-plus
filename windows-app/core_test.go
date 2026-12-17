package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeZip(t *testing.T, path string, files map[string][]byte) string {
	t.Helper()
	if err := writeSyntheticZip(path, files); err != nil {
		t.Fatal(err)
	}
	return path
}

func fabricMeta(id string, extra string) []byte {
	return []byte(`{"schemaVersion":1,"id":"` + id + `","version":"1.3.0",` +
		`"name":"Test Mod","license":"MIT"` + extra + `}`)
}

var contentFiles = map[string][]byte{
	"assets/testmod/lang/pl_pl.json":         []byte(`{"block.testmod.x":"X"}`),
	"data/testmod/recipes/x.json":            []byte(`{"type":"minecraft:crafting_shaped"}`),
	"data/testmod/loot_tables/blocks/x.json": []byte(`{"type":"minecraft:block"}`),
}

func merge(a, b map[string][]byte) map[string][]byte {
	out := map[string][]byte{}
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func makeInstance(t *testing.T, root string) string {
	t.Helper()
	inst := filepath.Join(root, "instance")
	if err := os.MkdirAll(inst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inst, "options.txt"),
		[]byte("renderDistance:12\nfov:0.5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return inst
}

func TestAnalyzeVerdicts(t *testing.T) {
	dir := t.TempDir()
	jar := makeZip(t, filepath.Join(dir, "testmod.jar"),
		merge(map[string][]byte{"fabric.mod.json": fabricMeta("testmod", "")},
			contentFiles))
	rep, err := analyzeJar(jar)
	if err != nil || rep.Verdict != "dziala" {
		t.Fatalf("content: %v %+v", err, rep)
	}
	jar2 := makeZip(t, filepath.Join(dir, "code.jar"), map[string][]byte{
		"fabric.mod.json": fabricMeta("code", `,"entrypoints":{"main":["x.Y"]}`),
		"x/Y.class":       {0xca, 0xfe, 0xba, 0xbe},
	})
	rep, _ = analyzeJar(jar2)
	if rep.Verdict != "wymaga_portu" {
		t.Fatalf("code only: %s", rep.Verdict)
	}
	jar3 := makeZip(t, filepath.Join(dir, "sodium.jar"), map[string][]byte{
		"fabric.mod.json": fabricMeta("sodium", ""),
		"x/Y.class":       {0xca, 0xfe, 0xba, 0xbe},
	})
	rep, _ = analyzeJar(jar3)
	if rep.Verdict != "niepotrzebny" {
		t.Fatalf("sodium: %s", rep.Verdict)
	}
	evil := makeZip(t, filepath.Join(dir, "evil.jar"), map[string][]byte{
		"fabric.mod.json": fabricMeta("evil", ""),
		"../evil.txt":     []byte("x"),
	})
	rep, _ = analyzeJar(evil)
	if rep.Verdict != "odrzucony" {
		t.Fatalf("traversal: %s", rep.Verdict)
	}
}

func TestNestedJarAndCustomTypes(t *testing.T) {
	dir := t.TempDir()
	var innerBuf bytes.Buffer
	zw := zip.NewWriter(&innerBuf)
	w, _ := zw.Create("fabric.mod.json")
	_, _ = w.Write(fabricMeta("innerlib", ""))
	w, _ = zw.Create("com/example/Inner.class")
	_, _ = w.Write([]byte{0xca, 0xfe, 0xba, 0xbe})
	_ = zw.Close()

	jar := makeZip(t, filepath.Join(dir, "testmod.jar"), merge(
		map[string][]byte{
			"fabric.mod.json":             fabricMeta("testmod", `,"jars":[{"file":"META-INF/jars/innerlib.jar"}]`),
			"META-INF/jars/innerlib.jar":  innerBuf.Bytes(),
			"data/testmod/recipes/m.json": []byte(`{"type":"testmod:maszyna"}`),
		}, contentFiles))
	rep, err := analyzeJar(jar)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.NestedJars) != 1 || rep.NestedJars[0].ID != "innerlib" {
		t.Fatalf("nested: %+v", rep.NestedJars)
	}
	if len(rep.CustomRecipeTypes) != 1 || rep.CustomRecipeTypes[0] != "testmod:maszyna" {
		t.Fatalf("custom types: %v", rep.CustomRecipeTypes)
	}
	if rep.Verdict != "czesciowo" {
		t.Fatalf("verdict: %s", rep.Verdict)
	}
}

func TestConvertCacheAndInstallFlow(t *testing.T) {
	dir := t.TempDir()
	instance := makeInstance(t, dir)
	jar := makeZip(t, filepath.Join(dir, "testmod.jar"), merge(
		map[string][]byte{
			"fabric.mod.json": fabricMeta("testmod",
				`,"entrypoints":{"main":["com.example.TestMod"]}`),
			"com/example/TestMod.class": {0xca, 0xfe, 0xba, 0xbe},
		}, contentFiles))
	outcome := installFile(instance, jar,
		func(title, body string) bool { return true }, false, "", nil)
	if outcome.Status != "zainstalowano" {
		t.Fatalf("install: %+v", outcome)
	}
	if _, err := os.Stat(filepath.Join(instance, "horizon-mods",
		"testmod.hmod")); err != nil {
		t.Fatal(err)
	}
	outcome2 := installFile(instance, jar,
		func(title, body string) bool { return true }, false, "", nil)
	if !strings.Contains(outcome2.Message, "cache") {
		t.Fatalf("cache: %s", outcome2.Message)
	}
	mods := listInstalled(instance)
	if len(mods) != 1 || !mods[0].Wlaczony {
		t.Fatalf("mods: %+v", mods)
	}
	if _, err := toggleMod(instance, "testmod", false); err != nil {
		t.Fatal(err)
	}
	if listInstalled(instance)[0].Wlaczony {
		t.Fatal("mod powinien być wyłączony")
	}
	// Kopia zapasowa horizon-mods.txt istnieje.
	backups, _ := filepath.Glob(filepath.Join(instance, backupDirName,
		"*", "horizon-mods.txt"))
	if len(backups) == 0 {
		t.Fatal("brak kopii zapasowej")
	}
}

func TestNativeNeedsConfirm(t *testing.T) {
	dir := t.TempDir()
	instance := makeInstance(t, dir)
	hmod := makeZip(t, filepath.Join(dir, "natywny.hmod"), map[string][]byte{
		"horizon-mod.toml": []byte("id = \"natywny\"\nname = \"Natywny\"\n" +
			"version = \"0.1.0\"\napi = \"0.2\"\n[native]\nminecraft = \"26.3\"\n"),
		"Cargo.toml": []byte("[package]\nname=\"natywny\"\nversion=\"0.1.0\"\n"),
		"src/lib.rs": []byte("// test\n"),
	})
	if outcome := installFile(instance, hmod, nil, false, "", nil); outcome.Status != "anulowano" {
		t.Fatalf("bez confirm: %+v", outcome)
	}
	outcome := installFile(instance, hmod,
		func(title, body string) bool {
			return strings.Contains(body, "NATYWNY")
		}, false, "", nil)
	if outcome.Status != "zainstalowano" {
		t.Fatalf("z confirm: %+v", outcome)
	}
}

func TestMrpackDelegation(t *testing.T) {
	dir := t.TempDir()
	instance := makeInstance(t, dir)
	index, _ := json.Marshal(map[string]interface{}{
		"formatVersion": 1, "game": "minecraft", "versionId": "1.0",
		"name": "Pack", "dependencies": map[string]string{"minecraft": "26.3"},
		"files": []interface{}{},
	})
	pack := makeZip(t, filepath.Join(dir, "pack.mrpack"),
		map[string][]byte{"modrinth.index.json": index})
	if outcome := installFile(instance, pack, nil, false, "", nil); outcome.Status != "wymaga_launchera" {
		t.Fatalf("bez CLI: %+v", outcome)
	}
	var gotArgs []string
	runner := func(name string, args ...string) (string, error) {
		gotArgs = append([]string{name}, args...)
		return "import ok", nil
	}
	outcome := installFile(instance, pack,
		func(title, body string) bool { return true }, false,
		"horizon-launcher.exe", runner)
	if outcome.Status != "zainstalowano" {
		t.Fatalf("z CLI: %+v", outcome)
	}
	if len(gotArgs) != 4 || gotArgs[1] != "modpack" || gotArgs[2] != "import" {
		t.Fatalf("args: %v", gotArgs)
	}
}

func TestDiscoverInstancesWindowsLayout(t *testing.T) {
	dir := t.TempDir()
	appdata := filepath.Join(dir, "AppData", "Roaming")
	main := filepath.Join(appdata, "horizon")
	second := filepath.Join(main, "instances", "Moja")
	for _, inst := range []string{main, second} {
		if err := os.MkdirAll(inst, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(inst, "options.txt"),
			[]byte("renderDistance:12\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	found := discoverInstances(map[string]string{"APPDATA": appdata},
		filepath.Join(dir, "home"))
	if len(found) != 2 {
		t.Fatalf("found: %+v", found)
	}
	if found[0].Name != "Horizon (główna)" || found[1].Name != "Moja" {
		t.Fatalf("names: %+v", found)
	}
}

func TestPresetAndBackup(t *testing.T) {
	dir := t.TempDir()
	instance := makeInstance(t, dir)
	if err := os.WriteFile(filepath.Join(instance, "horizon-graphics.txt"),
		[]byte("lodDistance:0\ngpuCulling:auto\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outcome := applyPresetGUI(instance, "daleki-widok")
	if outcome.Status != "zainstalowano" || !strings.Contains(outcome.Message, "512") {
		t.Fatalf("preset: %+v", outcome)
	}
	graphics, _ := os.ReadFile(filepath.Join(instance, "horizon-graphics.txt"))
	if !strings.Contains(string(graphics), "lodDistance:512") ||
		!strings.Contains(string(graphics), "gpuCulling:auto") {
		t.Fatalf("graphics: %s", graphics)
	}
	options, _ := os.ReadFile(filepath.Join(instance, "options.txt"))
	if !strings.Contains(string(options), "fov:0.5") {
		t.Fatalf("options zachowane: %s", options)
	}
	backups, _ := filepath.Glob(filepath.Join(instance, backupDirName,
		"*", "options.txt"))
	if len(backups) != 1 {
		t.Fatalf("backups: %v", backups)
	}
}

func TestBenchmarkSaveAndForm(t *testing.T) {
	dir := t.TempDir()
	entry, err := benchmarkEntryFromForm(map[string]string{
		"konfiguracja": "B", "scena": "wioska", "fps_srednie": "199,5",
		"fps_1_low": "150", "powtorzenie": "2"})
	if err != nil {
		t.Fatal(err)
	}
	csvPath, jsonPath, err := saveBenchmarkEntry(dir, entry)
	if err != nil {
		t.Fatal(err)
	}
	csvData, _ := os.ReadFile(csvPath)
	if !strings.Contains(string(csvData), "fps_srednie") ||
		!strings.Contains(string(csvData), "199.5") {
		t.Fatalf("csv: %s", csvData)
	}
	var entries []BenchmarkEntry
	raw, _ := os.ReadFile(jsonPath)
	if err := json.Unmarshal(raw, &entries); err != nil || len(entries) != 1 {
		t.Fatalf("json: %v %v", err, entries)
	}
	if _, err := benchmarkEntryFromForm(map[string]string{
		"konfiguracja": "X", "scena": "wioska", "fps_srednie": "100",
	}); err == nil {
		t.Fatal("oczekiwano błędu walidacji")
	}
}

func TestSelfTest(t *testing.T) {
	report, err := runSelfTest()
	if err != nil {
		t.Fatalf("selftest: %v\n%s", err, report)
	}
	if !strings.Contains(report, "AUTOTEST ZAKOŃCZONY POWODZENIEM") {
		t.Fatalf("report:\n%s", report)
	}
}
