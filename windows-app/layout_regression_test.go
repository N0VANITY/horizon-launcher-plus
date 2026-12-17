package main

import (
	"os"
	"strings"
	"testing"
)

// Regresja 1.4.3: pretty JSON bez rozpoznanego konta nie może spaść do
// parsera tekstowego i utworzyć konta „{” (awatar Jakuba z 1.4.2).
func TestParseAccountsRejectsJSONFragments(t *testing.T) {
	for _, output := range []string{
		"{\n  \"accounts\": []\n}",
		"{\n  \"state\": \"signed-out\"\n}",
		"{\n  \"name\": \"{\", \"uuid\": \"x\"\n}",
		"not json {",
		"[{\"display_name\": \"{\", \"current\": true}]",
	} {
		if got := parseAccounts(output); len(got) != 0 {
			t.Fatalf("parseAccounts(%q) = %v, chcę brak kont", output, got)
		}
	}
	got := parseAccounts(`{"accounts":[{"display_name":"Jakub","current":true,"id":"1"}]}`)
	if len(got) != 1 || got[0].Name != "Jakub" || !got[0].Selected {
		t.Fatalf("wariant display_name/current: %v", got)
	}
	got = parseAccounts("Accounts:\n* Jakub signed-in\n- Inny\n")
	if len(got) != 2 || got[0].Name != "Jakub" || !got[0].Selected || got[1].Name != "Inny" {
		t.Fatalf("parser tekstowy kont: %v", got)
	}
}

func TestProfileRejectsTechnicalNames(t *testing.T) {
	for _, bad := range []string{"", "{", "}", "[", "\"name\"", "accounts", "null", `C:\Users\Jakub`} {
		if got := profileDisplayName(nil, bad, bad, false); got != "Profil" {
			t.Fatalf("profil dla %q = %q, chcę Profil", bad, got)
		}
		if got := profileDisplayName(nil, bad, bad, true); got != "Niezalogowany" {
			t.Fatalf("profil znany dla %q = %q, chcę Niezalogowany", bad, got)
		}
		if got := profileInitial(bad); got != "P" {
			t.Fatalf("inicjał dla %q = %q, chcę P", bad, got)
		}
	}
	if got := profileInitial("Niezalogowany"); got != "N" {
		t.Fatalf("inicjał Niezalogowany = %q", got)
	}
	accounts := []AccountInfo{{Name: "{", Selected: true}, {Name: "Jakub"}}
	if got := profileDisplayName(accounts, "{", "{", true); got != "Jakub" {
		t.Fatalf("profil z wadliwym wybranym kontem = %q", got)
	}
	settings := defaultLauncherSettings()
	settings.CachedAccount = "{"
	settings.SelectedAccount = "{"
	_, _, cachedAccounts, _, known := statusCacheFromSettings(settings)
	if known || len(cachedAccounts) != 0 {
		t.Fatalf("wadliwy cache konta: accounts=%v known=%v", cachedAccounts, known)
	}
	if !updateStatusCache(&settings, nil, nil, nil) || settings.CachedAccount != "" {
		t.Fatalf("updateStatusCache nie wyczyścił wadliwego cache: %+v", settings)
	}
}

func TestHomeStatusFitsFourLines(t *testing.T) {
	for _, data := range []homeStatusData{
		{Loading: true},
		{CLIFound: true, Loading: true, InstanceName: "Horizon", Version: "nightly",
			AccountName: "Jakub", AccountKnown: true, Render: 12, LOD: 1024, Mods: 3, ScanKnown: true},
		{CLIFound: false, AccountKnown: true, Render: 8, LOD: 256, ScanKnown: true},
		{AccountName: "{", AccountKnown: true},
	} {
		status := formatHomeStatus(data)
		if lines := strings.Count(status, "\n") + 1; lines > 4 {
			t.Fatalf("status ma %d linii:\n%s", lines, status)
		}
		if strings.Contains(status, "Konto Microsoft: {") {
			t.Fatalf("status pokazuje wadliwe konto:\n%s", status)
		}
	}
}

