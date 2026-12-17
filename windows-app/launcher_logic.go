// Logika pełnego launchera Horizon Launcher Plus.
//
// Architektura: samodzielny polski interfejs użytkownika, który legalnie
// deleguje silnik gry, logowanie Microsoft, weryfikację własności gry,
// pobieranie plików Mojanga i podpisane aktualizacje do oficjalnego
// launchera Horizona przez jego udokumentowane CLI. Nie wyciągamy tokenów
// ani danych logowania; konta obsługuje wyłącznie oficjalny launcher.
package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const launcherVersion = "1.4.4"
const launcherName = "Horizon Launcher Plus"

// ---------- ustawienia launchera (lokalne) ----------

// CachedInstance is the last known good instance status. It lets the
// first window render instantly on weak PCs before any CLI call finishes.
type CachedInstance struct {
	Name     string `json:"name,omitempty"`
	CLIName  string `json:"cli_name,omitempty"`
	CLIID    string `json:"cli_id,omitempty"`
	Path     string `json:"path,omitempty"`
	Selected bool   `json:"selected,omitempty"`
}

type LauncherSettings struct {
	SelectedInstancePath string           `json:"selected_instance_path"`
	SelectedInstanceName string           `json:"selected_instance_name"`
	SelectedInstanceCLI  string           `json:"selected_instance_cli,omitempty"`
	SelectedVersion      string           `json:"selected_version"`
	SelectedAccount      string           `json:"selected_account"`
	Preset               string           `json:"preset"`
	WhilePlaying         string           `json:"while_playing"` // stay | minimize
	HorizonCLIPath       string           `json:"horizon_cli_path"`
	CheckUpdatesOnStart  bool             `json:"check_updates_on_start"`
	Theme                string           `json:"theme,omitempty"`
	Accent               string           `json:"accent,omitempty"`
	FontSize             string           `json:"font_size,omitempty"`
	WindowOpacity        int              `json:"window_opacity,omitempty"`
	AppearanceVersion    int              `json:"appearance_version,omitempty"`
	LastPlayed           string           `json:"last_played"`
	LastInstancePlayed   string           `json:"last_instance_played"`
	LocalServers         []Server         `json:"local_servers,omitempty"`
	ZoomTrustGranted     bool             `json:"zoom_trust_granted,omitempty"`
	ZoomMax              int              `json:"zoom_max,omitempty"` // 0 = bez limitu (domyślnie)
	CachedInstances      []CachedInstance `json:"cached_instances,omitempty"`
	CachedAccount        string           `json:"cached_account,omitempty"`
	CachedVersions       []string         `json:"cached_versions,omitempty"`
}

type Server struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

func defaultLauncherSettings() LauncherSettings {
	return LauncherSettings{Preset: "zbalansowany", WhilePlaying: "stay",
		CheckUpdatesOnStart: true, Theme: defaultTheme, Accent: defaultAccent,
		FontSize: defaultFontSize, WindowOpacity: defaultWindowOpacity,
		AppearanceVersion: appearanceVersion}
}

// launcherDataDir: %APPDATA%\HorizonLauncherPlus (Windows),
// nadpisywalne zmienną HORIZON_LAUNCHER_PLUS_HOME (testy/portable).
func launcherDataDir(env map[string]string, home string) string {
	if v := strings.TrimSpace(env["HORIZON_LAUNCHER_PLUS_HOME"]); v != "" {
		return v
	}
	if appdata := env["APPDATA"]; appdata != "" {
		return filepath.Join(appdata, "HorizonLauncherPlus")
	}
	if xdg := env["XDG_DATA_HOME"]; xdg != "" {
		return filepath.Join(xdg, "horizon-launcher-plus")
	}
	if home != "" {
		return filepath.Join(home, ".local", "share", "horizon-launcher-plus")
	}
	return "HorizonLauncherPlus"
}

func settingsPath(env map[string]string, home string) string {
	return filepath.Join(launcherDataDir(env, home), "settings.json")
}

func loadLauncherSettings(path string) (LauncherSettings, error) {
	settings := defaultLauncherSettings()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return settings, nil
		}
		return settings, err
	}
	if len(data) == 0 {
		return settings, nil
	}
	settings.AppearanceVersion = 0 // brak pola = ustawienia sprzed 1.4.0
	if err := json.Unmarshal(data, &settings); err != nil {
		return defaultLauncherSettings(),
			fmt.Errorf("Plik ustawień %s jest uszkodzony (%v) — używam ustawień domyślnych.", path, err)
	}
	if settings.Preset == "" {
		settings.Preset = "zbalansowany"
	}
	if settings.WhilePlaying != "minimize" {
		settings.WhilePlaying = "stay"
	}
	migrateLauncherSettings(&settings)
	return settings, nil
}

// migrateLauncherSettings repairs settings written by <=1.2.0, where the
// GUI label "Horizon (główna)" could be stored as if it were a CLI name.
func migrateLauncherSettings(settings *LauncherSettings) {
	if settings.SelectedInstanceName == fakeMainInstanceName {
		settings.SelectedInstanceName = "Horizon"
	}
	settings.ZoomMax = normalizeZoomMax(settings.ZoomMax)
	settings.SelectedInstanceCLI = sanitizeCLIInstanceName(settings.SelectedInstanceCLI)
	if settings.SelectedInstanceCLI == "" && settings.SelectedInstanceName == "Horizon" {
		settings.SelectedInstanceCLI = "Horizon"
	}
	normalizePersonalization(settings)
}

var settingsWriteMu sync.Mutex

