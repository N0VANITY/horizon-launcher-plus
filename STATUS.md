# STATUS — Horizon Launcher Plus 1.4.4 (pełny launcher)

Data: 2026-12-17. Kod jest opublikowany w repozytorium
`komputerowy/horizon-launcher-plus`. **Kod w repozytorium to nie to samo
co pobieralny plik**: gotowy `.exe` pojawia się w GitHub Releases po
uruchomieniu automatycznego workflow budowania, który czyta wersję
z pliku `VERSION` i startuje po jego zmianie na gałęzi `main`.
Wersja 1.2.0 nigdy nie została opublikowana jako Release (workflow w repo
był jeszcze stary, z wersją 1.1.0 na sztywno) i miała błąd GRAJ opisany
poniżej — nie publikujemy jej jako finalnej. Release **v1.3.0** jest
opublikowany, podobnie **v1.3.1**; wersja **1.4.0** odwzorowała
referencyjny ciemny granatowo-fioletowy wygląd podany przez Jakuba,
**1.4.1** robi zoom praktycznie bez końca, **1.4.2** naprawia
zawieszanie UI po starcie, **1.4.3** naprawia puste karty, sidebar
i profil, a **1.4.4** gruntownie porządkuje siatkę GUI, maksymalizację
i paletę po zdjęciach wszystkich sekcji 1.4.3 od Jakuba. Gotowy `.exe`
1.4.4 jest przekazywany Jakubowi bezpośrednio w czacie, a zmiana
`VERSION` na `1.4.4` ma uruchomić workflow publikujący Release v1.4.4.
Poprawka testu CRLF dla 1.4.3: commit `674babd661e59f29a7e581f9026f7cfec464b209`
(bez zmiany VERSION; Release v1.4.3 wymaga ręcznego Run workflow).

## Gruntowne dopracowanie GUI 1.4.4

Test 1.4.3 u Jakuba: stabilnie, bez wywalania i zacinania, ale sekcje
wyglądały słabo — duchy poprzednich sekcji, nakładające się tytuły,
ogromna niebieska karta z pustym dołem, nierówne przyciski, czarne
listy/edity z gwiazdkami, 4× „Horizon (główna)”, „PRACUJĘ…” na GRAJ
i rozjeżdżanie po maksymalizacji.

Przyczyny: ukryta transformacja `y=140+0,82y, h=0,92h` w `register()`
ściskała sekcje inne niż Start, mega-karta 972×662 zostawiała pusty
dół, letterbox 1220×840 odsuwał sidebar/profil od krawędzi, a
przełączanie sekcji nie czyściło odsłoniętego tła przy `WS_CLIPCHILDREN`.

- Nowy `layout_grid.go`: jeden układ projektowy, tokeny odstępów,
  równe kolumny `gridColumns`, responsywne `computeLayoutMetrics`
  (sidebar lewa krawędź, profil prawa, treść płynna z limitem 1080,
  czcionka od DPI/użytkownika). Wszystkie 9 sekcji przepisano na siatkę.
- Duchy: jednorazowy `RedrawWindow` obszaru treści przy zmianie sekcji
  (INVALIDATE|ERASE|ALLCHILDREN|UPDATENOW), bez timera/repaintu myszy.
- Paleta Horizon przyciemniona do ciemnego granatu/fioletu; migracja
  jasny+niebieski → horizon+fioletowy, inne wybory zachowane.
- Deduplikacja instancji (ścieżka/CLI ID/nazwa/główna, także cache),
  GRAJ zostaje „GRAJ” podczas odświeżania, preset combo szersze,
  owner-draw checkboxy, marginesy editów, nieprzezroczyste tło pól.
- Testy: Go z `-race` OK (w tym siatka dla kilku rozmiarów/czcionek,
  deduplikacja, paleta, CRLF), Python 55/55, kompilacja testów Windows
  OK. Wine niedostępny — podglądy z rzeczywistych współrzędnych:
  `dist/horizon-launcher-plus-1.4.4-normal-podglad.png` i
  `dist/horizon-launcher-plus-1.4.4-max-podglad.png`. Decyduje test Jakuba.
- Lokalny `.exe` 1.4.4: 8578048 bajtów, PE32+ GUI x86-64, niepodpisany,
  SHA-256 `c9d96e6bfc75d908ca2696bd83e828f592703138a4eba7cce916be576efcde90`.

## Naprawa pustych kart, sidebara i profilu 1.4.3

