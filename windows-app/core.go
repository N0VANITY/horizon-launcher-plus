// Rdzeń aplikacji „Mody do Horizona” (etap 2) — logika niezależna od GUI.
//
// Ta sama logika co w horizon_mods.py + gui_logic.py: analiza .jar/.mrpack/
// .hmod z polskim raportem zgodności, konwersja danych/assetów do .hmod
// z cache SHA-256, instalacja/włączanie/wyłączanie, presety LOD/zoom,
// kopie zapasowe konfiguracji, wykrywanie instancji i delegowanie paczek
// .mrpack do oficjalnego CLI Horizona. Tylko biblioteka standardowa Go;
// GUI Windows jest w main_windows.go (Win32 API, bez CGO).
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const toolVersion = "0.2.0"
const converterVersion = "2"
const backupDirName = ".horizon-mody-backups"

// Limity bezpieczeństwa archiwów (jak w wersji Python).
const (
	maxEntries           = 20000
	maxTotalUncompressed = 2 << 30
	maxSingleFile        = 512 << 20
	maxCompressionRatio  = 200.0
	maxMetadataBytes     = 4 << 20
)

var executableSuffixes = map[string]bool{
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".bat": true,
	".cmd": true, ".ps1": true, ".sh": true, ".com": true, ".scr": true,
	".msi": true, ".jar": true,
}

var perfModIDs = map[string]bool{
	"sodium": true, "lithium": true, "ferritecore": true,
	"immediatelyfast": true, "entityculling": true, "dynamicfps": true,
	"dynamic-fps": true, "krypton": true, "starlight": true,
	"modernfix": true, "c2me": true, "noisium": true,
	"memoryleakfix": true, "sodium-extra": true,
	"reeses-sodium-options": true, "iris": true, "optifine": true,
	"embeddium": true, "rubidium": true, "oculus": true, "chloride": true,
	"bad-optimizations": true, "moreculling": true, "fast-ip-ping": true,
	"debugify": true, "language-reload": true, "fastquit": true,
	"force-close-loading-screen": true,
}
var zoomModIDs = map[string]bool{
	"zoomify": true, "ok-zoomer": true, "okzoomer": true,
	"just-zoom": true, "wi-zoom": true,
}
var libraryModIDs = map[string]bool{
	"fabric-api": true, "fabric": true, "fabric-language-kotlin": true,
	"cloth-config": true, "cloth-config2": true, "architectury": true,
	"balm": true, "geckolib": true, "midnightlib": true,
	"yet-another-config-lib": true, "yacl": true, "collective": true,
	"supermartijn642corelib": true, "supermartijn642configlib": true,
	"puzzles-lib": true, "forge-config-api-port": true, "modmenu": true,
	"placeholder-api": true, "cardinal-components-api": true,
	"owo-lib": true, "libipn": true, "kotlinlangforge": true,
	"moonlight": true, "resourceful-lib": true, "resourceful-config": true,
	"creativecore": true, "curios": true, "trinkets": true,
}

var verdictPL = map[string]string{
	"dziala":       "DZIAŁA",
	"czesciowo":    "DZIAŁA CZĘŚCIOWO",
	"wymaga_portu": "WYMAGA PORTU",
	"niepotrzebny": "NIEPOTRZEBNY W HORIZONIE",
	"zgodny":       "ZGODNY Z HORIZONEM",
	"odrzucony":    "ODRZUCONY (bezpieczeństwo)",
	"mrpack":       "MODPACK — INSTALUJE LAUNCHER HORIZONA",
}

// ---------- pomocnicze ----------

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

var nonIDChars = regexp.MustCompile(`[^a-z0-9_]+`)

func sanitizeModID(raw string) string {
	s := nonIDChars.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), "_")
	s = strings.Trim(s, "_")
	if s == "" {
		s = "mod"
	}
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

var versionSuffixRe = regexp.MustCompile(`[-_ ]?(mc)?\d+(\.\d+)*.*$`)

func normalizeNameKey(name string) string {
	base := filepath.Base(name)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	s := versionSuffixRe.ReplaceAllString(strings.ToLower(stem), "")
	return strings.Trim(s, "-_ ")
}

func knownCategory(modID, filename string) string {
	candidates := map[string]bool{}
	if modID != "" {
		candidates[strings.ToLower(modID)] = true
		candidates[strings.ReplaceAll(strings.ToLower(modID), "_", "-")] = true
	}
	key := normalizeNameKey(filename)
	candidates[key] = true
	candidates[strings.ReplaceAll(key, "_", "-")] = true
	for c := range candidates {
		if perfModIDs[c] {
			return "perf"
		}
	}
	for c := range candidates {
		if zoomModIDs[c] {
			return "zoom"
		}
	}
	for c := range candidates {
		if libraryModIDs[c] {
			return "library"
		}
	}
	return ""
}

func pliki(n int) string {
	if n == 1 {
		return "plik"
	}
	if n%10 >= 2 && n%10 <= 4 && !(n%100 >= 12 && n%100 <= 14) {
		return "pliki"
	}
	return "plików"
}

func klasy(n int) string {
	if n == 1 {
		return "klasa"
	}
	if n%10 >= 2 && n%10 <= 4 && !(n%100 >= 12 && n%100 <= 14) {
		return "klasy"
	}
	return "klas"
}

// ---------- walidacja archiwum ----------

type archiveCheck struct {
	errors   []string
	warnings []string
	entries  []*zip.File
}

