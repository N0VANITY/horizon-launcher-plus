package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLauncherSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "settings.json")
	s := defaultLauncherSettings()
	s.SelectedInstanceName = "Moja"
	s.WhilePlaying = "minimize"
	s.LocalServers = []Server{{Name: "Test", Address: "example.org:25565"}}
	if err := saveLauncherSettings(path, s); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadLauncherSettings(path)
	if err != nil || loaded.SelectedInstanceName != "Moja" ||
		loaded.WhilePlaying != "minimize" || len(loaded.LocalServers) != 1 {
		t.Fatalf("loaded: %+v %v", loaded, err)
	}
	// Brak pliku = domyślne, uszkodzony = domyślne + błąd.
	if _, err := loadLauncherSettings(filepath.Join(dir, "brak.json")); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(path, []byte("{nie-json"), 0o644)
	loaded, err = loadLauncherSettings(path)
	if err == nil || loaded.Preset != "zbalansowany" {
		t.Fatalf("uszkodzone ustawienia: %+v %v", loaded, err)
	}
}

func TestHorizonCLIArgs(t *testing.T) {
	cases := map[string]struct {
		params map[string]string
		want   string
	}{
		"account-list":       {nil, "account list --json"},
		"account-sign-in":    {nil, "account sign-in"},
		"versions-installed": {nil, "versions --installed --json"},
		"update-check":       {nil, "update --check --json"},
		"install":            {map[string]string{"tag": "nightly-2026-12-16-abc1234"}, "install nightly-2026-12-16-abc1234"},
		"instance-create":    {map[string]string{"name": "Moja", "copy": "Horizon"}, "instance create Moja --copy Horizon"},
		"instance-version":   {map[string]string{"instance": "Moja", "version": "latest"}, "instance version Moja latest"},
		"packs-on":           {map[string]string{"pack": "x.zip", "kind": "resource", "instance": "Moja"}, "packs on x.zip --kind resource --instance Moja"},
		"multiplayer-add":    {map[string]string{"address": "example.org", "name": "Test"}, "multiplayer add example.org --name Test"},
		"servers-run":        {map[string]string{"server": "Moj", "command": "status"}, "servers run Moj -- status"},
		"mods-install":       {map[string]string{"project": "zoom", "instance": "Moja"}, "mods install zoom --instance Moja"},
		"logs-launcher":      {nil, "logs --launcher --lines 200"},
	}
	for command, tc := range cases {
		got := strings.Join(horizonCLIArgs(command, tc.params), " ")
		if got != tc.want {
			t.Errorf("%s: got %q want %q", command, got, tc.want)
		}
	}
	if got := playArgs("Moja", "latest", "", "", "KOD123", ""); strings.Join(got, " ") !=
		"play --instance Moja --join KOD123" {
		t.Fatalf("play join: %v", got)
	}
}

func TestParseAccountsAndVersions(t *testing.T) {
	accounts := parseAccounts(`{"accounts":[{"name":"Jakub","uuid":"u1","selected":true,"state":"ready"},{"name":"Drugi","uuid":"u2"}]}`)
	if len(accounts) != 2 || !accounts[0].Selected || accounts[0].Name != "Jakub" {
		t.Fatalf("accounts json: %+v", accounts)
	}
	accounts = parseAccounts("* Jakub (gra)\nDrugi\n")
	if len(accounts) != 2 || !accounts[0].Selected {
		t.Fatalf("accounts text: %+v", accounts)
	}
	versions := parseVersions(`[{"tag":"nightly-2026-12-16-abcdef1"},{"tag":"v0.2.110"}]`)
	if len(versions) != 2 || versions[0] != "nightly-2026-12-16-abcdef1" {
		t.Fatalf("versions json: %v", versions)
	}
	versions = parseVersions("* nightly-2026-12-15-1234567 (zainstalowana)\nv0.2.109\n")
	if len(versions) != 2 {
		t.Fatalf("versions text: %v", versions)
	}
}

