# Pakowanie na Windows

## Stan (etap 2): prawdziwy .exe istnieje

`dist/horizon-launcher-plus.exe` — PE32+ GUI x86-64, jeden plik, bez Pythona.
Aplikacja jest napisana w Go (`windows-app/`, tylko biblioteka standardowa,
GUI w Win32 API, bez CGO), więc cross-kompiluje się z Linuksa:

```bash
./packaging/build-exe.sh        # Linux/macOS: testy + build + SHA-256
```

Na Windows (Go 1.21+ z go.dev):

```bat
powershell -ExecutionPolicy Bypass -File packaging\windows\build-windows.ps1
```

Wybór technologii: w środowisku budowy nie było MinGW/Rusta/Wine, ale była
sieć — pobrano oficjalne Go do `.toolchain/` (checksum zweryfikowany).
Go wygrywa, bo `archive/zip`, `crypto/sha256` i `encoding/json` są w
bibliotece standardowej, a `GOOS=windows` daje natywny PE bez toolchaina
C. Preferowane Go 1.22: jego runtime działa na starszym Windows 10
i pod Wine 9 (Go 1.27 wymaga `bcryptprimitives.dll`).

Weryfikacja wykonana tutaj: nagłówki PE (machine 0x8664, subsystem GUI),
`go test` + 50 testów Pythona, autotest `.exe` pod Wine 9
(`--selftest`, 8/8 OK) i start okna GUI pod Wine+Xvfb bez crasha.
**Nie testowano na prawdziwym Windows.**

- `github-actions/build-windows.yml.draft` — szkic workflow CI, nadal
  nieaktywny; aktywacja wyłącznie po zgodzie Jakuba.
- `../dist/horizon-launcher-plus.zip` — paczka źródłowa (kod + testy + docs,
  bez toolchaina i upstreamu).

## Podpis i SmartScreen

Niepodpisany `.exe` wywoła ostrzeżenie SmartScreen („Windows protected your
PC”). Do użytku własnego: „Więcej informacji → Uruchom mimo to”. Publiczna
dystrybucja wymagałaby certyfikatu code-signing (płatny) — decyzja na
późniejszy etap. SHA-256 pliku jest w `dist/horizon-launcher-plus.exe.sha256`,
żeby Jakub mógł zweryfikować, że ma ten sam plik.
