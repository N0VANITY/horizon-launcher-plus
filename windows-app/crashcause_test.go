package main

import (
	"strings"
	"testing"
)

// Fixture z rzeczywistego logu Jakuba (1.4.1, 2026-12-17): okno wstało
// szybko, ale UI przestało odpowiadać podczas odświeżania, a oficjalnego
// Horizona/instancji nie znaleziono.
const jakub141Log = `2026-12-17 16:19:31.009 [INFO] [start] === Horizon Launcher Plus 1.4.1 start === system=windows/amd64 go=go1.22.12 pid=8836 poprzednie_zamkniecie=czyste/brak
2026-12-17 16:19:31.063 [INFO] [start] okno główne utworzone w 78ms od startu procesu
2026-12-17 16:19:31.101 [INFO] [odswiezanie] start etapowy (pełne=true, generacja=1)
2026-12-17 16:19:31.114 [INFO] [odswiezanie] etap lokalny: cli=false instancji=0
2026-12-17 16:19:31.115 [INFO] [odswiezanie] zakończono w 14ms
2026-12-17 16:19:37.015 [WARN] [watchdog] Wątek UI nie odpowiada od 3.941s. Ostatnia operacja: odswiezanie
`

func TestClassifyJakub141Log(t *testing.T) {
	cause := classifyCrashCause(previousSessionLog(jakub141Log))
	if cause.Kind != "ui-odswiezanie-brak-horizona" {
		t.Fatalf("kind=%q, chcę ui-odswiezanie-brak-horizona\n%s", cause.Kind, cause.Text())
	}
	for _, want := range []string{
		"zawiesiła interfejs", "odświeżania statusu",
		"nie znalazł też oficjalnego Horizona ani instancji",
		"1.4.3 poprawiono wątek okna", "Instalacja i aktualizacje",
		"nie wygląda na brak RAM ani winę moda",
	} {
		if !strings.Contains(cause.Text(), want) {
			t.Errorf("przyczyna nie zawiera %q:\n%s", want, cause.Text())
		}
	}
}

func TestClassifyCrashCauses(t *testing.T) {
	cases := []struct {
		name, log, kind string
	}{
		{"mod niezgodny", "horizon_plus_zoom was left out of this build: doesn't say what it uses", "mod-niezgodny"},
		{"mod wymaga portu", "mod wymaga portu na Horizon", "mod-niezgodny"},
		{"brak moda", "missing required mod: fabric-api", "mod-brak"},
		{"konwersja", "błąd konwersji .jar -> .hmod: uszkodzony zip", "konwersja"},
		{"ram", "java.lang.OutOfMemoryError: Java heap space / out of memory", "ram"},
		{"timeout", "polecenie CLI: limit czasu 12s przekroczony", "timeout"},
		{"panika", "[CRITICAL] [ui] PANIKA: index out of range", "panika"},
		{"brak horizona", "etap lokalny: cli=false", "brak-horizona"},
		{"brak instancji", "brak instancji — utwórz w oficjalnym Horizon", "brak-instancji-konta"},
		{"nieznana", "sesja urwana bez wpisu", "nieznana"},
	}
	for _, c := range cases {
		if got := classifyCrashCause(c.log); got.Kind != c.kind {
			t.Errorf("%s: kind=%q, chcę %q (%s)", c.name, got.Kind, c.kind, got.Text())
		}
	}
}

func TestPreviousSessionLogCutsCurrentSession(t *testing.T) {
	tail := jakub141Log +
		"2026-12-17 16:20:55.806 [INFO] [start] === Horizon Launcher Plus 1.4.1 start === poprzednie_zamkniecie=NIEPRAWIDŁOWE\n"
	prev := previousSessionLog(tail)
	// diagInit klasyfikuje przed dopisaniem bieżącego startu; helper ma
	// zwracać ostatnią sesję z ogona, więc tu dostajemy sesję 16:20.
	if !strings.Contains(prev, "16:20:55") {
		t.Fatalf("previousSessionLog nie wyciął ostatniej sesji:\n%s", prev)
	}
}