func entryPathProblem(name string) string {
	if name == "" {
		return "pusta nazwa wpisu"
	}
	if strings.Contains(name, "\\") {
		return fmt.Sprintf("backslash w ścieżce wpisu: %q", name)
	}
	if strings.Contains(name, ":") {
		return fmt.Sprintf("dwukropek w ścieżce wpisu: %q", name)
	}
	parts := strings.Split(name, "/")
	if strings.HasPrefix(name, "/") {
		return fmt.Sprintf("ścieżka bezwzględna: %q", name)
	}
	for _, p := range parts {
		if p == ".." {
			return fmt.Sprintf("path traversal (..): %q", name)
		}
	}
	for i, p := range parts {
		if p == "" && i < len(parts)-1 {
			return fmt.Sprintf("pusty segment ścieżki: %q", name)
		}
	}
	reserved := map[string]bool{"con": true, "prn": true, "aux": true, "nul": true}
	for i := 1; i <= 9; i++ {
		reserved[fmt.Sprintf("com%d", i)] = true
		reserved[fmt.Sprintf("lpt%d", i)] = true
	}
	for _, part := range parts {
		if part == "." || part == ".." || part == "" {
			continue
		}
		if (strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ")) &&
			strings.Trim(part, ". ") != "" {
			return fmt.Sprintf("segment kończy się kropką/spacją (Windows): %q", name)
		}
		base := strings.ToLower(strings.Split(part, ".")[0])
		if reserved[base] {
			return fmt.Sprintf("nazwa zarezerwowana w Windows: %q", name)
		}
		for _, c := range part {
			if c < 32 {
				return fmt.Sprintf("znak sterujący w ścieżce: %q", name)
			}
		}
	}
	return ""
}

func checkArchive(zr *zip.Reader) archiveCheck {
	chk := archiveCheck{entries: zr.File}
	if len(zr.File) > maxEntries {
		chk.errors = append(chk.errors, fmt.Sprintf(
			"za dużo wpisów w archiwum: %d (limit %d)", len(zr.File), maxEntries))
	}
	seen := map[string]int{}
	folded := map[string]string{}
	var total uint64
	for _, info := range zr.File {
		name := info.Name
		seen[name]++
		if problem := entryPathProblem(name); problem != "" {
			chk.errors = append(chk.errors, problem)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			chk.errors = append(chk.errors, fmt.Sprintf("wpis jest symlinkiem: %q", name))
		}
		if info.Flags&0x1 != 0 {
			chk.errors = append(chk.errors, fmt.Sprintf("wpis zaszyfrowany (nieobsługiwany): %q", name))
		}
		if info.Method != zip.Store && info.Method != zip.Deflate {
			chk.errors = append(chk.errors, fmt.Sprintf(
				"nieobsługiwana metoda kompresji wpisu %q (Horizon czyta tylko Stored/Deflate)", name))
		}
		if info.UncompressedSize64 > maxSingleFile {
			chk.errors = append(chk.errors, fmt.Sprintf(
				"plik %q ma %d B po rozpakowaniu (limit %d B)",
				name, info.UncompressedSize64, maxSingleFile))
		}
		total += info.UncompressedSize64
		if info.CompressedSize64 > 0 && info.UncompressedSize64 > 1024*1024 {
			ratio := float64(info.UncompressedSize64) / float64(info.CompressedSize64)
			if ratio > maxCompressionRatio {
				chk.errors = append(chk.errors, fmt.Sprintf(
					"podejrzany współczynnik kompresji %.0f:1 dla %q (możliwa zip-bomba)",
					ratio, name))
			}
		}
		if executableSuffixes[strings.ToLower(filepath.Ext(name))] &&
			!strings.HasSuffix(name, "/") {
			chk.warnings = append(chk.warnings, fmt.Sprintf(
				"plik wykonywalny/kod w archiwum: %s — nie zostanie przeniesiony do .hmod", name))
		}
		key := strings.ToLower(name)
		if prev, ok := folded[key]; ok && prev != name {
			chk.errors = append(chk.errors, fmt.Sprintf(
				"wpisy różniące się tylko wielkością liter: %q i %q (kolizja na Windows)",
				prev, name))
		}
		if _, ok := folded[key]; !ok {
			folded[key] = name
		}
	}
	if total > maxTotalUncompressed {
		chk.errors = append(chk.errors, fmt.Sprintf(
			"archiwum po rozpakowaniu ma %d B (limit %d B)", total, maxTotalUncompressed))
	}
	var dups []string
	for n, c := range seen {
		if c > 1 {
			dups = append(dups, n)
		}
	}
	if len(dups) > 0 {
		sort.Strings(dups)
		if len(dups) > 5 {
			dups = dups[:5]
		}
		chk.errors = append(chk.errors, fmt.Sprintf(
			"zduplikowane wpisy w archiwum: %s (Horizon odrzuca pakiet z powtórzoną ścieżką)",
			strings.Join(dups, ", ")))
	}
	return chk
}

func openZip(path string) (*zip.ReadCloser, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("Nie ma takiego pliku: %s", path)
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("%s nie jest poprawnym archiwum ZIP (jar/mrpack/hmod to zipy).",
			filepath.Base(path))
	}
	return zr, nil
}

func readEntry(zr *zip.Reader, name string, limit int64) []byte {
	for _, f := range zr.File {
		if f.Name == name {
			if int64(f.UncompressedSize64) > limit {
				return nil
			}
			rc, err := f.Open()
			if err != nil {
				return nil
			}
			defer rc.Close()
			data, err := io.ReadAll(io.LimitReader(rc, limit+1))
			if err != nil || int64(len(data)) > limit {
				return nil
			}
			return data
		}
	}
	return nil
}

func entryNames(zr *zip.Reader) []string {
	var names []string
	for _, f := range zr.File {
		if !strings.HasSuffix(f.Name, "/") {
			names = append(names, f.Name)
		}
	}
	return names
}

func hasEntry(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}

// ---------- analiza .jar ----------

type NestedJar struct {
	Plik        string
	ID          string
	Nazwa       string
	KodKlas     int
	TrescPlikow int
}

type JarReport struct {
	Path              string
	SHA256            string
	Verdict           string
	ModID             string
	Name              string
	Version           string
	Description       string
	Authors           []string
	License           string
	Loader            string
	Reasons           []string
	Warnings          []string
	SecurityErrors    []string
	ContentFiles      int
	CodeFiles         int
	MixinConfigs      []string
	Entrypoints       []string
	DataCategories    map[string]int
	AssetsCategories  map[string]int
	Namespaces        []string
	IconEntry         string
	NestedJars        []NestedJar
	CustomRecipeTypes []string
	CustomLootTypes   []string
}

func jsonString(m map[string]interface{}, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func parseFabric(zr *zip.Reader, rep *JarReport) {
	raw := readEntry(zr, "fabric.mod.json", maxMetadataBytes)
	loader := "fabric"
	if raw == nil {
		raw = readEntry(zr, "quilt.mod.json", maxMetadataBytes)
		loader = "quilt"
	}
	if raw == nil {
		return
	}
	rep.Loader = loader
	var meta map[string]interface{}
	if err := json.Unmarshal(raw, &meta); err != nil {
		rep.Warnings = append(rep.Warnings, "fabric.mod.json nie jest poprawnym JSON-em.")
		return
	}
	if q, ok := meta["quilt_loader"].(map[string]interface{}); ok {
		meta = q
	}
	rep.ModID = jsonString(meta, "id")
	rep.Name = jsonString(meta, "name")
	if rep.Name == "" {
		rep.Name = rep.ModID
	}
	if v, ok := meta["version"]; ok {
		rep.Version = fmt.Sprint(v)
	}
	rep.Description = jsonString(meta, "description")
	if authors, ok := meta["authors"].([]interface{}); ok {
		for _, a := range authors {
			if s, ok := a.(string); ok {
				rep.Authors = append(rep.Authors, s)
			} else if m, ok := a.(map[string]interface{}); ok {
				rep.Authors = append(rep.Authors, jsonString(m, "name"))
			}
		}
	}
	switch lic := meta["license"].(type) {
	case string:
		rep.License = lic
	case []interface{}:
		var parts []string
		for _, l := range lic {
			parts = append(parts, fmt.Sprint(l))
		}
		rep.License = strings.Join(parts, ", ")
	}
	rep.IconEntry = jsonString(meta, "icon")
	if eps, ok := meta["entrypoints"].(map[string]interface{}); ok {
		for kind, targets := range eps {
			if arr, ok := targets.([]interface{}); ok && len(arr) > 0 {
				rep.Entrypoints = append(rep.Entrypoints, kind)
			}
		}
		sort.Strings(rep.Entrypoints)
	}
	if mixins, ok := meta["mixins"].([]interface{}); ok {
		for _, m := range mixins {
			if s, ok := m.(string); ok {
				rep.MixinConfigs = append(rep.MixinConfigs, s)
			} else if mm, ok := m.(map[string]interface{}); ok {
				rep.MixinConfigs = append(rep.MixinConfigs, jsonString(mm, "config"))
			}
		}
	}
}

// Minimalny parser TOML: klucze tekstowe w sekcji głównej i [[mods]].
func tomlStringValues(text string) (root map[string]string, mods map[string]string, sections map[string]bool) {
	root = map[string]string{}
	mods = map[string]string{}
	sections = map[string]bool{}
	current := root
	kv := regexp.MustCompile(`^([A-Za-z0-9_-]+)\s*=\s*"([^"]*)"`)
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			sections[trimmed] = true
			if trimmed == "[[mods]]" {
				current = mods
			} else {
				current = map[string]string{}
			}
			continue
		}
		if m := kv.FindStringSubmatch(trimmed); m != nil {
			if _, exists := current[m[1]]; !exists {
				current[m[1]] = m[2]
			}
		}
	}
	return root, mods, sections
}

