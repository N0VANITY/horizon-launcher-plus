package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// CLIInstance is one authoritative entry returned by
// `horizon-launcher instance list` (JSON when supported, text otherwise).
type CLIInstance struct {
	Name     string
	ID       string
	Path     string
	Selected bool
}

func (c CLIInstance) ArgName() string {
	if strings.TrimSpace(c.ID) != "" {
		return strings.TrimSpace(c.ID)
	}
	return sanitizeCLIInstanceName(c.Name)
}

const fakeMainInstanceName = "Horizon (główna)"

// sanitizeCLIInstanceName must never let a GUI-only label reach Horizon CLI.
func sanitizeCLIInstanceName(name string) string {
	name = strings.TrimSpace(name)
	if name == fakeMainInstanceName {
		return "Horizon"
	}
	return name
}

func (c InstanceCandidate) DisplayName() string {
	if strings.TrimSpace(c.Name) != "" {
		return c.Name
	}
	if c.IsMain {
		return fakeMainInstanceName
	}
	return filepath.Base(c.Path)
}

// CLIArgName is the only value that may be passed as --instance /
// positional instance argument to the official launcher.
func (c InstanceCandidate) CLIArgName() string {
	if strings.TrimSpace(c.CLIID) != "" {
		return strings.TrimSpace(c.CLIID)
	}
	if strings.TrimSpace(c.CLIName) != "" {
		return sanitizeCLIInstanceName(c.CLIName)
	}
	if c.IsMain {
		// Horizon's own first instance is named "Horizon" (launcher docs).
		return "Horizon"
	}
	// Folder name is the documented fallback for instances/<name>.
	// Split manually so Windows paths also work in Linux tests.
	trimmed := strings.TrimRight(c.Path, `\/`)
	if idx := strings.LastIndexAny(trimmed, `\/`); idx >= 0 {
		trimmed = trimmed[idx+1:]
	}
	return sanitizeCLIInstanceName(trimmed)
}

func normalizeInstancePath(path string) string {
	path = strings.TrimSpace(strings.Trim(path, "\"'"))
	if path == "" {
		return ""
	}
	path = strings.ReplaceAll(path, "\\", "/")
	path = strings.TrimSuffix(path, "/")
	// Windows paths are case-insensitive; normalising case also makes
	// reconciliation deterministic in tests on Linux.
	return strings.ToLower(path)
}

func sameInstancePath(a, b string) bool {
	return a != "" && b != "" && normalizeInstancePath(a) == normalizeInstancePath(b)
}

var (
	windowsPathRe = regexp.MustCompile(`(?i)[a-z]:\\[^\r\n\t]+`)
	unixPathRe    = regexp.MustCompile(`(?:~|/)[^\s\r\n\t]+(?:/[^\s\r\n\t]+)+`)
)

