#!/usr/bin/env bash
# Buduje dist/horizon-launcher-plus.exe (Windows x64, GUI) przez cross-kompilację Go.
# Działa na Linuksie i macOS; nie wymaga Windows ani Wine.
# Wymaga Go 1.23+ w PATH albo lokalnego toolchaina w .toolchain/go.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

# Preferujemy Go 1.22: jego runtime działa też na starszym Windows 10
# i pod Wine 9 (nowsze Go wymaga bcryptprimitives.dll).
if [ -x "$ROOT/.toolchain/go122/bin/go" ]; then
  GO="$ROOT/.toolchain/go122/bin/go"
elif command -v go >/dev/null 2>&1; then
  GO=go
elif [ -x "$ROOT/.toolchain/go/bin/go" ]; then
  GO="$ROOT/.toolchain/go/bin/go"
else
  echo "Brak Go. Zainstaluj Go 1.21+ z https://go.dev/dl/ albo pobierz" >&2
  echo "tarball do .toolchain/ i rozpakuj (powstanie .toolchain/go)." >&2
  exit 1
fi

echo "Testy logiki (Go)..."
(cd windows-app && "$GO" test ./...)

if command -v python3 >/dev/null 2>&1; then
  echo "Testy rdzenia (Python)..."
  python3 -m unittest discover -s tests
fi

mkdir -p dist
echo "Buduję dist/horizon-launcher-plus.exe (GOOS=windows GOARCH=amd64)..."
(cd windows-app && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 "$GO" build \
  -trimpath -ldflags "-s -w -H windowsgui" -o ../dist/horizon-launcher-plus.exe .)

ls -lh dist/horizon-launcher-plus.exe
command -v file >/dev/null 2>&1 && file dist/horizon-launcher-plus.exe || true
sha256sum dist/horizon-launcher-plus.exe | tee dist/horizon-launcher-plus.exe.sha256
echo "Gotowe. Autotest na Windows: horizon-launcher-plus.exe --selftest"
echo "Uwaga: niepodpisany .exe może wywołać ostrzeżenie SmartScreen."