func TestLocalInstanceLifecycle(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "horizon")
	inst, err := createLocalInstance(home, "Moja Instancja!", "")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(inst) != "Moja-Instancja" {
		t.Fatalf("slug: %s", inst)
	}
	if _, err := createLocalInstance(home, "Moja Instancja!", ""); err == nil {
		t.Fatal("duplikat powinien być odrzucony")
	}
	_ = os.WriteFile(filepath.Join(inst, "saves", "swiat.txt"), []byte("x"), 0o644)
	clone, err := createLocalInstance(home, "Klon", inst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(clone, "saves", "swiat.txt")); err != nil {
		t.Fatal("klon bez świata")
	}
	exportPath := filepath.Join(dir, "inst.zip")
	if err := exportInstanceZip(clone, exportPath); err != nil {
		t.Fatal(err)
	}
	imported, err := importInstanceZip(exportPath, home, "Import")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(imported, "options.txt")); err != nil {
		t.Fatal(err)
	}
	backup, err := deleteLocalInstance(clone, filepath.Join(dir, "kopie"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(clone); !os.IsNotExist(err) {
		t.Fatal("klon powinien zniknąć z instances")
	}
	if _, err := os.Stat(filepath.Join(backup, "options.txt")); err != nil {
		t.Fatal("kopia usuniętej instancji niepełna")
	}
	// Import niebezpiecznego archiwum odrzucony.
	evil := makeZip(t, filepath.Join(dir, "evil.zip"),
		map[string][]byte{"../evil.txt": []byte("x")})
	if _, err := importInstanceZip(evil, home, "Evil"); err == nil {
		t.Fatal("path traversal powinien być odrzucony")
	}
}

func TestLocalPacksAndDatapacks(t *testing.T) {
	dir := t.TempDir()
	inst := makeInstance(t, dir)
	resource := makeZip(t, filepath.Join(dir, "tekstury.zip"), map[string][]byte{
		"pack.mcmeta":        []byte(`{"pack":{"pack_format":48}}`),
		"assets/minecraft/x": []byte("x"),
	})
	shader := makeZip(t, filepath.Join(dir, "shadery.zip"), map[string][]byte{
		"shaders/gbuffers.vsh": []byte("void main(){}"),
	})
	data := makeZip(t, filepath.Join(dir, "dane.zip"), map[string][]byte{
		"pack.mcmeta":         []byte(`{"pack":{"pack_format":48}}`),
		"data/test/recipes/x": []byte("{}"),
	})
	if detectPackKind(resource) != "resource" ||
		detectPackKind(shader) != "shader" ||
		detectPackKind(data) != "datapack" {
		t.Fatalf("kinds: %s %s %s", detectPackKind(resource),
			detectPackKind(shader), detectPackKind(data))
	}
	if _, err := addLocalPack(inst, "", resource); err != nil {
		t.Fatal(err)
	}
	if _, err := addLocalPack(inst, "", shader); err != nil {
		t.Fatal(err)
	}
	if len(listLocalPacks(inst, "resource")) != 1 ||
		len(listLocalPacks(inst, "shader")) != 1 {
		t.Fatal("listy paczek")
	}
	pack := listLocalPacks(inst, "resource")[0]
	if _, err := removeLocalPack(inst, pack.Path); err != nil {
		t.Fatal(err)
	}
	if len(listLocalPacks(inst, "resource")) != 0 {
		t.Fatal("paczka powinna być przeniesiona do kopii")
	}
	// Data pack do świata.
	worldDir := filepath.Join(inst, "saves", "Swiat1")
	_ = os.MkdirAll(worldDir, 0o755)
	if worlds := listWorlds(inst); len(worlds) != 1 || worlds[0] != "Swiat1" {
		t.Fatalf("worlds: %v", worlds)
	}
	if _, err := addWorldDatapack(inst, "Swiat1", data); err != nil {
		t.Fatal(err)
	}
	if packs := worldDatapacks(inst, "Swiat1"); len(packs) != 1 {
		t.Fatalf("datapacks: %+v", packs)
	}
}

func TestGameSettingsBackupRestore(t *testing.T) {
	dir := t.TempDir()
	inst := makeInstance(t, dir)
	if err := applyCustomView(inst, 16, 1024); err != nil {
		t.Fatal(err)
	}
	render, lod, found := readGameSettings(inst)
	if !found || render != 16 || lod != 1024 {
		t.Fatalf("render=%d lod=%d found=%v", render, lod, found)
	}
	if err := applyCustomView(inst, 16, 999); err == nil {
		t.Fatal("LOD spoza listy powinien być odrzucony")
	}
	if err := applyCustomView(inst, 100, 256); err == nil {
		t.Fatal("render spoza zakresu powinien być odrzucony")
	}
	backups := listConfigBackups(inst)
	if len(backups) == 0 {
		t.Fatal("brak kopii")
	}
	// Najstarsza kopia = stan przed zmianą (render 12 z makeInstance).
	if err := restoreConfigBackup(inst, backups[len(backups)-1]); err != nil {
		t.Fatal(err)
	}
	render, _, _ = readGameSettings(inst)
	if render != 12 {
		t.Fatalf("po przywróceniu render=%d, oczekiwano 12", render)
	}
}

func TestInstallerDownloadVerification(t *testing.T) {
	payload := []byte("MZ-fake-installer-content")
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])

	mux := http.NewServeMux()
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[{"tag_name":"launcher@0.2.110","html_url":"https://github.com/horizon-rust/horizon/releases/tag/launcher@0.2.110","assets":[{"name":"horizon-launcher-setup.exe","browser_download_url":"https://github.com/horizon-rust/horizon/releases/download/launcher@0.2.110/horizon-launcher-setup.exe","size":%d,"digest":"sha256:%s"}]}]`,
			len(payload), digest)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	info, err := findOfficialInstaller(server.Client(), server.URL+"/releases")
	if err != nil {
		t.Fatal(err)
	}
	if info.Tag != "launcher@0.2.110" || info.SHA256 != digest {
		t.Fatalf("info: %+v", info)
	}

	// Pobranie z mocka: nadpisujemy URL na lokalny serwer testowy,
	// ale walidacja hosta ma odrzucić nieoficjalny adres.
	if err := validateInstallerURL(server.URL + "/x.exe"); err == nil {
		t.Fatal("lokalny/obcy host powinien być odrzucony przez walidację")
	}
	if err := validateInstallerURL("http://github.com/x.exe"); err == nil {
		t.Fatal("http powinien być odrzucony")
	}
	if err := validateInstallerURL(info.URL); err != nil {
		t.Fatal(err)
	}

	// Weryfikacja sumy: zła suma = odrzucenie pliku.
	downloadMux := http.NewServeMux()
	downloadMux.HandleFunc("/setup.exe", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	})
	dlServer := httptest.NewServer(downloadMux)
	defer dlServer.Close()
	// downloadInstaller waliduje host — dla testu pobierania używamy
	// bezpośrednio logiki sumy przez tymczasową podmianę URL jest
	// niemożliwa, więc sprawdzamy, że zły host jest blokowany przed siecią.
	bad := &InstallerInfo{URL: dlServer.URL + "/setup.exe", Size: int64(len(payload)),
		SHA256: digest}
	if _, err := downloadInstaller(dlServer.Client(), bad, t.TempDir()); err == nil {
		t.Fatal("pobieranie z nieoficjalnego hosta powinno być zablokowane")
	}
}

func TestLogsTailAndCrash(t *testing.T) {
	dir := t.TempDir()
	inst := makeInstance(t, dir)
	_ = os.MkdirAll(filepath.Join(inst, "logs"), 0o755)
	_ = os.MkdirAll(filepath.Join(inst, "crash-reports"), 0o755)
	_ = os.WriteFile(filepath.Join(inst, "logs", "latest.log"),
		[]byte("a\nb\nc\nd\n"), 0o644)
	_ = os.WriteFile(filepath.Join(inst, "crash-reports", "crash-1.txt"),
		[]byte("crash"), 0o644)
	tail, err := tailFile(filepath.Join(inst, "logs", "latest.log"), 2)
	if err != nil || tail != "c\nd" {
		t.Fatalf("tail: %q %v", tail, err)
	}
	if newestCrashReport(inst) == "" {
		t.Fatal("brak raportu crasha")
	}
}

func TestLauncherSelfTest(t *testing.T) {
	report, err := runLauncherSelfTest()
	if err != nil {
		t.Fatalf("selftest launchera: %v\n%s", err, report)
	}
	if !strings.Contains(report, "AUTOTEST LAUNCHERA ZAKOŃCZONY POWODZENIEM") {
		t.Fatalf("report:\n%s", report)
	}
}

func TestMockCLIPlayUpdateServers(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("mock CLI w formie skryptu sh tylko na Linux/macOS")
	}
	dir := t.TempDir()
	logPath := filepath.Join(dir, "args.log")
	script := "#!/bin/sh\n" +
		"echo \"$@\" >> \"" + logPath + "\"\n" +
		"case \"$1 $2\" in\n" +
		"\"account list\") echo '[{\"name\":\"Jakub\",\"selected\":true}]' ;;\n" +
		"\"update --check\") echo '{\"update_available\":false}' ;;\n" +
		"\"multiplayer list\") echo 'example.org' ;;\n" +
		"\"servers list\") echo 'MojSerwer' ;;\n" +
		"*) echo ok ;;\n" +
		"esac\n"
	cli := filepath.Join(dir, "horizon-launcher")
	if err := os.WriteFile(cli, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	// GRAJ przez mock CLI
	res := runHorizonCLI(cli, 0, playArgs("Moja", "", "Jakub", "", "", "")...)
	if res.Err != nil {
		t.Fatalf("play mock: %v", res.Err)
	}
	// Aktualizacje i serwery przez mock CLI
	for _, cmd := range []string{"update-check", "multiplayer-list", "servers-list", "account-list"} {
		res = runHorizonCLI(cli, 0, horizonCLIArgs(cmd,
			map[string]string{"instance": "Moja"})...)
		if res.Err != nil {
			t.Fatalf("%s mock: %v", cmd, res.Err)
		}
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"play --instance Moja --account Jakub",
		"update --check --json",
		"multiplayer list --instance Moja",
		"servers list",
		"account list --json",
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("brak %q w logu mocka:\n%s", want, data)
		}
	}
	// Brak CLI = czytelny błąd, nie crash.
	if res := runHorizonCLI("", 0, "play"); res.Err == nil {
		t.Fatal("pusty CLI powinien dać błąd")
	}
	// Błąd sieci: nieosiągalny adres API instalatora.
	client := &http.Client{Timeout: 2 * time.Second}
	if _, err := findOfficialInstaller(client,
		"http://127.0.0.1:1/releases"); err == nil {
		t.Fatal("błąd sieci powinien być zgłoszony")
	}
}