Test 1.4.2 na Windows Jakuba (2026-12-17): okno otwierało się i nie
wisiało, ale Start pokazywał tylko nagłówki trzech kart; wnętrza były
puste, aktywny „Start / Graj” był przycięty u góry, a profil pokazywał
fragment nazwy i znak „{” w awatarze.

Przyczyna: karty i ramki pól to osobne okna dziecięce Win32
z nieprzezroczystym tłem, tworzone przed treścią. Bez jawnej kolejności
Z wcześniej utworzona karta przykrywała później utworzone etykiety,
combo, edity, listy i przyciski (także dużą kartę treści pozostałych
sekcji). Niezależnie kontrolki sekcji powstają bez `WS_VISIBLE`, a
pierwsze `switchSection(secStart)` miało `changed=false`, więc Start
nie był jawnie pokazywany. Sidebar łączył `DT_VCENTER|DT_WORDBREAK`,
co przycinało jednowierszowy tekst. Parser kont spadał z nierozpoznanego
pretty JSON do parsera tekstowego i zapisywał konto „{” do cache.

- Jawna kolejność Z (`SetWindowPos`): karty/ramki/grupy zawsze pod
  treścią po utworzeniu, layoucie, przełączeniu sekcji, personalizacji
  i pokazaniu/ukryciu banera; karta banera nad trzecią kartą, tekst
  i przyciski banera nad jego kartą, po ukryciu baner nie przykrywa
  Startu. Bez hover timera i pełnego repaintu przy myszy.
- `switchSection` zawsze stosuje widoczność i Z-order, także dla
  pierwszego Startu; wszystkie 9 sekcji zachowują treść po przełączeniu
  tam i z powrotem. Combo zachowuje wysokość listy rozwijanej przy
  layoucie, listy/combo dostają wysokość wiersza zgodną ze skalą/fontem,
  Tab/Shift+Tab chodzi po widocznych kontrolkach, focus nie zostaje
  na ukrytej kontrolce.
- Sidebar i przyciski centrują tekst pomiarem `DT_CALCRECT`; dwuwierszowe
  nazwy mieszczą się w przyciskach, aktywny „Start / Graj” nie jest
  przycięty. Status Startu ma maks. cztery linie i dynamiczną wysokość
  wiersza. Okno startowe dopasowuje się do obszaru roboczego, minimum
  ok. 980×675 zamiast wymuszonych 1220×840.
- Profil: parser JSON nie spada do tekstu, obsługuje warianty pól nazwy,
  cache i wyświetlanie odrzucają puste/techniczne/JSON-owe nazwy;
  bez konta „Profil”/„Niezalogowany” z inicjałem P/N, nazwa kończy się
  przed awatarem i nie jest przez niego przykrywana.
- Zachowane: wygląd ciemny granatowo-fioletowy, `LockOSThread`, legalne
  logowanie przez oficjalny Horizon, instancje, GRAJ, mody/konwersja
  .jar → .hmod, zoom bez limitu C + kółko, LOD, serwery, logi/przyczyna
  crasha, personalizacja, brak non-premium i optymalizacje słabego
  laptopa. Linia wersji nadal 1.4.x.
- Testy: Go 68/68 z `-race` (w tym regresje Z-order/widoczności,
  sidebara, profilu, parsera kont i czterech linii statusu), Python
  55/55, autotest launchera i modów OK, kompilacja testów Windows OK;
  `go vet` tylko wcześniejsze ostrzeżenia `unsafe.Pointer`. Wine
  niedostępny, więc GUI nie uruchomiono lokalnie; statyczny podgląd
  z rzeczywistych współrzędnych: `dist/horizon-launcher-plus-1.4.3-podglad.png`
  oraz wszystkie sekcje w `dist/horizon-launcher-plus-1.4.3-sekcje-podglad.png`.
  Decyduje test Jakuba na Windows.
- Lokalny `.exe` 1.4.3: 6716416 bajtów, PE32+ GUI x86-64, niepodpisany,
  SHA-256 `296de986275c460f5ece3829f9eda6016501e48c247b4bd6540678ac1e3cecd5`.

## Naprawa zawieszania UI 1.4.2

Test 1.4.1 na Windows Jakuba (2026-12-17): okno utworzone w 78 ms,
odświeżanie etapowe, etap lokalny `cli=false instancji=0`, po ~6 s
watchdog „Wątek UI nie odpowiada od 3.941s. Ostatnia operacja:
odswiezanie”; drugi start wykrył poprzednie nieprawidłowe zamknięcie
i znów watchdog 3.648 s. Diagnoza z kodu: brak `runtime.LockOSThread`
(główna goroutine mogła przejść na inny wątek OS niż kolejka komunikatów
okna) oraz modalny komunikat poprzedniej awarii przed pętlą komunikatów,
po ustawieniu timera heartbeat.

- `runtime.LockOSThread()` na samym początku `main()`, przed callbackami
  i tworzeniem okna; test regresji źródłowej pilnuje kolejności.
- Watchdog uzbrajany dopiero przy wejściu w pętlę komunikatów
  (`watchdog.arm`), wstrzymywany podczas modalnych dialogów
  (`beginModal`/`endModal` w `messageBox`).
- Brak oficjalnego Horizona = spokojny status „Nie znaleziono
  oficjalnego Horizona — zainstaluj go w sekcji Instalacja”, bez zawisu.
- Poprzednia nieprawidłowa sesja: baner na Starcie z przyczyną po polsku
  i przyciskami „Pokaż przyczynę” / „Otwórz logi” / „Ukryj”, pokazywany
  raz z kolejki UI po starcie pętli; czyste zamknięcie X usuwa
  `session.running`, więc kolejny start nie pokazuje awarii.
- Klasyfikator przyczyny (`crashcause.go`) dla logu poprzedniej sesji
  i bieżących błędów: zawis UI przy odświeżaniu, brak Horizona,
  brak instancji/konta, mod niezgodny/wymaga portu, brak wymaganego
  moda, błąd konwersji .jar → .hmod, brak RAM/przeciążenie, timeout CLI,
  panika, nieznana. Dla logu Jakuba komunikat mówi wprost o zawieszeniu
  interfejsu po starcie i braku Horizona/instancji oraz poprawce 1.4.2;
  nie obwinia RAM ani moda. Przyczyna jest też na górze podglądu logu
  i w raporcie diagnostycznym; surowy log zostaje poniżej.
- Wygląd 1.4.1, profil, personalizacja, zoom bez limitu, mody/konwersja,
  LOD, legalne logowanie i optymalizacje bez zmian; linia wersji 1.4.x.
- Testy: Go 64/64 z `-race` (fixture logu Jakuba, klasyfikator,
  watchdog start/modal, marker czystego zamknięcia, kolejność
  LockOSThread), Python 55/55, kompilacja testów pod Windows OK,
  `go vet` tylko wcześniejsze ostrzeżenia unsafe.Pointer. Wine
  niedostępny — GUI nie uruchomiono lokalnie; decyduje test Jakuba:
  start, 10 s oczekiwania, ruch myszy, zamknięcie X i drugi start
  bez komunikatu poprzedniej awarii.
- Lokalny `.exe` 1.4.2: 6703104 bajty, PE32+ GUI x86-64, niepodpisany,
  SHA-256 `2b4e11c15fcfccb3992ff5fb890dc7e5d7ff14587509795e8f536648224eac66`.

## Zoom bez limitu 1.4.1

Jakub doprecyzował: „kółkiem możesz kręcić w nieskończoność żeby
przybliżało coraz bardziej a nie że limit jest”. Wersja 1.4.1:

- Domyślnie **zoom bez limitu**: przytrzymaj C i kręć kółkiem —
  każde kręcenie przybliża bardziej, bez ściany 50×/1000×/1 000 000×.
  Nie ma domyślnego limitu 1000×.
- Stan zooma w modzie Rust i logice Go jest logarytmiczny (f64):
  każdy krok kółka dodaje stałą wartość, więc po 10 000 kroków stan
  nadal rośnie, bez inf/NaN, a odkręcanie wraca krok po kroku także
  z bardzo dużych wartości (testy Go, Rust i Python).
- Do API Horizona trafia skończony `factor` f32; techniczny sufit
  1e30 chroni tylko przed inf/NaN i nie zatrzymuje stanu. Silnik
  Horizona może wcześniej przycinać skrajne FOV przy projekcji —
  fizycznie nieskończone FOV nie istnieje, ale limit produktowy
  został usunięty.
- Karta „Zoom bez limitu (C + kółko myszy)” w sekcji Ustawienia gry:
  status, opcjonalny limit (presety Bez limitu/10×/50×/100×/500×/
  1000×/10000× i własne pole, puste = bez limitu), przycisk
  „Zastosuj zoom” i instalacji. Ustawienie `zoom_max` w settings.json
  (0/brak pola = bez limitu) jest wpisywane jako stała MAX do
  generowanej paczki .hmod; zmiana aktualizuje paczkę w instancji
  przy zastosowaniu albo GRAJ, z kopią zapasową i bez nadpisywania
  cudzych plików. Stara paczka z capem 1 000 000× jest wykrywana
  i aktualizowana do trybu bez limitu.
- Paczka zoomu podniesiona do 1.4.1; `uses.json`, pin buildu
  Horizona i linia konstrukcji `Zoom` (src/lib.rs:68) bez zmian —
  te same hooki i API, więc zgodność paczki zachowana.
- Wygląd 1.4.0, profil, personalizacja i optymalizacje bez zmian.
- Testy: Go 61/61 z `-race`, Python 55/55, Rust moda 5/5
  (10 000 kroków w górę i w dół, opcjonalny limit, skończony factor),
  autotest launchera, kompilacja testów pod Windows OK.
- Lokalny `.exe` 1.4.1: 6680576 bajtów, PE32+ GUI x86-64,
  SHA-256 `29a63d0b497ce6e8a5fc4fd1355491855e3eb583397f17a09a80d8c220a79a53`
  (też w `dist/horizon-launcher-plus.exe.sha256`), niepodpisany.
  GUI Windows/Wine nie zweryfikowano — test na laptopie Jakuba:
  karta zoomu, kręcenie daleko za 50×/1000× i odkręcanie.

## Korekta zakresu i wynik

Jakub wskazał, że od początku chciał **pełnoprawny launcher na bazie
Horizon Launcher**, a `horizon-mody.exe` był głównie menedżerem modów.
Zbudowano więc nowy program będący głównym punktem wejścia do gry, w którym
mody są jedną z dziewięciu sekcji:

- **`dist/horizon-launcher-plus.exe`** — PE32+ executable (GUI) x86-64,
  6665728 bajtów (6,4 MiB), Go 1.22, Win32 bez CGO,
  polski interfejs Win32 w ciemnym granatowo-fioletowym stylu
  z referencji, nawigacją boczną z ikonami, profilem w prawym
  górnym rogu, ikoną i VERSIONINFO 1.4.0.
- SHA-256 lokalnej budowy: `58737e75e0411d903c1b984751472f1087e55d122bf86d350ce39fe220dd058c`
  (też w `dist/horizon-launcher-plus.exe.sha256`). Budowa w GitHub Actions
  może mieć inną sumę; wiążąca jest suma dołączona do Release.
- Plik jest **niepodpisany** — SmartScreen: „Więcej informacji → Uruchom
  mimo to".
- Autotest: `horizon-launcher-plus.exe --selftest` zapisuje
  `horizon-launcher-plus-selftest.txt` obok programu.
- Zrzut GUI 1.4.0: brak (Wine niedostępny w środowisku budowy);
  wygląd, personalizacja i brak mrugania wymagają testu na Windows Jakuba.

## Wygląd z referencji 1.4.0

Jakub przysłał obraz ciemnego granatowo-fioletowego launchera i
zażądał odwzorowania 1:1, z profilem w prawym górnym rogu w miejscu
napisu Sobel i awatara. Wersja 1.4.0:

- Nagłówek HORIZON LAUNCHER / Launcher Plus 1.4.0, po prawej nazwa
  wybranego konta Microsoft (albo Profil/Niezalogowany) i okrągły
  awatar z inicjałem generowany lokalnie; klik profilu prowadzi do
  ustawień albo logowania. Żadne prywatne zdjęcie nie jest osadzone.
- Sidebar z liniowymi ikonami rysowanymi lokalnie, aktywną sekcją
  z fioletowym paskiem i podświetleniem.
- Start: tytuł, badge LOD 1024, karta „1. Status gotowości”, karta
  „2. Wybór gry i konto” z trzema ciemnymi polami, ogromny fioletowy
  GRAJ z ▶ i podpisem „Uruchom grę”, Zaloguj konto Microsoft
  i Odśwież status po prawej. Preset, kod zaproszenia, akcje konta,
  zoom hint i status gry są w karcie 3 poniżej.
- Pozostałe 8 sekcji: ta sama karta treści, ciemne zaokrąglone pola,
  listy i przyciski owner-draw, nagłówek, sidebar i profil.
- Wydajność: mgławica/gwiazdki generowane raz do cache bitmapy dla
  rozmiaru/motywu, WS_CLIPCHILDREN/CLIPSIBLINGS, leniwe sekcje, cache
  statusu i etapowe odświeżanie zachowane; brak timera hover,
  GetCursorPos/WindowFromPoint, animacji i pełnego RedrawWindow.
- Personalizacja zachowana; domyślny/reset to Horizon (ciemny
  fiolet). Domyślny zielony z 1.3.1 migruje jednorazowo
  (appearance_version=2), inny świadomy motyw zostaje.
- Funkcje zachowane: legalne logowanie przez oficjalny Horizon,
  prawdziwe instancje, GRAJ, zoom C + kółko z uses.json (paczka
  nadal 1.3.0), mody/konwersja, presety LOD, serwery, logi/raport.
  Bez non-premium.
- Testy: Go 57/57 z `-race` (w tym migracja wyglądu, profil,
  palety i regresja wydajności), Python 55/55, autotest launchera
  i modów w testach Go, kompilacja testów pod Windows OK.
  `go vet` dla Windows: wcześniejsze ostrzeżenia unsafe.Pointer
  przy DPI/min-max oraz standardowa konwersja LPARAM WM_DRAWITEM.
- Wygląd i brak mrugania na laptopie Jakuba nadal wymagają jego
  testu; Wine był niedostępny przy budowie, przygotowano statyczny
  podgląd `dist/horizon-launcher-plus-1.4.0-podglad.png`.

## Porządek i personalizacja 1.3.1

Po podglądzie 1.3.0 Jakub poprosił o bardziej przejrzyste, ładnie
poustawiane okno i ustawienia personalizacji, żeby launcher nie
wyglądał tak surowo. Wersja 1.3.1:

- Ekran Start ma trzy natywne ramki grup: „1. Status gotowości”,
  „2. Wybór gry i konto” oraz „3. Widok i gra ze znajomymi”.
  Instancja/build/konto są w wyrównanych kolumnach, GRAJ jest duży
  po lewej, akcje konta tworzą równą siatkę 2×2 po prawej, a preset
  widoku i dołączanie kodem mają dwie równe kolumny. Dodano krótką
  podpowiedź zoomu C + kółko.
- Domyślny wygląd to zielony motyw Minecraft z zielonym akcentem,
  paskiem akcentu przy sidebarze/górze treści i kolorowymi nagłówkami
  sekcji oraz ramek. Nadal tylko płaskie kolory i standardowe
  kontrolki Win32: bez owner-draw, gradientów, cieni, obrazów tła,
  animacji, hover i timera myszy.
- Sekcja „Ustawienia launchera” ma ramki „Podstawowe” i
  „Personalizacja wyglądu”. Personalizacja obejmuje motyw
  Jasny/Ciemny/Zielony (Minecraft)/Fioletowy, akcent
  niebieski/zielony/fioletowy/pomarańczowy/różowy, czcionkę
  Mała/Normalna/Duża, przejrzystość okna 100/95/90/85/80% oraz
  przyciski zastosowania i resetu. Wybór działa od razu bez restartu
  i zapisuje się w `settings.json`; stare ustawienia bez nowych pól
  dostają bezpieczne domyślne, a nieprawidłowe wartości są naprawiane.
- Przejrzystość domyślnie wynosi 100% i wtedy styl layered jest
  wyłączony. Niższe wartości włączają layered alpha tylko na życzenie
  użytkownika, z ostrzeżeniem o możliwym obciążeniu słabego komputera.
- Funkcje zachowane bez zmian: legalne logowanie przez oficjalny
  Horizon, prawdziwe instancje, GRAJ, wbudowany zoom C + kółko
  z `uses.json` (paczka zoomu celowo nadal 1.3.0), mody/konwersja,
  presety LOD, serwery, logi i raport. Bez non-premium.
- Testy: Go 55/55 z `-race` (w tym personalizacja: domyślne,
  migracja starego JSON, walidacja, zapis/odczyt, reset i kontrast
  palet), Python 55/55, autotest launchera i modów OK, kompilacja
  testów pod Windows OK. `go vet` dla Windows zgłasza tylko dwa
  wcześniejsze ostrzeżenia `unsafe.Pointer` przy DPI/min-max.
- Nie potwierdzono jeszcze wyglądu ani braku mrugania na laptopie
  Jakuba — to rozstrzyga jego test.

## Pełna przebudowa 1.3.0 po teście na słabym laptopie

Test 1.2.3: tytuł „brak odpowiedzi”, wiszące „Ładowanie statusu
Horizona...”, brak instancji, „sprawdzam konto...” i mruganie całego
launchera przy ruchu myszy. Przyczyny: timer hover 120 ms z
`InvalidateRect(erase=1)` owner-draw przycisków z gradientami,
`WM_ERASEBKGND` malujące gradient/karty/cienie, brak
`WS_CLIPCHILDREN`, pełne `RedrawWindow` przy layoutcie/sekcji,
budowanie wszystkich 9 sekcji w `WM_CREATE`, trzy równoległe procesy
CLI z publikacją dopiero po `wg.Wait()`, pipe CLI bez `WaitDelay`,
współdzielony bufor stdout/stderr bez mutexa oraz synchroniczny fsync
logów błędów z wątku UI.

Naprawa 1.3.0:

- GUI od zera: standardowe kontrolki Win32, płaskie jasne kolory,
  zero gradientów/owner-draw/hover/cieni/animacji/timera myszy
  (został heartbeat watchdoga 1 s bez odmalowania),
  `WS_CLIPCHILDREN`/`WS_CLIPSIBLINGS`, tło = 2 prostokąty + linia,
  brak `RedrawWindow` całego okna.
- Leniwe sekcje: na starcie tylko sidebar/status/Start; pozostałe
  sekcje przy pierwszym wejściu, wypełniane z cache. Listy/combo
  ograniczone (500/300 pozycji), skan data packów do 20 światów.
- Natychmiastowe okno z cache statusu (instancje/konto/wersje w
  ustawieniach); CLI/sieć/skan/aktualizacje dopiero po pokazaniu okna,
  sprawdzanie aktualizacji po odświeżeniu statusu.
- Odświeżanie sekwencyjne i etapowe: lokalne → instancje CLI (12 s) →
  konto (12 s) → wersje (12 s), publikacja każdego etapu od razu,
  generacja odświeżania ignoruje nieaktualne wyniki, błąd/timeout
  zachowuje ostatni dobry status, GRAJ i Odśwież nie są blokowane
  przez odświeżanie. Skan modów/paczek dopiero w sekcjach Mody/
  Ustawienia gry. Serwery: cache 30 s, bez blokowania GRAJ.
- CLI: `cmd.WaitDelay` 2 s we wszystkich runnerach (status, pomocnicze,
  proces gry), osobne bufory stdout/stderr po 128 KiB z mutexem.
- Logi: kolejka 128, rotacja 3 × 1 MiB, ERROR/CRITICAL nigdy nie
  blokują wywołującego (brak ack/fsync z UI), flush bez fsync.
- UI: tylko zmienione teksty/listy (cache sygnatur), zapis ustawień
  asynchroniczny i łączony, tylko przy zmianie cache statusu; layout
  tylko widocznych kontrolek bieżącej sekcji.
- Funkcje zachowane: legalne logowanie przez oficjalny Horizon,
  prawdziwe instancje, GRAJ, wbudowany zoom C + kółko z `uses.json`
  (wersja moda 1.3.0), mody/konwersja, presety LOD, serwery, logi i
  raport. Bez non-premium.
- Testy: Go 51/51 (w tym `-race`), Python 55/55, autotest launchera
  i modów OK. Nowe testy regresji: brak hover/gradientów/owner-draw/
  RedrawWindow w ścieżce GUI, leniwe sekcje, etapowa publikacja i
  zachowanie statusu, cache statusu, WaitDelay/pipe potomny, osobne
  bezpieczne bufory, nieblokujący log błędów.
- Nie zmierzono jeszcze braku mrugania/płynności ani GRAJ/zoomu na
  laptopie Jakuba — to rozstrzyga jego test.

## Logi i optymalizacja 1.2.3

Jakub potwierdził, że GUI i reszta 1.2.2 są poprawione, ale nadal coś
potrafi „wywalić” i nie wiadomo co. Wersja 1.2.3:

- Trwały log `%APPDATA%\HorizonLauncherPlus\logs\launcher.log`:
  znaczniki czasu, wersja, system/architektura, etapy startu, wykrywanie
  Horizona/instancji/konta, każde wywołanie CLI (komenda bez sekretów,
  czas, kod wyjścia, skrócone wyjście), cache/coalescing odświeżeń,
  instalacja/migracja zoomu, native-build, GRAJ krok po kroku (etapy
  1–4, pid procesu), błędy z kontekstem, paniki z recover i stack trace,
  zamykanie. Rotacja 3 × 2 MiB, zapis asynchroniczny z kolejką (UI nie
  czeka na dysk; fsync tylko dla ERROR/CRITICAL).
- Maskowanie: tokeny, hasła, Authorization/Bearer, JWT, kody urządzenia
  i dołączania, e-maile, nazwa użytkownika Windows w ścieżkach.
- Marker sesji: poprzednie nieprawidłowe zamknięcie jest wykrywane przy
  starcie; komunikat po polsku z propozycją otwarcia folderu logów.
- Sekcja Logi: podgląd ostatnich 200 wpisów, „Kopiuj raport
  diagnostyczny”, „Zapisz raport do wysłania” (.txt: status
  Horizona/instancji/buildu/konta bez sekretów, czasy operacji, ostatnie
  błędy, ogon logu), „Otwórz folder logów”, „Wyczyść logi”.
- Pomiary czasów w logu i raporcie: start→pierwsze okno, budowa okna,
  odświeżanie, skan instancji, zadania w tle, CLI, instalacja zoomu,
  GRAJ do startu procesu. Watchdog: UI bez odpowiedzi > 3 s = ostrzeżenie
  w logu z ostatnią operacją.
- Audyt „wywalania”: recover w goroutine'ach (zadania, odświeżanie,
  skan, konto, aktualizacje, GRAJ), callbackach UI, handleCommand,
  wndProc i oknie benchmarku; limit wyjścia CLI (256 KiB, początek+koniec)
  zamiast nieograniczonego CombinedOutput; odczyt logów tylko z końca
  pliku (512 KiB) zamiast całości; timeout 5 min poleceń pomocniczych
  CLI (wcześniej bez limitu); błędy zapisu ustawień logowane zamiast
  po cichu ignorowane.
- Optymalizacja GUI: cache pędzli/piór GDI (wcześniej Create/Delete przy
  każdym pasku gradientu i karcie), gradient maks. 16 pasów (było 32),
  tło 6 pasów (było 10), kolor tła kontrolki z rejestru bez wywołań
  Win32 w rysowaniu, layout pomija niezmienione kontrolki i odmalowuje
  raz (MoveWindow bez repaintu per kontrolka), zmiana sekcji przełącza
  tylko kontrolki ze zmianą widoczności i odświeża tylko stary/nowy
  przycisk nawigacji, sygnatury list/combo jako hash FNV zamiast
  łączenia całej listy w string.

## Naprawa 1.2.2 po teście na Windows Jakuba

Realny test 1.2.1: błąd instancji zniknął, ale oficjalny Horizon
pominął wbudowany zoom („horizon_plus_zoom was left out of this build:
... made by an older tool and doesn't say what it uses...") i gra nie
wystartowała. Przyczyna: paczka zoomu nie zawierała `uses.json`
(tabeli elementów API, których mod używa), a jej pin buildu
(`f3464f7...`, bez opublikowanego SDK) nie odpowiadał buildowi
instancji. Bez `uses.json` paczka działa tylko na przypiętym buildzie.
Naprawa:

- zoom przepięty na aktualny build Nightly
  `7ec3f5b46c2cd06bff377e8080bffef3e7edff19` (gra 26.3, SDK
  opublikowane), `uses.json` wygenerowane oficjalnym
  `cargo-horizon-mod` i dołączone do paczki `.hmod` obok
  `horizon-mod.toml`; dzięki temu Horizon sprawdza dopasowanie
  („fits”) także na innych buildach zamiast odrzucać paczkę,
- stara wadliwa paczka 1.2.1 u użytkownika jest rozpoznawana jako
  nasza i automatycznie zastępowana nową, z kopią zapasową; cudzych
  plików o tej samej nazwie launcher nadal nie nadpisuje,
- gdyby Horizon mimo to pominął zoom, launcher pokazuje krótki polski
  komunikat (bez potrójnego angielskiego logu) i pyta, czy grać bez
  zoomu; po zgodzie wyłącza zoom, przebudowuje mody i gra,
- testy regresji na komunikat „doesn't say what it uses”, format
  `uses.json`/manifestu i migrację starej paczki.

## Naprawa 1.2.1 po teście na Windows Jakuba

Realny test 2026-12-17: oficjalny Horizon i konto wykryte, ale GRAJ
kończyło się błędem `No instance Horizon (główna)`, a GUI mocno się
zacinało. Przyczyna: etykieta wyświetlana „Horizon (główna)” była
przekazywana do oficjalnego CLI jako nazwa instancji. Naprawa:

- rozdzielono nazwę wyświetlaną od prawdziwej nazwy/id CLI; etykieta GUI
  nigdy nie trafia do CLI (sanityzacja na granicy `playArgs`/`horizonCLIArgs`),
- autorytatywna lista z `instance list --json` (parser JSON i tekstowy,
  odporny na warianty pól), mapowanie po ścieżce/nazwie, główna instancja
  = „Horizon”, bezpieczny fallback bez CLI,
- migracja starych ustawień `SelectedInstanceName="Horizon (główna)"`,
- przed GRAJ preflight instancji w tle; błąd po polsku z listą prawdziwych
  instancji i jednym następnym krokiem,
- płynność: całe odświeżanie (wykrywanie folderów, CLI konto/wersje/
  instancje równolegle, skan modów/paczek/światów) poza wątkiem UI,
  cache skanu i statusu (30 s), łączenie powtórnych odświeżeń, lazy
  refresh sekcji, stany „Ładowanie…/Uruchamianie…”, timer hover 120 ms
  tylko przy ruchu kursora, layout tylko widocznych kontrolek, mniej
  pasów gradientu, brak zbędnych repaintów (`setText`/listy z cache),
- ekran Start: jedna karta statusu bez ścieżek (ścieżki w Instalacji/
  Instancjach), krótkie polskie komunikaty.

## Wbudowany zoom (od 1.2.0, wersja moda 1.2.2)

Własny mod zoomu (`windows-app/zoommod/`, id `horizon_plus_zoom`) jest
osadzony w `.exe` przez `go:embed`. Launcher pakuje go do `.hmod`,
instaluje do `horizon-native-mods/` wybranej instancji, włącza linią
`mod.horizon_plus_zoom:true` i przed grą wywołuje oficjalne
`native-build --trust-native-code` (jednorazowa zgoda w GUI, bo kod
natywny działa bez piaskownicy). Cudzych plików o tej samej nazwie nie
nadpisuje. W grze: przytrzymaj **C** i kręć kółkiem — scroll mnoży
powiększenie bez limitu produktowego 10×/50×; bezpiecznik numeryczny
1 000 000×. Mechanizm: publiczne API Horizona (`zoom` hook +
`mouse_scrolling` + rejestracja klawisza), implementacja własna.
Silnik może przycinać skrajne FOV przy projekcji; zoom powiększa tylko
rysowany teren. Kompilacja moda i działanie w grze wymagają testu na
Windows/koncie Jakuba (brak cargo/Horizona w tym środowisku).

## Redesign GUI 1.1.0

Na prośbę Jakuba interfejs został wyraźnie unowocześniony bez zmiany
funkcji i bez trybu non-premium: głęboka granatowa paleta, karty
grupujące treść każdej z dziewięciu sekcji, gradient fiolet–cyjan,
znak graficzny i aktywna nawigacja z kropką/indykatorem, eyebrow-y
sekcji, większy miętowo-cyjanowy przycisk GRAJ, spójne przyciski
i pola, stany hover/focus/pressed/disabled, ciemny pasek tytułu
(Windows 11: także zaokrąglone rogi), centrowane okno oraz
proporcjonalne skalowanie kontrolek i fontów przy zmianie rozmiaru
i DPI (Per-Monitor V2 z fallbackiem). Zrzut: `dist/horizon-launcher-plus-gui.png`.

## Decyzja architektury: wariant B, nie fork

**Wybrano wariant B:** nowy kompletny polski launcher (Go/Win32), który
legalnie deleguje silnik gry, logowanie Microsoft, weryfikację własności
Minecraft: Java Edition, pobieranie plików z Mojanga i podpisane
aktualizacje do **oficjalnego launchera Horizona przez jego udokumentowane
CLI**. Nasz kod nie zawiera kodu Horizona ani Mojanga i nie dołącza binariów
Horizona; instalator pobieramy wyłącznie z oficjalnych wydań
`horizon-rust/horizon` (allowlista hostów, weryfikacja rozmiaru i SHA-256,
gdy wydanie podaje digest) i uruchamiamy tylko za zgodą użytkownika.

**Wariant A (fork) odrzucony**, bo:

1. Logowanie Microsoft w forku wymaga **własnej rejestracji Azure i
   akceptacji Mojang (App ID)** — rejestracja Horizona obejmuje tylko jego
   własne buildy; używanie jej przez fork byłoby niedozwolone, a bez własnej
   rejestracji przycisk GRAJ by nie działał. Proces akceptacji trwa dni–
   tygodnie.
2. Dystrybucja forka pociąga obowiązki LGPL-3.0-or-later i utrzymywanie
   merge'y z szybko zmieniającym się upstream.
3. Budowa Rust/GPUI launchera na Windows x64 z tego środowiska Linuksa nie
   jest udokumentowana/praktyczna, a Go cross-kompilacja jest już sprawdzona
   w tym projekcie.

Nie wyciągamy tokenów ani danych logowania; nie używamy wewnętrznego
`account session`. Konta obsługuje wyłącznie oficjalny launcher.

## Działające sekcje

1. **Start / Graj** — status instalacji/konta (bez tokenów), instancja,
   build, konto, duży GRAJ (`play` przez CLI), status procesu, ostatnie
   uruchomienie, szybki preset, dołączanie kodem zaproszenia, logowanie/
   wybór/odświeżenie/wylogowanie konta przez CLI.
2. **Instalacja i aktualizacje** — wykrywanie Horizona, pobranie oficjalnego
   instalatora z weryfikacją, strona pobierania, `update --check`/`update`,
   naprawa przez `prepare`, przygotowanie z własnej kopii Minecrafta albo
   `prepare --download` dla właściciela gry, notatki wydania.
3. **Instancje** — lista, tworzenie, klonowanie, zmiana nazwy, usuwanie
   z potwierdzeniem (kosz/kopia zapasowa), wybór aktywnej, folder,
   eksport/import zip i import przez CLI, ręczny wybór folderu; osobne
   mody/ustawienia per instancja.
4. **Wersje/buildy** — zainstalowane/dostępne, instalacja latest/wybranej,
   usuwanie, przypięcie buildu do instancji, przygotowanie wersji.
5. **Mody i paczki** — drag-and-drop `.jar/.mrpack/.hmod/.zip/.hshader`,
   polski raport zgodności (działa/częściowo/wymaga portu/niepotrzebny),
   konwersja danych/assetów do `.hmod` z cache SHA-256 przy instalacji,
   potwierdzenie modów natywnych/częściowych, włączanie/wyłączanie,
   wyszukiwanie i instalacja projektów z rejestru/Modrinth przez CLI,
   aktualizacje modów, resource/shader packi, data packi światów,
   import modpacków przez oficjalne CLI.
6. **Ustawienia gry** — presety Wydajność/Zbalansowany/Daleki widok/
   Maksymalny, własny render 2–64 i LOD 0/64/128/256/512/1024 (tylko
   zweryfikowane klucze `renderDistance`/`lodDistance`), kopie zapasowe
   i przywracanie konfiguracji, status i instalacja wbudowanego zoomu
   bez limitu (C + kółko myszy).
7. **Serwery** — lista/dodawanie/usuwanie/dołączanie multiplayer przez CLI
   (lokalna lista bez Horizona), serwery dedykowane: tworzenie (z akceptacją
   EULA), start/stop/status/logi, zapominanie.
8. **Logi i diagnostyka** — log gry/launchera/crasha, kopiowanie, folder
   logów, autotest, formularz benchmarku FPS A/B/C/D (CSV/JSON), informacje
   o systemie.
9. **Ustawienia launchera** — ścieżka CLI, zachowanie okna podczas gry,
   domyślny preset, sprawdzanie aktualizacji przy starcie, foldery danych,
   opis działania i ograniczeń prawnych. Ustawienia w
   `%APPDATA%\HorizonLauncherPlus\settings.json`.

## Tabela parytetu: Horizon Launcher vs Horizon Launcher Plus

| Funkcja | Oficjalny Horizon Launcher | Horizon Launcher Plus |
|---|---|---|
| Gra (silnik, LOD, FPS) | tak | tak — ten sam silnik przez CLI |
| Logowanie Microsoft + owner-check | tak | delegowane do oficjalnego launchera |
| Instancje, buildy, aktualizacje | tak | tak, przez udokumentowane CLI |
| Mody `.hmod`, rejestr/Modrinth | tak | tak + polski raport i konwersja `.jar` |
| Resource/shader/data packi | tak | tak (CLI + lokalnie) |
| Serwery multiplayer, dołączanie | tak | tak |
| Serwery dedykowane (podstawy) | tak | tworzenie/start/stop/status/logi |
| Pełny panel serwera (gracze/TPS/RAM/konsola/backup/web) | tak | **nie — oficjalne GUI** |
| Zaproszenia Tailscale / limity dostępu | tak | **nie — oficjalne GUI** (dołączanie kodem: tak) |
| Hostowanie Play with Friends | w grze | w grze (jak oficjalnie) |
| Wardrobe, Shop, wyróżnione serwery, motywy | tak | **nie — oficjalne GUI** |
| Przeniesienie danych na inny dysk | tak | **nie — oficjalne GUI** |
| Logowanie w oknie prywatnym / głowy profili | tak | **nie — oficjalne GUI** |
| Cofanie zaufania do kodu natywnego | tak | **nie — oficjalne GUI** (Settings → Storage) |
| Tryb offline / offline names | nie (z założenia) | nie |
| Polski interfejs, presety LOD/zoom, benchmark | nie | tak (nasza wartość dodana) |

## Ograniczenia (uczciwie)

- **Kod Java modów (Fabric/Forge/NeoForge, mixiny) nie wykona się
  w Horizonie.** Automatycznie przenosimy dane i assety; logika wymaga
  ręcznego portu. Raport mówi: działa / częściowo / wymaga portu /
  niepotrzebny. Konwersja przy instalacji + cache = zero kosztu w grze.
- Zoom jest wbudowany (od 1.2.0) i nie ma limitu produktowego 10×/50×;
  bezpiecznik numeryczny moda to 1 000 000×, a silnik może przycinać
  skrajne FOV przy projekcji. Zoom nie pokazuje niewczytanego terenu —
  daleki widok daje LOD do 1024 chunków (uproszczony teren, może
  kosztować FPS). Pierwsza budowa moda natywnego wymaga jednorazowej
  zgody i pobrania SDK/toolchaina przez oficjalny launcher.
- **Parytet FPS niezmierzony.** Silnik jest ten sam, ale deklaracja wymaga
  benchmarku A/B/C na komputerze Jakuba wg `BENCHMARK.md`.
- Wersja 1.2.1 była testowana na Windows Jakuba (błąd zoomu opisany
  wyżej); naprawa 1.2.2 wymaga ponownego testu: GRAJ na jego
  instancji, akceptacja paczki zoomu przez jego build Horizona,
  zoom C + kółko w grze oraz płynność GUI.
- Gra wymaga własnego konta Microsoft z Minecraft: Java Edition. Projekt
  nieoficjalny, niepowiązany z Mojang/Microsoft/Horizon.

## Testy i weryfikacja

- Go: `go test ./...` — **37 testów** (rdzeń modów + launcher: ustawienia,
  argumenty CLI, parsowanie kont/wersji, cykl życia instancji, paczki,
  backup/restore, weryfikacja instalatora i błędów sieci, logi, mock CLI
  dla GRAJ/aktualizacji/serwerów, autotest oraz regresja 1.2.1: błąd
  „Horizon (główna)”, parsery `instance list`, mapowanie instancji,
  migracja ustawień, cache/debounce odświeżeń, status bez ścieżek oraz
  regresja 1.2.2: `uses.json` zgodny z pinem, migracja starej paczki
  zoomu, krótki polski komunikat pominięcia zoomu).
  `go vet` dla Windows zgłasza ostrzeżenia `unsafe.Pointer` przy
  rzutowaniu `lparam` Win32 (typowe dla obsługi komunikatów).
- Python: `python3 -m unittest discover -s tests` — **55 testów OK**.
- Zoom: oficjalne `cargo-horizon-mod check --uses` (native + wasm32)
  i `build` OK dla pinu `7ec3f5b...`; `fits` paczki z launchera:
  `7ec3f5b made for`, starszy build `f1bb66f fits`; natywna biblioteka
  moda zbudowana lokalnie przeciwko SDK tego buildu.
- Autotest (test Go `TestLauncherSelfTest`, ten sam kod co `--selftest`):
  kroki launchera + modów + wbudowanego zoomu + regresji instancji OK;
  Wine niedostępny w bieżącym środowisku budowy 1.2.2 (brak nowego
  zrzutu GUI; workflow CI uruchamia `--selftest` zbudowanego .exe),
  raport w `dist/horizon-launcher-plus-selftest.txt`; GUI 1.1.0 uruchomione
  pod Wine/Xvfb i zweryfikowane wizualnie na ekranie Start oraz wybranych
  sekcjach (poprawiono przycinanie etykiet, centrowanie przycisków
  i repaint tła z dziećmi).

## Budowanie

```bash
cd windows-app
python3 tools/make_resources.py   # ikona + VERSIONINFO (.syso)
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -ldflags="-s -w -H windowsgui" -o ../dist/horizon-launcher-plus.exe .
```

Preferowane Go 1.22 (runtime działa pod Wine 9 i starszym Windows 10).

## Następny test na Windows Jakuba

1. Uruchomić `horizon-launcher-plus.exe` (SmartScreen: „Więcej informacji"
   → „Uruchom mimo to").
2. Sekcja **Instalacja i aktualizacje**: zainstalować oficjalny Horizon,
   jeśli go nie ma.
3. Sekcja **Start / Graj**: „Zaloguj się (Microsoft)" — kod na
   microsoft.com/link, konto z Minecraft: Java Edition.
4. Sprawdzić wykrycie instancji/buildu/konta, zastosować preset
   **Zbalansowany**, kliknąć **GRAJ**.
5. Zainstalować 2–3 ulubione mody i sprawdzić raporty zgodności; przetestować
   jedną paczkę resource/shader/data.
6. Benchmark A/B/C wg `BENCHMARK.md` — dopiero potem oceniać parytet FPS.

Publikacja na GitHubie odbywa się za zgodą Jakuba.
