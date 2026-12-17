package main

// Personalizacja wyglądu (1.3.1): wyłącznie płaskie kolory i standardowe
// kontrolki Win32. Bez obrazów tła, animacji, gradientów i hover —
// zmiana motywu odmalowuje okno raz, ruch myszy nie robi nic.

const (
	defaultTheme         = "zielony"
	defaultAccent        = "zielony"
	defaultFontSize      = "normalna"
	defaultWindowOpacity = 100
)

type personalizationOption struct {
	Key   string
	Label string
}

var themeOptions = []personalizationOption{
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

// normalizePersonalization naprawia stare settings.json (bez nowych pól)
// i nieprawidłowe wartości, zawsze wracając do bezpiecznych domyślnych.
func normalizePersonalization(settings *LauncherSettings) {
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
	Sidebar      uint32
	Panel        uint32
	Input        uint32
	Border       uint32
	Text         uint32
	Muted        uint32
	SidebarText  uint32
	SidebarMuted uint32
	Accent       uint32
	Dark         bool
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
			return colorRef(183, 156, 255)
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
	palette.Accent = accentColor(settings.Accent, palette.Dark)
	return palette
}