// parseCLIInstances parses `instance list --json`, falling back to the
// documented human-readable list. It is deliberately tolerant: Horizon
// has used name/id/path variants across builds.
func parseCLIInstances(output string) []CLIInstance {
	output = strings.TrimSpace(output)
	if output == "" {
		return nil
	}
	if parsed := parseCLIInstancesJSON(output); len(parsed) > 0 {
		return dedupeCLIInstances(parsed)
	}
	// Some builds may print a short preamble before JSON.
	if idx := strings.IndexAny(output, "[{"); idx > 0 {
		if parsed := parseCLIInstancesJSON(output[idx:]); len(parsed) > 0 {
			return dedupeCLIInstances(parsed)
		}
	}
	var result []CLIInstance
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		lower := strings.ToLower(line)
		if lower == "instances" || lower == "instances:" ||
			strings.HasPrefix(lower, "no instance") ||
			strings.HasPrefix(lower, "brak instancji") {
			continue
		}
		inst := CLIInstance{}
		if strings.HasPrefix(line, "*") {
			inst.Selected = true
			line = strings.TrimSpace(strings.TrimPrefix(line, "*"))
		}
		line = strings.TrimPrefix(line, "- ")
		line = strings.TrimPrefix(line, "• ")
		// Path first: names may contain spaces, paths identify the split.
		if loc := windowsPathRe.FindStringIndex(line); loc != nil {
			inst.Path = strings.TrimSpace(line[loc[0]:loc[1]])
			line = strings.TrimSpace(line[:loc[0]])
		} else if loc := unixPathRe.FindStringIndex(line); loc != nil && loc[0] > 0 {
			inst.Path = strings.TrimSpace(line[loc[0]:loc[1]])
			line = strings.TrimSpace(line[:loc[0]])
		}
		for _, sep := range []string{"\t", " — ", " – ", " | ", " - "} {
			if idx := strings.Index(line, sep); idx >= 0 {
				rest := strings.TrimSpace(line[idx+len(sep):])
				line = strings.TrimSpace(line[:idx])
				if inst.Path == "" && (strings.Contains(rest, "\\") || strings.Contains(rest, "/")) {
					inst.Path = rest
				}
				break
			}
		}
		// Trailing annotations such as "(selected)", "(last played ...)".
		if idx := strings.LastIndex(line, " ("); idx > 0 && strings.HasSuffix(line, ")") {
			note := strings.ToLower(line[idx:])
			if strings.Contains(note, "selected") || strings.Contains(note, "wybrana") ||
				strings.Contains(note, "last played") || strings.Contains(note, "ostatnio") {
				if strings.Contains(note, "selected") || strings.Contains(note, "wybrana") {
					inst.Selected = true
				}
				line = strings.TrimSpace(line[:idx])
			}
		}
		inst.Name = strings.Trim(strings.TrimSpace(line), "\"'")
		inst.Name = strings.TrimSpace(strings.TrimRight(inst.Name, "—–-|"))
		if inst.Name != "" {
			result = append(result, inst)
		}
	}
	return dedupeCLIInstances(result)
}

func parseCLIInstancesJSON(output string) []CLIInstance {
	var parsed interface{}
	if json.Unmarshal([]byte(output), &parsed) != nil {
		return nil
	}
	var result []CLIInstance
	var walk func(interface{})
	walk = func(obj interface{}) {
		switch v := obj.(type) {
		case map[string]interface{}:
			name := firstJSONString(v, "name", "display_name", "displayName", "title")
			id := firstJSONString(v, "id", "instance_id", "instanceId", "slug")
			path := firstJSONString(v, "path", "dir", "folder", "game_dir", "gameDir", "game_folder", "gameFolder")
			if name != "" || id != "" {
				// Avoid treating unrelated nested metadata as instances:
				// an instance object has a path, an id, or selection state.
				_, hasSelected := v["selected"]
				_, hasDefault := v["default"]
				_, hasCurrent := v["current"]
				if path != "" || id != "" || hasSelected || hasDefault || hasCurrent {
					if name == "" {
						name = id
					}
					result = append(result, CLIInstance{
						Name: name, ID: id, Path: path,
						Selected: jsonBool(v, "selected") || jsonBool(v, "default") ||
							jsonBool(v, "current") || jsonBool(v, "is_selected") ||
							jsonBool(v, "isSelected"),
					})
					return
				}
			}
			// Deterministic traversal for maps such as {"Horizon": {...}}.
			keys := make([]string, 0, len(v))
			for k := range v {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				child := v[k]
				if childMap, ok := child.(map[string]interface{}); ok {
					if firstJSONString(childMap, "name", "display_name", "displayName") == "" &&
						(firstJSONString(childMap, "path", "dir", "folder", "game_dir", "gameDir") != "" ||
							firstJSONString(childMap, "id", "instance_id", "instanceId") != "") {
						copyMap := map[string]interface{}{}
						for ck, cv := range childMap {
							copyMap[ck] = cv
						}
						copyMap["name"] = k
						walk(copyMap)
						continue
					}
				}
				walk(child)
			}
		case []interface{}:
			for _, child := range v {
				walk(child)
			}
		case string:
			if strings.TrimSpace(v) != "" {
				result = append(result, CLIInstance{Name: strings.TrimSpace(v)})
			}
		}
	}
	walk(parsed)
	return result
}