func saveLauncherSettings(path string, settings LauncherSettings) error {
	settingsWriteMu.Lock()
	defer settingsWriteMu.Unlock()
	migrateLauncherSettings(&settings)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ---------- uruchamianie oficjalnego CLI Horizona ----------

type cliResult struct {
	Output   string
	ExitCode int
	Err      error
}

// cliWaitDelay bounds how long cmd.Run/Wait may block after the process
// exits or the context times out while a child process still holds the
// stdout/stderr pipes. Without it a status call could hang far beyond
// its timeout on a weak PC.
const cliWaitDelay = 2 * time.Second

// configureCLICommand gives stdout and stderr separate capped buffers.
// Sharing one buffer between both streams races: os/exec copies them
// from two goroutines.
func configureCLICommand(cmd *exec.Cmd) (stdout, stderr *cappedBuffer) {
	stdout = newCappedBuffer(128 << 10)
	stderr = newCappedBuffer(128 << 10)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = cliWaitDelay
	return stdout, stderr
}

func combineCLIOutput(stdout, stderr string) string {
	stdout = strings.TrimSpace(stdout)
	stderr = strings.TrimSpace(stderr)
	if stdout == "" {
		return stderr
	}
	if stderr == "" || stderr == stdout {
		return stdout
	}
	return stdout + "\n" + stderr
}

// runHorizonCLI uruchamia oficjalny launcher z limitem czasu i przechwytuje
// wyjście przez pipe (na Windows horizon-launcher.exe jest programem
// okienkowym — pipe + Wait daje wyjście i kod zakończenia).
func runHorizonCLI(cli string, timeout time.Duration, args ...string) cliResult {
	if cli == "" {
		return cliResult{Err: fmt.Errorf(
			"Nie znaleziono oficjalnego launchera Horizona. Zainstaluj go w sekcji „Instalacja i aktualizacje”.")}
	}
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	op := "cli:" + strings.Join(args, " ")
	diagSetOp(op)
	diagInfo("cli", "start: horizon-launcher %s (limit %s)", strings.Join(args, " "), timeout)
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, cli, args...)
	stdout, stderr := configureCLICommand(cmd)
	err := cmd.Run()
	result := cliResult{Output: combineCLIOutput(stdout.String(), stderr.String()), Err: err}
	if cmd.ProcessState != nil {
		result.ExitCode = cmd.ProcessState.ExitCode()
	}
	timedOut := ctx.Err() == context.DeadlineExceeded
	if timedOut {
		result.Err = fmt.Errorf("Polecenie launchera Horizona przekroczyło limit czasu (%s): %s",
			timeout, strings.Join(args, " "))
	}
	dur := time.Since(started)
	if diag != nil {
		diag.recordTiming(op, dur, result.Err)
	}
	outLog := truncateForLog(result.Output, 2000)
	if result.Err != nil {
		diagError("cli", "koniec: %s po %s, kod=%d timeout=%v błąd=%v wyjście: %s",
			strings.Join(args, " "), dur.Round(time.Millisecond),
			result.ExitCode, timedOut, result.Err, outLog)
	} else {
		diagInfo("cli", "koniec: %s po %s, kod=%d wyjście: %s",
			strings.Join(args, " "), dur.Round(time.Millisecond),
			result.ExitCode, outLog)
	}
	return result
}

// horizonCLIArgs buduje argumenty poleceń CLI (osobna funkcja = testowalna).
func horizonCLIArgs(command string, params map[string]string) []string {
	if params != nil && params["instance"] != "" {
		// Last line of defence: a GUI label must never reach Horizon CLI.
		params = cloneStringMap(params)
		params["instance"] = sanitizeCLIInstanceName(params["instance"])
	}
	switch command {
	case "account-list":
		return []string{"account", "list", "--json"}
	case "account-sign-in":
		return []string{"account", "sign-in"}
	case "account-select":
		return []string{"account", "select", params["account"]}
	case "account-refresh":
		return []string{"account", "refresh", params["account"]}
	case "account-sign-out":
		return []string{"account", "sign-out", params["account"]}
	case "versions-installed":
		return []string{"versions", "--installed", "--json"}
	case "versions":
		return []string{"versions", "--json"}
	case "update-check":
		return []string{"update", "--check", "--json"}
	case "update":
		return []string{"update"}
	case "install":
		return []string{"install", firstNonEmpty(params["tag"], "latest")}
	case "remove-version":
		return []string{"remove", params["tag"]}
	case "prepare":
		args := []string{"prepare"}
		if params["download"] == "1" {
			args = append(args, "--download")
		}
		if params["version"] != "" {
			args = append(args, "--version", params["version"])
		}
		return args
	case "instance-list":
		return []string{"instance", "list", "--json"}
	case "instance-create":
		args := []string{"instance", "create", params["name"]}
		if params["copy"] != "" {
			args = append(args, "--copy", params["copy"])
		}
		return args
	case "instance-rename":
		return []string{"instance", "rename", params["instance"], params["name"]}
	case "instance-delete":
		return []string{"instance", "delete", params["instance"]}
	case "instance-select":
		return []string{"instance", "select", params["instance"]}
	case "instance-version":
		return []string{"instance", "version", params["instance"], params["version"]}
	case "instance-export":
		args := []string{"instance", "export"}
		if params["instance"] != "" {
			args = append(args, params["instance"])
		}
		args = append(args, "--format", firstNonEmpty(params["format"], "zip"))
		if params["out"] != "" {
			args = append(args, "--out", params["out"])
		}
		return args
	case "instance-import":
		args := []string{"instance", "import", params["file"]}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "packs-list":
		args := []string{"packs", "list"}
		if params["kind"] != "" {
			args = append(args, "--kind", params["kind"])
		}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "packs-add":
		args := []string{"packs", "add", params["file"]}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "packs-on", "packs-off", "packs-remove":
		verb := strings.TrimPrefix(command, "packs-")
		args := []string{"packs", verb, params["pack"]}
		if params["kind"] != "" {
			args = append(args, "--kind", params["kind"])
		}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "worlds-list":
		args := []string{"worlds", "list"}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "datapack-list":
		args := []string{"worlds", "datapack-list", params["world"]}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "datapack-add":
		args := []string{"worlds", "datapack-add", params["world"], params["file"]}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "datapack-remove":
		args := []string{"worlds", "datapack-remove", params["world"], params["pack"]}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "multiplayer-list":
		args := []string{"multiplayer", "list"}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "multiplayer-add":
		args := []string{"multiplayer", "add", params["address"]}
		if params["name"] != "" {
			args = append(args, "--name", params["name"])
		}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "multiplayer-remove":
		args := []string{"multiplayer", "remove", params["server"]}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "servers-list":
		return []string{"servers", "list"}
	case "servers-create":
		args := []string{"servers", "create", "--accept-eula"}
		if params["name"] != "" {
			args = append(args, "--name", params["name"])
		}
		return args
	case "servers-run":
		return []string{"servers", "run", params["server"], "--", params["command"]}
	case "servers-forget":
		return []string{"servers", "forget", params["server"]}
	case "mods-search":
		args := []string{"mods", "search"}
		if params["text"] != "" {
			args = append(args, params["text"])
		}
		if params["kind"] != "" {
			args = append(args, "--kind", params["kind"])
		}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "mods-install":
		args := []string{"mods", "install", params["project"]}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "mods-update-check":
		args := []string{"mods", "update", "--check"}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "mods-update":
		args := []string{"mods", "update"}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "logs":
		args := []string{"logs", "--lines", firstNonEmpty(params["lines"], "200")}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "logs-launcher":
		return []string{"logs", "--launcher", "--lines", firstNonEmpty(params["lines"], "200")}
	case "logs-crash":
		args := []string{"logs", "--crash"}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		return args
	case "native-build":
		args := []string{"native-build"}
		if params["instance"] != "" {
			args = append(args, "--instance", params["instance"])
		}
		args = append(args, "--trust-native-code")
		return args
	case "settings-show":
		return []string{"settings"}
	case "notes":
		args := []string{"notes"}
		if params["tag"] != "" {
			args = append(args, params["tag"])
		}
		return args
	}
	return nil
}

func cloneStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// playArgs buduje argumenty uruchomienia gry przez oficjalny launcher.
func playArgs(instance, version, account, server, joinCode, world string) []string {
	instance = sanitizeCLIInstanceName(instance)
	args := []string{"play"}
	if instance != "" {
		args = append(args, "--instance", instance)
	}
	if version != "" && version != "latest" {
		args = append(args, "--version", version)
	}
	if account != "" {
		args = append(args, "--account", account)
	}
	if server != "" {
		args = append(args, "--server", server)
	}
	if joinCode != "" {
		args = append(args, "--join", joinCode)
	}
	if world != "" {
		args = append(args, "--world", world)
	}
	return args
}

// ---------- parsowanie wyjścia CLI (JSON albo tekst) ----------

type AccountInfo struct {
	Name     string
	UUID     string
	Selected bool
	Status   string
}

// parseAccounts wyciąga konta z wyjścia `account list` (JSON lub tekst).
// Nigdy nie zwraca tokenów — CLI ich nie wypisuje, a my ich nie szukamy.
// Wyjście wyglądające jak JSON nigdy nie spada do parsera tekstowego:
// wcześniej pretty JSON bez rozpoznanego konta dawał konto o nazwie „{”,
// które trafiało do cache i awatara profilu.
func parseAccounts(output string) []AccountInfo {
	output = strings.TrimSpace(output)
	if output == "" {
		return nil
	}
	var accounts []AccountInfo
	seen := map[string]bool{}
	add := func(acc AccountInfo) {
		name, ok := validAccountName(acc.Name)
		if !ok {
			return
		}
		acc.Name = name
		key := strings.ToLower(name) + "\x00" + acc.UUID
		if seen[key] {
			return
		}
		seen[key] = true
		accounts = append(accounts, acc)
	}
	if strings.HasPrefix(output, "{") || strings.HasPrefix(output, "[") {
		var parsed interface{}
		if json.Unmarshal([]byte(output), &parsed) != nil {
			return nil
		}
		var walk func(obj interface{})
		walk = func(obj interface{}) {
			switch v := obj.(type) {
			case map[string]interface{}:
				name := firstJSONString(v, "name", "display_name", "displayName",
					"username", "user_name", "gamertag", "player_name", "playerName")
				uuid := firstJSONString(v, "uuid", "id", "account_id", "accountId")
				_, hasSelected := v["selected"]
				_, hasCurrent := v["current"]
				_, hasDefault := v["default"]
				status := firstJSONString(v, "state", "status")
				if name != "" && (uuid != "" || hasSelected || hasCurrent ||
					hasDefault || status != "") {
					acc := AccountInfo{Name: name, UUID: uuid, Status: status}
					acc.Selected = jsonBool(v, "selected") || jsonBool(v, "current") ||
						jsonBool(v, "default") || jsonBool(v, "is_selected") ||
						jsonBool(v, "isSelected")
					add(acc)
					return
				}
				// Deterministyczna kolejność kluczy dla map kont.
				keys := make([]string, 0, len(v))
				for k := range v {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					walk(v[k])
				}
			case []interface{}:
				for _, child := range v {
					walk(child)
				}
			}
		}
		walk(parsed)
		return accounts
	}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.ContainsAny(line, "{}[]") {
			continue
		}
		lower := strings.ToLower(line)
		if lower == "accounts" || lower == "accounts:" || lower == "konta" ||
			lower == "konta:" || strings.HasPrefix(lower, "no account") ||
			strings.HasPrefix(lower, "brak konta") ||
			strings.HasPrefix(lower, "not signed in") {
			continue
		}
		acc := AccountInfo{}
		if strings.HasPrefix(line, "*") {
			acc.Selected = true
			line = strings.TrimSpace(strings.TrimPrefix(line, "*"))
		}
		line = strings.TrimPrefix(line, "- ")
		line = strings.TrimPrefix(line, "• ")
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		acc.Name = fields[0]
		if len(fields) > 1 {
			acc.Status = strings.Join(fields[1:], " ")
		}
		add(acc)
	}
	return accounts
}

var versionTagRe = regexp.MustCompile(
	`(?i)\b(nightly-\d{4}-\d{2}-\d{2}(?:-[0-9a-f]{6,40})?|v\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?|launcher@\d+\.\d+\.\d+)\b`)

// parseVersions wyciąga tagi buildów z wyjścia `versions` (JSON lub tekst).
func parseVersions(output string) []string {
	seen := map[string]bool{}
	var versions []string
	add := func(tag string) {
		tag = strings.Trim(tag, " \t\"',[]()")
		if tag == "" || seen[tag] {
			return
		}
		seen[tag] = true
		versions = append(versions, tag)
	}
	var parsed interface{}
	if json.Unmarshal([]byte(output), &parsed) == nil {
		var walk func(obj interface{})
		walk = func(obj interface{}) {
			switch v := obj.(type) {
			case map[string]interface{}:
				for _, key := range []string{"tag", "version", "name", "id"} {
					if s, ok := v[key].(string); ok && versionTagRe.MatchString(s) {
						add(versionTagRe.FindString(s))
					}
				}
				for _, child := range v {
					walk(child)
				}
			case []interface{}:
				for _, child := range v {
					walk(child)
				}
			case string:
				if versionTagRe.MatchString(v) {
					add(versionTagRe.FindString(v))
				}
			}
		}
		walk(parsed)
	}
	if len(versions) == 0 {
		for _, m := range versionTagRe.FindAllString(output, -1) {
			add(m)
		}
	}
	return versions
}

