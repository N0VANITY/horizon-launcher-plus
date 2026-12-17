package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Regression: Jakub's real Windows test (2026-12-17) failed with
// "No instance Horizon (główna)" because the GUI label reached the CLI.
func TestMainInstanceNeverSendsGUILabelToCLI(t *testing.T) {
	main := InstanceCandidate{
		Path: `C:\Users\Jakub\AppData\Roaming\horizon`,
		Name: fakeMainInstanceName, IsMain: true,
	}
	if got := main.CLIArgName(); got != "Horizon" {
		t.Fatalf("CLIArgName = %q, want Horizon", got)
	}
	if got := main.DisplayName(); got != fakeMainInstanceName {
		t.Fatalf("DisplayName = %q", got)
	}
	for _, args := range [][]string{
		playArgs(main.CLIArgName(), "", "", "", "", ""),
		playArgs(fakeMainInstanceName, "", "", "", "", ""), // defence in depth
		horizonCLIArgs("native-build", map[string]string{"instance": fakeMainInstanceName}),
		horizonCLIArgs("instance-select", map[string]string{"instance": fakeMainInstanceName}),
		horizonCLIArgs("instance-delete", map[string]string{"instance": fakeMainInstanceName}),
		horizonCLIArgs("mods-install", map[string]string{"instance": fakeMainInstanceName, "project": "x"}),
		horizonCLIArgs("logs", map[string]string{"instance": fakeMainInstanceName}),
	} {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, fakeMainInstanceName) {
			t.Fatalf("GUI label leaked into CLI args: %v", args)
		}
		if !strings.Contains(joined, "Horizon") {
			t.Fatalf("expected Horizon in args: %v", args)
		}
	}
}

