// Logika aplikacji GUI: wykrywanie instancji, przepływ instalacji,
// integracja z CLI Horizona, benchmark FPS i autotest (--selftest).
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------- wykrywanie instancji ----------

type InstanceCandidate struct {
	Path        string
	Name        string // nazwa wyświetlana w GUI (może być „Horizon (główna)”)
	CLIName     string // prawdziwa nazwa znana oficjalnemu CLI
	CLIID       string // prawdziwe id znane oficjalnemu CLI (jeśli podaje)
	CLISelected bool
	CLIResolved bool // potwierdzona przez `instance list`
	IsMain      bool
	Source      string
	HasOptions  bool
}

// Label is GUI-only and intentionally path-free on the Start screen.
func (c InstanceCandidate) Label() string { return c.DisplayName() }

func looksLikeInstance(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	for _, marker := range []string{"options.txt", "horizon-mods.txt",
		"horizon-mods", "horizon-native-mods", "saves"} {
		if _, err := os.Stat(filepath.Join(path, marker)); err == nil {
			return true
		}
	}
	return false
}

type rootSpec struct {
	path   string
	source string
}

func candidateRoots(env map[string]string, home string) []rootSpec {
	var roots []rootSpec
	add := func(path, source string) {
		if path == "" {
			return
		}
		for _, r := range roots {
			if r.path == path {
				return
			}
		}
		roots = append(roots, rootSpec{path, source})
	}
	if env["HORIZON_HOME"] != "" {
		add(env["HORIZON_HOME"], "zmienna HORIZON_HOME")
	}
	if env["HORIZON_LAUNCHER_HOME"] != "" {
		add(env["HORIZON_LAUNCHER_HOME"], "zmienna HORIZON_LAUNCHER_HOME")
	}
	if appdata := env["APPDATA"]; appdata != "" {
		add(filepath.Join(appdata, "horizon"), `%APPDATA%\horizon`)
		add(filepath.Join(appdata, "horizon-launcher"), `%APPDATA%\horizon-launcher`)
	}
	if local := env["LOCALAPPDATA"]; local != "" {
		add(filepath.Join(local, "horizon"), `%LOCALAPPDATA%\horizon`)
	}
	if xdg := env["XDG_DATA_HOME"]; xdg != "" {
		add(filepath.Join(xdg, "horizon"), "XDG_DATA_HOME/horizon")
		add(filepath.Join(xdg, "horizon-launcher"), "XDG_DATA_HOME/horizon-launcher")
	}
	if home != "" {
		add(filepath.Join(home, ".local", "share", "horizon"), "~/.local/share/horizon")
		add(filepath.Join(home, "Library", "Application Support", "horizon"),
			"~/Library/Application Support/horizon")
	}
	return roots
}

func namesFromInstancesJSON(root string) map[string]string {
	names := map[string]string{}
	for _, candidate := range []string{
		filepath.Join(root, "instances.json"),
		filepath.Join(filepath.Dir(root), "horizon-launcher", "instances.json"),
	} {
		data, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		var parsed interface{}
		if json.Unmarshal(data, &parsed) != nil {
			continue
		}
		var walk func(obj interface{})
		walk = func(obj interface{}) {
			switch v := obj.(type) {
			case map[string]interface{}:
				name, _ := v["name"].(string)
				for _, key := range []string{"path", "dir", "folder", "game_dir", "gameDir"} {
					if value, ok := v[key].(string); ok && name != "" {
						names[value] = name
					}
				}
				for _, child := range v {
					walk(child)
				}
			case []interface{}:
				for _, child := range v {
					walk(child)
				}
			}
		}
		walk(parsed)
	}
	return names
}