func parseForgeToml(zr *zip.Reader, rep *JarReport) {
	for _, cand := range []struct{ file, loader string }{
		{"META-INF/neoforge.mods.toml", "neoforge"},
		{"META-INF/mods.toml", "forge"},
	} {
		raw := readEntry(zr, cand.file, maxMetadataBytes)
		if raw == nil {
			continue
		}
		rep.Loader = cand.loader
		root, mods, _ := tomlStringValues(string(raw))
		rep.ModID = mods["modId"]
		rep.Name = mods["displayName"]
		if rep.Name == "" {
			rep.Name = rep.ModID
		}
		rep.Version = mods["version"]
		rep.Description = mods["description"]
		if mods["authors"] != "" {
			rep.Authors = []string{mods["authors"]}
		}
		rep.License = root["license"]
		return
	}
}

func collectTypeValues(obj interface{}, out map[string]bool, depth int) {
	if depth > 12 {
		return
	}
	switch v := obj.(type) {
	case map[string]interface{}:
		if t, ok := v["type"].(string); ok && strings.Contains(t, ":") {
			out[t] = true
		}
		for _, child := range v {
			collectTypeValues(child, out, depth+1)
		}
	case []interface{}:
		for _, child := range v {
			collectTypeValues(child, out, depth+1)
		}
	}
}

func scanCustomTypes(zr *zip.Reader, names []string, rep *JarReport) {
	recipeTypes := map[string]bool{}
	lootTypes := map[string]bool{}
	scanned := 0
	for _, name := range names {
		parts := strings.Split(name, "/")
		if len(parts) < 4 || parts[0] != "data" || !strings.HasSuffix(name, ".json") {
			continue
		}
		category := parts[2]
		if category != "recipes" && category != "recipe" &&
			category != "loot_tables" && category != "loot_table" {
			continue
		}
		if scanned >= 3000 {
			rep.Warnings = append(rep.Warnings,
				"Pominięto część plików receptur/lootu przy skanie typów (limit 3000 plików) — raport może nie wykryć wszystkich.")
			break
		}
		raw := readEntry(zr, name, 1024*1024)
		if raw == nil {
			continue
		}
		scanned++
		var data interface{}
		if err := json.Unmarshal(raw, &data); err != nil {
			continue
		}
		found := map[string]bool{}
		target := lootTypes
		if category == "recipes" || category == "recipe" {
			target = recipeTypes
			if m, ok := data.(map[string]interface{}); ok {
				if t, ok := m["type"].(string); ok && strings.Contains(t, ":") {
					found[t] = true
				}
			}
		} else {
			collectTypeValues(data, found, 0)
		}
		for t := range found {
			if !strings.HasPrefix(t, "minecraft:") {
				target[t] = true
			}
		}
	}
	for t := range recipeTypes {
		rep.CustomRecipeTypes = append(rep.CustomRecipeTypes, t)
	}
	for t := range lootTypes {
		rep.CustomLootTypes = append(rep.CustomLootTypes, t)
	}
	sort.Strings(rep.CustomRecipeTypes)
	sort.Strings(rep.CustomLootTypes)
}

func scanNestedJars(zr *zip.Reader, names []string, rep *JarReport) {
	var nested []string
	for _, n := range names {
		if strings.HasSuffix(strings.ToLower(n), ".jar") {
			nested = append(nested, n)
		}
	}
	for i, name := range nested {
		if i >= 50 {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf(
				"Mod zawiera %d zagnieżdżonych jarów; przeanalizowano pierwsze 50.", len(nested)))
			break
		}
		info := NestedJar{Plik: name}
		data := readEntry(zr, name, 64*1024*1024)
		if data != nil {
			if inner, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
				for _, f := range inner.File {
					if strings.HasSuffix(f.Name, ".class") {
						info.KodKlas++
					}
					parts := strings.Split(f.Name, "/")
					if len(parts) >= 3 && (parts[0] == "assets" || parts[0] == "data") {
						info.TrescPlikow++
					}
				}
				raw := readEntry(inner, "fabric.mod.json", maxMetadataBytes)
				if raw == nil {
					raw = readEntry(inner, "quilt.mod.json", maxMetadataBytes)
				}
				if raw != nil {
					var meta map[string]interface{}
					if err := json.Unmarshal(raw, &meta); err == nil {
						if q, ok := meta["quilt_loader"].(map[string]interface{}); ok {
							meta = q
						}
						info.ID = jsonString(meta, "id")
						info.Nazwa = jsonString(meta, "name")
						if info.Nazwa == "" {
							info.Nazwa = info.ID
						}
					}
				}
			} else {
				info.Nazwa = "(nie udało się odczytać)"
			}
		}
		rep.NestedJars = append(rep.NestedJars, info)
	}
}

