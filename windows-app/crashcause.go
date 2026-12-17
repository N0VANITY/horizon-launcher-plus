package main

import "strings"

// crashCause jest czytelnym wyjaśnieniem błędu po polsku. Surowy log
// zostaje w diagnostyce, ale użytkownik najpierw widzi: co się stało,
// prawdopodobną przyczynę i co zrobić.
type crashCause struct {
	Kind   string
	Title  string
	What   string
	Cause  string
	Action string
}

func (c crashCause) Text() string {
	return c.Title + "\n\nCo się stało: " + c.What +
		"\nPrawdopodobna przyczyna: " + c.Cause +
		"\nCo zrobić: " + c.Action
}

func (c crashCause) Short() string {
	return c.Title + " — " + c.Action
}

// previousSessionLog wycina z ogona logu ostatnią sesję przed bieżącym
// startem. diagInit woła to przed dopisaniem własnego nagłówka startu.
func previousSessionLog(tail string) string {
	const marker = "=== " + launcherName + " "
	idx := strings.LastIndex(tail, marker)
	if idx < 0 {
		// Starszy log mógł mieć inny zapis nagłówka; klasyfikator i tak
		// poradzi sobie z całym ogonem.
		return tail
	}
	// Cofnij się do początku linii z nagłówkiem sesji.
	if lineStart := strings.LastIndex(tail[:idx], "\n"); lineStart >= 0 {
		idx = lineStart + 1
	}
	return tail[idx:]
}

func containsAny(s string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}