// parseNameList parsuje proste listy tekstowe CLI (instancje, serwery, paczki).
func parseNameList(output string) []string {
	var names []string
	var parsed interface{}
	if json.Unmarshal([]byte(output), &parsed) == nil {
		var walk func(obj interface{})
		walk = func(obj interface{}) {
			switch v := obj.(type) {
			case map[string]interface{}:
				if name, ok := v["name"].(string); ok && name != "" {
					names = append(names, name)
					return
				}
				for _, child := range v {
					walk(child)
				}
			case []interface{}:
				for _, child := range v {
					walk(child)
				}
			case string:
				if strings.TrimSpace(v) != "" {
					names = append(names, strings.TrimSpace(v))
				}
			}
		}
		walk(parsed)
		if len(names) > 0 {
			return names
		}
	}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "*"))
		if line != "" {
			names = append(names, line)
		}
	}
	return names
}

// ---------- instancje lokalnie (fallback bez CLI + eksport/import) ----------

func slugifyInstanceName(name string) string {
	name = strings.TrimSpace(name)
	var b strings.Builder
	lastDash := false
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '-', r == '_':
			b.WriteRune(r)
			lastDash = false
		case r == ' ':
			if !lastDash {
				b.WriteRune('-')
				lastDash = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-_")
	if slug == "" {
		slug = "instancja"
	}
	return slug
}

// createLocalInstance tworzy folder instancji w <horizon>/instances/<slug>.
func createLocalInstance(horizonHome, name, copyFrom string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("Podaj nazwę instancji.")
	}
	target := filepath.Join(horizonHome, "instances", slugifyInstanceName(name))
	if _, err := os.Stat(target); err == nil {
		return "", fmt.Errorf("Instancja o tej nazwie już istnieje: %s", target)
	}
	if copyFrom != "" {
		if err := copyInstanceDir(copyFrom, target); err != nil {
			return "", err
		}
		return target, nil
	}
	for _, sub := range []string{"", "saves", "horizon-mods",
		"horizon-native-mods", "resourcepacks", "shaderpacks", "logs"} {
		if err := os.MkdirAll(filepath.Join(target, sub), 0o755); err != nil {
			return "", err
		}
	}
	// Opcje kopiujemy z głównej instancji, jeśli istnieją.
	options := []byte("renderDistance:12\n")
	if data, err := os.ReadFile(filepath.Join(horizonHome, "options.txt")); err == nil {
		options = data
	}
	if err := os.WriteFile(filepath.Join(target, "options.txt"), options, 0o644); err != nil {
		return "", err
	}
	return target, nil
}

var instanceCopySkip = map[string]bool{
	"logs": true, "crash-reports": true, "sessions": true,
	".horizon-mody-cache": true, "cache": true, "screenshots": true,
}

func copyInstanceDir(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("Folder źródłowy instancji nie istnieje: %s", src)
	}
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if instanceCopySkip[parts[0]] {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil // nie kopiujemy symlinków
		}
		return copyFile(path, target)
	})
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// deleteLocalInstance przenosi instancję do kopii zapasowej (nie kasuje na stałe).
func deleteLocalInstance(instancePath, backupRoot string) (string, error) {
	info, err := os.Stat(instancePath)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("Folder instancji nie istnieje: %s", instancePath)
	}
	if err := os.MkdirAll(backupRoot, 0o755); err != nil {
		return "", err
	}
	stamp := time.Now().Format("20060102-150405")
	target := filepath.Join(backupRoot,
		filepath.Base(instancePath)+"-usunieta-"+stamp)
	if err := os.Rename(instancePath, target); err != nil {
		// Inny dysk: kopiuj i usuń.
		if err := copyInstanceDir(instancePath, target); err != nil {
			return "", err
		}
		if err := os.RemoveAll(instancePath); err != nil {
			return target, err
		}
	}
	return target, nil
}

var exportSkip = map[string]bool{
	"logs": true, "crash-reports": true, "sessions": true,
	"screenshots": true, ".horizon-mody-cache": true, "cache": true,
	"backups": true,
}

// exportInstanceZip eksportuje instancję do zip (bez logów/kont/sesji).
func exportInstanceZip(instancePath, outPath string) error {
	if _, err := os.Stat(instancePath); err != nil {
		return fmt.Errorf("Folder instancji nie istnieje: %s", instancePath)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	walkErr := filepath.Walk(instancePath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(instancePath, path)
		if err != nil || rel == "." {
			return err
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if exportSkip[parts[0]] || strings.HasPrefix(parts[0], ".horizon-mody") {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		header.Method = zip.Deflate
		w, err := zw.CreateHeader(header)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return walkErr
}

// importInstanceZip bezpiecznie rozpakowuje zip instancji do nowego folderu.
func importInstanceZip(zipPath, horizonHome, name string) (string, error) {
	zr, err := openZip(zipPath)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	if check := checkArchive(&zr.Reader); len(check.errors) > 0 {
		return "", fmt.Errorf("Archiwum odrzucone ze względów bezpieczeństwa: %s",
			strings.Join(check.errors, "; "))
	}
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(zipPath), filepath.Ext(zipPath))
	}
	target := filepath.Join(horizonHome, "instances", slugifyInstanceName(name))
	if _, err := os.Stat(target); err == nil {
		return "", fmt.Errorf("Instancja o tej nazwie już istnieje: %s", target)
	}
	for _, entry := range zr.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		rel := filepath.FromSlash(entry.Name)
		dest := filepath.Join(target, rel)
		if !strings.HasPrefix(dest, filepath.Clean(target)+string(filepath.Separator)) {
			return "", fmt.Errorf("Niebezpieczna ścieżka w archiwum: %s", entry.Name)
		}
		rc, err := entry.Open()
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			rc.Close()
			return "", err
		}
		out, err := os.Create(dest)
		if err != nil {
			rc.Close()
			return "", err
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, 512<<20))
		out.Close()
		rc.Close()
		if copyErr != nil {
			return "", copyErr
		}
	}
	if _, err := os.Stat(filepath.Join(target, "options.txt")); err != nil {
		_ = os.WriteFile(filepath.Join(target, "options.txt"),
			[]byte("renderDistance:12\n"), 0o644)
	}
	return target, nil
}

// ---------- paczki lokalnie (resource/shader/data) ----------