func analyzeJar(path string) (*JarReport, error) {
	hash, err := sha256File(path)
	if err != nil {
		return nil, fmt.Errorf("Nie ma takiego pliku: %s", path)
	}
	rep := &JarReport{Path: path, SHA256: hash, Verdict: "wymaga_portu",
		DataCategories: map[string]int{}, AssetsCategories: map[string]int{}}
	zrc, err := openZip(path)
	if err != nil {
		return nil, err
	}
	defer zrc.Close()
	zr := &zrc.Reader
	chk := checkArchive(zr)
	rep.SecurityErrors = chk.errors
	rep.Warnings = append(rep.Warnings, chk.warnings...)
	names := entryNames(zr)

	parseFabric(zr, rep)
	if rep.Loader == "" {
		parseForgeToml(zr, rep)
	}
	if rep.Loader == "" && hasEntry(names, "pack.mcmeta") {
		rep.Loader = "datapack/resourcepack"
	}

	namespaces := map[string]bool{}
	for _, name := range names {
		parts := strings.Split(name, "/")
		if strings.HasSuffix(name, ".class") {
			rep.CodeFiles++
		} else if len(parts) >= 3 && (parts[0] == "assets" || parts[0] == "data") {
			rep.ContentFiles++
			namespaces[parts[1]] = true
			if parts[0] == "assets" {
				rep.AssetsCategories[parts[2]]++
			} else {
				rep.DataCategories[parts[2]]++
			}
		}
		if strings.HasSuffix(name, ".mixins.json") && !hasEntry(rep.MixinConfigs, name) {
			rep.MixinConfigs = append(rep.MixinConfigs, name)
		}
	}
	for ns := range namespaces {
		rep.Namespaces = append(rep.Namespaces, ns)
	}
	sort.Strings(rep.Namespaces)

	hasAccessWidener, hasScripts, hasNativeLibs := false, false, false
	for _, n := range names {
		if strings.HasSuffix(n, ".accesswidener") {
			hasAccessWidener = true
		}
		if strings.HasPrefix(n, "kubejs/") || strings.HasPrefix(n, "scripts/") ||
			((strings.HasSuffix(n, ".js") || strings.HasSuffix(n, ".zs")) &&
				strings.Contains(n, "kubejs")) {
			hasScripts = true
		}
		ext := strings.ToLower(filepath.Ext(n))
		if ext == ".dll" || ext == ".so" || ext == ".dylib" {
			hasNativeLibs = true
		}
	}
	hasCoremods := hasEntry(names, "META-INF/coremods.json")
	scanCustomTypes(zr, names, rep)
	scanNestedJars(zr, names, rep)

	if rep.ModID == "" {
		rep.ModID = strings.ReplaceAll(normalizeNameKey(path), "-", "_")
	}
	if rep.Name == "" {
		rep.Name = rep.ModID
	}

	if len(rep.SecurityErrors) > 0 {
		rep.Verdict = "odrzucony"
		rep.Reasons = append(rep.Reasons, "Archiwum nie przeszło walidacji bezpieczeństwa.")
		return rep, nil
	}
	switch knownCategory(rep.ModID, path) {
	case "perf":
		rep.Verdict = "niepotrzebny"
		rep.Reasons = append(rep.Reasons,
			"To mod wydajnościowy pod Javę. Horizon sam jest zamiennikiem (natywny silnik), więc ten mod nie jest potrzebny.")
		return rep, nil
	case "zoom":
		rep.Verdict = "niepotrzebny"
		rep.Reasons = append(rep.Reasons,
			"Zoom w Javie zastępuje wbudowany zoom Horizon Launcher Plus (C + kółko, bez limitu).")
		return rep, nil
	case "library":
		rep.Verdict = "niepotrzebny"
		rep.Reasons = append(rep.Reasons,
			"To biblioteka/API dla innych modów Java. Sama nie dodaje treści; mody, które jej wymagają i mają kod, potrzebują portu.")
		return rep, nil
	}

	hasCode := rep.CodeFiles > 0 || len(rep.Entrypoints) > 0
	hasMixins := len(rep.MixinConfigs) > 0 || hasAccessWidener || hasCoremods
	switch {
	case rep.ContentFiles > 0 && !hasCode && !hasMixins:
		rep.Verdict = "dziala"
		rep.Reasons = append(rep.Reasons,
			"Mod składa się wyłącznie z danych i assetów (content) — da się go przenieść do .hmod w całości.")
	case rep.ContentFiles > 0 && (hasCode || hasMixins):
		rep.Verdict = "czesciowo"
		mixinInfo := ""
		if len(rep.MixinConfigs) > 0 {
			mixinInfo = ", mixiny: " + strings.Join(first(rep.MixinConfigs, 3), ", ")
		}
		rep.Reasons = append(rep.Reasons, fmt.Sprintf(
			"Dane i assety (%d %s) da się przenieść do .hmod, ale kod Java (%d %s%s) nie wykona się w Horizonie — zachowanie bloków/przedmiotów/mobów z kodu nie zadziała bez portu.",
			rep.ContentFiles, pliki(rep.ContentFiles), rep.CodeFiles, klasy(rep.CodeFiles), mixinInfo))
	case hasCode || hasMixins:
		rep.Verdict = "wymaga_portu"
		mixinInfo := ""
		if hasMixins {
			mixinInfo = " z mixinami"
		}
		rep.Reasons = append(rep.Reasons,
			"Mod to głównie kod Java"+mixinInfo+" i nie ma treści do przeniesienia. Wymaga ręcznego portu na mod natywny Rust / WebAssembly Horizona.")
	default:
		rep.Verdict = "wymaga_portu"
		rep.Reasons = append(rep.Reasons,
			"Nie znaleziono ani treści (assets/data), ani rozpoznawalnych metadanych moda. Nie da się tego automatycznie przenieść.")
	}

	if hasScripts {
		rep.Reasons = append(rep.Reasons, "Wykryto skrypty (np. KubeJS) — nie działają w Horizonie.")
		if rep.Verdict == "dziala" {
			rep.Verdict = "czesciowo"
		}
	}
	if hasNativeLibs {
		rep.Warnings = append(rep.Warnings,
			"Archiwum zawiera biblioteki natywne (.dll/.so/.dylib) — nie zostaną przeniesione ani uruchomione.")
	}
	if len(rep.NestedJars) > 0 {
		var labels []string
		for _, j := range firstNested(rep.NestedJars, 5) {
			label := j.Nazwa
			if label == "" {
				label = j.ID
			}
			if label == "" {
				label = j.Plik
			}
			labels = append(labels, label)
		}
		rep.Reasons = append(rep.Reasons, fmt.Sprintf(
			"Wykryto zagnieżdżone jary (%d: %s). Ich kod Java nie wykona się w Horizonie, a dane/assety z ich wnętrza nie są konwertowane — funkcje zależne od nich nie zadziałają.",
			len(rep.NestedJars), strings.Join(labels, ", ")))
		if rep.Verdict == "dziala" {
			rep.Verdict = "czesciowo"
		}
	}
	if len(rep.CustomRecipeTypes) > 0 || len(rep.CustomLootTypes) > 0 {
		var details []string
		if len(rep.CustomRecipeTypes) > 0 {
			details = append(details, "receptury: "+strings.Join(first(rep.CustomRecipeTypes, 5), ", "))
		}
		if len(rep.CustomLootTypes) > 0 {
			details = append(details, "loot: "+strings.Join(first(rep.CustomLootTypes, 5), ", "))
		}
		rep.Reasons = append(rep.Reasons,
			"Wykryto niestandardowe typy z kodu moda ("+strings.Join(details, "; ")+
				"). Horizon zna typy vanilla, więc te receptury/loot mogą nie zadziałać bez portu, mimo że pliki zostaną przeniesione.")
		if rep.Verdict == "dziala" {
			rep.Verdict = "czesciowo"
		}
	}
	if (rep.Loader == "forge" || rep.Loader == "neoforge") && rep.Verdict == "dziala" {
		rep.Reasons = append(rep.Reasons,
			"Uwaga: metadane Forge/NeoForge; przenosimy same dane/assety, definicje z kodu rejestrującego bloki/przedmioty mogą nie istnieć.")
	}
	return rep, nil
}

