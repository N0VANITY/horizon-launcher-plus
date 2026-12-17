package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestPersonalizationDefaultsAndOldSettingsMigration(t *testing.T) {
	defaults := defaultLauncherSettings()
	if defaults.Theme != defaultTheme || defaults.Accent != defaultAccent ||
		defaults.FontSize != defaultFontSize ||
		defaults.WindowOpacity != defaultWindowOpacity {
		t.Fatalf("domyślna personalizacja: %+v", defaults)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	old := []byte(`{"selected_instance_name":"Horizon","preset":"zbalansowany","while_playing":"stay","check_updates_on_start":true}`)
	if err := os.WriteFile(path, old, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadLauncherSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Theme != defaultTheme || loaded.Accent != defaultAccent ||
		loaded.FontSize != defaultFontSize ||
		loaded.WindowOpacity != defaultWindowOpacity {
		t.Fatalf("stare ustawienia nie dostały domyślnej personalizacji: %+v", loaded)
	}
}

func TestPersonalizationValidationAndRoundTrip(t *testing.T) {
	settings := defaultLauncherSettings()
	settings.Theme = "nie-ma-takiego"
	settings.Accent = ""
	settings.FontSize = "ogromna"
	settings.WindowOpacity = 37
	normalizePersonalization(&settings)
	if settings.Theme != defaultTheme || settings.Accent != defaultAccent ||
		settings.FontSize != defaultFontSize ||
		settings.WindowOpacity != defaultWindowOpacity {
		t.Fatalf("nieprawidłowe wartości nie wróciły do domyślnych: %+v", settings)
	}

	settings.Theme = "ciemny"
	settings.Accent = "fioletowy"
	settings.FontSize = "duza"
	settings.WindowOpacity = 85
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := saveLauncherSettings(path, settings); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadLauncherSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Theme != "ciemny" || loaded.Accent != "fioletowy" ||
		loaded.FontSize != "duza" || loaded.WindowOpacity != 85 {
		t.Fatalf("personalizacja po zapisie/odczycie: %+v", loaded)
	}
	if got := fontScaleForSettings(loaded); got != 1.12 {
		t.Fatalf("skala dużej czcionki = %v", got)
	}
	if got := windowOpacityAlpha(loaded); got != 217 {
		t.Fatalf("alpha dla 85%% = %d, chcę 217", got)
	}

	resetPersonalization(&loaded)
	if loaded.Theme != defaultTheme || loaded.Accent != defaultAccent ||
		loaded.FontSize != defaultFontSize ||
		loaded.WindowOpacity != defaultWindowOpacity {
		t.Fatalf("reset personalizacji: %+v", loaded)
	}
}

func colorLuminance(color uint32) float64 {
	channel := func(value uint32) float64 {
		v := float64(value) / 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(color&0xFF) +
		0.7152*channel((color>>8)&0xFF) +
		0.0722*channel((color>>16)&0xFF)
}

func contrastRatio(a, b uint32) float64 {
	la, lb := colorLuminance(a), colorLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestPersonalizationPalettesAreReadable(t *testing.T) {
	for _, theme := range themeOptions {
		for _, accent := range accentOptions {
			settings := defaultLauncherSettings()
			settings.Theme = theme.Key
			settings.Accent = accent.Key
			palette := paletteForSettings(settings)
			pairs := []struct {
				name string
				fg   uint32
				bg   uint32
			}{
				{"tekst/tło", palette.Text, palette.BG},
				{"tekst/panel", palette.Text, palette.Panel},
				{"tekst/pole", palette.Text, palette.Input},
				{"sidebar", palette.SidebarText, palette.Sidebar},
				{"akcent/tło", palette.Accent, palette.BG},
				{"akcent/sidebar", palette.Accent, palette.Sidebar},
			}
			for _, pair := range pairs {
				if ratio := contrastRatio(pair.fg, pair.bg); ratio < 4.5 {
					t.Errorf("%s/%s %s: kontrast %.2f < 4.5",
						theme.Key, accent.Key, pair.name, ratio)
				}
			}
		}
	}
}