func discoverInstances(env map[string]string, home string) []InstanceCandidate {
	found := map[string]InstanceCandidate{}
	for _, root := range candidateRoots(env, home) {
		info, err := os.Stat(root.path)
		if err != nil || !info.IsDir() {
			continue
		}
		names := namesFromInstancesJSON(root.path)
		register := func(path, defaultName, cliName, source string, isMain bool) {
			key := path
			if resolved, err := filepath.EvalSymlinks(path); err == nil {
				key = resolved
			}
			if _, exists := found[key]; exists {
				return
			}
			name := names[path]
			if name == "" {
				name = defaultName
			}
			if cliName == "" {
				cliName = sanitizeCLIInstanceName(name)
			}
			_, optionsErr := os.Stat(filepath.Join(path, "options.txt"))
			found[key] = InstanceCandidate{Path: path, Name: name, CLIName: cliName,
				IsMain: isMain, Source: source, HasOptions: optionsErr == nil}
		}
		if looksLikeInstance(root.path) {
			register(root.path, fakeMainInstanceName, "Horizon", root.source, true)
		}
		instancesDir := filepath.Join(root.path, "instances")
		children, _ := os.ReadDir(instancesDir)
		sort.Slice(children, func(i, j int) bool {
			return children[i].Name() < children[j].Name()
		})
		for _, child := range children {
			if !child.IsDir() {
				continue
			}
			childPath := filepath.Join(instancesDir, child.Name())
			if looksLikeInstance(childPath) {
				register(childPath, child.Name(), child.Name(), root.source+`\instances`, false)
				continue
			}
			subs, _ := os.ReadDir(childPath)
			for _, sub := range subs {
				if sub.IsDir() && looksLikeInstance(filepath.Join(childPath, sub.Name())) {
					register(filepath.Join(childPath, sub.Name()), child.Name(), child.Name(),
						root.source+`\instances`, false)
				}
			}
		}
	}
	var result []InstanceCandidate
	for _, c := range found {
		result = append(result, c)
	}
	sort.Slice(result, func(i, j int) bool {
		iMain := result[i].IsMain
		jMain := result[j].IsMain
		if iMain != jMain {
			return iMain
		}
		return strings.ToLower(result[i].Name) < strings.ToLower(result[j].Name)
	})
	return result
}

// validateInstance: status ok | ostrzezenie | blad + polski komunikat.
func validateInstance(path string) (string, string) {
	info, err := os.Stat(path)
	if err != nil {
		return "blad", "Folder nie istnieje: " + path
	}
	if !info.IsDir() {
		return "blad", "To nie jest folder: " + path
	}
	if _, err := os.Stat(filepath.Join(path, "options.txt")); err == nil {
		return "ok", "Wygląda na folder instancji Horizona (jest options.txt)."
	}
	if looksLikeInstance(path) {
		return "ok", "Wygląda na folder instancji Horizona (są foldery modów/zapisów, brak options.txt)."
	}
	return "ostrzezenie", "W tym folderze nie ma options.txt ani folderów Horizona. " +
		"Czy na pewno to folder instancji? Mody i ustawienia zapiszą się właśnie tutaj."
}

// ---------- analiza pliku dla GUI ----------

type FileAnalysis struct {
	Path               string
	Kind               string // jar | mrpack | hmod
	Verdict            string
	VerdictLabel       string
	Title              string
	ReportText         string
	Installable        bool
	NeedsNativeConfirm bool
	Jar                *JarReport
	Hmod               *HmodReport
	Mrpack             *MrpackReport
}