type PackInfo struct {
	Name string
	Path string
	Kind string // resource | shader | datapack
	Size int64
}

func packFolder(instance, kind string) string {
	switch kind {
	case "shader":
		return filepath.Join(instance, "shaderpacks")
	case "datapack":
		return filepath.Join(instance, "datapacks")
	default:
		return filepath.Join(instance, "resourcepacks")
	}
}

func listLocalPacks(instance, kind string) []PackInfo {
	dir := packFolder(instance, kind)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var packs []PackInfo
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if ext != ".zip" && ext != ".hshader" {
			continue
		}
		info, _ := e.Info()
		var size int64
		if info != nil {
			size = info.Size()
		}
		packs = append(packs, PackInfo{Name: e.Name(),
			Path: filepath.Join(dir, e.Name()), Kind: kind, Size: size})
	}
	sort.Slice(packs, func(i, j int) bool { return packs[i].Name < packs[j].Name })
	return packs
}

// detectPackKind rozpoznaje rodzaj paczki po zawartości zip.
func detectPackKind(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == ".hshader" {
		return "shader"
	}
	zr, err := openZip(path)
	if err != nil {
		return ""
	}
	defer zr.Close()
	names := entryNames(&zr.Reader)
	for _, name := range names {
		if strings.HasPrefix(name, "shaders/") {
			return "shader"
		}
	}
	for _, name := range names {
		if name == "pack.mcmeta" {
			// data pack ma data/, resource pack ma assets/
			hasData, hasAssets := false, false
			for _, n := range names {
				if strings.HasPrefix(n, "data/") {
					hasData = true
				}
				if strings.HasPrefix(n, "assets/") {
					hasAssets = true
				}
			}
			if hasData && !hasAssets {
				return "datapack"
			}
			return "resource"
		}
	}
	return ""
}