func first(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func firstNested(s []NestedJar, n int) []NestedJar {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// ---------- konwersja .jar -> .hmod ----------

func tomlEscape(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\"", "\\\"")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

var versionRe = regexp.MustCompile(`^(\d+(?:\.\d+){0,3})(?:[-+][0-9A-Za-z.-]+)?$`)

func sanitizeVersion(raw string) string {
	m := versionRe.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return "0.1.0"
	}
	parts := strings.Split(m[1], ".")
	for len(parts) < 3 {
		parts = append(parts, "0")
	}
	return strings.Join(parts[:3], ".")
}

func buildManifest(rep *JarReport) string {
	modID := sanitizeModID(rep.ModID)
	var lines []string
	lines = append(lines,
		"# Manifest wygenerowany przez Mody do Horizona (konwersja content z .jar).",
		"# Przeniesiono wyłącznie dane i assety; kod Java nie działa w Horizonie.",
		fmt.Sprintf("id = %q", modID),
		fmt.Sprintf("name = %q", tomlEscape(firstNonEmpty(rep.Name, modID))),
		fmt.Sprintf("version = %q", sanitizeVersion(rep.Version)))
	if rep.Description != "" {
		desc := tomlEscape(rep.Description)
		if len(desc) > 300 {
			desc = desc[:300]
		}
		lines = append(lines, fmt.Sprintf("description = %q", desc))
	}
	var authors []string
	for _, a := range rep.Authors {
		if a != "" {
			authors = append(authors, fmt.Sprintf("%q", tomlEscape(a)))
		}
	}
	if len(authors) > 0 {
		lines = append(lines, "authors = ["+strings.Join(authors, ", ")+"]")
	}
	lines = append(lines,
		fmt.Sprintf("license = %q", tomlEscape(firstNonEmpty(rep.License, "Unknown"))),
		`api = "0.2"`,
		`side = "both"`,
		`capabilities = ["registries"]`)
	nsRe := regexp.MustCompile(`^[a-z0-9_.-]+$`)
	var extra []string
	for _, ns := range rep.Namespaces {
		if sanitizeModID(ns) != modID && nsRe.MatchString(ns) {
			extra = append(extra, fmt.Sprintf("%q", tomlEscape(ns)))
		}
	}
	if len(extra) > 0 {
		lines = append(lines, "namespaces = ["+strings.Join(extra, ", ")+"]")
	}
	return strings.Join(lines, "\n") + "\n"
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

type ConvertResult struct {
	HmodPath      string
	FromCache     bool
	Report        *JarReport
	IncludedFiles int
	SkippedFiles  int
	Notes         []string
}

func convertJar(path, outDir, cacheDir string, force bool) (*ConvertResult, error) {
	rep, err := analyzeJar(path)
	if err != nil {
		return nil, err
	}
	if rep.Verdict == "odrzucony" {
		return nil, fmt.Errorf("Konwersja wstrzymana — archiwum nie przeszło walidacji: %s",
			strings.Join(rep.SecurityErrors, "; "))
	}
	if rep.Verdict == "niepotrzebny" && !force {
		return nil, fmt.Errorf("„%s” jest niepotrzebny w Horizonie. %s",
			rep.Name, strings.Join(rep.Reasons, " "))
	}
	if rep.ContentFiles == 0 {
		return nil, fmt.Errorf("„%s” nie ma danych/assetów do przeniesienia. %s",
			rep.Name, strings.Join(rep.Reasons, " "))
	}
	modID := sanitizeModID(rep.ModID)
	keyHash := sha256.Sum256([]byte(rep.SHA256 + ":" + converterVersion))
	cacheKey := hex.EncodeToString(keyHash[:])
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	outPath := filepath.Join(outDir, modID+".hmod")

	if cacheDir != "" && !force {
		cached := filepath.Join(cacheDir, cacheKey, modID+".hmod")
		metaFile := filepath.Join(cacheDir, cacheKey, "meta.json")
		if data, err := os.ReadFile(cached); err == nil {
			if metaRaw, err := os.ReadFile(metaFile); err == nil {
				var meta map[string]interface{}
				_ = json.Unmarshal(metaRaw, &meta)
				if err := os.WriteFile(outPath, data, 0o644); err == nil {
					return &ConvertResult{
						HmodPath: outPath, FromCache: true, Report: rep,
						IncludedFiles: intFromMeta(meta, "included_files"),
						SkippedFiles:  intFromMeta(meta, "skipped_files"),
						Notes:         []string{"Wynik z cache (ten sam SHA-256 pliku źródłowego)."},
					}, nil
				}
			}
		}
	}

	var notes []string
	if len(rep.NestedJars) > 0 {
		notes = append(notes, fmt.Sprintf(
			"Zagnieżdżone jary (%d) pominięto — ich kod i treść nie trafiają do .hmod.",
			len(rep.NestedJars)))
	}
	if len(rep.CustomRecipeTypes) > 0 || len(rep.CustomLootTypes) > 0 {
		notes = append(notes,
			"Pliki z niestandardowymi typami receptur/lootu przeniesiono, ale Horizon może ich nie obsłużyć bez portu moda.")
	}

	type entry struct {
		name string
		data []byte
	}
	var included []entry
	skipped := 0
	zrc, err := openZip(path)
	if err != nil {
		return nil, err
	}
	defer zrc.Close()
	zr := &zrc.Reader
	chk := checkArchive(zr)
	if len(chk.errors) > 0 {
		return nil, fmt.Errorf("Walidacja archiwum: %s", strings.Join(chk.errors, "; "))
	}
	for _, info := range chk.entries {
		name := info.Name
		if strings.HasSuffix(name, "/") {
			continue
		}
		parts := strings.Split(name, "/")
		isContent := len(parts) >= 3 && (parts[0] == "assets" || parts[0] == "data")
		if isContent && executableSuffixes[strings.ToLower(filepath.Ext(name))] {
			skipped++
			notes = append(notes, fmt.Sprintf(
				"Pominięto plik wykonywalny w treści: %s (Horizon odrzuca takie pakiety).", name))
		} else if isContent {
			data := readEntry(zr, name, maxSingleFile)
			if data == nil {
				return nil, fmt.Errorf("Nie udało się odczytać %s z archiwum.", name)
			}
			included = append(included, entry{name, data})
		} else {
			skipped++
		}
	}
	if rep.IconEntry != "" {
		if icon := readEntry(zr, rep.IconEntry, 256*1024); icon != nil {
			if len(icon) >= 8 && bytes.Equal(icon[:8], []byte("\x89PNG\r\n\x1a\n")) {
				included = append(included, entry{"icon.png", icon})
			} else {
				notes = append(notes, "Ikona pominięta (nie PNG albo > 256 KiB).")
			}
		}
	}
	included = append(included, entry{"horizon-mod.toml", []byte(buildManifest(rep))})
	sort.Slice(included, func(i, j int) bool { return included[i].name < included[j].name })

	outFile, err := os.Create(outPath)
	if err != nil {
		return nil, err
	}
	zw := zip.NewWriter(outFile)
	for _, e := range included {
		header := &zip.FileHeader{Name: e.name, Method: zip.Deflate,
			Modified: time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)}
		header.ExternalAttrs = 0o644 << 16
		w, err := zw.CreateHeader(header)
		if err != nil {
			outFile.Close()
			return nil, err
		}
		if _, err := w.Write(e.data); err != nil {
			outFile.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		outFile.Close()
		return nil, err
	}
	if err := outFile.Close(); err != nil {
		return nil, err
	}

	result := &ConvertResult{HmodPath: outPath, Report: rep,
		IncludedFiles: len(included), SkippedFiles: skipped, Notes: notes}
	if cacheDir != "" {
		slot := filepath.Join(cacheDir, cacheKey)
		if err := os.MkdirAll(slot, 0o755); err == nil {
			if data, err := os.ReadFile(outPath); err == nil {
				_ = os.WriteFile(filepath.Join(slot, modID+".hmod"), data, 0o644)
				meta, _ := json.MarshalIndent(map[string]interface{}{
					"source_sha256": rep.SHA256, "converter_version": converterVersion,
					"mod_id": modID, "verdict": rep.Verdict,
					"included_files": result.IncludedFiles,
					"skipped_files":  result.SkippedFiles,
				}, "", "  ")
				_ = os.WriteFile(filepath.Join(slot, "meta.json"), meta, 0o644)
			}
		}
	}
	return result, nil
}

func intFromMeta(meta map[string]interface{}, key string) int {
	if v, ok := meta[key].(float64); ok {
		return int(v)
	}
	return 0
}

// ---------- analiza .mrpack ----------

type MrpackReport struct {
	Path           string
	SHA256         string
	Name           string
	VersionID      string
	Minecraft      string
	Loader         string
	FilesTotal     int
	ByCategory     map[string]int
	OverridesFiles int
	SecurityErrors []string
	Warnings       []string
	Sample         map[string][]string
}

func analyzeMrpack(path string) (*MrpackReport, error) {
	hash, err := sha256File(path)
	if err != nil {
		return nil, fmt.Errorf("Nie ma takiego pliku: %s", path)
	}
	rep := &MrpackReport{Path: path, SHA256: hash,
		ByCategory: map[string]int{}, Sample: map[string][]string{}}
	zrc, err := openZip(path)
	if err != nil {
		return nil, err
	}
	defer zrc.Close()
	zr := &zrc.Reader
	chk := checkArchive(zr)
	rep.SecurityErrors = chk.errors
	rep.Warnings = append(rep.Warnings, chk.warnings...)
	for _, name := range entryNames(zr) {
		if strings.HasPrefix(name, "overrides/") ||
			strings.HasPrefix(name, "client-overrides/") ||
			strings.HasPrefix(name, "server-overrides/") {
			rep.OverridesFiles++
		}
	}
	raw := readEntry(zr, "modrinth.index.json", maxMetadataBytes)
	if raw == nil {
		return nil, fmt.Errorf("To nie wygląda na .mrpack: brak modrinth.index.json w archiwum.")
	}
	var index map[string]interface{}
	if err := json.Unmarshal(raw, &index); err != nil {
		return nil, fmt.Errorf("modrinth.index.json nie jest poprawnym JSON-em.")
	}
	rep.Name = jsonString(index, "name")
	rep.VersionID = jsonString(index, "versionId")
	if deps, ok := index["dependencies"].(map[string]interface{}); ok {
		rep.Minecraft = jsonString(deps, "minecraft")
		for _, key := range []string{"fabric-loader", "quilt-loader", "forge", "neoforge"} {
			if v := jsonString(deps, key); v != "" {
				rep.Loader = key + " " + v
			}
		}
	}
	files, _ := index["files"].([]interface{})
	rep.FilesTotal = len(files)
	for _, f := range files {
		m, _ := f.(map[string]interface{})
		fpath := jsonString(m, "path")
		base := filepath.Base(fpath)
		var cat string
		switch {
		case strings.HasPrefix(fpath, "resourcepacks/"):
			cat = "resourcepacki (działają w Horizonie)"
		case strings.HasPrefix(fpath, "shaderpacks/"):
			cat = "shaderpacki (format Iris/OptiFine obsługiwany częściowo)"
		case strings.HasPrefix(fpath, "mods/"):
			switch knownCategory("", base) {
			case "perf":
				cat = "mody wydajnościowe (niepotrzebne)"
			case "zoom":
				cat = "zoom Java (zastąpiony)"
			case "library":
				cat = "biblioteki (niepotrzebne same w sobie)"
			default:
				cat = "mody do analizy pojedynczo (jar)"
			}
		default:
			cat = "inne pliki"
		}
		rep.ByCategory[cat]++
		if len(rep.Sample[cat]) < 5 {
			rep.Sample[cat] = append(rep.Sample[cat], base)
		}
	}
	return rep, nil
}

// ---------- analiza i instalacja .hmod ----------

type HmodReport struct {
	Path           string
	SHA256         string
	ModID          string
	Name           string
	Version        string
	Kind           string // content | native | wasm
	API            string
	Side           string
	Verdict        string
	Reasons        []string
	Warnings       []string
	SecurityErrors []string
}

var modIDRe = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

func analyzeHmod(path string) (*HmodReport, error) {
	hash, err := sha256File(path)
	if err != nil {
		return nil, fmt.Errorf("Nie ma takiego pliku: %s", path)
	}
	rep := &HmodReport{Path: path, SHA256: hash, Kind: "content",
		Verdict: "zgodny", Side: "client"}
	zrc, err := openZip(path)
	if err != nil {
		return nil, err
	}
	defer zrc.Close()
	zr := &zrc.Reader
	chk := checkArchive(zr)
	rep.SecurityErrors = chk.errors
	rep.Warnings = append(rep.Warnings, chk.warnings...)
	names := entryNames(zr)
	raw := readEntry(zr, "horizon-mod.toml", maxMetadataBytes)
	if raw == nil {
		return nil, fmt.Errorf("To nie jest poprawny .hmod: brak horizon-mod.toml w korzeniu archiwum.")
	}
	root, _, sections := tomlStringValues(string(raw))
	rep.ModID = root["id"]
	rep.Name = firstNonEmpty(root["name"], rep.ModID)
	rep.Version = root["version"]
	rep.API = root["api"]
	if root["side"] != "" {
		rep.Side = root["side"]
	}
	if !modIDRe.MatchString(rep.ModID) {
		rep.SecurityErrors = append(rep.SecurityErrors, fmt.Sprintf(
			"niepoprawne id moda w manifeście: %q (wymagane [a-z0-9_], 1-64)", rep.ModID))
	}
	if rep.API != "0.2" {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf(
			"api = %q, a dokumentacja Horizona wymaga \"0.2\" — mod może nie zostać wczytany przez bieżący build.",
			rep.API))
	}
	hasSrc := false
	for _, n := range names {
		if strings.HasPrefix(n, "src/") {
			hasSrc = true
		}
	}
	switch {
	case sections["[native]"] || (hasEntry(names, "Cargo.toml") && hasSrc):
		rep.Kind = "native"
		rep.Warnings = append(rep.Warnings,
			"MOD NATYWNY: launcher Horizona skompiluje jego kod Rust na Twoim komputerze. Nie jest piaskownicą — działa z Twoimi uprawnieniami. Instaluj tylko od zaufanych autorów.")
	case sections["[wasm]"] || hasEntry(names, "mod.wasm"):
		rep.Kind = "wasm"
		rep.Reasons = append(rep.Reasons, "Mod WebAssembly: działa w piaskownicy Horizona.")
	default:
		rep.Kind = "content"
		rep.Reasons = append(rep.Reasons, "Mod content: tylko dane i assety, bez kodu.")
	}
	if len(rep.SecurityErrors) > 0 {
		rep.Verdict = "odrzucony"
	}
	return rep, nil
}

// ---------- kopie zapasowe i ustawienia instancji ----------

func backupConfigFiles(instance string, relativeNames []string,
	now time.Time) (string, error) {
	var existing []string
	for _, name := range relativeNames {
		if info, err := os.Stat(filepath.Join(instance, name)); err == nil && !info.IsDir() {
			existing = append(existing, name)
		}
	}
	if len(existing) == 0 {
		return "", nil
	}
	stamp := now.Format("20060102-150405")
	destRoot := filepath.Join(instance, backupDirName, stamp)
	for suffix := 2; ; suffix++ {
		if _, err := os.Stat(destRoot); os.IsNotExist(err) {
			break
		}
		destRoot = filepath.Join(instance, backupDirName,
			fmt.Sprintf("%s-%d", stamp, suffix))
	}
	for _, name := range existing {
		target := filepath.Join(destRoot, name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return "", fmt.Errorf("Nie udało się zrobić kopii zapasowej ustawień (%v). Zmiana została wstrzymana, nic nie nadpisano.", err)
		}
		data, err := os.ReadFile(filepath.Join(instance, name))
		if err != nil {
			return "", fmt.Errorf("Nie udało się zrobić kopii zapasowej ustawień (%v). Zmiana została wstrzymana, nic nie nadpisano.", err)
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return "", fmt.Errorf("Nie udało się zrobić kopii zapasowej ustawień (%v). Zmiana została wstrzymana, nic nie nadpisano.", err)
		}
	}
	return destRoot, nil
}

func setModEnabled(instance, modID string, enabled bool) error {
	return setModEnabledBackup(instance, modID, enabled, true)
}

func setModEnabledBackup(instance, modID string, enabled, backup bool) error {
	modID = sanitizeModID(modID)
	if err := os.MkdirAll(instance, 0o755); err != nil {
		return err
	}
	if backup {
		if _, err := backupConfigFiles(instance,
			[]string{"horizon-mods.txt"}, time.Now()); err != nil {
			return err
		}
	}
	txtPath := filepath.Join(instance, "horizon-mods.txt")
	var lines []string
	if data, err := os.ReadFile(txtPath); err == nil {
		lines = strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		// usuń końcową pustą linię po ostatnim \n
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	}
	prefix := "mod." + modID + ":"
	newLine := prefix + strconv.FormatBool(enabled)
	var out []string
	replaced := false
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), prefix) {
			if !replaced {
				out = append(out, newLine)
				replaced = true
			}
		} else {
			out = append(out, line)
		}
	}
	if !replaced {
		out = append(out, newLine)
	}
	return os.WriteFile(txtPath, []byte(strings.Join(out, "\n")+"\n"), 0o644)
}

