# Metodologia benchmarku FPS: czysty Horizon vs Horizon + warstwa modów

Cel: sprawdzić uczciwie, czy warstwa modów (skonwertowane content mody +
presety LOD/zoom) obniża FPS względem czystego Horizona. **Parytetu FPS nie
wolno deklarować bez pomiaru na komputerze Jakuba** — ten dokument to
protokół pomiaru, a nie wynik.

## Zasada

Porównujemy A/B na tym samym sprzęcie, w tych samych scenach i ustawieniach.
Jedyna różnica między przebiegami: obecność warstwy modów (i osobno: preset
LOD). Konwersja modów odbywa się przed grą i jest cache'owana po SHA-256,
więc w trakcie renderowania nie działa żaden nasz kod — mierzony koszt to
koszt samych content modów w silniku Horizona oraz koszt LOD.

## Konfiguracje do porównania

| ID | Konfiguracja | Ustawienia |
|----|--------------|------------|
| A | Czysty Horizon (baseline) | renderDistance 12, lodDistance 256, brak modów |
| B | Horizon + warstwa modów | jak A + zainstalowane skonwertowane .hmod + Zoom |
| C | Horizon + preset maksymalny | renderDistance 16, lodDistance 1024 + mody jak B |
| D (opcjonalnie) | Czysty Horizon, LOD wyłączony | renderDistance 12, lodDistance 0 |

A vs B izoluje koszt modów. A vs C pokazuje koszt maksymalnego dalekiego
widoku. D pokazuje, ile kosztuje samo LOD.

## Sceny (stałe, odtwarzalne)

Ten sam świat testowy (ten sam seed, kopia zapasowa przywracana przed
każdym przebiegiem), te same punkty startu i trasy:

1. **Wioska/równina** — lot prostą linią na wysokości ~y=100 przez 60 s.
2. **Las i góry** — obrót kamery 360° w miejscu + lot przez 60 s.
3. **Pod ziemią/jaskinia** — przejście korytarzem 60 s (kontrola: LOD nie
   powinien tu kosztować).
4. **Start gry** — czas od kliknięcia Play do ekranu tytułowego oraz od
   wejścia do świata do pełnego wczytania chunków w promieniu render
   distance (stoper / logi launchera).

Jeśli Horizon udostępnia własne narzędzie benchmarku (`tools/perf_bench.py`
w repozytorium upstream), użyć go jako podstawy tras i dodać konfiguracje
A–D; wyniki upstream (FPS, 1% low, czas startu, ładowanie chunków) są
punktem odniesienia, ale nie zastępują pomiaru na sprzęcie Jakuba.

## Procedura

- Ten sam komputer, zasilanie z sieci, zamknięte inne programy, ta sama
  rozdzielczość i tryb okna (borderless fullscreen), VSync wyłączony,
  limit FPS wyłączony (lub ustawiony wysoko), ten sam build Horizona
  (zapisać wersję/nightly), te same sterowniki GPU.
- Rozgrzewka: 2 minuty gry przed pomiarem (cache LOD/shaderów), potem
  restart gry przed właściwym przebiegiem.
- Każdy przebieg: minimum 5 powtórzeń każdej sceny (10 dla startu
  i ładowania chunków), w blokach ABBA (nie wszystkie A potem wszystkie
  B — dryf termiczny). Jednostką statystyczną jest przebieg, nie klatka;
  raportować medianę/IQR i przedział ufności stosunku B/A.
- Nagrywanie klatek: overlay wydajności Horizona (frame time) albo
  zewnętrzne narzędzie (np. PresentMon/CapFrameX na Windows). Zapisywać
  surowe czasy klatek do CSV, nie tylko średnią z ekranu.
- Dla LOD: przed pomiarem pozwolić dalekiemu terenowi się dogenerować
  (stać w miejscu do ustabilizowania), inaczej mierzymy generowanie,
  a nie rysowanie. Osobno zanotować czas dogenerowania LOD po wejściu
  do świata.

## Metryki i raport

Dla każdej konfiguracji i sceny:

- FPS średnie, mediana, **1% low** i 0,1% low (z czasów klatek),
- czas startu do ekranu tytułowego (s), czas wczytania świata/chunków (s),
- zużycie RAM gry (szczyt), rozmiar cache LOD na dysku,
- wersja Horizona, CPU/GPU/RAM, rozdzielczość, ustawienia (render/LOD),
  lista modów z wersjami.

Kryterium sukcesu (progi ustalić przed pomiarem): B względem A — średnia
geometryczna stosunku FPS ≥ 0,97, 1% low ≥ 0,95, żadna scena poniżej 0,95
bez wyjaśnienia, czas ładowania chunków ≤ 1,10× A, ciepły start nie
wolniejszy o więcej niż 10% lub 300 ms. Jeśli przedział ufności przecina
próg, wniosek brzmi „jeszcze nie wykazano”, a nie „prawie przechodzi”.
Jeśli C (LOD 1024) kosztuje więcej, raportujemy to wprost i rekomendujemy
preset zbalansowany jako domyślny. Definicje: FPS średnie = klatki/czas;
1% low = 1000 / średni czas najwolniejszych 1% klatek.

## Szablon tabeli wyników

| Konfig. | Scena | FPS śr. | 1% low | 0,1% low | Start (s) | Świat (s) | RAM (GB) | Uwagi |
|---------|-------|---------|--------|----------|-----------|-----------|----------|-------|
| A | wioska | | | | | | | |
| B | wioska | | | | | | | |
| C | wioska | | | | | | | |
| … | … | | | | | | | |

## Formularz zapisu wyników (etap 2)

Nie trzeba przepisywać tabeli ręcznie. W programie `horizon-launcher-plus.exe` (sekcja **Logi i diagnostyka**)
przycisk **„Benchmark FPS…"** otwiera formularz: konfiguracja (A/B/C/D),
scena, FPS średnie / 1% low / 0,1% low, czas startu i ładowania świata,
RAM, powtórzenie, wersja Horizona, CPU/GPU/RAM, rozdzielczość,
render/LOD distance, lista modów i uwagi. Każdy przebieg dopisuje się do
`benchmark-wyniki.csv` (separator `;`, BOM — otwiera się w Excelu) oraz
`benchmark-wyniki.json` w folderze instancji.

To samo z linii komend:

```bash
python benchmark_log.py dodaj --folder <instancja> --config A --scena wioska \
    --fps 240 --fps-1-low 180 --start 3.1 --swiat 5.0 --wersja-horizona nightly-...
python benchmark_log.py podsumowanie <instancja>/benchmark-wyniki.csv
```

Podsumowanie liczy mediany per konfiguracja/scena i stosunek B/A wobec
kryteriów powyżej. Formularz niczego nie mierzy sam — liczby pochodzą
z overlayu wydajności Horizona albo PresentMon/CapFrameX.

## Ograniczenia

- Wynik dotyczy konkretnego sprzętu i builda Horizona; nightly zmieniają
  się szybko — przy każdej większej aktualizacji powtórzyć A/B.
- Content mody z dużą liczbą bloków wydłużają ładowanie świata (upstream
  raportuje np. ~40 s dla 42 przeniesionych modów z All the Mods 10 wobec
  ~5 s bez modów) — to koszt startu, nie FPS, i też go raportujemy.
- Serwery: LOD na cudzym serwerze opiera się na chunkach wysłanych przez
  serwer; benchmark robimy w singleplayerze, a zachowanie na serwerze
  opisujemy osobno.