func analyzeFile(path string) (*FileAnalysis, error) {
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return nil, fmt.Errorf("Nie ma takiego pliku: %s", path)
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jar":
		rep, err := analyzeJar(path)
		if err != nil {
			return nil, err
		}
		return &FileAnalysis{Path: path, Kind: "jar", Verdict: rep.Verdict,
			VerdictLabel: verdictPL[rep.Verdict],
			Title:        fmt.Sprintf("%s (%s)", rep.Name, firstNonEmpty(rep.Loader, "loader nieznany")),
			ReportText:   formatJarReport(rep),
			Installable: (rep.Verdict == "dziala" || rep.Verdict == "czesciowo") &&
				rep.ContentFiles > 0,
			Jar: rep}, nil
	case ".hmod":
		rep, err := analyzeHmod(path)
		if err != nil {
			return nil, err
		}
		return &FileAnalysis{Path: path, Kind: "hmod", Verdict: rep.Verdict,
			VerdictLabel:       verdictPL[rep.Verdict],
			Title:              fmt.Sprintf("%s (mod Horizona: %s)", rep.Name, rep.Kind),
			ReportText:         formatHmodReport(rep),
			Installable:        rep.Verdict != "odrzucony",
			NeedsNativeConfirm: rep.Kind == "native",
			Hmod:               rep}, nil
	case ".mrpack":
		rep, err := analyzeMrpack(path)
		if err != nil {
			return nil, err
		}
		return &FileAnalysis{Path: path, Kind: "mrpack", Verdict: "mrpack",
			VerdictLabel: verdictPL["mrpack"],
			Title: fmt.Sprintf("%s (modpack)",
				firstNonEmpty(rep.Name, strings.TrimSuffix(filepath.Base(path), ".mrpack"))),
			ReportText:  formatMrpackReport(rep),
			Installable: len(rep.SecurityErrors) == 0,
			Mrpack:      rep}, nil
	default:
		return nil, fmt.Errorf("Nieobsługiwany plik %s. Wybierz .jar, .mrpack albo .hmod.",
			filepath.Base(path))
	}
}

// ---------- oficjalny CLI Horizona ----------