func installHmod(instance, hmodPath string, enable, allowNative bool) (*HmodReport, error) {
	rep, err := analyzeHmod(hmodPath)
	if err != nil {
		return nil, err
	}
	if rep.Verdict == "odrzucony" {
		return nil, fmt.Errorf("Instalacja wstrzymana: %s",
			strings.Join(rep.SecurityErrors, "; "))
	}
	if rep.Kind == "native" && !allowNative {
		return nil, fmt.Errorf("To mod natywny (kod Rust kompilowany na Twoim komputerze, bez piaskownicy). Jeśli ufasz autorowi, potwierdź instalację osobno.")
	}
	subdir := "horizon-mods"
	if rep.Kind == "native" {
		subdir = "horizon-native-mods"
	}
	destDir := filepath.Join(instance, subdir)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return nil, err
	}
	destName := sanitizeModID(rep.ModID) + ".hmod"
	backup, err := backupConfigFiles(instance,
		[]string{"horizon-mods.txt", filepath.Join(subdir, destName)}, time.Now())
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(hmodPath)
	if err != nil {
		return nil, err
	}
	dest := filepath.Join(destDir, destName)
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return nil, err
	}
	if err := setModEnabledBackup(instance, rep.ModID, enable, false); err != nil {
		return nil, err
	}
	state := "włączono"
	if !enable {
		state = "zostawiono wyłączony"
	}
	rep.Reasons = append(rep.Reasons,
		fmt.Sprintf("Zainstalowano do %s i %s.", dest, state))
	if backup != "" {
		rep.Reasons = append(rep.Reasons,
			"Poprzednie ustawienia zapisano w kopii: "+backup)
	}
	return rep, nil
}