func firstJSONString(m map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		if value, ok := m[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func jsonBool(m map[string]interface{}, key string) bool {
	value, _ := m[key].(bool)
	return value
}

func dedupeCLIInstances(in []CLIInstance) []CLIInstance {
	seen := map[string]bool{}
	var out []CLIInstance
	for _, inst := range in {
		inst.Name = sanitizeCLIInstanceName(inst.Name)
		key := strings.ToLower(inst.ID) + "\x00" + strings.ToLower(inst.Name) +
			"\x00" + normalizeInstancePath(inst.Path)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, inst)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Selected != out[j].Selected {
			return out[i].Selected
		}
		iMain := strings.EqualFold(out[i].Name, "Horizon")
		jMain := strings.EqualFold(out[j].Name, "Horizon")
		if iMain != jMain {
			return iMain
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// dedupeInstanceCandidates usuwa duplikaty tej samej instancji wykryte
// przez kilka aliasów folderów/cache. Klucz: ścieżka, potem CLI id/nazwa,
// a główna instancja Horizon zawsze tylko raz. Preferujemy wpis z
// folderem, opcjami i rozwiązanym CLI.
func dedupeInstanceCandidates(in []InstanceCandidate) []InstanceCandidate {
	var out []InstanceCandidate
	index := map[string]int{}
	score := func(c InstanceCandidate) int {
		n := 0
		if c.Path != "" {
			n += 4
		}
		if c.HasOptions {
			n += 2
		}
		if c.CLIResolved {
			n++
		}
		if c.CLISelected {
			n++
		}
		return n
	}
	for _, c := range in {
		keys := []string{}
		if c.Path != "" {
			keys = append(keys, "path:"+normalizeInstancePath(c.Path))
		}
		if c.CLIID != "" {
			keys = append(keys, "id:"+strings.ToLower(strings.TrimSpace(c.CLIID)))
		}
		cliName := strings.ToLower(sanitizeCLIInstanceName(c.CLIName))
		if cliName != "" {
			keys = append(keys, "cli:"+cliName)
		}
		if c.IsMain || cliName == "horizon" ||
			strings.EqualFold(c.DisplayName(), fakeMainInstanceName) {
			keys = append(keys, "main:horizon")
		}
		if len(keys) == 0 {
			keys = append(keys, "name:"+strings.ToLower(c.DisplayName()))
		}
		found := -1
		for _, k := range keys {
			if i, ok := index[k]; ok {
				found = i
				break
			}
		}
		if found < 0 {
			found = len(out)
			out = append(out, c)
		} else if score(c) > score(out[found]) {
			keepSelected := out[found].CLISelected || c.CLISelected
			out[found] = c
			out[found].CLISelected = keepSelected
		} else if c.CLISelected {
			out[found].CLISelected = true
		}
		for _, k := range keys {
			index[k] = found
		}
	}
	return out
}

// reconcileInstances maps local folders to authoritative CLI entries.
// Matching order: exact path, exact id/name, main->Horizon, single/single.
func reconcileInstances(local []InstanceCandidate, cli []CLIInstance) []InstanceCandidate {
	local = dedupeInstanceCandidates(local)
	if len(cli) == 0 {
		return local
	}
	used := make([]bool, len(cli))
	out := append([]InstanceCandidate(nil), local...)
	match := func(i int, pred func(CLIInstance) bool) bool {
		for j, entry := range cli {
			if !used[j] && pred(entry) {
				used[j] = true
				out[i].CLIName = sanitizeCLIInstanceName(entry.Name)
				out[i].CLIID = entry.ID
				out[i].CLISelected = entry.Selected
				out[i].CLIResolved = true
				if out[i].IsMain {
					if entry.Name == "Horizon" {
						out[i].Name = fakeMainInstanceName
					} else if entry.Name != "" {
						out[i].Name = entry.Name
					}
				} else if entry.Name != "" {
					out[i].Name = entry.Name
				}
				return true
			}
		}
		return false
	}
	for i := range out {
		match(i, func(e CLIInstance) bool { return sameInstancePath(out[i].Path, e.Path) })
	}
	for i := range out {
		if out[i].CLIResolved {
			continue
		}
		candidate := out[i]
		match(i, func(e CLIInstance) bool {
			return strings.EqualFold(candidate.CLIName, e.Name) ||
				strings.EqualFold(candidate.CLIName, e.ID) ||
				strings.EqualFold(candidate.Name, e.Name) ||
				strings.EqualFold(candidate.Name, e.ID)
		})
	}
	for i := range out {
		if out[i].CLIResolved || !out[i].IsMain {
			continue
		}
		match(i, func(e CLIInstance) bool {
			return strings.EqualFold(e.Name, "Horizon") || strings.EqualFold(e.ID, "Horizon")
		})
	}
	if len(out) == 1 && len(cli) == 1 && !out[0].CLIResolved {
		match(0, func(CLIInstance) bool { return true })
	}
	// Add CLI-only instances so the user can select a real one even when
	// local folder discovery missed it. Path may be empty; GUI actions that
	// need files validate it and explain the next step.
	for j, entry := range cli {
		if used[j] {
			continue
		}
		display := entry.Name
		isMain := strings.EqualFold(entry.Name, "Horizon") || strings.EqualFold(entry.ID, "Horizon")
		if isMain {
			display = fakeMainInstanceName
		}
		out = append(out, InstanceCandidate{
			Path: entry.Path, Name: display, CLIName: sanitizeCLIInstanceName(entry.Name),
			CLIID: entry.ID, CLISelected: entry.Selected, CLIResolved: true,
			Source: "oficjalny launcher (instance list)", IsMain: isMain,
		})
	}
	out = dedupeInstanceCandidates(out)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsMain != out[j].IsMain {
			return out[i].IsMain
		}
		return strings.ToLower(out[i].DisplayName()) < strings.ToLower(out[j].DisplayName())
	})
	return out
}

func cliInstanceNames(cli []CLIInstance) []string {
	names := make([]string, 0, len(cli))
	for _, inst := range cli {
		if inst.Name != "" {
			names = append(names, inst.Name)
		}
	}
	return names
}

// missingInstanceMessage is the one clear next step shown instead of a
// generic list of possible causes when Horizon reports no such instance.
func missingInstanceMessage(wanted string, cli []CLIInstance) string {
	names := cliInstanceNames(cli)
	if len(names) == 0 {
		return "Oficjalny Horizon nie zgłosił żadnej instancji. Otwórz oficjalny launcher, " +
			"utwórz lub wybierz instancję, a potem wróć tutaj i kliknij „Odśwież status”."
	}
	return fmt.Sprintf("Wybrana instancja „%s” nie istnieje w oficjalnym Horizon. "+
		"Dostępne instancje: %s. Wybierz jedną z listy na ekranie Start i kliknij GRAJ jeszcze raz.",
		sanitizeCLIInstanceName(wanted), strings.Join(names, ", "))
}

func isNoInstanceError(output string) bool {
	lower := strings.ToLower(output)
	return strings.Contains(lower, "no instance") ||
		strings.Contains(lower, "instance not found") ||
		strings.Contains(lower, "unknown instance")
}

// refreshGate coalesces repeated refresh requests and enforces a cache TTL.
// It is pure logic so the anti-freeze behaviour is unit-testable.
type refreshGate struct {
	inFlight    bool
	pending     bool
	pendingFull bool
	lastDone    time.Time
	ttl         time.Duration
	calls       int
	coalesced   int
}

func (g *refreshGate) begin(now time.Time, full, force bool) bool {
	if g.inFlight {
		g.pending = true
		g.pendingFull = g.pendingFull || full
		g.coalesced++
		return false
	}
	if !force && !g.lastDone.IsZero() && now.Sub(g.lastDone) < g.ttl {
		g.coalesced++
		return false
	}
	g.inFlight = true
	g.calls++
	return true
}

// finish returns whether a coalesced follow-up refresh should run.
func (g *refreshGate) finish(now time.Time) (bool, bool) {
	g.inFlight = false
	g.lastDone = now
	if !g.pending {
		return false, false
	}
	full := g.pendingFull
	g.pending = false
	g.pendingFull = false
	// A queued explicit refresh bypasses TTL once, then coalesces again.
	g.lastDone = time.Time{}
	return true, full
}

type homeStatusData struct {
	CLIFound     bool
	Loading      bool
	InstanceName string
	Version      string
	AccountName  string
	AccountKnown bool
	Render       int
	LOD          int
	Mods         int
	ScanKnown    bool
	ZoomMax      int // 0 = bez limitu
}

// formatHomeStatus is intentionally short and path-free. Full paths live
// in Logi i diagnostyka / Instancje.
func formatHomeStatus(d homeStatusData) string {
	if d.Loading && d.InstanceName == "" && !d.AccountKnown {
		return "Startuję… sprawdzam Horizon w tle.\n" +
			"Okno jest już gotowe; instancja i konto pojawią się etapami.\n\n" +
			"Zoom bez limitu: przytrzymaj C i kręć kółkiem — każde kręcenie przybliża bardziej."
	}
	var b strings.Builder
	if d.CLIFound {
		b.WriteString("✓ Oficjalny Horizon: gotowy\n")
	} else {
		b.WriteString("! Nie znaleziono oficjalnego Horizona — zainstaluj go w sekcji Instalacja\n")
	}
	version := d.Version
	if version == "" {
		version = "najnowsza (auto)"
	}
	if d.InstanceName != "" {
		fmt.Fprintf(&b, "✓ Instancja: %s  •  Wersja gry: %s\n", d.InstanceName, version)
	} else {
		fmt.Fprintf(&b, "! Instancja: brak — utwórz ją w oficjalnym Horizonie  •  Wersja gry: %s\n", version)
	}
	if accountName, ok := validAccountName(d.AccountName); ok {
		fmt.Fprintf(&b, "✓ Konto Microsoft: %s\n", accountName)
	} else if d.AccountKnown {
		b.WriteString("! Konto Microsoft: zaloguj się przyciskiem poniżej\n")
	} else {
		b.WriteString("• Konto Microsoft: sprawdzam…\n")
	}
	// Karta statusu ma miejsce na cztery linie. Łączymy widok/zoom i
	// odświeżanie w ostatniej linii zamiast dokładać kolejne, które
	// wychodziły poza kartę przy większej czcionce.
	switch {
	case d.Loading && d.ScanKnown:
		fmt.Fprintf(&b, "• Odświeżam status w tle…  •  Widok: render %d, LOD %d, modów: %d",
			d.Render, d.LOD, d.Mods)
	case d.Loading:
		b.WriteString("• Odświeżam status w tle…")
	case d.ScanKnown:
		fmt.Fprintf(&b, "• Widok: render %d, LOD %d, modów: %d  •  Zoom: %s (C + kółko)",
			d.Render, d.LOD, d.Mods, zoomMaxLabel(d.ZoomMax))
	default:
		fmt.Fprintf(&b, "• Zoom: %s. Przytrzymaj C i kręć kółkiem myszy.",
			zoomMaxLabel(d.ZoomMax))
	}
	return b.String()
}

// instanceScan is a cached snapshot of everything expensive to read from
// an instance folder. The UI renders from this cache; disk scans happen
// only in background refreshes.
type instanceScan struct {
	Path          string
	Known         bool
	Render        int
	LOD           int
	Mods          []InstalledMod
	Worlds        []string
	ResourcePacks []PackInfo
	ShaderPacks   []PackInfo
	Datapacks     map[string][]PackInfo
	Backups       []string
	ZoomText      string
	ValidateMsg   string
}

func scanInstance(inst InstanceCandidate, zoomMax int) instanceScan {
	scan := instanceScan{Path: inst.Path, Known: true, Datapacks: map[string][]PackInfo{}}
	if inst.Path == "" {
		scan.ValidateMsg = "Folder instancji nie jest znany lokalnie — wybierz go ręcznie w sekcji Instancje."
		return scan
	}
	_, scan.ValidateMsg = validateInstance(inst.Path)
	scan.Render, scan.LOD, _ = readGameSettings(inst.Path)
	scan.Mods = listInstalled(inst.Path)
	scan.Worlds = listWorlds(inst.Path)
	scan.ResourcePacks = listLocalPacks(inst.Path, "resource")
	scan.ShaderPacks = listLocalPacks(inst.Path, "shader")
	for i, world := range scan.Worlds {
		if i >= 20 {
			break // słaby dysk: data packi tylko dla pierwszych światów
		}
		scan.Datapacks[world] = worldDatapacks(inst.Path, world)
	}
	scan.Backups = listConfigBackups(inst.Path)
	scan.ZoomText = builtinZoomStatus(inst.Path, zoomMax).Describe()
	return scan
}

// ---------- etapowe odświeżanie i cache statusu (1.3.0) ----------

// refreshResultCurrent reports whether a staged refresh result still
// belongs to the newest refresh generation. Stale results are ignored
// instead of overwriting fresher status.
func refreshResultCurrent(resultGen, currentGen uint64) bool {
	return resultGen != 0 && resultGen == currentGen
}

// preserveLastGood keeps the previous status when a stage failed or
// timed out; a successful stage replaces it even with an empty list
// (for example after signing out).
func preserveLastGood[T any](old, fresh []T, success bool) []T {
	if !success {
		return old
	}
	return fresh
}

// statusCacheFromSettings rebuilds the last known good status so the
// first window can render immediately, before any CLI call finishes.
func statusCacheFromSettings(settings LauncherSettings) (
	instances []InstanceCandidate, cliInstances []CLIInstance,
	accounts []AccountInfo, versions []string, accountKnown bool) {
	for _, cached := range settings.CachedInstances {
		name := cached.Name
		if name == "" {
			name = cached.CLIName
		}
		instances = append(instances, InstanceCandidate{
			Path: cached.Path, Name: name, CLIName: cached.CLIName,
			CLIID: cached.CLIID, CLISelected: cached.Selected,
			CLIResolved: cached.CLIName != "" || cached.CLIID != "",
			IsMain:      sanitizeCLIInstanceName(cached.CLIName) == "Horizon",
			Source:      "cache statusu",
		})
		if cached.CLIName != "" || cached.CLIID != "" {
			cliInstances = append(cliInstances, CLIInstance{
				Name: cached.CLIName, ID: cached.CLIID,
				Path: cached.Path, Selected: cached.Selected,
			})
		}
	}
	if len(instances) == 0 && (settings.SelectedInstanceName != "" ||
		settings.SelectedInstanceCLI != "" || settings.SelectedInstancePath != "") {
		name := settings.SelectedInstanceName
		if name == "" {
			name = settings.SelectedInstanceCLI
		}
		instances = append(instances, InstanceCandidate{
			Path: settings.SelectedInstancePath, Name: name,
			CLIName:     sanitizeCLIInstanceName(settings.SelectedInstanceCLI),
			CLISelected: true, Source: "cache statusu",
			IsMain: sanitizeCLIInstanceName(settings.SelectedInstanceCLI) == "Horizon",
		})
	}
	account, _ := validAccountName(settings.CachedAccount)
	if account == "" {
		account, _ = validAccountName(settings.SelectedAccount)
	}
	if account != "" {
		accounts = []AccountInfo{{Name: account, Selected: true}}
		accountKnown = true
	}
	instances = dedupeInstanceCandidates(instances)
	versions = append([]string(nil), settings.CachedVersions...)
	return instances, cliInstances, accounts, versions, accountKnown
}

// updateStatusCache stores the newest good status in settings and
// reports whether anything changed (so callers save only on change).
func updateStatusCache(settings *LauncherSettings,
	instances []InstanceCandidate, accounts []AccountInfo,
	versions []string) bool {
	instances = dedupeInstanceCandidates(instances)
	var cached []CachedInstance
	for _, inst := range instances {
		if len(cached) >= 50 {
			break
		}
		cached = append(cached, CachedInstance{
			Name: inst.DisplayName(), CLIName: inst.CLIArgName(),
			CLIID: inst.CLIID, Path: inst.Path, Selected: inst.CLISelected,
		})
	}
	account := ""
	for _, acc := range accounts {
		if acc.Selected || acc.Name == settings.SelectedAccount {
			if name, ok := validAccountName(acc.Name); ok {
				account = name
				break
			}
		}
	}
	if account == "" {
		for _, acc := range accounts {
			if name, ok := validAccountName(acc.Name); ok {
				account = name
				break
			}
		}
	}
	trimmedVersions := versions
	if len(trimmedVersions) > 20 {
		trimmedVersions = trimmedVersions[:20]
	}
	changed := fmt.Sprint(settings.CachedInstances) != fmt.Sprint(cached) ||
		settings.CachedAccount != account ||
		fmt.Sprint(settings.CachedVersions) != fmt.Sprint(trimmedVersions)
	if changed {
		settings.CachedInstances = cached
		settings.CachedAccount = account
		settings.CachedVersions = append([]string(nil), trimmedVersions...)
	}
	return changed
}