func findHorizonCLI(env map[string]string,
	lookPath func(string) (string, error)) string {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	for _, name := range []string{"horizon-launcher.exe", "horizon-launcher"} {
		if found, err := lookPath(name); err == nil && found != "" {
			return found
		}
	}
	var candidates []string
	if local := env["LOCALAPPDATA"]; local != "" {
		candidates = append(candidates,
			filepath.Join(local, "Programs", "Horizon Launcher", "horizon-launcher.exe"),
			filepath.Join(local, "Programs", "Horizon", "horizon-launcher.exe"))
	}
	if appdata := env["APPDATA"]; appdata != "" {
		candidates = append(candidates,
			filepath.Join(appdata, "horizon-launcher", "horizon-launcher.exe"))
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

type cliRunner func(name string, args ...string) (string, error)

// defaultCLIRunner ma limit czasu i limituje wyjście — wcześniej wiszące
// polecenie CLI blokowało operację bez śladu w logu.
func defaultCLIRunner(name string, args ...string) (string, error) {
	diagInfo("cli", "start (pomocnicze): %s %s", filepath.Base(name), strings.Join(args, " "))
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	stdout, stderr := configureCLICommand(cmd)
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("polecenie przekroczyło limit czasu (5m): %s", strings.Join(args, " "))
	}
	diagTimed("cli:"+strings.Join(args, " "), started, err)
	return combineCLIOutput(stdout.String(), stderr.String()), err
}

// ---------- instalacja jednym przyciskiem ----------

type InstallOutcome struct {
	Status  string // zainstalowano | anulowano | niepotrzebny | blad | wymaga_launchera
	Message string
	Details string
}

type confirmFn func(title, body string) bool

func installFile(instance, path string, confirm confirmFn, force bool,
	cli string, runner cliRunner) InstallOutcome {
	if status, message := validateInstance(instance); status == "blad" {
		return InstallOutcome{"blad", message, ""}
	}
	analysis, err := analyzeFile(path)
	if err != nil {
		return InstallOutcome{"blad", err.Error(), ""}
	}
	if analysis.Verdict == "odrzucony" {
		return InstallOutcome{"blad",
			"Plik odrzucony ze względów bezpieczeństwa — nie zainstalowano.",
			analysis.ReportText}
	}
	switch analysis.Kind {
	case "jar":
		rep := analysis.Jar
		if rep.Verdict == "niepotrzebny" && !force {
			return InstallOutcome{"niepotrzebny",
				fmt.Sprintf("„%s” nie jest potrzebny w Horizonie — nie zainstalowano.", rep.Name),
				analysis.ReportText}
		}
		if rep.ContentFiles == 0 {
			return InstallOutcome{"blad",
				fmt.Sprintf("„%s” wymaga portu: nie ma danych/assetów, które da się przenieść automatycznie.", rep.Name),
				analysis.ReportText}
		}
		if rep.Verdict == "czesciowo" && confirm != nil {
			if !confirm("Mod zadziała częściowo",
				fmt.Sprintf("„%s” zadziała tylko częściowo: przeniesiemy dane i assety, ale kod Java nie wykona się w Horizonie. Zainstalować mimo to?", rep.Name)) {
				return InstallOutcome{"anulowano", "Anulowano przed instalacją.", ""}
			}
		}
		work := filepath.Join(instance, ".horizon-mody-cache")
		result, err := convertJar(path, filepath.Join(work, "converted"),
			filepath.Join(work, "cache"), force)
		if err != nil {
			return InstallOutcome{"blad", err.Error(), analysis.ReportText}
		}
		installed, err := installHmod(instance, result.HmodPath, true, false)
		if err != nil {
			return InstallOutcome{"blad", err.Error(), analysis.ReportText}
		}
		notes := append(append([]string{}, result.Notes...), installed.Reasons...)
		message := fmt.Sprintf("Zainstalowano i włączono „%s”.", rep.Name)
		if result.FromCache {
			message = fmt.Sprintf("Zainstalowano i włączono „%s” (wynik z cache konwersji).", rep.Name)
		}
		return InstallOutcome{"zainstalowano", message, strings.Join(notes, "\n")}

	case "hmod":
		rep := analysis.Hmod
		if rep.Kind == "native" {
			if confirm == nil || !confirm("Mod natywny — wymagane potwierdzenie",
				fmt.Sprintf("„%s” to mod NATYWNY. Launcher Horizona skompiluje jego kod Rust na Twoim komputerze. Nie ma piaskownicy — kod działa z Twoimi uprawnieniami, jak zwykły program. Instaluj tylko, jeśli ufasz autorowi. Zainstalować?", rep.Name)) {
				return InstallOutcome{"anulowano",
					"Anulowano: mod natywny wymaga wyraźnej zgody.", ""}
			}
		}
		installed, err := installHmod(instance, path, true, rep.Kind == "native")
		if err != nil {
			return InstallOutcome{"blad", err.Error(), analysis.ReportText}
		}
		return InstallOutcome{"zainstalowano",
			fmt.Sprintf("Zainstalowano i włączono „%s”.", rep.Name),
			strings.Join(installed.Reasons, "\n")}

	default: // mrpack — delegujemy do oficjalnego CLI Horizona
		if cli == "" {
			return InstallOutcome{"wymaga_launchera",
				"Modpack instaluje oficjalny launcher Horizona, którego nie znalazłem na tym komputerze. Zainstaluj launcher Horizona albo zaimportuj paczkę ręcznie w launcherze (Modpacks → Import). Raport powyżej pokazuje, co w paczce zadziała.",
				analysis.ReportText}
		}
		if confirm != nil && !confirm("Import modpacka przez launcher Horizona",
			"Paczka zostanie zaimportowana oficjalnym CLI Horizona ("+
				filepath.Base(cli)+" modpack import). Konwersję i raport pokrycia wykona launcher; pobieranie plików paczki może wymagać internetu. Kontynuować?") {
			return InstallOutcome{"anulowano", "Anulowano import modpacka.", ""}
		}
		if runner == nil {
			runner = defaultCLIRunner
		}
		output, err := runner(cli, "modpack", "import", path)
		if err != nil {
			return InstallOutcome{"blad",
				"Launcher Horizona nie zaimportował paczki. Szczegóły poniżej.",
				strings.TrimSpace(output + "\n" + err.Error())}
		}
		return InstallOutcome{"zainstalowano",
			"Modpack zaimportowany przez launcher Horizona. Otwórz launcher, aby zobaczyć raport pokrycia i ewentualnie dokończyć port (Modpacks → Port).",
			strings.TrimSpace(output)}
	}
}

func toggleMod(instance, modID string, enabled bool) (string, error) {
	if err := setModEnabled(instance, modID, enabled); err != nil {
		return "", err
	}
	verb := "Wyłączono"
	if enabled {
		verb = "Włączono"
	}
	return fmt.Sprintf("%s mod „%s”. Zmiana zadziała po ponownym uruchomieniu gry.",
		verb, modID), nil
}

func applyPresetGUI(instance, presetKey string) InstallOutcome {
	if status, message := validateInstance(instance); status == "blad" {
		return InstallOutcome{"blad", message, ""}
	}
	record, err := applyPreset(instance, presetKey)
	if err != nil {
		return InstallOutcome{"blad", err.Error(), ""}
	}
	preset, _ := presetByKey(presetKey)
	details := zoomNote
	if backup, ok := record["kopia_zapasowa"].(string); ok && backup != "" {
		details += "\nPoprzednie ustawienia: kopia w " + backup
	}
	return InstallOutcome{"zainstalowano",
		fmt.Sprintf("Zastosowano preset „%s”: render %d chunków, LOD %d chunków, wbudowany zoom bez limitu (C + kółko). Uruchom grę ponownie, aby zobaczyć efekt.",
			preset.Label, preset.RenderDistance, preset.LodDistance),
		details}
}

// ---------- benchmark FPS ----------

var benchmarkConfigs = map[string]string{
	"A": "Czysty Horizon (baseline)",
	"B": "Horizon + warstwa modów",
	"C": "Horizon + preset maksymalny (LOD 1024)",
	"D": "Czysty Horizon, LOD wyłączony",
}

var benchmarkCSVFields = []string{
	"data", "konfiguracja", "scena", "powtorzenie", "fps_srednie",
	"fps_1_low", "fps_01_low", "start_s", "ladowanie_swiata_s", "ram_gb",
	"wersja_horizona", "cpu", "gpu", "ram_calkowity_gb", "rozdzielczosc",
	"render_distance", "lod_distance", "mody", "uwagi",
}

type BenchmarkEntry struct {
	Data             string   `json:"data"`
	Konfiguracja     string   `json:"konfiguracja"`
	Scena            string   `json:"scena"`
	Powtorzenie      int      `json:"powtorzenie"`
	FpsSrednie       *float64 `json:"fps_srednie"`
	Fps1Low          *float64 `json:"fps_1_low"`
	Fps01Low         *float64 `json:"fps_01_low"`
	StartS           *float64 `json:"start_s"`
	LadowanieSwiataS *float64 `json:"ladowanie_swiata_s"`
	RamGB            *float64 `json:"ram_gb"`
	WersjaHorizona   string   `json:"wersja_horizona"`
	CPU              string   `json:"cpu"`
	GPU              string   `json:"gpu"`
	RamCalkowityGB   *float64 `json:"ram_calkowity_gb"`
	Rozdzielczosc    string   `json:"rozdzielczosc"`
	RenderDistance   *int     `json:"render_distance"`
	LodDistance      *int     `json:"lod_distance"`
	Mody             string   `json:"mody"`
	Uwagi            string   `json:"uwagi"`
}

func (e *BenchmarkEntry) validate() error {
	if _, ok := benchmarkConfigs[e.Konfiguracja]; !ok {
		return fmt.Errorf("Konfiguracja musi być jedną z: A, B, C, D (otrzymano %q).",
			e.Konfiguracja)
	}
	if strings.TrimSpace(e.Scena) == "" {
		return fmt.Errorf("Podaj nazwę sceny (np. wioska).")
	}
	if e.Powtorzenie < 1 {
		return fmt.Errorf("Numer powtórzenia musi być >= 1.")
	}
	for name, value := range map[string]*float64{
		"fps_srednie": e.FpsSrednie, "fps_1_low": e.Fps1Low,
		"fps_01_low": e.Fps01Low, "start_s": e.StartS,
		"ladowanie_swiata_s": e.LadowanieSwiataS, "ram_gb": e.RamGB,
	} {
		if value != nil && *value < 0 {
			return fmt.Errorf("Wartość %s nie może być ujemna.", name)
		}
	}
	if e.FpsSrednie != nil && *e.FpsSrednie == 0 {
		return fmt.Errorf("FPS średnie musi być większe od 0.")
	}
	if e.Fps1Low != nil && e.FpsSrednie != nil && *e.Fps1Low > *e.FpsSrednie {
		return fmt.Errorf("1%% low nie może być wyższe od FPS średniego — sprawdź liczby.")
	}
	if e.Scena != "start" && e.FpsSrednie == nil {
		return fmt.Errorf("Dla sceny innej niż „start” podaj FPS średnie.")
	}
	if e.Scena == "start" && e.StartS == nil && e.LadowanieSwiataS == nil {
		return fmt.Errorf("Dla sceny „start” podaj czas startu albo ładowania świata.")
	}
	return nil
}

func formatFloatPtr(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

func formatIntPtr(v *int) string {
	if v == nil {
		return ""
	}
	return strconv.Itoa(*v)
}

func (e *BenchmarkEntry) csvRow() []string {
	return []string{e.Data, e.Konfiguracja, e.Scena, strconv.Itoa(e.Powtorzenie),
		formatFloatPtr(e.FpsSrednie), formatFloatPtr(e.Fps1Low),
		formatFloatPtr(e.Fps01Low), formatFloatPtr(e.StartS),
		formatFloatPtr(e.LadowanieSwiataS), formatFloatPtr(e.RamGB),
		e.WersjaHorizona, e.CPU, e.GPU, formatFloatPtr(e.RamCalkowityGB),
		e.Rozdzielczosc, formatIntPtr(e.RenderDistance),
		formatIntPtr(e.LodDistance), e.Mody, e.Uwagi}
}

func saveBenchmarkEntry(baseDir string, entry *BenchmarkEntry) (string, string, error) {
	if entry.Data == "" {
		entry.Data = time.Now().Format("2006-01-02T15:04:05")
	}
	if err := entry.validate(); err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(baseDir, 0o755); err != nil {
		return "", "", err
	}
	csvPath := filepath.Join(baseDir, "benchmark-wyniki.csv")
	jsonPath := filepath.Join(baseDir, "benchmark-wyniki.json")

	newFile := true
	if info, err := os.Stat(csvPath); err == nil && info.Size() > 0 {
		newFile = false
	}
	f, err := os.OpenFile(csvPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return "", "", err
	}
	if newFile {
		_, _ = f.Write([]byte("\xef\xbb\xbf")) // BOM dla Excela
	}
	writer := csv.NewWriter(f)
	writer.Comma = ';'
	if newFile {
		_ = writer.Write(benchmarkCSVFields)
	}
	_ = writer.Write(entry.csvRow())
	writer.Flush()
	if err := f.Close(); err != nil {
		return "", "", err
	}

	var entries []BenchmarkEntry
	if data, err := os.ReadFile(jsonPath); err == nil && len(data) > 0 {
		if json.Unmarshal(data, &entries) != nil {
			return "", "", fmt.Errorf(
				"Plik %s istnieje, ale nie jest poprawnym JSON-em — nie nadpisuję go.", jsonPath)
		}
	}
	entries = append(entries, *entry)
	raw, _ := json.MarshalIndent(entries, "", "  ")
	if err := os.WriteFile(jsonPath, raw, 0o644); err != nil {
		return "", "", err
	}
	return csvPath, jsonPath, nil
}

func parseFormNumber(form map[string]string, key, label string) (*float64, error) {
	text := strings.TrimSpace(form[key])
	if text == "" {
		return nil, nil
	}
	value, err := strconv.ParseFloat(strings.ReplaceAll(text, ",", "."), 64)
	if err != nil {
		return nil, fmt.Errorf("„%s” musi być liczbą (otrzymano %q).", label, text)
	}
	return &value, nil
}

func benchmarkEntryFromForm(form map[string]string) (*BenchmarkEntry, error) {
	entry := &BenchmarkEntry{Powtorzenie: 1}
	config := strings.ToUpper(strings.TrimSpace(form["konfiguracja"]))
	if len(config) > 1 {
		config = config[:1]
	}
	if config == "" {
		config = "A"
	}
	entry.Konfiguracja = config
	entry.Scena = strings.TrimSpace(form["scena"])
	var err error
	if entry.FpsSrednie, err = parseFormNumber(form, "fps_srednie", "FPS średnie"); err != nil {
		return nil, err
	}
	if entry.Fps1Low, err = parseFormNumber(form, "fps_1_low", "FPS 1% low"); err != nil {
		return nil, err
	}
	if entry.Fps01Low, err = parseFormNumber(form, "fps_01_low", "FPS 0,1% low"); err != nil {
		return nil, err
	}
	if entry.StartS, err = parseFormNumber(form, "start_s", "Czas startu (s)"); err != nil {
		return nil, err
	}
	if entry.LadowanieSwiataS, err = parseFormNumber(form, "ladowanie_swiata_s", "Ładowanie świata (s)"); err != nil {
		return nil, err
	}
	if entry.RamGB, err = parseFormNumber(form, "ram_gb", "RAM gry (GB)"); err != nil {
		return nil, err
	}
	if entry.RamCalkowityGB, err = parseFormNumber(form, "ram_calkowity_gb", "RAM komputera (GB)"); err != nil {
		return nil, err
	}
	if repeat, err := parseFormNumber(form, "powtorzenie", "Powtórzenie"); err != nil {
		return nil, err
	} else if repeat != nil {
		entry.Powtorzenie = int(*repeat)
	}
	if rd, err := parseFormNumber(form, "render_distance", "Render distance"); err != nil {
		return nil, err
	} else if rd != nil {
		v := int(*rd)
		entry.RenderDistance = &v
	}
	if lod, err := parseFormNumber(form, "lod_distance", "LOD distance"); err != nil {
		return nil, err
	} else if lod != nil {
		v := int(*lod)
		entry.LodDistance = &v
	}
	entry.WersjaHorizona = strings.TrimSpace(form["wersja_horizona"])
	entry.CPU = strings.TrimSpace(form["cpu"])
	entry.GPU = strings.TrimSpace(form["gpu"])
	entry.Rozdzielczosc = strings.TrimSpace(form["rozdzielczosc"])
	entry.Mody = strings.TrimSpace(form["mody"])
	entry.Uwagi = strings.TrimSpace(form["uwagi"])
	if err := entry.validate(); err != nil {
		return nil, err
	}
	return entry, nil
}

// ---------- autotest (weryfikacja .exe, np. pod Wine) ----------

func writeSyntheticZip(path string, files map[string][]byte) error {
	var names []string
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		if _, err := w.Write(files[name]); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// runSelfTest wykonuje pełny przepływ na syntetycznych danych w folderze
// tymczasowym i zwraca raport. Używane przez `horizon-mody.exe --selftest`.
func runSelfTest() (string, error) {
	var lines []string
	step := func(name string, err error) error {
		if err != nil {
			lines = append(lines, "BŁĄD: "+name+": "+err.Error())
			return err
		}
		lines = append(lines, "OK: "+name)
		return nil
	}
	dir, err := os.MkdirTemp("", "horizon-mody-selftest-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	lines = append(lines, "Autotest Mody do Horizona "+toolVersion)

	instance := filepath.Join(dir, "instance")
	if err := os.MkdirAll(instance, 0o755); err != nil {
		return strings.Join(lines, "\n"), err
	}
	_ = os.WriteFile(filepath.Join(instance, "options.txt"),
		[]byte("renderDistance:12\nfov:0.5\n"), 0o644)

	jarPath := filepath.Join(dir, "testmod.jar")
	meta := `{"schemaVersion":1,"id":"testmod","version":"1.2.3","name":"Test Mod",` +
		`"entrypoints":{"main":["com.example.TestMod"]},"license":"MIT"}`
	if err := step("utworzenie syntetycznego .jar", writeSyntheticZip(jarPath,
		map[string][]byte{
			"fabric.mod.json":                []byte(meta),
			"com/example/TestMod.class":      {0xca, 0xfe, 0xba, 0xbe},
			"assets/testmod/lang/pl_pl.json": []byte(`{"block.testmod.x":"X"}`),
			"data/testmod/recipes/x.json":    []byte(`{"type":"minecraft:crafting_shaped"}`),
		})); err != nil {
		return strings.Join(lines, "\n"), err
	}

	analysis, err := analyzeFile(jarPath)
	if err := step("analiza .jar (werdykt częściowo)", err); err != nil {
		return strings.Join(lines, "\n"), err
	}
	if analysis.Verdict != "czesciowo" {
		err = fmt.Errorf("oczekiwano czesciowo, otrzymano %s", analysis.Verdict)
		_ = step("werdykt", err)
		return strings.Join(lines, "\n"), err
	}

	outcome := installFile(instance, jarPath,
		func(title, body string) bool { return true }, false, "", nil)
	if outcome.Status != "zainstalowano" {
		err = fmt.Errorf("instalacja: %s %s", outcome.Status, outcome.Message)
		_ = step("instalacja .jar jednym przyciskiem", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("instalacja .jar jednym przyciskiem (konwersja+cache)", nil)

	mods := listInstalled(instance)
	if len(mods) != 1 || !mods[0].Wlaczony {
		err = fmt.Errorf("lista modów: %+v", mods)
		_ = step("lista zainstalowanych modów", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("lista zainstalowanych modów", nil)

	if _, err := toggleMod(instance, "testmod", false); err != nil {
		_ = step("wyłączanie moda", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("wyłączanie moda (z kopią zapasową)", nil)

	presetOutcome := applyPresetGUI(instance, "zbalansowany")
	if presetOutcome.Status != "zainstalowano" {
		err = fmt.Errorf("preset: %s", presetOutcome.Message)
		_ = step("preset zbalansowany", err)
		return strings.Join(lines, "\n"), err
	}
	graphics, _ := os.ReadFile(filepath.Join(instance, "horizon-graphics.txt"))
	if !strings.Contains(string(graphics), "lodDistance:256") {
		err = fmt.Errorf("brak lodDistance:256 w horizon-graphics.txt")
		_ = step("preset zapisuje LOD", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("preset zbalansowany (render 12, LOD 256)", nil)

	// Mod natywny bez zgody musi zostać anulowany.
	nativePath := filepath.Join(dir, "natywny.hmod")
	_ = writeSyntheticZip(nativePath, map[string][]byte{
		"horizon-mod.toml": []byte("id = \"natywny\"\nname = \"Natywny\"\n" +
			"version = \"0.1.0\"\napi = \"0.2\"\n[native]\nminecraft = \"26.3\"\n"),
		"Cargo.toml": []byte("[package]\nname=\"natywny\"\nversion=\"0.1.0\"\n"),
		"src/lib.rs": []byte("// test\n"),
	})
	nativeOutcome := installFile(instance, nativePath,
		func(title, body string) bool { return false }, false, "", nil)
	if nativeOutcome.Status != "anulowano" {
		err = fmt.Errorf("mod natywny bez zgody: %s", nativeOutcome.Status)
		_ = step("mod natywny wymaga potwierdzenia", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("mod natywny wymaga osobnego potwierdzenia", nil)

	fps := 240.0
	low := 180.0
	if _, _, err := saveBenchmarkEntry(dir, &BenchmarkEntry{
		Konfiguracja: "A", Scena: "wioska", Powtorzenie: 1,
		FpsSrednie: &fps, Fps1Low: &low}); err != nil {
		_ = step("zapis benchmarku CSV/JSON", err)
		return strings.Join(lines, "\n"), err
	}
	_ = step("zapis benchmarku CSV/JSON", nil)

	lines = append(lines, "AUTOTEST ZAKOŃCZONY POWODZENIEM")
	return strings.Join(lines, "\n"), nil
}
