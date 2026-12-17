package main

import "math"

// Siatka GUI 1.4.4.
//
// Wszystkie sekcje projektujemy w jednym układzie współrzędnych:
//   - sidebar: x 0..208,
//   - nagłówek: y 0..104,
//   - treść: x 236..1180 (944 px), y 148..768 (620 px).
//
// Nie ma ukrytej transformacji y/h ani jednej mega-karty. Przy zmianie
// rozmiaru okna treść dostaje płynną szerokość z limitem, sidebar i
// profil trzymają się krawędzi, a czcionka zależy głównie od DPI i
// ustawienia użytkownika, nie od tego, czy okno jest zmaksymalizowane.
const (
	designW        = 1220
	designH        = 792
	sidebarW       = 208
	headerH        = 104
	contentX       = 236
	contentW       = 944
	contentTop     = 148
	contentBottom  = 768
	contentDesignH = contentBottom - contentTop

	gridGap       = 16
	gridPad       = 24
	gridRow       = 40
	gridRowSmall  = 36
	gridLabelH    = 20
	gridCardTitle = 36
)

type layoutMetrics struct {
	ClientW, ClientH int32
	FontScale        float64
	SidebarW         int32
	HeaderH          int32
	ContentX         int32
	ContentY         int32
	ContentW         int32
	ContentH         int32
	ScaleX           float64
	ScaleY           float64
}

func clampFloat(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}

func round32(v float64) int32 {
	if v < 0 {
		return -int32(-v + 0.5)
	}
	return int32(v + 0.5)
}

// computeLayoutMetrics liczy responsywną geometrię bez Win32, dzięki
// czemu testy mogą sprawdzić normalne, małe i zmaksymalizowane okna.
//
//   - 1220x760: układ projektowy 1:1,
//   - 1366x689: treść wypełnia szerokość, wiersze lekko niższe,
//   - 1920x1001: treść ma limit szerokości i jest wyśrodkowana w
//     strefie po prawej stronie sidebara; nic nie rozjeżdża się na
//     cały pulpit, a nadmiar wysokości trafia do list/editów przez
//     ScaleY z limitem i wyśrodkowanie bloku treści.
func computeLayoutMetrics(clientW, clientH int32, dpiScale, userFont float64) layoutMetrics {
	if clientW < 320 {
		clientW = 320
	}
	if clientH < 320 {
		clientH = 320
	}
	if dpiScale <= 0 {
		dpiScale = 1
	}
	if userFont <= 0 {
		userFont = 1
	}
	// Czcionka: DPI × wybór użytkownika, z łagodną korektą dla bardzo
	// niskich okien. Maksymalizacja nie robi liter gigantycznych.
	heightFit := float64(clientH) / 760
	fontScale := dpiScale * userFont * clampFloat(heightFit, 0.90, 1.06)

	sidebar := round32(sidebarW * fontScale)
	header := round32(headerH * fontScale)
	pad := round32(gridPad * fontScale)
	availableW := clientW - sidebar - 2*pad
	maxContentW := round32(1080 * fontScale)
	contentWidth := availableW
	if contentWidth > maxContentW {
		contentWidth = maxContentW
	}
	if contentWidth < 320 {
		contentWidth = 320
	}
	contentLeft := sidebar + (clientW-sidebar-contentWidth)/2
	if contentLeft < sidebar+8 {
		contentLeft = sidebar + 8
	}

	availableH := clientH - header - round32(36*fontScale)
	scaleY := clampFloat(float64(availableH)/contentDesignH, 0.72, 1.18)
	contentHeight := round32(contentDesignH * scaleY)
	contentTopPx := header + round32(18*fontScale)
	if extra := clientH - contentTopPx - contentHeight; extra > round32(24*fontScale) {
		contentTopPx += (extra - round32(20*fontScale)) / 2
	}

	return layoutMetrics{
		ClientW: clientW, ClientH: clientH,
		FontScale: fontScale,
		SidebarW:  sidebar,
		HeaderH:   header,
		ContentX:  contentLeft,
		ContentY:  contentTopPx,
		ContentW:  contentWidth,
		ContentH:  contentHeight,
		ScaleX:    float64(contentWidth) / contentW,
		ScaleY:    scaleY,
	}
}

// mapContentRect przelicza prostokąt projektowy sekcji na piksele klienta.
func (m layoutMetrics) mapContentRect(x, y, w, h int32) (int32, int32, int32, int32) {
	px := m.ContentX + round32(float64(x-contentX)*m.ScaleX)
	py := m.ContentY + round32(float64(y-contentTop)*m.ScaleY)
	pw := round32(float64(w) * m.ScaleX)
	ph := round32(float64(h) * m.ScaleY)
	if pw < 1 {
		pw = 1
	}
	if ph < 1 {
		ph = 1
	}
	return px, py, pw, ph
}

// gridColumns dzieli szerokość treści na równe kolumny z równymi
// odstępami. Zwraca x i szerokości w współrzędnych projektowych.
func gridColumns(count int) ([]int32, []int32) {
	if count < 1 {
		count = 1
	}
	totalGap := int32(gridGap * (count - 1))
	base := (contentW - totalGap) / int32(count)
	xs := make([]int32, count)
	ws := make([]int32, count)
	x := int32(contentX)
	for i := 0; i < count; i++ {
		w := base
		if i == count-1 {
			w = contentX + contentW - x
		}
		xs[i], ws[i] = x, w
		x += w + gridGap
	}
	return xs, ws
}