func addLocalPack(instance, kind, file string) (string, error) {
	if kind == "" {
		kind = detectPackKind(file)
	}
	if kind == "" {
		return "", fmt.Errorf("Nie rozpoznano rodzaju paczki %s (oczekiwano resource/shader/data pack).",
			filepath.Base(file))
	}
	dest := filepath.Join(packFolder(instance, kind), filepath.Base(file))
	if err := copyFile(file, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// removeLocalPack przenosi paczkę do kopii zapasowej instancji.
func removeLocalPack(instance, packPath string) (string, error) {
	if _, err := os.Stat(packPath); err != nil {
		return "", fmt.Errorf("Paczka nie istnieje: %s", packPath)
	}
	backupDir := filepath.Join(instance, backupDirName,
		time.Now().Format("20060102-150405"), "paczki")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(backupDir, filepath.Base(packPath))
	if err := os.Rename(packPath, target); err != nil {
		if err := copyFile(packPath, target); err != nil {
			return "", err
		}
		return target, os.Remove(packPath)
	}
	return target, nil
}

// światy i data packi lokalnie
func listWorlds(instance string) []string {
	entries, err := os.ReadDir(filepath.Join(instance, "saves"))
	if err != nil {
		return nil
	}
	var worlds []string
	for _, e := range entries {
		if e.IsDir() {
			worlds = append(worlds, e.Name())
		}
	}
	sort.Strings(worlds)
	return worlds
}

func worldDatapacks(instance, world string) []PackInfo {
	dir := filepath.Join(instance, "saves", world, "datapacks")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var packs []PackInfo
	for _, e := range entries {
		if e.IsDir() || strings.ToLower(filepath.Ext(e.Name())) != ".zip" {
			continue
		}
		info, _ := e.Info()
		var size int64
		if info != nil {
			size = info.Size()
		}
		packs = append(packs, PackInfo{Name: e.Name(),
			Path: filepath.Join(dir, e.Name()), Kind: "datapack", Size: size})
	}
	sort.Slice(packs, func(i, j int) bool { return packs[i].Name < packs[j].Name })
	return packs
}

func addWorldDatapack(instance, world, file string) (string, error) {
	if world == "" {
		return "", fmt.Errorf("Wybierz świat dla data packa.")
	}
	dest := filepath.Join(instance, "saves", world, "datapacks", filepath.Base(file))
	if err := copyFile(file, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// ---------- ustawienia gry: odczyt i przywracanie ----------

func readGameSettings(instance string) (render, lod int, found bool) {
	render, lod = 12, 0
	if data, err := os.ReadFile(filepath.Join(instance, "options.txt")); err == nil {
		found = true
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "renderDistance:") {
				if v, err := strconv.Atoi(strings.TrimSpace(
					strings.TrimPrefix(line, "renderDistance:"))); err == nil {
					render = v
				}
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(instance, "horizon-graphics.txt")); err == nil {
		found = true
		for _, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(line, "lodDistance:") {
				if v, err := strconv.Atoi(strings.TrimSpace(
					strings.TrimPrefix(line, "lodDistance:"))); err == nil {
					lod = v
				}
			}
		}
	}
	return render, lod, found
}

// applyCustomView zapisuje render/LOD z kopią zapasową (zweryfikowane klucze).
func applyCustomView(instance string, render, lod int) error {
	if render < 2 || render > 64 {
		return fmt.Errorf("Render distance musi być w zakresie 2–64 chunków.")
	}
	allowedLOD := map[int]bool{0: true, 64: true, 128: true, 256: true, 512: true, 1024: true}
	if !allowedLOD[lod] {
		return fmt.Errorf("LOD musi być jedną z wartości: 0, 64, 128, 256, 512, 1024.")
	}
	if _, err := backupConfigFiles(instance,
		[]string{"options.txt", "horizon-graphics.txt"}, time.Now()); err != nil {
		return err
	}
	if err := mergeKeyValueFile(filepath.Join(instance, "options.txt"),
		map[string]string{"renderDistance": strconv.Itoa(render)}); err != nil {
		return err
	}
	return mergeKeyValueFile(filepath.Join(instance, "horizon-graphics.txt"),
		map[string]string{"lodDistance": strconv.Itoa(lod)})
}

func listConfigBackups(instance string) []string {
	entries, err := os.ReadDir(filepath.Join(instance, backupDirName))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	return names
}

// restoreConfigBackup przywraca pliki konfiguracyjne z wybranej kopii
// (najpierw kopiuje bieżące, więc przywracanie też jest odwracalne).
func restoreConfigBackup(instance, backupName string) error {
	backupDir := filepath.Join(instance, backupDirName, backupName)
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return fmt.Errorf("Nie ma takiej kopii zapasowej: %s", backupName)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() {
			files = append(files, e.Name())
		}
	}
	if len(files) == 0 {
		return fmt.Errorf("Kopia %s nie zawiera plików konfiguracyjnych.", backupName)
	}
	if _, err := backupConfigFiles(instance, files, time.Now()); err != nil {
		return err
	}
	for _, name := range files {
		if err := copyFile(filepath.Join(backupDir, name),
			filepath.Join(instance, name)); err != nil {
			return err
		}
	}
	return nil
}

// ---------- logi ----------

func tailFile(path string, maxLines int) (string, error) {
	// Tylko koniec pliku (max 512 KiB) — log gry potrafi mieć setki MB
	// i czytanie całości potrafiło wywalić launcher.
	raw, err := readFileTail(path, diagTailMaxBytes)
	if err != nil {
		return "", err
	}
	text := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if maxLines > 0 && len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n"), nil
}

func newestCrashReport(instance string) string {
	dir := filepath.Join(instance, "crash-reports")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	var newest string
	var newestTime time.Time
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err == nil && info.ModTime().After(newestTime) {
			newestTime = info.ModTime()
			newest = filepath.Join(dir, e.Name())
		}
	}
	return newest
}

func launcherLogPath(env map[string]string, home string) string {
	for _, root := range candidateRoots(env, home) {
		if strings.Contains(root.path, "horizon-launcher") {
			candidate := filepath.Join(root.path, "logs", "launcher.log")
			if _, err := os.Stat(candidate); err == nil {
				return candidate
			}
		}
	}
	if appdata := env["APPDATA"]; appdata != "" {
		return filepath.Join(appdata, "horizon-launcher", "logs", "launcher.log")
	}
	return ""
}

func systemInfo(env map[string]string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n", launcherName, launcherVersion)
	fmt.Fprintf(&b, "System: %s/%s, Go %s\n", runtime.GOOS, runtime.GOARCH, runtime.Version())
	fmt.Fprintf(&b, "Procesory logiczne: %d\n", runtime.NumCPU())
	if env["PROCESSOR_IDENTIFIER"] != "" {
		fmt.Fprintf(&b, "CPU: %s\n", env["PROCESSOR_IDENTIFIER"])
	}
	if env["NUMBER_OF_PROCESSORS"] != "" {
		fmt.Fprintf(&b, "Procesory (Windows): %s\n", env["NUMBER_OF_PROCESSORS"])
	}
	return b.String()
}

// ---------- pobieranie oficjalnego instalatora Horizona ----------

const (
	officialDownloadPage = "https://playhorizon.dev/download"
	officialReleasesAPI  = "https://api.github.com/repos/horizon-rust/horizon/releases?per_page=30"
	installerAssetName   = "horizon-launcher-setup.exe"
)

type InstallerInfo struct {
	Tag         string
	URL         string
	Size        int64
	SHA256      string // z pola digest GitHub API, jeśli dostępne
	ReleasePage string
}

type githubRelease struct {
	TagName string `json:"tag_name"`
	HTMLURL string `json:"html_url"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
		Digest             string `json:"digest"`
	} `json:"assets"`
}

// findOfficialInstaller szuka najnowszego instalatora Windows x64
// w oficjalnych wydaniach horizon-rust/horizon (GitHub API).
func findOfficialInstaller(client *http.Client, apiURL string) (*InstallerInfo, error) {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	if apiURL == "" {
		apiURL = officialReleasesAPI
	}
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "HorizonLauncherPlus/"+launcherVersion)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Nie udało się połączyć z GitHubem (oficjalne wydania Horizona): %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub odpowiedział błędem %s przy szukaniu instalatora Horizona.",
			resp.Status)
	}
	var releases []githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&releases); err != nil {
		return nil, fmt.Errorf("Nie udało się odczytać listy wydań Horizona: %v", err)
	}
	for _, rel := range releases {
		if !strings.HasPrefix(rel.TagName, "launcher@") {
			continue
		}
		for _, asset := range rel.Assets {
			if asset.Name != installerAssetName {
				continue
			}
			info := &InstallerInfo{Tag: rel.TagName,
				URL: asset.BrowserDownloadURL, Size: asset.Size,
				ReleasePage: rel.HTMLURL}
			if strings.HasPrefix(asset.Digest, "sha256:") {
				info.SHA256 = strings.TrimPrefix(asset.Digest, "sha256:")
			}
			if err := validateInstallerURL(info.URL); err != nil {
				return nil, err
			}
			return info, nil
		}
	}
	return nil, fmt.Errorf(
		"W oficjalnych wydaniach Horizona nie znalazłem pliku %s. Pobierz launcher ręcznie z %s.",
		installerAssetName, officialDownloadPage)
}

var allowedDownloadHosts = map[string]bool{
	"github.com": true, "objects.githubusercontent.com": true,
	"release-assets.githubusercontent.com": true,
	"playhorizon.dev":                      true, "dl.playhorizon.dev": true,
}

func validateInstallerURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" {
		return fmt.Errorf("Adres instalatora nie jest bezpiecznym adresem HTTPS: %s", raw)
	}
	if !allowedDownloadHosts[parsed.Hostname()] {
		return fmt.Errorf("Adres instalatora prowadzi poza oficjalne źródła Horizona (%s) — odrzucam.",
			parsed.Hostname())
	}
	return nil
}

// downloadInstaller pobiera instalator i weryfikuje rozmiar oraz SHA-256
// (jeśli GitHub podał digest). Zwraca ścieżkę pobranego pliku.
func downloadInstaller(client *http.Client, info *InstallerInfo, destDir string) (string, error) {
	if err := validateInstallerURL(info.URL); err != nil {
		return "", err
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	req, err := http.NewRequest(http.MethodGet, info.URL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "HorizonLauncherPlus/"+launcherVersion)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("Pobieranie instalatora nie powiodło się: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Serwer odpowiedział błędem %s przy pobieraniu instalatora.",
			resp.Status)
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(destDir, installerAssetName)
	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(f, hash),
		io.LimitReader(resp.Body, 512<<20))
	closeErr := f.Close()
	if copyErr != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("Pobieranie instalatora przerwane: %v", copyErr)
	}
	if closeErr != nil {
		os.Remove(tmp)
		return "", closeErr
	}
	if info.Size > 0 && written != info.Size {
		os.Remove(tmp)
		return "", fmt.Errorf(
			"Rozmiar pobranego instalatora (%d B) nie zgadza się z oficjalnym wydaniem (%d B) — plik odrzucony.",
			written, info.Size)
	}
	if info.SHA256 != "" {
		got := hex.EncodeToString(hash.Sum(nil))
		if !strings.EqualFold(got, info.SHA256) {
			os.Remove(tmp)
			return "", fmt.Errorf(
				"Suma SHA-256 instalatora nie zgadza się z oficjalnym wydaniem — plik odrzucony.")
		}
	}
	if err := os.Rename(tmp, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// ---------- status instalacji ----------

type HorizonStatus struct {
	CLIPath       string
	Installed     bool
	Instances     []InstanceCandidate
	Accounts      []AccountInfo
	Versions      []string
	AccountError  string
	VersionsError string
}

func horizonHomeDir(env map[string]string, home string) string {
	if env["HORIZON_HOME"] != "" {
		return env["HORIZON_HOME"]
	}
	if appdata := env["APPDATA"]; appdata != "" {
		return filepath.Join(appdata, "horizon")
	}
	if home != "" {
		return filepath.Join(home, ".local", "share", "horizon")
	}
	return ""
}

// ---------- autotest launchera ----------

func runLauncherSelfTest() (string, error) {
	var lines []string
	step := func(name string, err error) error {
		if err != nil {
			lines = append(lines, "BŁĄD: "+name+": "+err.Error())
			return err
		}
		lines = append(lines, "OK: "+name)
		return nil
	}
	lines = append(lines, "Autotest "+launcherName+" "+launcherVersion)
	dir, err := os.MkdirTemp("", "horizon-launcher-plus-selftest-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)

	// Ustawienia: zapis/odczyt.
	settingsFile := filepath.Join(dir, "settings.json")
	settings := defaultLauncherSettings()
	settings.SelectedInstanceName = "Testowa"
	settings.Preset = "daleki-widok"
	if err := step("zapis ustawień launchera",
		saveLauncherSettings(settingsFile, settings)); err != nil {
		return strings.Join(lines, "\n"), err
	}
	loaded, err := loadLauncherSettings(settingsFile)
	if err != nil || loaded.SelectedInstanceName != "Testowa" {
		err = fmt.Errorf("odczyt ustawień: %+v %v", loaded, err)
		_ = step("odczyt ustawień launchera", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("odczyt ustawień launchera", nil)

	// Instancje lokalnie: utworzenie, klon, eksport, import, usunięcie do kopii.
	horizonHome := filepath.Join(dir, "horizon")
	instPath, err := createLocalInstance(horizonHome, "Moja Instancja", "")
	if err := step("utworzenie instancji", err); err != nil {
		return strings.Join(lines, "\n"), err
	}
	clonePath, err := createLocalInstance(horizonHome, "Klon", instPath)
	if err := step("klonowanie instancji", err); err != nil {
		return strings.Join(lines, "\n"), err
	}
	exportPath := filepath.Join(dir, "eksport.zip")
	if err := step("eksport instancji do zip",
		exportInstanceZip(clonePath, exportPath)); err != nil {
		return strings.Join(lines, "\n"), err
	}
	imported, err := importInstanceZip(exportPath, horizonHome, "Zaimportowana")
	if err := step("import instancji z zip", err); err != nil {
		return strings.Join(lines, "\n"), err
	}
	if _, err := os.Stat(filepath.Join(imported, "options.txt")); err != nil {
		_ = step("import zawiera options.txt", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("import zawiera options.txt", nil)
	backup, err := deleteLocalInstance(clonePath, filepath.Join(dir, "kopie"))
	if err := step("usunięcie instancji do kopii zapasowej", err); err != nil {
		return strings.Join(lines, "\n"), err
	}
	if _, err := os.Stat(backup); err != nil {
		_ = step("kopia usuniętej instancji istnieje", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("kopia usuniętej instancji istnieje", nil)

	// Paczki: wykrycie rodzaju, dodanie, lista, usunięcie.
	packPath := filepath.Join(dir, "tekstury.zip")
	if err := writeSyntheticZip(packPath, map[string][]byte{
		"pack.mcmeta":        []byte(`{"pack":{"pack_format":48,"description":"x"}}`),
		"assets/minecraft/x": []byte("x"),
	}); err != nil {
		_ = step("utworzenie paczki testowej", err)
		return strings.Join(lines, "\n"), err
	}
	if kind := detectPackKind(packPath); kind != "resource" {
		err = fmt.Errorf("rodzaj paczki: %s", kind)
		_ = step("wykrycie resource packa", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("wykrycie resource packa", nil)
	if _, err := addLocalPack(instPath, "", packPath); err != nil {
		_ = step("dodanie paczki", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("dodanie paczki", nil)
	if packs := listLocalPacks(instPath, "resource"); len(packs) != 1 {
		err = fmt.Errorf("lista paczek: %+v", packs)
		_ = step("lista paczek", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("lista paczek", nil)

	// Ustawienia gry: preset własny + przywracanie kopii.
	if err := applyCustomView(instPath, 16, 512); err != nil {
		_ = step("własny render/LOD", err)
		return strings.Join(lines, "\n"), err
	}
	render, lod, _ := readGameSettings(instPath)
	if render != 16 || lod != 512 {
		err = fmt.Errorf("render=%d lod=%d", render, lod)
		_ = step("odczyt render/LOD", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("własny render 16 / LOD 512", nil)
	backups := listConfigBackups(instPath)
	if len(backups) == 0 {
		err = fmt.Errorf("brak kopii konfiguracji")
		_ = step("kopia konfiguracji", err)
		return strings.Join(lines, "\n"), err
	}
	if err := restoreConfigBackup(instPath, backups[len(backups)-1]); err != nil {
		_ = step("przywracanie konfiguracji", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("przywracanie konfiguracji z kopii", nil)

	// Parsowanie wyjścia CLI.
	accounts := parseAccounts(`[{"name":"Jakub","uuid":"abc","selected":true}]`)
	if len(accounts) != 1 || !accounts[0].Selected {
		err = fmt.Errorf("konta: %+v", accounts)
		_ = step("parsowanie kont CLI", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("parsowanie kont CLI (bez tokenów)", nil)
	versions := parseVersions("nightly-2026-12-16-abcdef1\nv0.2.110\n")
	if len(versions) != 2 {
		err = fmt.Errorf("wersje: %v", versions)
		_ = step("parsowanie wersji CLI", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("parsowanie wersji CLI", nil)

	// Argumenty GRAJ i walidacja adresu instalatora.
	args := playArgs("Moja", "nightly-2026-12-16-abcdef1", "", "example.org", "", "")
	if strings.Join(args, " ") != "play --instance Moja --version nightly-2026-12-16-abcdef1 --server example.org" {
		err = fmt.Errorf("play args: %v", args)
		_ = step("argumenty uruchomienia gry", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("argumenty uruchomienia gry", nil)
	if err := validateInstallerURL("https://evil.example/horizon-launcher-setup.exe"); err == nil {
		err = fmt.Errorf("obcy host powinien być odrzucony")
		_ = step("walidacja źródła instalatora", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("walidacja źródła instalatora (tylko oficjalne hosty)", nil)

	// Rdzeń modów nadal działa (analiza + konwersja z cache).
	jarPath := filepath.Join(dir, "testmod.jar")
	meta := `{"schemaVersion":1,"id":"testmod","version":"1.0.0","name":"Test Mod","license":"MIT"}`
	_ = writeSyntheticZip(jarPath, map[string][]byte{
		"fabric.mod.json":             []byte(meta),
		"assets/testmod/lang/pl.json": []byte(`{}`),
		"data/testmod/recipes/x.json": []byte(`{"type":"minecraft:crafting_shaped"}`),
	})
	outcome := installFile(instPath, jarPath,
		func(title, body string) bool { return true }, false, "", nil)
	if outcome.Status != "zainstalowano" {
		err = fmt.Errorf("instalacja moda: %+v", outcome)
		_ = step("instalacja moda z konwersją", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("instalacja moda z konwersją i cache", nil)

	// Regresja 1.2.1: etykieta GUI „Horizon (główna)” nigdy nie trafia do CLI.
	mainInst := InstanceCandidate{Path: horizonHome, Name: fakeMainInstanceName, IsMain: true}
	cliInst := parseCLIInstances(`[{"name":"Horizon","selected":true}]`)
	reconciled := reconcileInstances([]InstanceCandidate{mainInst}, cliInst)
	if len(reconciled) != 1 || reconciled[0].CLIArgName() != "Horizon" ||
		strings.Contains(strings.Join(playArgs(reconciled[0].CLIArgName(), "", "", "", "", ""), " "),
			fakeMainInstanceName) {
		err = fmt.Errorf("instancja główna: %+v", reconciled)
		_ = step("instancja główna używa nazwy CLI Horizon", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("instancja główna używa nazwy CLI Horizon (nie etykiety GUI)", nil)
	gate := refreshGate{ttl: 30 * time.Second}
	now := time.Unix(1000, 0)
	if !gate.begin(now, true, false) || gate.begin(now, true, true) || gate.calls != 1 {
		err = fmt.Errorf("refresh gate: %+v", gate)
		_ = step("łączenie powtórnych odświeżeń (cache/debounce)", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("łączenie powtórnych odświeżeń (cache/debounce)", nil)

	// Wbudowany zoom: instalacja, włączenie, idempotencja, logika scrolla.
	zst, zerr := installBuiltinZoom(instPath, defaultZoomMax)
	if zerr != nil || !zst.Installed || !zst.Enabled || !zst.UpToDate {
		err = fmt.Errorf("wbudowany zoom: %+v %v", zst, zerr)
		_ = step("instalacja wbudowanego zoomu", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("instalacja i włączenie wbudowanego zoomu bez limitu (C + kółko)", nil)
	// Zoom bez limitu: tysiące kroków, każdy przybliża bardziej,
	// bez inf/NaN, a odkręcanie wraca z bardzo dużych wartości.
	logZ := math.Log(builtinZoomStart)
	zoomOK := true
	for i := 0; i < 10000; i++ {
		next := zoomLogAfterScroll(logZ, 1, defaultZoomMax)
		if !(next > logZ) || math.IsInf(next, 0) || math.IsNaN(next) {
			zoomOK = false
			break
		}
		logZ = next
	}
	if f := zoomFactorFromLog(logZ); math.IsInf(f, 0) || math.IsNaN(f) || f <= 1_000_000 {
		zoomOK = false
	}
	for i := 0; i < 10000 && zoomOK; i++ {
		next := zoomLogAfterScroll(logZ, -1, defaultZoomMax)
		if !(next < logZ) {
			zoomOK = false
			break
		}
		logZ = next
	}
	if !zoomOK || math.Abs(logZ-math.Log(builtinZoomStart)) > 1e-9 {
		err = fmt.Errorf("zoom bez limitu po 10000 kroków tam i z powrotem: log=%v", logZ)
		_ = step("zoom bez limitu (10000 kroków)", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("zoom bez limitu: 10000 kroków w górę i w dół, bez ściany", nil)

	// Log diagnostyczny: zapis, maskowanie sekretów, raport, marker awarii.
	diagDir := filepath.Join(dir, "diagdata")
	dl, _ := diagInit(diagDir)
	dl.log("INFO", "autotest", "wpis testowy token=sekret-autotestu")
	dl.log("ERROR", "autotest", "błąd testowy")
	report := buildDiagnosticReport("status autotestu")
	reportPath, reportErr := saveDiagnosticReport("status autotestu")
	if reportErr != nil || !strings.Contains(report, "RAPORT DIAGNOSTYCZNY") ||
		strings.Contains(report, "sekret-autotestu") {
		err = fmt.Errorf("raport diagnostyczny: %v", reportErr)
		_ = step("log diagnostyczny i raport", err)
		dl.close(true)
		return strings.Join(lines, "\n"), err
	}
	_ = reportPath
	dl.close(false) // symulacja awarii — marker ma zostać
	dl2, prevCrash := diagInit(diagDir)
	dl2.close(true)
	if !prevCrash {
		err = fmt.Errorf("marker awarii nie został wykryty")
		_ = step("wykrywanie nieprawidłowego zamknięcia", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("log diagnostyczny, maskowanie, raport i marker awarii", nil)

	lines = append(lines, "AUTOTEST LAUNCHERA ZAKOŃCZONY POWODZENIEM")
	return strings.Join(lines, "\n"), nil
}
