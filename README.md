# Horizon Launcher Plus 1.1.0 — pełny polski launcher Horizona

## Pobieranie

Gotowy plik Windows **`horizon-launcher-plus.exe`** pobierzesz z zakładki
**Releases** tego repozytorium. Program jest niepodpisany, więc SmartScreen
może pokazać ostrzeżenie: „Więcej informacji → Uruchom mimo to". To główny punkt wejścia do gry: start, instalacja, instancje,
wersje, mody i paczki, ustawienia widoku, serwery, logi i ustawienia
launchera w jednym nowoczesnym, ciemnym polskim interfejsie.

Wersja 1.1.0 odświeża GUI: granatowe tło, karty sekcji, gradientowy
akcent fiolet–cyjan, wyraźną aktywną nawigację, większy miętowo-cyjanowy
przycisk GRAJ, stany hover/focus/pressed/disabled oraz skalowanie układu
i fontów przy zmianie rozmiaru okna i DPI. Funkcje i legalne logowanie
przez oficjalny Horizon pozostają bez zmian.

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
- **Ustawienia gry** — presety, render distance, LOD do 1024, zoom
  (10× oficjalnie, 50× Navi's Camera), kopie konfiguracji.
- **Serwery** — multiplayer i serwery dedykowane (podstawy przez CLI).
- **Logi i diagnostyka** — logi, autotest, benchmark FPS.
- **Ustawienia launchera** — lokalne preferencje w
  `%APPDATA%\HorizonLauncherPlus`.

Autotest: `horizon-launcher-plus.exe --selftest` (raport obok programu).

## Uczciwie o ograniczeniach

Kod Java modów nie wykona się w Horizonie — automatycznie przechodzą dane
i assety, logika wymaga portu. Zoom 100× wymaga własnego moda WASM.
Parytet FPS wymaga pomiaru na Twoim komputerze (`BENCHMARK.md`). Pełny
panel serwerów, Wardrobe/Shop i zaproszenia Tailscale są tylko
w oficjalnym GUI Horizona — tabela parytetu w `STATUS.md`.

## Budowanie i testy

```bash
cd windows-app && python3 tools/make_resources.py
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -ldflags="-s -w -H windowsgui" -o ../dist/horizon-launcher-plus.exe .
go test ./...                              # 19 testów Go
python3 -m unittest discover -s ../tests   # 50 testów Pythona (rdzeń)
```


## Licencje

Kod projektu: MIT. Horizon: LGPL-3.0-or-later (część starszego kodu MIT) —
nie zawiera jego kodu, współpracuje przez CLI. Mody zachowują własne
licencje; konwersja lokalnie z plików użytkownika. Minecraft jest znakiem
towarowym Mojang/Microsoft; projekt nieoficjalny.