func TestDiscoverMainInstanceHasRealCLIName(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "horizon")
	if err := os.MkdirAll(filepath.Join(home, "instances", "Druga"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "options.txt"), []byte("renderDistance:12\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "instances", "Druga", "options.txt"),
		[]byte("renderDistance:8\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	instances := discoverInstances(map[string]string{"HORIZON_HOME": home}, dir)
	if len(instances) != 2 {
		t.Fatalf("instances = %+v", instances)
	}
	if !instances[0].IsMain || instances[0].CLIArgName() != "Horizon" {
		t.Fatalf("main instance = %+v cli=%q", instances[0], instances[0].CLIArgName())
	}
	if instances[1].CLIArgName() != "Druga" {
		t.Fatalf("second instance cli = %q", instances[1].CLIArgName())
	}
}

func TestParseCLIInstancesJSONVariants(t *testing.T) {
	cases := []string{
		`[{"name":"Horizon","path":"C:\\Users\\J\\AppData\\Roaming\\horizon","selected":true},{"name":"Druga","id":"druga-1","path":"C:\\h\\instances\\Druga"}]`,
		`{"instances":[{"name":"Horizon","game_dir":"/home/j/.local/share/horizon","default":true}]}`,
		`{"Horizon":{"path":"/home/j/horizon","selected":true},"Druga":{"path":"/home/j/horizon/instances/Druga"}}`,
		`["Horizon","Druga"]`,
	}
	for _, input := range cases {
		parsed := parseCLIInstances(input)
		if len(parsed) == 0 || parsed[0].Name != "Horizon" {
			t.Fatalf("parse %s -> %+v", input, parsed)
		}
	}
	parsed := parseCLIInstances(cases[0])
	if !parsed[0].Selected || parsed[1].ArgName() != "druga-1" {
		t.Fatalf("parsed = %+v", parsed)
	}
}

func TestParseCLIInstancesTextVariants(t *testing.T) {
	parsed := parseCLIInstances("Instances:\n* Horizon  C:\\Users\\J\\AppData\\Roaming\\horizon\n  Druga — C:\\h\\instances\\Druga\n")
	if len(parsed) != 2 || !parsed[0].Selected || parsed[0].Name != "Horizon" ||
		parsed[1].Name != "Druga" {
		t.Fatalf("parsed = %+v", parsed)
	}
	if got := parseCLIInstances(""); len(got) != 0 {
		t.Fatalf("empty -> %+v", got)
	}
	if got := parseCLIInstances("No instances yet"); len(got) != 0 {
		t.Fatalf("no instances -> %+v", got)
	}
}

func TestReconcileInstancesByPathNameAndMain(t *testing.T) {
	local := []InstanceCandidate{
		{Path: `C:\Users\J\AppData\Roaming\horizon`, Name: fakeMainInstanceName, IsMain: true},
		{Path: `C:\Users\J\AppData\Roaming\horizon\instances\folder1`, Name: "folder1"},
	}
	cli := []CLIInstance{
		{Name: "Horizon", Path: `c:/users/j/appdata/roaming/horizon/`, Selected: true},
		{Name: "Moja nazwa", ID: "moja-1", Path: `C:\Users\J\AppData\Roaming\horizon\instances\folder1`},
		{Name: "Tylko CLI", Path: `C:\elsewhere`},
	}
	out := reconcileInstances(local, cli)
	if len(out) != 3 {
		t.Fatalf("out = %+v", out)
	}
	if out[0].CLIArgName() != "Horizon" || !out[0].CLIResolved || !out[0].CLISelected {
		t.Fatalf("main = %+v", out[0])
	}
	if out[1].CLIArgName() != "moja-1" || out[1].DisplayName() != "Moja nazwa" {
		t.Fatalf("second = %+v", out[1])
	}
	if out[2].CLIArgName() != "Tylko CLI" {
		t.Fatalf("cli-only = %+v", out[2])
	}
	// Fallback without CLI data keeps safe names.
	fallback := reconcileInstances(local, nil)
	if fallback[0].CLIArgName() != "Horizon" || fallback[1].CLIArgName() != "folder1" {
		t.Fatalf("fallback = %+v", fallback)
	}
}

func TestMigrateOldSettingsFakeMainName(t *testing.T) {
	settings := defaultLauncherSettings()
	settings.SelectedInstanceName = fakeMainInstanceName
	migrateLauncherSettings(&settings)
	if settings.SelectedInstanceName != "Horizon" || settings.SelectedInstanceCLI != "Horizon" {
		t.Fatalf("settings = %+v", settings)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(file,
		[]byte(`{"selected_instance_name":"Horizon (główna)"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadLauncherSettings(file)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.SelectedInstanceCLI != "Horizon" {
		t.Fatalf("loaded = %+v", loaded)
	}
}

func TestMissingInstanceMessageIsClearPolish(t *testing.T) {
	msg := missingInstanceMessage(fakeMainInstanceName,
		[]CLIInstance{{Name: "Horizon"}, {Name: "Druga"}})
	for _, want := range []string{"Horizon, Druga", "Wybierz jedną z listy", "GRAJ"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("message %q missing %q", msg, want)
		}
	}
	if strings.Contains(msg, fakeMainInstanceName) {
		t.Fatalf("message leaks GUI label: %q", msg)
	}
	empty := missingInstanceMessage("Horizon", nil)
	if !strings.Contains(empty, "Odśwież status") {
		t.Fatalf("empty message = %q", empty)
	}
	if !isNoInstanceError("error: No instance Horizon (główna): horizon-launcher instance list shows them") {
		t.Fatal("isNoInstanceError false")
	}
}

func TestRefreshGateCoalescesAndCaches(t *testing.T) {
	gate := refreshGate{ttl: 30 * time.Second}
	now := time.Unix(1000, 0)
	if !gate.begin(now, true, false) {
		t.Fatal("first begin rejected")
	}
	if gate.begin(now, true, true) || gate.begin(now, false, true) {
		t.Fatal("overlapping refresh allowed")
	}
	if gate.calls != 1 || gate.coalesced != 2 {
		t.Fatalf("calls=%d coalesced=%d", gate.calls, gate.coalesced)
	}
	again, full := gate.finish(now)
	if !again || !full {
		t.Fatal("coalesced follow-up missing")
	}
	if !gate.begin(now, full, true) {
		t.Fatal("follow-up begin rejected")
	}
	if again, _ := gate.finish(now); again {
		t.Fatal("unexpected extra follow-up")
	}
	// Within TTL, non-forced refresh is served from cache.
	if gate.begin(now.Add(10*time.Second), true, false) {
		t.Fatal("TTL cache ignored")
	}
	if !gate.begin(now.Add(10*time.Second), true, true) {
		t.Fatal("forced refresh rejected")
	}
	_, _ = gate.finish(now.Add(10 * time.Second))
	if !gate.begin(now.Add(41*time.Second), true, false) {
		t.Fatal("expired cache still blocks")
	}
}

func TestHomeStatusIsShortAndPathFree(t *testing.T) {
	text := formatHomeStatus(homeStatusData{
		CLIFound: true, InstanceName: fakeMainInstanceName, Version: "",
		AccountName: "Jakub", AccountKnown: true,
		Render: 12, LOD: 256, Mods: 3, ScanKnown: true,
	})
	for _, want := range []string{"Horizon (główna)", "Jakub", "bez limitu — każde kręcenie przybliża bardziej"} {
		if !strings.Contains(text, want) {
			t.Fatalf("status %q missing %q", text, want)
		}
	}
	for _, banned := range []string{"AppData", "C:\\", "/home/"} {
		if strings.Contains(text, banned) {
			t.Fatalf("status leaks path %q: %q", banned, text)
		}
	}
	loading := formatHomeStatus(homeStatusData{Loading: true})
	if !strings.Contains(loading, "sprawdzam Horizon w tle") {
		t.Fatalf("loading = %q", loading)
	}
}

func TestVersionIs142(t *testing.T) {
	if launcherVersion != "1.4.2" {
		t.Fatalf("launcherVersion = %s", launcherVersion)
	}
	// Paczka zoomu 1.4.1: logarytmiczny zoom bez limitu; uses.json
	// i pin buildu bez zmian (te same hooki, linia Zoom bez zmian).
	if builtinZoomVersion != "1.4.1" {
		t.Fatalf("builtinZoomVersion = %s", builtinZoomVersion)
	}
}
