# Buduje dist\horizon-launcher-plus.exe na Windows (Go, GUI Win32, bez Pythona).
# Uruchomienie z katalogu projektu:
#   powershell -ExecutionPolicy Bypass -File packaging\windows\build-windows.ps1
# Wymaga Go 1.23+ (https://go.dev/dl/) w PATH.
$ErrorActionPreference = "Stop"

$Root = Resolve-Path (Join-Path $PSScriptRoot "..\..")
Set-Location $Root

if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    throw "Brak Go w PATH. Zainstaluj Go 1.23+ z https://go.dev/dl/ (instalator sam dodaje PATH)."
}

# Testy przed budowaniem - nie pakujemy zepsutego kodu.
Push-Location windows-app
try {
    go test ./...
    if ($LASTEXITCODE -ne 0) { throw "Testy Go nie przeszly - wstrzymuje budowanie." }
} finally {
    Pop-Location
}

if (Get-Command python -ErrorAction SilentlyContinue) {
    python -m unittest discover -s tests
    if ($LASTEXITCODE -ne 0) { throw "Testy Pythona nie przeszly - wstrzymuje budowanie." }
}

New-Item -ItemType Directory -Force dist | Out-Null
Push-Location windows-app
try {
    $env:GOOS = "windows"; $env:GOARCH = "amd64"; $env:CGO_ENABLED = "0"
    go build -trimpath -ldflags "-s -w -H windowsgui" -o ..\dist\horizon-launcher-plus.exe .
    if ($LASTEXITCODE -ne 0) { throw "go build zakonczyl sie bledem." }
} finally {
    Pop-Location
}

$hash = Get-FileHash dist\horizon-launcher-plus.exe -Algorithm SHA256
"$($hash.Hash.ToLower())  horizon-launcher-plus.exe" | Set-Content dist\horizon-launcher-plus.exe.sha256

Write-Host ""
Write-Host "Gotowe: $Root\dist\horizon-launcher-plus.exe"
Write-Host "Autotest: .\dist\horizon-launcher-plus.exe --selftest  (wynik w horizon-mody-selftest.txt)"
Write-Host "Uwaga: niepodpisany .exe moze wywolac ostrzezenie SmartScreen (Wiecej informacji -> Uruchom mimo to)."
