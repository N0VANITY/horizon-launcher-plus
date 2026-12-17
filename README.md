# Horizon Launcher Plus 1.4.4 — pełny polski launcher Horizona

## Pobieranie

Gotowy plik Windows **`horizon-launcher-plus.exe`** w wersji **1.4.4**
jest przekazywany bezpośrednio jako plik do pobrania, a po zmianie
pliku `VERSION` automatyczny workflow GitHub Actions buduje go
i publikuje w zakładce **Releases** jako **v1.4.4**.
Program jest niepodpisany, więc SmartScreen może pokazać ostrzeżenie:
„Więcej informacji → Uruchom mimo to". To główny punkt wejścia do gry:
start, instalacja, instancje, wersje, mody i paczki, ustawienia widoku,
serwery, logi i ustawienia launchera w jednym polskim interfejsie.

Wersja 1.4.4 zachowuje odwzorowany w 1.4.0 referencyjny wygląd podany przez Jakuba:
ciemne granatowe okno z fioletową mgławicą i gwiazdkami, nagłówek
**HORIZON LAUNCHER**, profil użytkownika (nazwa wybranego konta
Microsoft i okrągły awatar z inicjałem) w prawym górnym rogu, sidebar
z ikonami, zaokrąglone karty statusu i wyboru gry, ciemne pola
Instancja / Build / Konto oraz ogromny fioletowy przycisk **GRAJ**
z podpisem „Uruchom grę". Pozostałe sekcje mają ten sam styl.
Dodatkowe funkcje Startu (preset, kod zaproszenia, akcje konta) są
w karcie poniżej głównej kompozycji.

Personalizacja w sekcji **Ustawienia launchera** zostaje: motyw
Horizon (ciemny fiolet, domyślny) / Jasny / Ciemny / Zielony
(Minecraft) / Fioletowy, kolor akcentu, rozmiar czcionki i
przejrzystość okna 100–80%. Reset wraca do wyglądu z referencji.
Domyślny zielony motyw z 1.3.1 migruje jednorazowo do ciemnego
fioletu; świadomie inny motyw jest zachowany. Tło z mgławicą jest
generowane raz do cache bitmapy, karty i przyciski rysują się tylko
przy własnym odmalowaniu — bez animacji, timera hover i repaintu przy
ruchu myszy, żeby nie mrugać na słabym laptopie.

Wersja 1.4.4 gruntownie porządkuje GUI po teście 1.4.3 u Jakuba:
jedna siatka layoutu bez ukrytej transformacji sekcji i bez mega-karty,
równe kolumny/wiersze/odstępy we wszystkich 9 sekcjach, responsywna
maksymalizacja (sidebar i profil przy krawędziach, treść z limitem
szerokości wyśrodkowana), ciemniejsza granatowo-fioletowa paleta,
czyszczenie duchów poprzednich sekcji przy przełączaniu, deduplikacja
instancji, przycisk GRAJ bez tekstu „PRACUJĘ…” podczas odświeżania,
owner-draw checkboxy i marginesy pól tekstowych. Stary jasnoniebieski
wygląd migruje jednorazowo do ciemnego fioletu Horizon.