type InstalledMod struct {
	Plik     string
	Folder   string
	Rodzaj   string
	ID       string
	Wlaczony bool
}

var modsTxtLineRe = regexp.MustCompile(`^\s*mod\.([a-z0-9_]+):(true|false)\s*$`)

func listInstalled(instance string) []InstalledMod {
	enabled := map[string]bool{}
	if data, err := os.ReadFile(filepath.Join(instance, "horizon-mods.txt")); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			if m := modsTxtLineRe.FindStringSubmatch(line); m != nil {
				enabled[m[1]] = m[2] == "true"
			}
		}
	}
	var result []InstalledMod
	for _, spec := range []struct{ subdir, kind string }{
		{"horizon-mods", "content/wasm"},
		{"horizon-native-mods", "native"},
	} {
		files, _ := filepath.Glob(filepath.Join(instance, spec.subdir, "*.hmod"))
		sort.Strings(files)
		for _, f := range files {
			id := strings.TrimSuffix(filepath.Base(f), ".hmod")
			result = append(result, InstalledMod{
				Plik: f, Folder: spec.subdir, Rodzaj: spec.kind,
				ID: id, Wlaczony: enabled[id]})
		}
	}
	return result
}

// ---------- presety ----------

type Preset struct {
	Key            string
	Label          string
	Opis           string
	RenderDistance int
	LodDistance    int
	ZoomMaxX       int
}

// ZoomMaxX w presetach: 0 = zoom bez limitu.
var presets = []Preset{
	{"wydajnosc", "Wydajność",
		"Maksymalne FPS: skromny render distance, LOD 64, wbudowany zoom bez limitu (C + kółko).", 8, 64, 0},
	{"zbalansowany", "Zbalansowany (polecany)",
		"Polecany start: render 12 + LOD 256 (przykład z dokumentacji Horizona), wbudowany zoom bez limitu (C + kółko).", 12, 256, 0},
	{"daleki-widok", "Daleki widok",
		"Daleko widać: render 16 + LOD 512, wbudowany zoom bez limitu (C + kółko). Wymaga mocniejszego GPU.", 16, 512, 0},
	{"maksymalny", "Maksymalny",
		"LOD 1024 chunków i wbudowany zoom bez limitu (C + kółko). Na zintegrowanym GPU Horizon sam ograniczy daleki teren.", 16, 1024, 0},
}

func presetByKey(key string) (Preset, bool) {
	for _, p := range presets {
		if p.Key == key {
			return p, true
		}
	}
	return Preset{}, false
}

func (p Preset) FullDescription() string {
	return fmt.Sprintf("%s: render distance %d chunków, daleki teren (LOD) %d chunków, wbudowany zoom bez limitu (przytrzymaj C i kręć kółkiem). %s",
		p.Label, p.RenderDistance, p.LodDistance, p.Opis)
}

const zoomNote = "Zoom bez limitu: przytrzymaj C i kręć kółkiem — każde kręcenie przybliża bardziej. " +
	"Nie ma ściany 50×/1000×; opcjonalny limit ustawisz tylko świadomie w Ustawieniach gry. " +
	"Zoom powiększa tylko to, co gra już rysuje — daleki teren daje LOD, nie zoom."

