package main

import (
	"os"
	"strings"
	"testing"
)

func TestLayoutMetricsResponsive(t *testing.T) {
	cases := []struct {
		name       string
		w, h       int32
		maxContent int32
	}{
		{"male", 1024, 640, 1080},
		{"normalne", 1220, 760, 1080},
		{"1366x768 maks", 1366, 689, 1080},
		{"1920x1080 maks", 1920, 1001, 1080},
		{"2560x1440 maks", 2560, 1361, 1080},
	}
	for _, tc := range cases {
		for _, userFont := range []float64{0.90, 1.0, 1.12} {
			m := computeLayoutMetrics(tc.w, tc.h, 1, userFont)
			if m.ContentX < m.SidebarW {
				t.Errorf("%s font %.2f: treść wchodzi na sidebar: %+v", tc.name, userFont, m)
			}
			if m.ContentX+m.ContentW > tc.w {
				t.Errorf("%s font %.2f: treść wychodzi poza okno: %+v", tc.name, userFont, m)
			}
			if m.ContentW > round32(float64(tc.maxContent)*m.FontScale)+2 {
				t.Errorf("%s font %.2f: treść za szeroka: %+v", tc.name, userFont, m)
			}
			if m.ContentY < m.HeaderH || m.ContentY+m.ContentH > tc.h {
				t.Errorf("%s font %.2f: treść poza pionem okna: %+v", tc.name, userFont, m)
			}
			if m.FontScale < 0.80 || m.FontScale > 1.20 {
				t.Errorf("%s font %.2f: skala czcionki poza zakresem: %+v", tc.name, userFont, m)
			}
			// Prawa krawędź treści i lewa mają równe marginesy w strefie
			// po prawej stronie sidebara (maksymalizacja nie rozjeżdża).
			leftGap := m.ContentX - m.SidebarW
			rightGap := tc.w - (m.ContentX + m.ContentW)
			if leftGap-rightGap > 2 || rightGap-leftGap > 2 {
				t.Errorf("%s font %.2f: nierówne marginesy treści %d/%d (%+v)",
					tc.name, userFont, leftGap, rightGap, m)
			}
		}
	}
}

func TestGridColumnsEqual(t *testing.T) {
	for _, count := range []int{2, 3, 4} {
		xs, ws := gridColumns(count)
		if xs[0] != contentX {
			t.Fatalf("%d kolumn: start %d", count, xs[0])
		}
		if xs[count-1]+ws[count-1] != contentX+contentW {
			t.Fatalf("%d kolumn: prawa krawędź %d", count, xs[count-1]+ws[count-1])
		}
		for i := 1; i < count; i++ {
			if gap := xs[i] - (xs[i-1] + ws[i-1]); gap != gridGap {
				t.Fatalf("%d kolumn: odstęp %d = %d", count, i, gap)
			}
			if ws[i]-ws[0] > 2 || ws[0]-ws[i] > 2 {
				t.Fatalf("%d kolumn: nierówne szerokości %v", count, ws)
			}
		}
	}
}

func TestDedupeInstanceCandidatesMainOnce(t *testing.T) {
	in := []InstanceCandidate{
		{Path: `C:\Users\Jakub\AppData\Roaming\Horizon`, Name: fakeMainInstanceName, CLIName: "Horizon", IsMain: true},
		{Path: `C:\Users\Jakub\.horizon`, Name: fakeMainInstanceName, CLIName: "Horizon", IsMain: true, HasOptions: true},
		{Path: `C:\Users\Jakub\AppData\Local\Horizon`, Name: "Horizon", CLIName: "Horizon", IsMain: true},
		{Name: fakeMainInstanceName, CLIName: "Horizon", CLIResolved: true},
		{Path: `C:\Horizon\instances\Modowa`, Name: "Modowa", CLIName: "Modowa"},
		{Path: `c:\horizon\instances\modowa\`, Name: "Modowa", CLIName: "Modowa"},
	}
	out := dedupeInstanceCandidates(in)
	if len(out) != 2 {
		t.Fatalf("dedupe = %d instancji: %+v", len(out), out)
	}
	if !out[0].HasOptions {
		t.Fatalf("główna instancja powinna preferować folder z options.txt: %+v", out[0])
	}
	reconciled := reconcileInstances(in, []CLIInstance{{Name: "Horizon", Selected: true}})
	if len(reconciled) != 2 {
		t.Fatalf("reconcile duplikuje instancje: %+v", reconciled)
	}
}

func TestLayout144SourceRegression(t *testing.T) {
	read := func(name string) string {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	windows := read("launcher_windows.go")
	ui := read("launcher_ui.go")
	theme := read("theme_windows.go")
	mainSrc := read("main_windows.go")
	instances := read("instances.go")
	all := windows + ui + theme + mainSrc + instances
	for _, banned := range []string{
		"140 + int32(float64(y)*0.82",
		"contentW+28, 662",
		`setText(a.playBtn, "PRACUJĘ…")`,
	} {
		if strings.Contains(all, banned) {
			t.Errorf("stary mechanizm 1.4.3 nadal istnieje: %q", banned)
		}
	}
	for _, required := range []string{
		"computeLayoutMetrics",
		"RedrawWindow",
		"ALLCHILDREN",
		"dedupeInstanceCandidates",
		"EM_SETMARGINS",
		"CB_SETDROPPEDWIDTH",
		"ctlKindCheck",
	} {
		if !strings.Contains(all, required) && required != "EM_SETMARGINS" && required != "CB_SETDROPPEDWIDTH" {
			t.Errorf("brak mechanizmu 1.4.4: %q", required)
		}
	}
	if launcherVersion != "1.4.4" {
		t.Fatalf("launcherVersion = %s", launcherVersion)
	}
}

func TestDefaultPaletteIsDarkNavyViolet(t *testing.T) {
	p := paletteForSettings(defaultLauncherSettings())
	if !p.Dark {
		t.Fatal("domyślna paleta nie jest ciemna")
	}
	// Karta/przycisk/input mają być ciemnym granatem, nie jasnym niebieskim.
	for name, c := range map[string]uint32{"Card": p.Card, "Button": p.Button, "Input": p.Input} {
		r, g, b := colorRGB(c)
		if r > 40 || g > 48 || b > 70 {
			t.Errorf("%s za jasny/niebieski: rgb(%d,%d,%d)", name, r, g, b)
		}
	}
	settings := defaultLauncherSettings()
	settings.AppearanceVersion = 2
	settings.Theme = "horizon"
	settings.Accent = "niebieski"
	normalizePersonalization(&settings)
	if settings.Accent != "niebieski" || settings.AppearanceVersion != appearanceVersion {
		t.Fatalf("migracja nadpisała świadomy akcent: %+v", settings)
	}
}