Wersja 1.4.3 naprawia puste wnętrza kart ze zrzutu 1.4.2. Karty i ramki
pól są osobnymi oknami Win32 z nieprzezroczystym tłem i bez jawnej
kolejności Z przykrywały etykiety, combo, edity, listy i przyciski
utworzone po nich; dodatkowo pierwszy Start mógł nie zostać jawnie
pokazany, bo kontrolki powstają ukryte, a przełączenie na już wybrany
Start było traktowane jako brak zmiany. Teraz karty/ramki zawsze są pod
treścią, Start pokazuje się przy starcie, przełączanie wszystkich
dziewięciu sekcji zachowuje widoczność, baner poprzedniej awarii jest nad
trzecią kartą tylko gdy widoczny, combo ma miejsce na listę rozwijaną,
sidebar centruje tekst bez przycinania, a profil odrzuca techniczne
nazwy z JSON/cache (np. samo „{”) i pokazuje „Profil”/„Niezalogowany”
z sensownym inicjałem. Okno dopasowuje się też do mniejszego ekranu.

Wersja 1.4.2 naprawia zawieszanie interfejsu po starcie wykryte w teście
1.4.1 na Windows Jakuba (okno otwierało się, ale watchdog zgłaszał brak
odpowiedzi UI podczas odświeżania, a następny start pokazywał poprzednią
awarię). Główny wątek jest przypięty do wątku komunikatów Windows
(`runtime.LockOSThread`), watchdog alarmuje dopiero po wejściu w pętlę
komunikatów i milczy podczas modalnych dialogów, a brak oficjalnego
Horizona jest spokojnym statusem „Nie znaleziono oficjalnego Horizona —
zainstaluj go w sekcji Instalacja”. Poprzednia nieprawidłowa sesja pokazuje
baner z czytelną przyczyną po polsku (co się stało, prawdopodobna
przyczyna, co zrobić) i przyciskami „Pokaż przyczynę”, „Otwórz logi”,
„Ukryj” zamiast modalnego okna przed startem pętli. Klasyfikator rozpoznaje
m.in. zawis UI, brak Horizona/instancji/konta, niezgodny lub brakujący mod,
błąd konwersji .jar → .hmod, brak RAM, timeout CLI i panikę launchera.

Wersja 1.4.1: **zoom bez limitu**. Przytrzymaj **C** i kręć kółkiem
myszy — każde kręcenie przybliża bardziej, bez ściany 50×/1000×/
1 000 000×. Stan zooma jest logarytmiczny, więc rośnie po tysiącach
kroków bez przepełnienia, a odkręcanie działa także z bardzo dużych
wartości. W sekcji **Ustawienia gry — widok i zoom** jest karta
„Zoom bez limitu” z opcjonalnym limitem (presety i własne pole)
tylko na świadome życzenie; domyślnie limit jest wyłączony.
Techniczny sufit wartości przekazywanej do API Horizona (1e30)
chroni jedynie przed inf/NaN w f32, a silnik może wcześniej
przycinać skrajne FOV przy projekcji.

Wersja 1.3.1 porządkowała ekran Start i dodała personalizację, ale
wygląd uznano za zbyt surowy; 1.4.0 zastępuje go stylem z referencji
przy zachowaniu funkcji i optymalizacji.

Wersja 1.3.0 to pełna przebudowa pod najsłabsze komputery po teście
1.2.3, w którym okno miało status „brak odpowiedzi”, a cały launcher
mrugał przy ruchu myszy. Usunięto owner-draw przyciski, gradienty,
cienie, hover i timer myszy; GUI używa standardowych kontrolek Win32
i płaskich kolorów z `WS_CLIPCHILDREN`/`WS_CLIPSIBLINGS`. Na starcie
powstaje tylko ekran Start, pozostałe sekcje budują się przy pierwszym
wejściu. Okno pokazuje od razu ostatni znany status z cache, a
odświeżanie działa sekwencyjnie i etapami (instancje → konto → wersje),
z krótkimi timeoutami, `WaitDelay` dla pipe'ów CLI, osobnymi buforami
stdout/stderr i zachowaniem ostatniego dobrego statusu przy błędzie.
GRAJ nie jest blokowane przez odświeżanie w tle. Logi nie robią już
synchronicznego fsync z wątku UI.

Wersja 1.2.3 dodaje porządne logi diagnostyczne i dalszą optymalizację.
Launcher zapisuje każdy etap (start, odświeżanie, polecenia oficjalnego
Horizona z czasem i kodem wyjścia, instalację zoomu, GRAJ krok po kroku,
błędy i paniki) do `%APPDATA%\HorizonLauncherPlus\logs\launcher.log`
(rotacja: maks. 3 pliki po 1 MiB, zapis asynchroniczny, tokeny/hasła/kody
maskowane). Po nieprawidłowym zamknięciu następny start o tym informuje
i proponuje otwarcie folderu logów. W sekcji „Logi i diagnostyka” są
przyciski „Kopiuj raport diagnostyczny” i „Zapisz raport do wysłania”
(jeden plik .txt ze statusem, czasami operacji, ostatnimi błędami i ogonem
logu), podgląd logu, folder logów i czyszczenie.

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
przytrzymaj klawisz **C** i kręć kółkiem myszy — bez limitu — każde kręcenie
przybliża bardziej (stan logarytmiczny od 1.4.1). Zoom jest
osadzony w pliku `.exe`, sam instaluje się i włącza dla wybranej instancji
przy uruchomieniu gry; pierwszy raz oficjalny launcher Horizona kompiluje
jego kod natywny po jednorazowej zgodzie w launcherze. Nie trzeba pobierać
żadnego osobnego moda. Legalne logowanie przez oficjalny Horizon
pozostaje bez zmian.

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
  zoom bez limitu (C + kółko, każde kręcenie przybliża bardziej) z kartą ustawień, opcjonalnym limitem i przyciskiem instalacji,
  kopie konfiguracji.
- **Serwery** — multiplayer i serwery dedykowane (podstawy przez CLI).
- **Logi i diagnostyka** — logi, autotest, benchmark FPS.
- **Ustawienia launchera** — lokalne preferencje i personalizacja
  wyglądu (motyw, akcent, czcionka, przejrzystość) w
  `%APPDATA%\HorizonLauncherPlus`.

Autotest: `horizon-launcher-plus.exe --selftest` (raport obok programu).

## Uczciwie o ograniczeniach

Kod Java modów nie wykona się w Horizonie — automatycznie przechodzą dane
i assety, logika wymaga portu. Wbudowany zoom domyślnie nie ma limitu — każde kręcenie kółkiem przybliża bardziej;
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