func mergeKeyValueFile(path string, updates map[string]string) error {
	var lines []string
	if data, err := os.ReadFile(path); err == nil {
		lines = strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
	}
	remaining := map[string]string{}
	for k, v := range updates {
		remaining[k] = v
	}
	var out []string
	for _, line := range lines {
		key := ""
		if idx := strings.Index(line, ":"); idx >= 0 {
			key = strings.TrimSpace(line[:idx])
		}
		if value, ok := remaining[key]; ok {
			out = append(out, key+":"+value)
			delete(remaining, key)
		} else {
			out = append(out, line)
		}
	}
	var keys []string
	for k := range remaining {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, k+":"+remaining[k])
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o644)
}

func applyPreset(instance, presetKey string) (map[string]interface{}, error) {
	preset, ok := presetByKey(presetKey)
	if !ok {
		return nil, fmt.Errorf("Nieznany preset %q.", presetKey)
	}
	if err := os.MkdirAll(instance, 0o755); err != nil {
		return nil, err
	}
	backup, err := backupConfigFiles(instance,
		[]string{"options.txt", "horizon-graphics.txt", "horizon-preset.json"},
		time.Now())
	if err != nil {
		return nil, err
	}
	if err := mergeKeyValueFile(filepath.Join(instance, "horizon-graphics.txt"),
		map[string]string{"lodDistance": strconv.Itoa(preset.LodDistance)}); err != nil {
		return nil, err
	}
	if err := mergeKeyValueFile(filepath.Join(instance, "options.txt"),
		map[string]string{"renderDistance": strconv.Itoa(preset.RenderDistance)}); err != nil {
		return nil, err
	}
	record := map[string]interface{}{
		"preset": preset.Key, "render_distance_chunki": preset.RenderDistance,
		"lod_distance_chunki": preset.LodDistance, "zoom_bez_limitu": preset.ZoomMaxX == 0,
		"zoom_uwaga": zoomNote, "opis": preset.Opis,
	}
	if backup != "" {
		record["kopia_zapasowa"] = backup
	} else {
		record["kopia_zapasowa"] = nil
	}
	raw, _ := json.MarshalIndent(record, "", "  ")
	_ = os.WriteFile(filepath.Join(instance, "horizon-preset.json"), raw, 0o644)
	return record, nil
}

// ---------- raporty tekstowe ----------

func sortedCategories(cats map[string]int) string {
	var keys []string
	for k := range cats {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", k, cats[k]))
	}
	return strings.Join(parts, ", ")
}

func formatJarReport(rep *JarReport) string {
	var lines []string
	lines = append(lines,
		"Plik: "+rep.Path,
		"SHA-256: "+rep.SHA256,
		fmt.Sprintf("Mod: %s (id: %s, wersja: %s, loader: %s)",
			rep.Name, rep.ModID, firstNonEmpty(rep.Version, "?"),
			firstNonEmpty(rep.Loader, "nieznany")),
		"Werdykt: "+verdictPL[rep.Verdict])
	for _, r := range rep.Reasons {
		lines = append(lines, "  - "+r)
	}
	lines = append(lines, fmt.Sprintf("Treść (assets/data): %d %s; kod Java (.class): %d",
		rep.ContentFiles, pliki(rep.ContentFiles), rep.CodeFiles))
	if len(rep.DataCategories) > 0 {
		lines = append(lines, "  data/: "+sortedCategories(rep.DataCategories))
	}
	if len(rep.AssetsCategories) > 0 {
		lines = append(lines, "  assets/: "+sortedCategories(rep.AssetsCategories))
	}
	if len(rep.Namespaces) > 0 {
		lines = append(lines, "  namespace'y: "+strings.Join(rep.Namespaces, ", "))
	}
	if len(rep.NestedJars) > 0 {
		var parts []string
		for _, j := range rep.NestedJars {
			label := firstNonEmpty(j.Nazwa, j.ID, j.Plik)
			parts = append(parts, fmt.Sprintf("%s (kod: %d, treść: %d)",
				label, j.KodKlas, j.TrescPlikow))
		}
		lines = append(lines, "  zagnieżdżone jary: "+strings.Join(parts, ", "))
	}
	if len(rep.CustomRecipeTypes) > 0 {
		lines = append(lines, "  niestandardowe typy receptur: "+
			strings.Join(rep.CustomRecipeTypes, ", "))
	}
	if len(rep.CustomLootTypes) > 0 {
		lines = append(lines, "  niestandardowe typy lootu: "+
			strings.Join(rep.CustomLootTypes, ", "))
	}
	for _, w := range rep.Warnings {
		lines = append(lines, "  ! "+w)
	}
	for _, e := range rep.SecurityErrors {
		lines = append(lines, "  !! BŁĄD BEZPIECZEŃSTWA: "+e)
	}
	return strings.Join(lines, "\n")
}

func formatMrpackReport(rep *MrpackReport) string {
	var lines []string
	lines = append(lines,
		"Plik: "+rep.Path,
		"SHA-256: "+rep.SHA256,
		fmt.Sprintf("Modpack: %s %s (Minecraft %s, %s)", rep.Name, rep.VersionID,
			firstNonEmpty(rep.Minecraft, "?"), firstNonEmpty(rep.Loader, "loader ?")),
		fmt.Sprintf("Plików w manifeście: %d; overrides: %d",
			rep.FilesTotal, rep.OverridesFiles))
	type kv struct {
		k string
		v int
	}
	var cats []kv
	for k, v := range rep.ByCategory {
		cats = append(cats, kv{k, v})
	}
	sort.Slice(cats, func(i, j int) bool { return cats[i].v > cats[j].v })
	for _, c := range cats {
		line := fmt.Sprintf("  - %s: %d", c.k, c.v)
		if sample := rep.Sample[c.k]; len(sample) > 0 {
			line += " (np. " + strings.Join(sample, ", ") + ")"
		}
		lines = append(lines, line)
	}
	lines = append(lines,
		"Uwaga: to analiza manifestu bez pobierania. Właściwą konwersję paczki robi launcher Horizona (Modpacks → Import → Port); ten raport mówi wcześniej, czego się spodziewać.")
	for _, w := range rep.Warnings {
		lines = append(lines, "  ! "+w)
	}
	for _, e := range rep.SecurityErrors {
		lines = append(lines, "  !! BŁĄD BEZPIECZEŃSTWA: "+e)
	}
	return strings.Join(lines, "\n")
}

func formatHmodReport(rep *HmodReport) string {
	var lines []string
	lines = append(lines,
		"Plik: "+rep.Path,
		"SHA-256: "+rep.SHA256,
		fmt.Sprintf("Mod Horizona: %s (id: %s, wersja: %s, rodzaj: %s, api: %s, side: %s)",
			rep.Name, rep.ModID, firstNonEmpty(rep.Version, "?"), rep.Kind,
			firstNonEmpty(rep.API, "?"), rep.Side),
		"Werdykt: "+verdictPL[rep.Verdict])
	for _, r := range rep.Reasons {
		lines = append(lines, "  - "+r)
	}
	for _, w := range rep.Warnings {
		lines = append(lines, "  ! "+w)
	}
	for _, e := range rep.SecurityErrors {
		lines = append(lines, "  !! BŁĄD BEZPIECZEŃSTWA: "+e)
	}
	return strings.Join(lines, "\n")
}
