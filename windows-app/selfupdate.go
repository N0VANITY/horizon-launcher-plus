package main

// Sprawdzanie aktualizacji samego Horizon Launcher Plus.
// Przy starcie launcher pyta GitHub API o najnowsze wydanie repozytorium
// projektu i — tylko gdy jest nowsze od bieżącej wersji — proponuje
// otwarcie strony wydania. Nic nie pobiera ani nie instaluje sam;
// błąd sieci jest cichy, żeby nie przeszkadzać w graniu.

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const selfUpdateAPI = "https://api.github.com/repos/komputerowy/horizon-launcher-plus/releases/latest"

type selfUpdateInfo struct {
	Version     string // np. "1.4.5" (bez prefiksu v)
	ReleasePage string
	DownloadURL string // asset .exe, jeśli jest w wydaniu
}

// parseVersion zamienia "v1.4.5" / "1.4.5" na [1 4 5].
// Zwraca ok=false dla tagów, które nie są wersją x.y.z.
func parseVersion(s string) ([3]int, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "v"))
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

// versionNewer mówi, czy candidate jest nowsza od current (obie x.y.z).
func versionNewer(candidate, current string) bool {
	c, okC := parseVersion(candidate)
	cur, okCur := parseVersion(current)
	if !okC || !okCur {
		return false
	}
	for i := 0; i < 3; i++ {
		if c[i] != cur[i] {
			return c[i] > cur[i]
		}
	}
	return false
}

// checkSelfUpdate zwraca informacje o nowszym wydaniu albo nil, gdy
// bieżąca wersja jest najnowsza. Błąd zwraca tylko przy problemach
// z siecią/odpowiedzią — wywołujący może go zignorować.
func checkSelfUpdate(client *http.Client, apiURL, current string) (*selfUpdateInfo, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	if apiURL == "" {
		apiURL = selfUpdateAPI
	}
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "HorizonLauncherPlus/"+launcherVersion)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sprawdzanie aktualizacji launchera: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sprawdzanie aktualizacji launchera: GitHub odpowiedział %s", resp.Status)
	}
	var rel githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("sprawdzanie aktualizacji launchera: %v", err)
	}
	version := strings.TrimPrefix(strings.TrimSpace(rel.TagName), "v")
	if !versionNewer(version, current) {
		return nil, nil
	}
	info := &selfUpdateInfo{Version: version, ReleasePage: rel.HTMLURL}
	for _, asset := range rel.Assets {
		if strings.HasSuffix(strings.ToLower(asset.Name), ".exe") {
			info.DownloadURL = asset.BrowserDownloadURL
			break
		}
	}
	return info, nil
}
