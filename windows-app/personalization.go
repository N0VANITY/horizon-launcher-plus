package main

import (
	"strings"
	"unicode"
)

// Personalizacja wyglądu (1.4.0): domyślny ciemny granatowo-fioletowy
// wygląd z referencji Jakuba. Tło/mgławica i owner-draw są statyczne
// i cache'owane; bez animacji, timera hover i odmalowywania przy myszy.

const (
	defaultTheme         = "horizon"
	defaultAccent        = "fioletowy"
	defaultFontSize      = "normalna"
	defaultWindowOpacity = 100
	appearanceVersion    = 3
)

type personalizationOption struct {
	Key   string
	Label string
}

var themeOptions = []personalizationOption{
	{Key: "horizon", Label: "Horizon (ciemny fiolet)"},
	{Key: "jasny", Label: "Jasny"},
	{Key: "ciemny", Label: "Ciemny"},
	{Key: "zielony", Label: "Zielony (Minecraft)"},
	{Key: "fioletowy", Label: "Fioletowy"},
}

var accentOptions = []personalizationOption{
	{Key: "niebieski", Label: "Niebieski"},
	{Key: "zielony", Label: "Zielony"},
	{Key: "fioletowy", Label: "Fioletowy"},
	{Key: "pomaranczowy", Label: "Pomarańczowy"},
	{Key: "rozowy", Label: "Różowy"},
}

var fontSizeOptions = []personalizationOption{
	{Key: "mala", Label: "Mała"},
	{Key: "normalna", Label: "Normalna"},
	{Key: "duza", Label: "Duża"},
}

var windowOpacityOptions = []int{100, 95, 90, 85, 80}

func validPersonalizationKey(options []personalizationOption, key string) bool {
	for _, option := range options {
		if option.Key == key {
			return true
		}
	}
	return false
}

func personalizationOptionIndex(options []personalizationOption, key string) int {
	for i, option := range options {
		if option.Key == key {
			return i
		}
	}
	return 0
}

func personalizationLabels(options []personalizationOption) []string {
	labels := make([]string, len(options))
	for i, option := range options {
		labels[i] = option.Label
	}
	return labels
}

func validWindowOpacity(opacity int) bool {
	for _, option := range windowOpacityOptions {
		if option == opacity {
			return true
		}
	}
	return false
}

func windowOpacityIndex(opacity int) int {
	for i, option := range windowOpacityOptions {
		if option == opacity {
			return i
		}
	}
	return 0
}

// normalizePersonalization naprawia stare settings.json i nieprawidłowe
// wartości. Jednorazowa migracja 1.4.0: domyślny zielony motyw+akcent
// z 1.3.1 przechodzi na ciemny fiolet z referencji; świadomie inny
// motyw/akcent zostaje zachowany. Inne ustawienia nie są kasowane.
func normalizePersonalization(settings *LauncherSettings) {
	if settings.AppearanceVersion < appearanceVersion {
		if settings.AppearanceVersion < 2 &&
			(settings.Theme == "" || settings.Theme == "zielony") &&
			(settings.Accent == "" || settings.Accent == "zielony") {
			settings.Theme = defaultTheme
			settings.Accent = defaultAccent
		}
		// 1.4.4: stary jasnoniebieski wygląd ze zdjęć Jakuba wraca do
		// ciemnego granatu/fioletu z referencji. Inne świadome wybory
		// motywu/akcentu (np. horizon + niebieski) zostają bez zmian.
		if settings.Theme == "jasny" && settings.Accent == "niebieski" {
			settings.Theme = defaultTheme
			settings.Accent = defaultAccent
		}
		settings.AppearanceVersion = appearanceVersion
	}
	if !validPersonalizationKey(themeOptions, settings.Theme) {
		settings.Theme = defaultTheme
	}
	if !validPersonalizationKey(accentOptions, settings.Accent) {
		settings.Accent = defaultAccent
	}
	if !validPersonalizationKey(fontSizeOptions, settings.FontSize) {
		settings.FontSize = defaultFontSize
	}
	if !validWindowOpacity(settings.WindowOpacity) {
		settings.WindowOpacity = defaultWindowOpacity
	}
}

func resetPersonalization(settings *LauncherSettings) {
	settings.Theme = defaultTheme
	settings.Accent = defaultAccent
	settings.FontSize = defaultFontSize
	settings.WindowOpacity = defaultWindowOpacity
}

