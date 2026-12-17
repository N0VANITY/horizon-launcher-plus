#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Logika GUI niezależna od wyświetlania (etap 2).

Wykrywanie instancji Horizona, przepływ instalacji jednym przyciskiem,
presety i integracja z oficjalnym CLI Horizona. Tę samą logikę realizuje
natywna aplikacja Windows w `windows-app/` (Go + Win32 API, plik .exe);
moduł Pythona jest referencją i jest pokryty testami bez GUI.

Zasady:
- analiza działa offline, bez pobierania plików;
- paczki .mrpack delegujemy do oficjalnego CLI Horizona
  (`horizon-launcher modpack import <plik>`), jeśli jest zainstalowane —
  nie dublujemy konwersji paczek;
- mod natywny wymaga osobnego, wyraźnego potwierdzenia (callback);
- przed zmianą ustawień robimy kopię zapasową (horizon_mods.backup_*).
"""

from __future__ import annotations

import json
import os
import shutil
import subprocess
from dataclasses import dataclass, field
from pathlib import Path
from typing import Callable, Mapping

import horizon_mods as hm

SUPPORTED_SUFFIXES = (".jar", ".mrpack", ".hmod")

PRESET_LABELS = {
    "wydajnosc": "Wydajność",
    "zbalansowany": "Zbalansowany (polecany)",
    "daleki-widok": "Daleki widok",
    "maksymalny": "Maksymalny",
}


# ---------------------------------------------------------------------------
# Wykrywanie instancji
# ---------------------------------------------------------------------------

@dataclass
class InstanceCandidate:
    path: Path
    name: str
    source: str                 # skąd wiemy o instancji (po polsku)
    has_options: bool = False

    def label(self) -> str:
        return f"{self.name} — {self.path}"


def looks_like_instance(path: Path) -> bool:
    """Folder gry instancji: options.txt albo ślady modów Horizona."""
    if not path.is_dir():
        return False
    return ((path / "options.txt").is_file()
            or (path / "horizon-mods.txt").is_file()
            or (path / "horizon-mods").is_dir()
            or (path / "horizon-native-mods").is_dir()
            or (path / "saves").is_dir())


def candidate_roots(env: Mapping[str, str] | None = None,
                    home: Path | None = None) -> list[tuple[Path, str]]:
    """Typowe lokalizacje danych Horizona (Windows najpierw).

    Dokumentacja upstream: folder gry `%APPDATA%\\horizon` (pierwsza
    instancja „Horizon", nowe instancje w `instances/<nazwa>/`), dane
    launchera `%APPDATA%\\horizon-launcher` (m.in. `instances.json`).
    Zmienne HORIZON_HOME / HORIZON_LAUNCHER_HOME nadpisują lokalizacje.
    """
    env = os.environ if env is None else env
    home = Path.home() if home is None else home
    roots: list[tuple[Path, str]] = []

    def add(path: Path | None, source: str) -> None:
        if path is not None and all(path != r for r, _ in roots):
            roots.append((path, source))

    if env.get("HORIZON_HOME"):
        add(Path(env["HORIZON_HOME"]), "zmienna HORIZON_HOME")
    if env.get("HORIZON_LAUNCHER_HOME"):
        add(Path(env["HORIZON_LAUNCHER_HOME"]), "zmienna HORIZON_LAUNCHER_HOME")
    appdata = env.get("APPDATA")
    if appdata:
        add(Path(appdata) / "horizon", "%APPDATA%\\horizon")
        add(Path(appdata) / "horizon-launcher", "%APPDATA%\\horizon-launcher")
    localappdata = env.get("LOCALAPPDATA")
    if localappdata:
        add(Path(localappdata) / "horizon", "%LOCALAPPDATA%\\horizon")
    # Linux/macOS (do testów i pracy deweloperskiej).
    xdg = env.get("XDG_DATA_HOME")
    if xdg:
        add(Path(xdg) / "horizon", "XDG_DATA_HOME/horizon")
        add(Path(xdg) / "horizon-launcher", "XDG_DATA_HOME/horizon-launcher")
    add(home / ".local" / "share" / "horizon", "~/.local/share/horizon")
    add(home / "Library" / "Application Support" / "horizon",
        "~/Library/Application Support/horizon")
    return roots


def _names_from_instances_json(root: Path) -> dict[str, str]:
    """Nazwy instancji z instances.json launchera (format czytamy obronnie)."""
    names: dict[str, str] = {}
    for candidate in (root / "instances.json",
                      root.parent / "horizon-launcher" / "instances.json"):
        if not candidate.is_file():
            continue
        try:
            data = json.loads(candidate.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue

        def walk(obj) -> None:
            if isinstance(obj, dict):
                name = obj.get("name")
                for key in ("path", "dir", "folder", "game_dir", "gameDir"):
                    value = obj.get(key)
                    if isinstance(name, str) and isinstance(value, str):
                        names[str(Path(value))] = name
                for v in obj.values():
                    walk(v)
            elif isinstance(obj, list):
                for v in obj:
                    walk(v)

        walk(data)
    return names


def discover_instances(env: Mapping[str, str] | None = None,
                       home: Path | None = None,
                       roots: list[tuple[Path, str]] | None = None,
                       ) -> list[InstanceCandidate]:
    """Znajduje instancje: folder główny + instances/<nazwa> w każdym korzeniu."""
    found: dict[str, InstanceCandidate] = {}
    for root, source in (roots if roots is not None
                         else candidate_roots(env, home)):
        if not root.is_dir():
            continue
        names = _names_from_instances_json(root)

        def register(path: Path, default_name: str, src: str) -> None:
            key = str(path.resolve()) if path.exists() else str(path)
            if key in found:
                return
            found[key] = InstanceCandidate(
                path=path,
                name=names.get(str(path), default_name),
                source=src,
                has_options=(path / "options.txt").is_file(),
            )

        if looks_like_instance(root):
            register(root, "Horizon (główna)", source)
        instances_dir = root / "instances"
        if instances_dir.is_dir():
            for child in sorted(instances_dir.iterdir()):
                if child.is_dir() and looks_like_instance(child):
                    register(child, child.name, f"{source}\\instances")
                elif child.is_dir():
                    # Instancja może mieć folder gry poziom niżej.
                    for sub in sorted(child.iterdir()):
                        if sub.is_dir() and looks_like_instance(sub):
                            register(sub, child.name,
                                     f"{source}\\instances")
    return sorted(found.values(),
                  key=lambda c: (0 if "główna" in c.name else 1,
                                 c.name.lower()))


def validate_instance(path: Path) -> tuple[str, str]:
    """Zwraca (status, komunikat PL): ok | ostrzezenie | blad."""
    if not path.exists():
        return "blad", f"Folder nie istnieje: {path}"
    if not path.is_dir():
        return "blad", f"To nie jest folder: {path}"
    if (path / "options.txt").is_file():
        return "ok", "Wygląda na folder instancji Horizona (jest options.txt)."
    if looks_like_instance(path):
        return "ok", ("Wygląda na folder instancji Horizona "
                      "(są foldery modów/zapisów, brak options.txt).")
    return "ostrzezenie", (
        "W tym folderze nie ma options.txt ani folderów Horizona. "
        "Czy na pewno to folder instancji? Mody i ustawienia zapiszą się "
        "właśnie tutaj.")


# ---------------------------------------------------------------------------
# Analiza pliku dla GUI
# ---------------------------------------------------------------------------

@dataclass
class FileAnalysis:
    path: Path
    kind: str                    # jar | mrpack | hmod
    verdict: str                 # dziala/czesciowo/wymaga_portu/niepotrzebny/zgodny/odrzucony/mrpack
    verdict_label: str
    title: str
    report_text: str
    installable: bool
    needs_native_confirm: bool = False
    report: object = None


def analyze_file(path: Path) -> FileAnalysis:
    """Analiza offline + gotowy polski raport do pokazania przed instalacją."""
    if not path.is_file():
        raise hm.ModToolError(f"Nie ma takiego pliku: {path}")
    suffix = path.suffix.lower()
    if suffix not in SUPPORTED_SUFFIXES:
        raise hm.ModToolError(
            f"Nieobsługiwany plik {path.name}. Wybierz .jar, .mrpack albo .hmod.")
    try:
        rep = hm.analyze_any(path)
    except hm.ModToolError:
        raise
    except (OSError, ValueError) as e:
        raise hm.ModToolError(f"Nie udało się przeanalizować {path.name}: {e}")

    if isinstance(rep, hm.JarReport):
        installable = rep.verdict in ("dziala", "czesciowo") \
            and rep.content_files > 0
        return FileAnalysis(
            path=path, kind="jar", verdict=rep.verdict,
            verdict_label=hm.VERDICT_PL.get(rep.verdict, rep.verdict),
            title=f"{rep.name} ({rep.loader or 'loader nieznany'})",
            report_text=hm.format_jar_report(rep),
            installable=installable, report=rep)
    if isinstance(rep, hm.HmodReport):
        return FileAnalysis(
            path=path, kind="hmod", verdict=rep.verdict,
            verdict_label=hm.VERDICT_PL.get(rep.verdict, rep.verdict),
            title=f"{rep.name} (mod Horizona: {rep.kind})",
            report_text=hm.format_hmod_report(rep),
            installable=rep.verdict != "odrzucony",
            needs_native_confirm=rep.kind == "native", report=rep)
    # .mrpack: instalacja przez oficjalny CLI/launchera Horizona.
    return FileAnalysis(
        path=path, kind="mrpack", verdict="mrpack",
        verdict_label="MODPACK — INSTALUJE LAUNCHER HORIZONA",
        title=f"{rep.name or path.stem} (modpack)",
        report_text=hm.format_mrpack_report(rep),
        installable=not rep.security_errors, report=rep)


# ---------------------------------------------------------------------------
# Oficjalny CLI Horizona
# ---------------------------------------------------------------------------

def find_horizon_cli(env: Mapping[str, str] | None = None,
                     which: Callable[[str], str | None] = shutil.which,
                     ) -> Path | None:
    """Szuka horizon-launcher(.exe): PATH + typowa instalacja Windows."""
    env = os.environ if env is None else env
    for name in ("horizon-launcher.exe", "horizon-launcher"):
        found = which(name)
        if found:
            return Path(found)
    candidates: list[Path] = []
    localappdata = env.get("LOCALAPPDATA")
    if localappdata:
        candidates.append(Path(localappdata) / "Programs" / "Horizon Launcher"
                          / "horizon-launcher.exe")
        candidates.append(Path(localappdata) / "Programs" / "Horizon"
                          / "horizon-launcher.exe")
    appdata = env.get("APPDATA")
    if appdata:
        candidates.append(Path(appdata) / "horizon-launcher"
                          / "horizon-launcher.exe")
    for candidate in candidates:
        if candidate.is_file():
            return candidate
    return None


def run_horizon_cli(cli: Path, args: list[str],
                    runner: Callable[..., subprocess.CompletedProcess]
                    = subprocess.run,
                    timeout: int = 600) -> tuple[bool, str]:
    """Uruchamia udokumentowaną komendę CLI; zwraca (sukces, wyjście)."""
    try:
        proc = runner([str(cli), *args], capture_output=True, text=True,
                      timeout=timeout)
    except (OSError, subprocess.TimeoutExpired) as e:
        return False, f"Nie udało się uruchomić launchera Horizona: {e}"
    output = ((proc.stdout or "") + (proc.stderr or "")).strip()
    return proc.returncode == 0, output


# ---------------------------------------------------------------------------
# Instalacja jednym przyciskiem
# ---------------------------------------------------------------------------

@dataclass
class InstallOutcome:
    status: str     # zainstalowano | anulowano | niepotrzebny | blad | wymaga_launchera
    message: str
    details: str = ""


ConfirmFn = Callable[[str, str], bool]   # (tytuł, treść) -> zgoda?


def install_file(instance: Path, path: Path,
                 confirm: ConfirmFn | None = None,
                 force: bool = False,
                 cli: Path | None = None,
                 runner: Callable[..., subprocess.CompletedProcess]
                 = subprocess.run,
                 cache_dir: Path | None = None) -> InstallOutcome:
    """Pełny przepływ przycisku „Zainstaluj" (bez GUI, testowalny)."""
    status, message = validate_instance(instance)
    if status == "blad":
        return InstallOutcome("blad", message)
    try:
        analysis = analyze_file(path)
    except hm.ModToolError as e:
        return InstallOutcome("blad", str(e))

    if analysis.verdict == "odrzucony":
        return InstallOutcome(
            "blad", "Plik odrzucony ze względów bezpieczeństwa — "
                    "nie zainstalowano.", analysis.report_text)

    try:
        if analysis.kind == "jar":
            rep: hm.JarReport = analysis.report  # type: ignore[assignment]
            if rep.verdict == "niepotrzebny" and not force:
                return InstallOutcome(
                    "niepotrzebny",
                    f"„{rep.name}” nie jest potrzebny w Horizonie — "
                    "nie zainstalowano.", analysis.report_text)
            if rep.content_files == 0:
                return InstallOutcome(
                    "blad",
                    f"„{rep.name}” wymaga portu: nie ma danych/assetów, "
                    "które da się przenieść automatycznie.",
                    analysis.report_text)
            if rep.verdict == "czesciowo" and confirm is not None:
                if not confirm(
                        "Mod zadziała częściowo",
                        f"„{rep.name}” zadziała tylko częściowo: przeniesiemy "
                        "dane i assety, ale kod Java nie wykona się w "
                        "Horizonie. Zainstalować mimo to?"):
                    return InstallOutcome("anulowano",
                                          "Anulowano przed instalacją.")
            work = instance / ".horizon-mody-cache"
            result = hm.convert_jar(
                path, work / "converted",
                cache_dir or work / "cache", force=force)
            installed = hm.install_hmod(instance, Path(result.hmod_path))
            notes = "\n".join(result.notes + installed.reasons)
            return InstallOutcome(
                "zainstalowano",
                f"Zainstalowano i włączono „{rep.name}”"
                + (" (wynik z cache konwersji)." if result.from_cache else "."),
                notes)

        if analysis.kind == "hmod":
            rep_h: hm.HmodReport = analysis.report  # type: ignore[assignment]
            if rep_h.kind == "native":
                if confirm is None or not confirm(
                        "Mod natywny — wymagane potwierdzenie",
                        f"„{rep_h.name}” to mod NATYWNY. Launcher Horizona "
                        "skompiluje jego kod Rust na Twoim komputerze. Nie ma "
                        "piaskownicy — kod działa z Twoimi uprawnieniami, jak "
                        "zwykły program. Instaluj tylko, jeśli ufasz autorowi. "
                        "Zainstalować?"):
                    return InstallOutcome(
                        "anulowano",
                        "Anulowano: mod natywny wymaga wyraźnej zgody.")
            installed = hm.install_hmod(
                instance, path, allow_native=rep_h.kind == "native")
            return InstallOutcome(
                "zainstalowano",
                f"Zainstalowano i włączono „{rep_h.name}”.",
                "\n".join(installed.reasons))

        # .mrpack — delegujemy do oficjalnego CLI Horizona.
        if cli is None:
            return InstallOutcome(
                "wymaga_launchera",
                "Modpack instaluje oficjalny launcher Horizona, którego nie "
                "znalazłem na tym komputerze. Zainstaluj launcher Horizona "
                "albo zaimportuj paczkę ręcznie w launcherze "
                "(Modpacks → Import). Raport powyżej pokazuje, co w paczce "
                "zadziała.", analysis.report_text)
        if confirm is not None and not confirm(
                "Import modpacka przez launcher Horizona",
                "Paczka zostanie zaimportowana oficjalnym CLI Horizona "
                f"({cli.name} modpack import). Konwersję i raport pokrycia "
                "wykona launcher; pobieranie plików paczki może wymagać "
                "internetu. Kontynuować?"):
            return InstallOutcome("anulowano", "Anulowano import modpacka.")
        ok, output = run_horizon_cli(cli, ["modpack", "import", str(path)],
                                     runner=runner)
        if not ok:
            return InstallOutcome(
                "blad",
                "Launcher Horizona nie zaimportował paczki. Szczegóły poniżej.",
                output)
        return InstallOutcome(
            "zainstalowano",
            "Modpack zaimportowany przez launcher Horizona. Otwórz launcher, "
            "aby zobaczyć raport pokrycia i ewentualnie dokończyć port "
            "(Modpacks → Port).", output)
    except hm.ModToolError as e:
        return InstallOutcome("blad", str(e), analysis.report_text)
    except OSError as e:
        return InstallOutcome(
            "blad", f"Błąd zapisu na dysk: {e}. Sprawdź, czy folder instancji "
                    "jest zapisywalny i czy gra nie jest uruchomiona.")


# ---------------------------------------------------------------------------
# Lista modów i presety dla GUI
# ---------------------------------------------------------------------------

def installed_mods(instance: Path) -> list[dict]:
    return hm.list_installed(instance)


def toggle_mod(instance: Path, mod_id: str, enabled: bool) -> str:
    hm.set_mod_enabled(instance, mod_id, enabled)
    return (f"{'Włączono' if enabled else 'Wyłączono'} mod „{mod_id}”. "
            "Zmiana zadziała po ponownym uruchomieniu gry.")


def preset_choices() -> list[dict]:
    """Presety z opisem render distance / LOD / zoomu dla GUI."""
    choices = []
    for key in ("wydajnosc", "zbalansowany", "daleki-widok", "maksymalny"):
        preset = hm.PRESETS[key]
        choices.append({
            "key": key,
            "label": PRESET_LABELS[key],
            "opis": preset["opis"],
            "render_distance": preset["render_distance"],
            "lod_distance": preset["lod_distance"],
            "zoom_max_x": preset["zoom_max_x"],
            "opis_pelny": (
                f"{PRESET_LABELS[key]}: render distance "
                f"{preset['render_distance']} chunków, daleki teren (LOD) "
                f"{preset['lod_distance']} chunków, wbudowany zoom bez "
                f"limitu (przytrzymaj C i kręć kółkiem). {preset['opis']}"),
        })
    return choices


def apply_preset_gui(instance: Path, preset_key: str) -> InstallOutcome:
    status, message = validate_instance(instance)
    if status == "blad":
        return InstallOutcome("blad", message)
    try:
        record = hm.apply_preset(instance, preset_key)
    except hm.ModToolError as e:
        return InstallOutcome("blad", str(e))
    except OSError as e:
        return InstallOutcome("blad", f"Błąd zapisu ustawień: {e}")
    details = record["zoom_uwaga"]
    if record.get("kopia_zapasowa"):
        details += f"\nPoprzednie ustawienia: kopia w {record['kopia_zapasowa']}"
    return InstallOutcome(
        "zainstalowano",
        f"Zastosowano preset „{PRESET_LABELS.get(preset_key, preset_key)}”: "
        f"render {record['render_distance_chunki']} chunków, LOD "
        f"{record['lod_distance_chunki']} chunków, wbudowany zoom bez "
        f"limitu (C + kółko). Uruchom grę ponownie, aby zobaczyć efekt.",
        details)
