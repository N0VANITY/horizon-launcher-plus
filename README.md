# Horizon Launcher Plus 1.2.3 — pełny polski launcher Horizona

## Pobieranie

Gotowy plik Windows **`horizon-launcher-plus.exe`** pobierzesz z zakładki
**Releases** tego repozytorium (najnowsza opublikowana wersja: **v1.2.2**; kod w repozytorium to **1.2.3**). Uwaga:
kod w repozytorium i pobieralny Release to dwie różne rzeczy — plik do
pobrania pojawia się w Releases dopiero po zbudowaniu go przez workflow
GitHub Actions. Program jest niepodpisany, więc SmartScreen
może pokazać ostrzeżenie: „Więcej informacji → Uruchom mimo to". To główny punkt wejścia do gry: start, instalacja, instancje,
wersje, mody i paczki, ustawienia widoku, serwery, logi i ustawienia
launchera w jednym nowoczesnym, ciemnym polskim interfejsie.

Wersja 1.2.3 dodaje porządne logi diagnostyczne i dalszą optymalizację.
Launcher zapisuje każdy etap (start, odświeżanie, polecenia oficjalnego
Horizona z czasem i kodem wyjścia, instalację zoomu, GRAJ krok po kroku,
błędy i paniki) do `%APPDATA%\HorizonLauncherPlus\logs\launcher.log`
(rotacja: maks. 3 pliki po 2 MiB, zapis asynchroniczny, tokeny/hasła/kody
maskowane). Po nieprawidłowym zamknięciu następny start o tym informuje
i proponuje otwarcie folderu logów. W sekcji „Logi i diagnostyka” są
przyciski „Kopiuj raport diagnostyczny” i „Zapisz raport do wysłania”
(jeden plik .txt ze statusem, czasami operacji, ostatnimi błędami i ogonem
logu), podgląd logu, folder logów i czyszczenie. Optymalizacje: cache
pędzli/piór GDI, mniej pasów gradientu, layout pomijający niezmienione
kontrolki i jedno odmalowanie, przełączanie sekcji tylko ze zmianą
widoczności, hash sygnatur list, limit rozmiaru wyjścia CLI i odczytu
logów, timeouty poleceń pomocniczych, recover panik w goroutine'ach
i obsłudze komunikatów oraz watchdog zacięć UI (ostrzeżenie w logu po
3 s bez odpowiedzi, z ostatnią operacją).

Wersja 1.2.2 naprawia odrzucanie wbudowanego zoomu przez aktualny
Horizon (komunikat „doesn't say what it uses”): paczka zoomu zawiera
teraz `uses.json` wygenerowane oficjalnym narzędziem modów Horizona
i jest przypięta do aktualnego buildu gry, a stara wadliwa paczka
z wersji 1.2.1 jest automatycznie zastępowana nową (z kopią zapasową).
Gdyby Horizon mimo to pominął zoom, launcher zapyta, czy grać bez
niego, zamiast blokować grę. Wersja 1.2.1 naprawiła błąd GRAJ
„No instance Horizon (główna)”, zawieszanie interfejsu przy
odświeżaniu i uprościła ekran Start. Wbudowany, praktycznie
nielimitowany zoom z wersji 1.2.0 zostaje: w grze
przytrzymaj klawisz **C** i kręć kółkiem myszy — bez limitu 10×/50×
(jedyny bezpiecznik to 1 000 000× przeciw przepełnieniu liczb). Zoom jest
osadzony w pliku `.exe`, sam instaluje się i włącza dla wybranej instancji
przy uruchomieniu gry; pierwszy raz oficjalny launcher Horizona kompiluje
jego kod natywny po jednorazowej zgodzie w launcherze. Nie trzeba pobierać
żadnego osobnego moda. GUI z wersji 1.1.0 i legalne logowanie przez
oficjalny Horizon pozostają bez zmian.

Silnik gry, logowanie Microsoft, weryfikacja własności Minecraft: Java
Edition, pobieranie plików z Mojanga i podpisane aktualizacje wykonuje
**oficjalny launcher Horizona**, którym sterujemy przez jego udokumentowane
CLI. Nie wyciągamy tokenów, nie używamy rejestracji Azure Horizona i nie
dołączamy plików Mojanga. Gra wymaga własnego konta Microsoft z Minecraft:
Java Edition.

## Sekcje

- **Start / Graj** — status, instancja/build/konto, GRAJ, presety widoku,
  dołączanie kodem zaproszenia.
- **Instalacja i aktualizacje** — oficjalny instalator z weryfikacją
  rozmiaru/SHA-256, aktualizacje, przygotowanie gry.
- **Instancje** — tworzenie, klonowanie, eksport/import, usuwanie z kopią.
- **Wersje/buildy** — zainstalowane/dostępne, przypinanie do instancji.
- **Mody i paczki** — przeciągnij `.jar/.mrpack/.hmod/.zip`: polski raport
  zgodności, konwersja z cache przy instalacji, rejestr/Modrinth,
  resource/shader/data packi.
- **Ustawienia gry** — presety, render distance, LOD do 1024, wbudowany
  zoom bez limitu (C + kółko myszy) ze statusem i przyciskiem instalacji,
  kopie konfiguracji.
- **Serwery** — multiplayer i serwery dedykowane (podstawy przez CLI).
- **Logi i diagnostyka** — logi, autotest, benchmark FPS.
- **Ustawienia launchera** — lokalne preferencje w
  `%APPDATA%\HorizonLauncherPlus`.

Autotest: `horizon-launcher-plus.exe --selftest` (raport obok programu).

## Uczciwie o ograniczeniach

Kod Java modów nie wykona się w Horizonie — automatycznie przechodzą dane
i assety, logika wymaga portu. Wbudowany zoom nie ma limitu produktowego;
przy skrajnych powiększeniach silnik może przycinać FOV przy projekcji,
a zoom powiększa tylko teren już rysowany (daleki widok daje LOD).
Parytet FPS wymaga pomiaru na Twoim komputerze (`BENCHMARK.md`). Pełny
panel serwerów, Wardrobe/Shop i zaproszenia Tailscale są tylko
w oficjalnym GUI Horizona — tabela parytetu w `STATUS.md`.

## Budowanie i testy

```bash
cd windows-app && python3 tools/make_resources.py
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -ldflags="-s -w -H windowsgui" -o ../dist/horizon-launcher-plus.exe .
go test ./...                              # 37 testów Go
python3 -m unittest discover -s ../tests   # 55 testów Pythona (rdzeń)
```


## Licencje

Kod projektu: MIT. Horizon: LGPL-3.0-or-later (część starszego kodu MIT) —
nie zawiera jego kodu, współpracuje przez CLI. Mody zachowują własne
licencje; konwersja lokalnie z plików użytkownika. Minecraft jest znakiem
towarowym Mojang/Microsoft; projekt nieoficjalny.