func fontScaleForSettings(settings LauncherSettings) float64 {
	switch settings.FontSize {
	case "mala":
		return 0.90
	case "duza":
		return 1.12
	default:
		return 1.0
	}
}

func windowOpacityAlpha(settings LauncherSettings) byte {
	opacity := settings.WindowOpacity
	if !validWindowOpacity(opacity) {
		opacity = defaultWindowOpacity
	}
	return byte((opacity*255 + 50) / 100)
}

// uiPalette przechowuje kolory jako COLORREF (0x00BBGGRR), tak jak Win32.
type uiPalette struct {
	BG           uint32
	BG2          uint32
	Header       uint32
	Sidebar      uint32
	Panel        uint32
	Card         uint32
	Card2        uint32
	Input        uint32
	Button       uint32
	Button2      uint32
	Border       uint32
	Text         uint32
	Muted        uint32
	SidebarText  uint32
	SidebarMuted uint32
	Accent       uint32
	Accent2      uint32
	Play         uint32
	Play2        uint32
	Success      uint32
	Dark         bool
}

func colorRGB(c uint32) (int32, int32, int32) {
	return int32(c & 0xFF), int32((c >> 8) & 0xFF), int32((c >> 16) & 0xFF)
}

func colorRef(r, g, b uint32) uint32 {
	return r | g<<8 | b<<16
}

func accentColor(accent string, dark bool) uint32 {
	if dark {
		switch accent {
		case "niebieski":
			return colorRef(108, 182, 255)
		case "fioletowy":
			return colorRef(167, 139, 250)
		case "pomaranczowy":
			return colorRef(255, 184, 107)
		case "rozowy":
			return colorRef(255, 143, 199)
		default: // zielony
			return colorRef(123, 216, 138)
		}
	}
	switch accent {
	case "niebieski":
		return colorRef(0, 90, 170)
	case "fioletowy":
		return colorRef(92, 58, 180)
	case "pomaranczowy":
		return colorRef(154, 68, 8)
	case "rozowy":
		return colorRef(165, 40, 110)
	default: // zielony
		return colorRef(34, 105, 42)
	}
}

func paletteForSettings(settings LauncherSettings) uiPalette {
	normalizePersonalization(&settings)
	var palette uiPalette
	switch settings.Theme {
	case "horizon":
		palette = uiPalette{
			BG: colorRef(8, 10, 18), BG2: colorRef(13, 15, 27),
			Header: colorRef(13, 16, 27), Sidebar: colorRef(10, 13, 22),
			Panel: colorRef(20, 24, 38), Card: colorRef(17, 21, 34),
			Card2: colorRef(23, 28, 44), Input: colorRef(24, 29, 45),
			Button: colorRef(24, 29, 45), Button2: colorRef(30, 36, 54),
			Border: colorRef(52, 60, 84), Text: colorRef(244, 246, 252),
			Muted: colorRef(178, 186, 205), SidebarText: colorRef(238, 241, 250),
			SidebarMuted: colorRef(164, 174, 196), Dark: true,
		}
	case "ciemny":
		palette = uiPalette{
			BG:           colorRef(23, 27, 33),
			Sidebar:      colorRef(16, 20, 26),
			Panel:        colorRef(34, 41, 51),
			Input:        colorRef(42, 51, 63),
			Border:       colorRef(58, 70, 84),
			Text:         colorRef(238, 243, 248),
			Muted:        colorRef(183, 194, 207),
			SidebarText:  colorRef(238, 243, 248),
			SidebarMuted: colorRef(170, 183, 198),
			Dark:         true,
		}
	case "zielony":
		palette = uiPalette{
			BG:           colorRef(244, 247, 240),
			Sidebar:      colorRef(220, 235, 221),
			Panel:        colorRef(255, 255, 255),
			Input:        colorRef(255, 255, 255),
			Border:       colorRef(185, 205, 187),
			Text:         colorRef(23, 37, 26),
			Muted:        colorRef(82, 99, 87),
			SidebarText:  colorRef(23, 37, 26),
			SidebarMuted: colorRef(74, 94, 78),
		}
	case "fioletowy":
		palette = uiPalette{
			BG:           colorRef(246, 242, 251),
			Sidebar:      colorRef(231, 221, 245),
			Panel:        colorRef(255, 255, 255),
			Input:        colorRef(255, 255, 255),
			Border:       colorRef(205, 190, 226),
			Text:         colorRef(42, 32, 56),
			Muted:        colorRef(102, 90, 120),
			SidebarText:  colorRef(42, 32, 56),
			SidebarMuted: colorRef(94, 80, 114),
		}
	default: // jasny
		palette = uiPalette{
			BG:           colorRef(245, 247, 250),
			Sidebar:      colorRef(232, 238, 245),
			Panel:        colorRef(255, 255, 255),
			Input:        colorRef(255, 255, 255),
			Border:       colorRef(200, 210, 220),
			Text:         colorRef(27, 36, 48),
			Muted:        colorRef(91, 104, 117),
			SidebarText:  colorRef(27, 36, 48),
			SidebarMuted: colorRef(84, 98, 112),
		}
	}
	if palette.BG2 == 0 {
		palette.BG2 = palette.BG
	}
	if palette.Header == 0 {
		palette.Header = palette.Sidebar
	}
	if palette.Card == 0 {
		palette.Card = palette.Panel
	}
	if palette.Card2 == 0 {
		palette.Card2 = palette.Panel
	}
	if palette.Button == 0 {
		palette.Button = palette.Panel
	}
	if palette.Button2 == 0 {
		palette.Button2 = palette.Panel
	}
	palette.Accent = accentColor(settings.Accent, palette.Dark)
	palette.Accent2 = palette.Accent
	palette.Play = palette.Accent
	palette.Play2 = palette.Accent
	if settings.Theme == "horizon" && settings.Accent == "fioletowy" {
		palette.Accent = colorRef(167, 139, 250)
		palette.Accent2 = colorRef(196, 181, 253)
		palette.Play = colorRef(76, 29, 149)
		palette.Play2 = colorRef(124, 58, 237)
	}
	if palette.Dark {
		palette.Success = colorRef(74, 222, 128)
	} else {
		palette.Success = colorRef(22, 101, 52)
	}
	return palette
}