// classifyCrashCause rozpoznaje przyczynę z logu poprzedniej sesji albo
// z bieżącego komunikatu błędu. Kolejność jest celowa: konkretne dowody
// (panika, RAM, mod, timeout) wygrywają z ogólnym brakiem Horizona.
func classifyCrashCause(text string) crashCause {
	lower := strings.ToLower(text)

	switch {
	case containsAny(lower, "panika", "panic:", "goroutine "):
		return crashCause{
			Kind:   "panika",
			Title:  "Launcher napotkał wewnętrzny błąd",
			What:   "program przerwał operację przez błąd w kodzie launchera.",
			Cause:  "to nie wygląda na winę moda ani konta — w logu jest zapisana panika launchera.",
			Action: "uruchom launcher jeszcze raz; jeśli wróci, wyślij raport z sekcji „Logi i diagnostyka”.",
		}
	case containsAny(lower,
		"out of memory", "cannot allocate memory", "brak pamięci",
		"brak pamieci", "nie ma wystarczającej ilości pamięci",
		"memory allocation failed", "killed (oom", "oom-kill"):
		return crashCause{
			Kind:   "ram",
			Title:  "Zabrakło pamięci RAM albo komputer był przeciążony",
			What:   "operacja została przerwana, bo system nie miał dość wolnej pamięci.",
			Cause:  "log wprost wskazuje brak RAM/przeciążenie, np. przy dużej paczce modów albo dalekim widoku.",
			Action: "zamknij zbędne programy, wybierz preset „Wydajność” i spróbuj ponownie z mniejszą liczbą modów.",
		}
	case containsAny(lower,
		"wymaga portu", "requires a port", "niezgodny mod", "mod niezgodny",
		"incompatible mod", "was left out of this build",
		"doesn't say what it uses", "nie pasuje do tego buildu"):
		return crashCause{
			Kind:   "mod-niezgodny",
			Title:  "Mod jest niezgodny z Horizonem albo wymaga portu",
			What:   "Horizon pominął mod albo nie mógł go zbudować dla tej wersji gry.",
			Cause:  "mod Java może zawierać kod, którego Horizon nie wykona automatycznie; same dane i grafiki to za mało.",
			Action: "wyłącz ten mod albo wybierz jego wersję dla Horizona (.hmod). Reszta gry może działać bez niego.",
		}
	case containsAny(lower,
		"brak wymaganego moda", "missing required mod", "missing dependency",
		"required mod", "brak zależności", "brak zaleznosci",
		"depends on", "wymagana zależność"):
		return crashCause{
			Kind:   "mod-brak",
			Title:  "Brakuje wymaganego moda",
			What:   "wybrany mod potrzebuje innego moda, którego nie ma w instancji.",
			Cause:  "zależność moda nie została zainstalowana albo jest wyłączona.",
			Action: "doinstaluj brakujący mod wskazany w raporcie zgodności albo wyłącz mod, który go wymaga.",
		}
	case containsAny(lower,
		"konwersja .jar", "konwersji .jar", "conversion failed",
		"błąd konwersji", "blad konwersji", "nie udało się przekonwertować",
		"nie udalo sie przekonwertowac", "jar -> .hmod", "jar → .hmod"):
		return crashCause{
			Kind:   "konwersja",
			Title:  "Nie udało się przekonwertować moda .jar na .hmod",
			What:   "launcher nie mógł przygotować tego moda dla Horizona.",
			Cause:  "plik może być uszkodzony, przeznaczony dla innej wersji gry albo zawierać kod wymagający ręcznego portu.",
			Action: "sprawdź wersję moda dla Minecrafta, pobierz go ponownie z oficjalnego źródła albo wybierz wersję .hmod.",
		}
	case containsAny(lower,
		"limit czasu", "timeout", "timed out", "deadline exceeded",
		"przekroczono czas"):
		return crashCause{
			Kind:   "timeout",
			Title:  "Oficjalny Horizon nie odpowiedział na czas",
			What:   "polecenie do oficjalnego launchera trwało za długo i zostało przerwane.",
			Cause:  "słaby komputer, wolny dysk/sieć albo zawieszony proces oficjalnego Horizona.",
			Action: "poczekaj chwilę i kliknij „Odśwież status”; jeśli wraca, zamknij oficjalny Horizon i uruchom launcher ponownie.",
		}
	case containsAny(lower,
		"wątek ui nie odpowiada", "watek ui nie odpowiada",
		"ui nie odpowiada", "[watchdog]"):
		if containsAny(lower, "cli=false", "instancji=0",
			"nie znaleziono oficjalnego", "brak oficjalnego horizona") {
			return crashCause{
				Kind:   "ui-odswiezanie-brak-horizona",
				Title:  "Poprzednia wersja zawiesiła interfejs po starcie",
				What:   "okno otworzyło się, ale podczas odświeżania statusu przestało odpowiadać i sesja nie zamknęła się czysto. Launcher nie znalazł też oficjalnego Horizona ani instancji.",
				Cause:  "wątek okna nie był przypięty do wątku komunikatów Windows, a brak Horizona nie był obsłużony jako spokojny status. To nie wygląda na brak RAM ani winę moda.",
				Action: "w wersji 1.4.2 poprawiono wątek okna i obsługę braku Horizona. Jeśli status pokaże brak Horizona, zainstaluj go w sekcji „Instalacja i aktualizacje”.",
			}
		}
		return crashCause{
			Kind:   "ui-zawis",
			Title:  "Interfejs launchera zawiesił się",
			What:   "okno przestało odpowiadać podczas pracy, najczęściej przy odświeżaniu statusu albo starcie.",
			Cause:  "wątek okna nie przetwarzał komunikatów Windows; w 1.4.2 wątek UI jest przypięty do wątku komunikatów.",
			Action: "uruchom wersję 1.4.2 i poczekaj kilka sekund po starcie. Jeśli zawis wróci, wyślij raport z logów.",
		}
	case containsAny(lower,
		"cli=false", "nie znaleziono oficjalnego launchera",
		"nie znaleziono oficjalnego horizona", "brak horizona",
		"horizon-launcher.exe: nie znaleziono"):
		return crashCause{
			Kind:   "brak-horizona",
			Title:  "Nie znaleziono oficjalnego Horizona",
			What:   "launcher Plus działa, ale nie ma jeszcze oficjalnego Horizona, który obsługuje konto i silnik gry.",
			Cause:  "oficjalny Horizon nie jest zainstalowany albo launcher nie zna jego ścieżki.",
			Action: "przejdź do sekcji „Instalacja i aktualizacje” i zainstaluj oficjalny Horizon.",
		}
	case containsAny(lower,
		"brak instancji", "instancji=0", "no instance",
		"brak zalogowanego konta", "brak wybranego konta",
		"nie zalogowano", "no account"):
		return crashCause{
			Kind:   "brak-instancji-konta",
			Title:  "Brakuje instancji albo zalogowanego konta",
			What:   "nie można jeszcze uruchomić gry, bo nie ma wybranej instancji lub konta Microsoft z Minecraftem.",
			Cause:  "instancja/konto nie zostały jeszcze utworzone w oficjalnym Horizonie albo status nie zdążył się odświeżyć.",
			Action: "zaloguj konto Microsoft, utwórz lub wybierz instancję i kliknij „Odśwież status”.",
		}
	default:
		return crashCause{
			Kind:   "nieznana",
			Title:  "Poprzednia sesja nie zamknęła się czysto",
			What:   "launcher został zamknięty siłowo albo przerwał pracę bez zapisania dokładnej przyczyny.",
			Cause:  "z dostępnego logu nie da się uczciwie wskazać jednej przyczyny.",
			Action: "jeśli problem wróci, zapisz raport w sekcji „Logi i diagnostyka” i wyślij go do sprawdzenia.",
		}
	}
}