// Źródłowa regresja kolejności Z/widoczności: GUI Win32 nie da się
// uruchomić w testach Linux, więc pilnujemy mechanizmów, które naprawiają
// puste karty z 1.4.2 we wszystkich sekcjach.
func TestZOrderVisibilityAndSidebarRegression(t *testing.T) {
	read := func(name string) string {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		// Windows checkout może mieć CRLF; test źródłowy nie może
		// zależeć od końcówek linii.
		return normalizeSourceLineEndings(string(raw))
	}
	windows := read("launcher_windows.go")
	ui := read("launcher_ui.go")
	theme := read("theme_windows.go")
	mainSrc := read("main_windows.go")
	all := windows + ui + theme + mainSrc

	for _, required := range []string{
		"func (a *launcherApp) applyZOrder()",
		"isBackgroundCtlKind(a.ctls[i].kind)",
		"setWindowZOrder(a.ctls[i].hwnd, hwndBottom)",
		"setWindowZOrder(a.ctls[i].hwnd, hwndTop)",
		"func (a *launcherApp) applyVisibility()",
		"a.applyVisibility()",
		"ctlKindCombo", "ctlKindEdit", "ctlKindList", "ctlKindCheck",
		"windowH = h + round32(244*m.FontScale)",
		"idCrashBannerCard",
		"drawTextVCentered",
		"dtCalcRect",
		"focusNextControl",
		"SystemParametersInfoW",
		"1040*float64(dpi)/96",
	} {
		if !strings.Contains(all, required) {
			t.Errorf("brak mechanizmu naprawy 1.4.3: %q", required)
		}
	}
	if strings.Contains(theme, "dtVCenter|dtWordBreak") ||
		strings.Contains(theme, "dtWordBreak|dtVCenter") {
		t.Error("sidebar/przyciski nadal łączą DT_VCENTER z DT_WORDBREAK")
	}
	// switchSection: applyVisibility poza blokiem changed, inaczej
	// pierwszy Start (section już = secStart) zostaje ukryty.
	start := strings.Index(windows, "func (a *launcherApp) switchSection")
	end := strings.Index(windows[start:], "func (a *launcherApp) postToUI")
	if start < 0 || end < 0 {
		t.Fatal("nie znaleziono switchSection")
	}
	switchSrc := windows[start : start+end]
	changedEnd := strings.Index(switchSrc, "\n\t}\n\tif a.layoutW")
	applyIdx := strings.Index(switchSrc, "a.applyVisibility()")
	if changedEnd < 0 || applyIdx < changedEnd {
		t.Error("applyVisibility nie jest bezwarunkowe w switchSection")
	}
	// Baner używa tej samej ścieżki widoczności/Z-order.
	if !strings.Contains(ui, "func (a *launcherApp) setCrashBannerVisible") ||
		!strings.Contains(ui, "a.applyVisibility()") {
		t.Error("baner crasha nie używa applyVisibility")
	}
	// Wszystkie dziewięć sekcji ma builder i tytuł/treść.
	for _, builder := range []string{
		"buildStartSection", "buildInstallSection", "buildInstancesSection",
		"buildVersionsSection", "buildModsSection", "buildGameSettingsSection",
		"buildServersSection", "buildLogsSection", "buildLauncherSettingsSection",
	} {
		if !strings.Contains(ui, "func "+builder) {
			t.Errorf("brak buildera sekcji %s", builder)
		}
	}
	if launcherVersion != "1.4.4" {
		t.Fatalf("launcherVersion = %s, chcę 1.4.4", launcherVersion)
	}
}

// normalizeSourceLineEndings ujednolica CRLF/CR z checkoutu Windows do LF,
// żeby wyszukiwanie fragmentów źródła działało tak samo lokalnie i w CI.
func normalizeSourceLineEndings(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	return strings.ReplaceAll(src, "\r", "\n")
}

func TestNormalizeSourceLineEndingsCRLF(t *testing.T) {
	crlf := "func (a *launcherApp) switchSection(section int) {\r\n\tchanged := true\r\n\tif changed {\r\n\t}\r\n\tif a.layoutW > 0 {\r\n\t}\r\n\ta.applyVisibility()\r\n}"
	normalized := normalizeSourceLineEndings(crlf)
	if strings.Contains(normalized, "\r") {
		t.Fatalf("normalizacja zostawiła CR: %q", normalized)
	}
	changedEnd := strings.Index(normalized, "\n\t}\n\tif a.layoutW")
	applyIdx := strings.Index(normalized, "a.applyVisibility()")
	if changedEnd < 0 || applyIdx < changedEnd {
		t.Fatalf("CRLF nadal psuje wykrywanie applyVisibility: changedEnd=%d applyIdx=%d", changedEnd, applyIdx)
	}
}

// Regresja 1.4.4: read-only EDIT (logi) wysyła WM_CTLCOLORSTATIC, nie
// WM_CTLCOLOREDIT. ctlColor musi rozpoznać go po klasie i dać mu
// nieprzezroczyste tło, inaczej tekst rozmazuje się przy przewijaniu.
func TestReadonlyEditOpaqueBackgroundRegression(t *testing.T) {
	raw, err := os.ReadFile("main_windows.go")
	if err != nil {
		t.Fatal(err)
	}
	src := normalizeSourceLineEndings(string(raw))
	for _, required := range []string{
		`message == wmCtlColorStatic && strings.EqualFold(getClassName(hwnd), "Edit")`,
		"if isEdit || message == wmCtlColorListBox",
	} {
		if !strings.Contains(src, required) {
			t.Errorf("brak naprawy rozmazywania logów: %q", required)
		}
	}
	// Gałąź nieprzezroczysta musi stać przed przezroczystą dla etykiet.
	opaque := strings.Index(src, `proc(gdi32, "SetBkMode").Call(hdc, 2)`)
	transparent := strings.Index(src, `proc(gdi32, "SetBkMode").Call(hdc, 1)`)
	if opaque < 0 || transparent < 0 || opaque > transparent {
		t.Errorf("kolejność tła w ctlColor: opaque=%d transparent=%d", opaque, transparent)
	}
}