// validAccountName odrzuca fragmenty JSON i techniczne wartości, które
// starszy parser mógł zapisać w cache jako nazwę konta (np. samo „{”
// z pretty-printowanego JSON-a bez rozpoznanego konta). Prawdziwa nazwa
// gracza/display name zaczyna się literą lub cyfrą i nie zawiera składni
// JSON, ścieżek ani cudzysłowów.
func validAccountName(name string) (string, bool) {
	name = strings.TrimSpace(strings.Trim(name, "\"'"))
	if name == "" || len([]rune(name)) > 64 {
		return "", false
	}
	switch strings.ToLower(name) {
	case "accounts", "account", "name", "username", "display_name",
		"displayname", "uuid", "id", "selected", "state", "status",
		"null", "true", "false", "brak", "none":
		return "", false
	}
	for i, r := range name {
		if i == 0 && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return "", false
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			continue
		}
		switch r {
		case ' ', '_', '-', '.', '@':
			continue
		default:
			return "", false
		}
	}
	return name, true
}

// profileDisplayName wybiera nazwę profilu w prawym górnym rogu:
// wybrane konto Horizona, potem cache/ostatni wybór, a bez konta
// czytelny stan zamiast pustego miejsca. Nieprawidłowy cache z JSON-a
// nigdy nie trafia do nagłówka ani awatara.
func profileDisplayName(accounts []AccountInfo, selected, cached string, known bool) string {
	selectedName, _ := validAccountName(selected)
	for _, acc := range accounts {
		if acc.Selected || (selectedName != "" && acc.Name == selectedName) {
			if name, ok := validAccountName(acc.Name); ok {
				return name
			}
		}
	}
	for _, acc := range accounts {
		if name, ok := validAccountName(acc.Name); ok {
			return name
		}
	}
	if name, ok := validAccountName(cached); ok {
		return name
	}
	if selectedName != "" {
		return selectedName
	}
	if known {
		return "Niezalogowany"
	}
	return "Profil"
}

func profileInitial(name string) string {
	if valid, ok := validAccountName(name); ok {
		for _, r := range valid {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return strings.ToUpper(string(r))
			}
		}
	}
	if strings.TrimSpace(name) == "Niezalogowany" {
		return "N"
	}
	return "P"
}
