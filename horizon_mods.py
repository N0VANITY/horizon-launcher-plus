#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
Polski menedżer i konwerter modów dla Horizona (prototyp, etap 1).

Horizon to Minecraft: Java Edition przepisany w Ruście (natywny klient,
bez JVM). Zwykłe mody Java (Fabric/Forge/NeoForge) NIE wykonują się w nim:
przenieść da się tylko ich dane i assety (content), a kod wymaga osobnego
portu na mod natywny Rust / WebAssembly Horizona.

To narzędzie:
  * analizuje pliki .jar / .mrpack / .hmod i wystawia uczciwy raport
    zgodności po polsku (działa / częściowo / wymaga portu / niepotrzebny),
  * konwertuje wspieraną część danych i assetów z .jar do formatu .hmod
    (content mod), z cache po SHA-256 — konwersja dzieje się raz, przy
    instalacji, a nie przy każdej klatce gry,
  * instaluje/włącza/wyłącza mody .hmod w folderze instancji Horizona
    (horizon-mods/, horizon-native-mods/, horizon-mods.txt),
  * generuje presety dalekiego widoku (LOD) i zoomu zgodne z rzeczywistymi
    ustawieniami Horizona (horizon-graphics.txt: lodDistance,
    options.txt: renderDistance),
  * waliduje archiwa: path traversal, symlinki, limity rozmiaru i liczby
    wpisów, współczynnik kompresji (zip-bomby), pliki wykonywalne.

Tylko biblioteka standardowa Pythona 3.11+. Bez assetów Mojanga, bez
pobierania plików gry, bez obchodzenia logowania: gra wymaga własnego
konta Microsoft z Minecraft: Java Edition (obsługuje to launcher Horizona).

Licencja tego prototypu: MIT (kod własny; nie zawiera kodu Horizona ani
Mojanga). Horizon jest na LGPL-3.0-or-later — patrz STATUS.md.
"""

from __future__ import annotations

import argparse
import datetime
import hashlib
import io
import json
import re
import shutil
import sys
import zipfile
from dataclasses import dataclass, field
from pathlib import Path

try:
    import tomllib
except ModuleNotFoundError:  # Python < 3.11
    tomllib = None  # type: ignore

TOOL_VERSION = "0.2.0"
CONVERTER_VERSION = "2"  # podbij, gdy zmieni się format wyniku konwersji

# ---------------------------------------------------------------------------
# Limity bezpieczeństwa archiwów
# ---------------------------------------------------------------------------

@dataclass
class Limits:
    max_entries: int = 20_000
    max_total_uncompressed: int = 2 * 1024**3      # 2 GiB
    max_single_file: int = 512 * 1024**2           # 512 MiB
    max_compression_ratio: float = 200.0           # powyżej: podejrzenie zip-bomby
    max_metadata_bytes: int = 4 * 1024**2          # pliki metadanych czytane w całości


DEFAULT_LIMITS = Limits()

EXECUTABLE_SUFFIXES = {
    ".exe", ".dll", ".so", ".dylib", ".bat", ".cmd", ".ps1", ".sh",
    ".com", ".scr", ".msi", ".jar",  # zagnieżdżony jar = kod Java, nie zadziała
}

# Mody wydajnościowe: w Horizonie niepotrzebne (silnik jest zamiennikiem).
PERF_MOD_IDS = {
    "sodium", "lithium", "ferritecore", "immediatelyfast", "entityculling",
    "dynamicfps", "dynamic-fps", "krypton", "starlight", "modernfix",
    "c2me", "noisium", "memoryleakfix", "sodium-extra", "reeses-sodium-options",
    "iris", "optifine", "embeddium", "rubidium", "oculus", "chloride",
    "bad-optimizations", "moreculling", "fast-ip-ping", "debugify",
    "language-reload", "fastquit", "force-close-loading-screen",
}
# Zoom w Javie: zastępuje go wbudowany zoom Horizon Launcher Plus (C + kółko, bez limitu).
ZOOM_MOD_IDS = {"zoomify", "ok-zoomer", "okzoomer", "just-zoom", "wi-zoom"}
# Biblioteki/API: same nie działają i nie są potrzebne; zależne od nich mody
# z kodem wymagają portu.
LIBRARY_MOD_IDS = {
    "fabric-api", "fabric", "fabric-language-kotlin", "cloth-config",
    "cloth-config2", "architectury", "balm", "geckolib", "midnightlib",
    "yet-another-config-lib", "yacl", "collective", "supermartijn642corelib",
    "supermartijn642configlib", "puzzles-lib", "forge-config-api-port",
    "modmenu", "placeholder-api", "cardinal-components-api", "owo-lib",
    "libipn", "kotlinlangforge", "moonlight", "resourceful-lib",
    "resourceful-config", "creativecore", "curios", "trinkets",
}

VERDICT_PL = {
    "dziala": "DZIAŁA",
    "czesciowo": "DZIAŁA CZĘŚCIOWO",
    "wymaga_portu": "WYMAGA PORTU",
    "niepotrzebny": "NIEPOTRZEBNY W HORIZONIE",
    "zgodny": "ZGODNY Z HORIZONEM",
    "odrzucony": "ODRZUCONY (bezpieczeństwo)",
}


class ModToolError(Exception):
    """Błąd zrozumiały dla użytkownika (komunikat po polsku)."""


# ---------------------------------------------------------------------------
# Pomocnicze
# ---------------------------------------------------------------------------

def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def sanitize_mod_id(raw: str) -> str:
    """Id moda Horizona: 1-64 znaki [a-z0-9_]."""
    s = re.sub(r"[^a-z0-9_]+", "_", (raw or "").strip().lower()).strip("_")
    return (s or "mod")[:64]


def normalize_name_key(name: str) -> str:
    """Klucz do dopasowania znanych modów po nazwie pliku/id."""
    s = Path(name).stem.lower()
    s = re.sub(r"[-_ ]?(mc)?\d+(\.\d+)*.*$", "", s)  # utnij wersje na końcu
    return s.strip("-_ ")


def known_category(mod_id: str | None, filename: str) -> str | None:
    """Zwraca 'perf' | 'zoom' | 'library' | None dla znanych modów."""
    candidates = set()
    if mod_id:
        candidates.add(mod_id.lower())
        candidates.add(mod_id.lower().replace("_", "-"))
    candidates.add(normalize_name_key(filename))
    candidates.add(normalize_name_key(filename).replace("_", "-"))
    if candidates & PERF_MOD_IDS:
        return "perf"
    if candidates & ZOOM_MOD_IDS:
        return "zoom"
    if candidates & LIBRARY_MOD_IDS:
        return "library"
    return None



def _pliki(n: int) -> str:
    return "plik" if n == 1 else ("pliki" if 2 <= n % 10 <= 4 and not 12 <= n % 100 <= 14 else "plików")


def _klasy(n: int) -> str:
    return "klasa" if n == 1 else ("klasy" if 2 <= n % 10 <= 4 and not 12 <= n % 100 <= 14 else "klas")

# ---------------------------------------------------------------------------
# Walidacja archiwum ZIP (jar/mrpack/hmod to zipy)
# ---------------------------------------------------------------------------

@dataclass
class ArchiveCheck:
    ok: bool = True
    errors: list[str] = field(default_factory=list)    # blokują konwersję/instalację
    warnings: list[str] = field(default_factory=list)
    entries: list[zipfile.ZipInfo] = field(default_factory=list)
    total_uncompressed: int = 0


def _entry_path_problem(name: str) -> str | None:
    if not name:
        return "pusta nazwa wpisu"
    if "\\" in name:
        # Backslash w zipie to wektor traversal na Windows; Horizon też go odrzuca.
        return f"backslash w ścieżce wpisu: {name!r}"
    if ":" in name:
        return f"dwukropek w ścieżce wpisu: {name!r}"
    parts = name.replace("\\", "/").split("/")
    if name.startswith("/") or re.match(r"^[a-zA-Z]:", name):
        return f"ścieżka bezwzględna: {name!r}"
    if ".." in parts:
        return f"path traversal (..): {name!r}"
    if any(p == "" for p in parts[:-1]):
        return f"pusty segment ścieżki: {name!r}"
    reserved = {"con", "prn", "aux", "nul"} | {f"com{i}" for i in range(1, 10)} \
        | {f"lpt{i}" for i in range(1, 10)}
    for part in parts:
        if part in (".", ".."):
            continue
        if part.endswith((".", " ")) and part.strip(". "):
            return f"segment kończy się kropką/spacją (Windows): {name!r}"
        if part.split(".")[0].lower() in reserved:
            return f"nazwa zarezerwowana w Windows: {name!r}"
        if any(ord(c) < 32 for c in part):
            return f"znak sterujący w ścieżce: {name!r}"
    return None


def check_archive(zf: zipfile.ZipFile, limits: Limits = DEFAULT_LIMITS) -> ArchiveCheck:
    chk = ArchiveCheck()
    infos = zf.infolist()
    chk.entries = infos
    if len(infos) > limits.max_entries:
        chk.errors.append(
            f"za dużo wpisów w archiwum: {len(infos)} (limit {limits.max_entries})")
    seen: dict[str, int] = {}
    for info in infos:
        name = info.filename
        seen[name] = seen.get(name, 0) + 1
        # Na Windows zipfile normalizuje backslashe w filename, ale surowa
        # nazwa z archiwum zostaje w orig_filename.
        problem = _entry_path_problem(info.orig_filename or name)
        if problem:
            chk.errors.append(problem)
        # Symlink unixowy: typ pliku 0o120000 w external_attr.
        mode = (info.external_attr >> 16) & 0xFFFF
        if mode and (mode & 0o170000) == 0o120000:
            chk.errors.append(f"wpis jest symlinkiem: {name!r}")
        if info.flag_bits & 0x1:
            chk.errors.append(f"wpis zaszyfrowany (nieobsługiwany): {name!r}")
        if info.compress_type not in (zipfile.ZIP_STORED, zipfile.ZIP_DEFLATED):
            chk.errors.append(
                f"nieobsługiwana metoda kompresji wpisu {name!r} "
                "(Horizon czyta tylko Stored/Deflate)")
        if info.file_size > limits.max_single_file:
            chk.errors.append(
                f"plik {name!r} ma {info.file_size} B po rozpakowaniu "
                f"(limit {limits.max_single_file} B)")
        chk.total_uncompressed += info.file_size
        if info.compress_size > 0 and info.file_size > 1024 * 1024:
            ratio = info.file_size / info.compress_size
            if ratio > limits.max_compression_ratio:
                chk.errors.append(
                    f"podejrzany współczynnik kompresji {ratio:.0f}:1 dla {name!r} "
                    "(możliwa zip-bomba)")
        suffix = Path(name).suffix.lower()
        if suffix in EXECUTABLE_SUFFIXES and not name.endswith("/"):
            chk.warnings.append(
                f"plik wykonywalny/kod w archiwum: {name} — nie zostanie "
                "przeniesiony do .hmod")
    if chk.total_uncompressed > limits.max_total_uncompressed:
        chk.errors.append(
            f"archiwum po rozpakowaniu ma {chk.total_uncompressed} B "
            f"(limit {limits.max_total_uncompressed} B)")
    folded: dict[str, str] = {}
    for n in seen:
        key = n.casefold()
        if key in folded and folded[key] != n:
            chk.errors.append(
                f"wpisy różniące się tylko wielkością liter: {folded[key]!r} i {n!r} "
                "(kolizja na Windows)")
        folded.setdefault(key, n)
    dups = [n for n, c in seen.items() if c > 1]
    if dups:
        chk.errors.append(
            f"zduplikowane wpisy w archiwum: {', '.join(dups[:5])} "
            "(Horizon odrzuca pakiet z powtórzoną ścieżką)")
    chk.ok = not chk.errors
    return chk


def open_zip(path: Path) -> zipfile.ZipFile:
    if not path.is_file():
        raise ModToolError(f"Nie ma takiego pliku: {path}")
    if not zipfile.is_zipfile(path):
        raise ModToolError(
            f"{path.name} nie jest poprawnym archiwum ZIP (jar/mrpack/hmod to zipy).")
    return zipfile.ZipFile(path)


def read_small(zf: zipfile.ZipFile, name: str,
               limits: Limits = DEFAULT_LIMITS) -> bytes | None:
    try:
        info = zf.getinfo(name)
    except KeyError:
        return None
    if info.file_size > limits.max_metadata_bytes:
        return None
    return zf.read(name)


# ---------------------------------------------------------------------------
# Analiza .jar (mod Java)
# ---------------------------------------------------------------------------

@dataclass
class JarReport:
    path: str
    sha256: str
    verdict: str = "wymaga_portu"
    mod_id: str | None = None
    name: str | None = None
    version: str | None = None
    description: str | None = None
    authors: list[str] = field(default_factory=list)
    license: str | None = None
    loader: str | None = None            # fabric / forge / neoforge / quilt / datapack
    reasons: list[str] = field(default_factory=list)
    warnings: list[str] = field(default_factory=list)
    security_errors: list[str] = field(default_factory=list)
    content_files: int = 0               # assets/ + data/
    code_files: int = 0                  # .class
    mixin_configs: list[str] = field(default_factory=list)
    entrypoints: list[str] = field(default_factory=list)
    data_categories: dict[str, int] = field(default_factory=dict)
    assets_categories: dict[str, int] = field(default_factory=dict)
    namespaces: list[str] = field(default_factory=list)
    icon_entry: str | None = None
    nested_jars: list[dict] = field(default_factory=list)   # jars-in-jar
    custom_recipe_types: list[str] = field(default_factory=list)
    custom_loot_types: list[str] = field(default_factory=list)

    def to_dict(self) -> dict:
        return self.__dict__.copy()


def _parse_fabric(zf: zipfile.ZipFile, rep: JarReport) -> None:
    raw = read_small(zf, "fabric.mod.json") or read_small(zf, "quilt.mod.json")
    if not raw:
        return
    rep.loader = "fabric" if zf.NameToInfo.get("fabric.mod.json") else "quilt"
    try:
        meta = json.loads(raw.decode("utf-8", "replace"))
    except json.JSONDecodeError:
        rep.warnings.append("fabric.mod.json nie jest poprawnym JSON-em.")
        return
    # Quilt zagnieżdża metadane pod kluczem quilt_loader.
    meta = meta.get("quilt_loader", meta)
    rep.mod_id = meta.get("id")
    rep.name = meta.get("name") or rep.mod_id
    rep.version = str(meta.get("version")) if meta.get("version") else None
    rep.description = meta.get("description")
    authors = meta.get("authors") or []
    rep.authors = [a if isinstance(a, str) else str(a.get("name", ""))
                   for a in authors]
    lic = meta.get("license")
    rep.license = ", ".join(lic) if isinstance(lic, list) else lic
    icon = meta.get("icon")
    if isinstance(icon, str):
        rep.icon_entry = icon
    eps = meta.get("entrypoints") or {}
    if isinstance(eps, dict):
        for kind, targets in eps.items():
            if targets:
                rep.entrypoints.append(kind)
    mixins = meta.get("mixins") or []
    for m in mixins:
        rep.mixin_configs.append(m if isinstance(m, str) else str(m.get("config", m)))


def _parse_forge_toml(zf: zipfile.ZipFile, rep: JarReport) -> None:
    for candidate, loader in (("META-INF/neoforge.mods.toml", "neoforge"),
                              ("META-INF/mods.toml", "forge")):
        raw = read_small(zf, candidate)
        if not raw:
            continue
        rep.loader = loader
        if tomllib is None:
            rep.warnings.append("Brak tomllib (Python < 3.11) — nie czytam mods.toml.")
            return
        try:
            meta = tomllib.loads(raw.decode("utf-8", "replace"))
        except Exception:
            rep.warnings.append(f"{candidate} nie jest poprawnym TOML-em.")
            return
        mods = meta.get("mods") or []
        if mods:
            m = mods[0]
            rep.mod_id = m.get("modId")
            rep.name = m.get("displayName") or rep.mod_id
            rep.version = str(m.get("version")) if m.get("version") else None
            rep.description = m.get("description")
            if m.get("authors"):
                rep.authors = [str(m["authors"])]
        rep.license = meta.get("license") or rep.license
        return


def _collect_type_values(obj, out: set[str], depth: int = 0) -> None:
    """Zbiera wartości pól "type" z JSON-a (loot: funkcje/warunki/wpisy)."""
    if depth > 12:
        return
    if isinstance(obj, dict):
        t = obj.get("type")
        if isinstance(t, str) and ":" in t:
            out.add(t)
        for v in obj.values():
            _collect_type_values(v, out, depth + 1)
    elif isinstance(obj, list):
        for v in obj:
            _collect_type_values(v, out, depth + 1)


def _scan_custom_types(zf: zipfile.ZipFile, names: list[str],
                       rep: JarReport) -> None:
    """Niestandardowe typy receptur/lootu (namespace inny niż minecraft).

    Horizon zna typy vanilla; typ z kodu moda (np. "mod:maszyna") bez portu
    najpewniej nie zadziała, więc taki mod nie jest już „działa w całości".
    Skan jest ograniczony (liczba i rozmiar plików), żeby analiza była szybka.
    """
    recipe_types: set[str] = set()
    loot_types: set[str] = set()
    scanned = 0
    small = Limits(max_metadata_bytes=1024 * 1024)
    for name in names:
        parts = name.split("/")
        if len(parts) < 4 or parts[0] != "data" or not name.endswith(".json"):
            continue
        category = parts[2]
        if category not in ("recipes", "recipe", "loot_tables", "loot_table"):
            continue
        if scanned >= 3000:
            rep.warnings.append(
                "Pominięto część plików receptur/lootu przy skanie typów "
                "(limit 3000 plików) — raport może nie wykryć wszystkich.")
            break
        raw = read_small(zf, name, small)
        if raw is None:
            continue
        scanned += 1
        try:
            data = json.loads(raw.decode("utf-8", "replace"))
        except json.JSONDecodeError:
            continue
        found: set[str] = set()
        if category in ("recipes", "recipe"):
            t = data.get("type") if isinstance(data, dict) else None
            if isinstance(t, str) and ":" in t:
                found.add(t)
            target = recipe_types
        else:
            _collect_type_values(data, found)
            target = loot_types
        for t in found:
            if not t.startswith("minecraft:"):
                target.add(t)
    rep.custom_recipe_types = sorted(recipe_types)
    rep.custom_loot_types = sorted(loot_types)


def _scan_nested_jars(zf: zipfile.ZipFile, names: list[str],
                      rep: JarReport) -> None:
    """Zagnieżdżone jary (Fabric jars-in-jar, Forge JarJar).

    Czytamy tylko metadane z pamięci (bez rozpakowywania na dysk) i z limitem
    rozmiaru. Kod z zagnieżdżonego jara nie wykona się w Horizonie, a jego
    dane/assety nie są obecnie konwertowane.
    """
    nested = [n for n in names if n.lower().endswith(".jar")]
    for name in nested[:50]:
        info = {"plik": name, "id": None, "nazwa": None,
                "kod_klas": 0, "tresc_plikow": 0}
        try:
            entry = zf.getinfo(name)
            if entry.file_size <= 64 * 1024 * 1024:
                with zipfile.ZipFile(io.BytesIO(zf.read(name))) as inner:
                    inner_names = [i.filename for i in inner.infolist()
                                   if not i.filename.endswith("/")]
                    info["kod_klas"] = sum(
                        1 for n in inner_names if n.endswith(".class"))
                    info["tresc_plikow"] = sum(
                        1 for n in inner_names
                        if len(n.split("/")) >= 3
                        and n.split("/")[0] in ("assets", "data"))
                    raw = read_small(inner, "fabric.mod.json") or \
                        read_small(inner, "quilt.mod.json")
                    if raw:
                        try:
                            meta = json.loads(raw.decode("utf-8", "replace"))
                            meta = meta.get("quilt_loader", meta)
                            info["id"] = meta.get("id")
                            info["nazwa"] = meta.get("name") or meta.get("id")
                        except json.JSONDecodeError:
                            pass
        except (zipfile.BadZipFile, KeyError, OSError, RuntimeError):
            info["nazwa"] = "(nie udało się odczytać)"
        rep.nested_jars.append(info)
    if len(nested) > 50:
        rep.warnings.append(
            f"Mod zawiera {len(nested)} zagnieżdżonych jarów; "
            "przeanalizowano pierwsze 50.")


def analyze_jar(path: Path, limits: Limits = DEFAULT_LIMITS) -> JarReport:
    rep = JarReport(path=str(path), sha256=sha256_file(path))
    with open_zip(path) as zf:
        chk = check_archive(zf, limits)
        rep.security_errors = chk.errors
        rep.warnings.extend(chk.warnings)
        names = [i.filename for i in chk.entries if not i.filename.endswith("/")]

        _parse_fabric(zf, rep)
        if rep.loader is None:
            _parse_forge_toml(zf, rep)
        if rep.loader is None and "pack.mcmeta" in names:
            rep.loader = "datapack/resourcepack"

        namespaces = set()
        for name in names:
            parts = name.split("/")
            if name.endswith(".class"):
                rep.code_files += 1
            elif len(parts) >= 3 and parts[0] in ("assets", "data"):
                rep.content_files += 1
                namespaces.add(parts[1])
                cats = rep.assets_categories if parts[0] == "assets" else rep.data_categories
                cats[parts[2]] = cats.get(parts[2], 0) + 1
            if name.endswith(".mixins.json") and name not in rep.mixin_configs:
                rep.mixin_configs.append(name)
        rep.namespaces = sorted(namespaces)

        has_access_widener = any(n.endswith(".accesswidener") for n in names)
        has_coremods = "META-INF/coremods.json" in names
        has_scripts = any(n.startswith(("kubejs/", "scripts/")) or
                          n.endswith((".js", ".zs")) and "kubejs" in n for n in names)
        has_native_libs = any(Path(n).suffix.lower() in {".dll", ".so", ".dylib"}
                              for n in names)
        _scan_custom_types(zf, names, rep)
        _scan_nested_jars(zf, names, rep)

    if rep.mod_id is None:
        rep.mod_id = normalize_name_key(path.name).replace("-", "_")
    if rep.name is None:
        rep.name = rep.mod_id

    # --- klasyfikacja (uczciwa, bez obiecywania translacji kodu) ---
    if rep.security_errors:
        rep.verdict = "odrzucony"
        rep.reasons.append("Archiwum nie przeszło walidacji bezpieczeństwa.")
        return rep

    known = known_category(rep.mod_id, path.name)
    if known == "perf":
        rep.verdict = "niepotrzebny"
        rep.reasons.append(
            "To mod wydajnościowy pod Javę. Horizon sam jest zamiennikiem "
            "(natywny silnik), więc ten mod nie jest potrzebny.")
        return rep
    if known == "zoom":
        rep.verdict = "niepotrzebny"
        rep.reasons.append(
            "Zoom w Javie zastępuje wbudowany zoom Horizon Launcher Plus "
            "(przytrzymaj C i kręć kółkiem, bez limitu — każde kręcenie przybliża bardziej).")
        return rep
    if known == "library":
        rep.verdict = "niepotrzebny"
        rep.reasons.append(
            "To biblioteka/API dla innych modów Java. Sama nie dodaje treści; "
            "mody, które jej wymagają i mają kod, potrzebują portu.")
        return rep

    has_code = rep.code_files > 0 or bool(rep.entrypoints)
    has_mixins = bool(rep.mixin_configs) or has_access_widener or has_coremods

    if rep.content_files and not has_code and not has_mixins:
        rep.verdict = "dziala"
        rep.reasons.append(
            "Mod składa się wyłącznie z danych i assetów (content) — da się go "
            "przenieść do .hmod w całości.")
    elif rep.content_files and (has_code or has_mixins):
        rep.verdict = "czesciowo"
        rep.reasons.append(
            f"Dane i assety ({rep.content_files} {_pliki(rep.content_files)}) da się przenieść do .hmod, "
            f"ale kod Java ({rep.code_files} {_klasy(rep.code_files)}"
            + (f", mixiny: {', '.join(rep.mixin_configs[:3])}" if rep.mixin_configs else "")
            + ") nie wykona się w Horizonie — zachowanie bloków/przedmiotów/mobów "
              "z kodu nie zadziała bez portu.")
    elif has_code or has_mixins:
        rep.verdict = "wymaga_portu"
        rep.reasons.append(
            "Mod to głównie kod Java"
            + (" z mixinami" if has_mixins else "")
            + " i nie ma treści do przeniesienia. Wymaga ręcznego portu na mod "
              "natywny Rust / WebAssembly Horizona.")
    else:
        rep.verdict = "wymaga_portu"
        rep.reasons.append(
            "Nie znaleziono ani treści (assets/data), ani rozpoznawalnych "
            "metadanych moda. Nie da się tego automatycznie przenieść.")

    if has_scripts:
        rep.reasons.append("Wykryto skrypty (np. KubeJS) — nie działają w Horizonie.")
        if rep.verdict == "dziala":
            rep.verdict = "czesciowo"
    if has_native_libs:
        rep.warnings.append(
            "Archiwum zawiera biblioteki natywne (.dll/.so/.dylib) — nie zostaną "
            "przeniesione ani uruchomione.")
    if rep.nested_jars:
        labels = ", ".join(
            str(j.get("nazwa") or j.get("id") or j["plik"])
            for j in rep.nested_jars[:5])
        rep.reasons.append(
            f"Wykryto zagnieżdżone jary ({len(rep.nested_jars)}: {labels}). "
            "Ich kod Java nie wykona się w Horizonie, a dane/assety z ich "
            "wnętrza nie są konwertowane — funkcje zależne od nich nie zadziałają.")
        if rep.verdict == "dziala":
            rep.verdict = "czesciowo"
    if rep.custom_recipe_types or rep.custom_loot_types:
        details = []
        if rep.custom_recipe_types:
            details.append("receptury: " + ", ".join(rep.custom_recipe_types[:5]))
        if rep.custom_loot_types:
            details.append("loot: " + ", ".join(rep.custom_loot_types[:5]))
        rep.reasons.append(
            "Wykryto niestandardowe typy z kodu moda (" + "; ".join(details) +
            "). Horizon zna typy vanilla, więc te receptury/loot mogą nie "
            "zadziałać bez portu, mimo że pliki zostaną przeniesione.")
        if rep.verdict == "dziala":
            rep.verdict = "czesciowo"
    if rep.loader in ("forge", "neoforge") and rep.verdict == "dziala":
        rep.reasons.append(
            "Uwaga: metadane Forge/NeoForge; przenosimy same dane/assety, "
            "definicje z kodu rejestrującego bloki/przedmioty mogą nie istnieć.")
    return rep


# ---------------------------------------------------------------------------
# Konwersja .jar -> .hmod (content) z cache po SHA-256
# ---------------------------------------------------------------------------

def _toml_escape(s: str) -> str:
    return s.replace("\\", "\\\\").replace('"', '\\"').replace("\n", " ").strip()


def sanitize_version(raw: str | None) -> str:
    """Wersja do manifestu: semver-podobna; placeholdery Forge itp. -> 0.1.0."""
    if raw:
        m = re.match(r"^(\d+(?:\.\d+){0,3})(?:[-+][0-9A-Za-z.-]+)?$", raw.strip())
        if m:
            parts = m.group(1).split(".")
            while len(parts) < 3:
                parts.append("0")
            return ".".join(parts[:3])
    return "0.1.0"


def build_manifest(rep: JarReport) -> str:
    mod_id = sanitize_mod_id(rep.mod_id or "mod")
    lines = [
        "# Manifest wygenerowany przez horizon_mods.py (konwersja content z .jar).",
        "# Przeniesiono wyłącznie dane i assety; kod Java nie działa w Horizonie.",
        f'id = "{mod_id}"',
        f'name = "{_toml_escape(rep.name or mod_id)}"',
        f'version = "{sanitize_version(rep.version)}"',
    ]
    if rep.description:
        lines.append(f'description = "{_toml_escape(rep.description)[:300]}"')
    authors = [a for a in rep.authors if a]
    if authors:
        lines.append("authors = [" + ", ".join(
            f'"{_toml_escape(a)}"' for a in authors) + "]")
    lines.append(f'license = "{_toml_escape(rep.license or "Unknown")}"')
    lines.append('api = "0.2"')
    lines.append('side = "both"')
    lines.append('capabilities = ["registries"]')
    extra_ns = [ns for ns in rep.namespaces
                if sanitize_mod_id(ns) != mod_id and re.fullmatch(r"[a-z0-9_.-]+", ns)]
    if extra_ns:
        lines.append("namespaces = [" + ", ".join(
            f'"{_toml_escape(ns)}"' for ns in extra_ns) + "]")
    return "\n".join(lines) + "\n"


@dataclass
class ConvertResult:
    hmod_path: str
    from_cache: bool
    report: JarReport
    included_files: int = 0
    skipped_files: int = 0
    notes: list[str] = field(default_factory=list)


def convert_jar(path: Path, out_dir: Path, cache_dir: Path | None = None,
                force: bool = False,
                limits: Limits = DEFAULT_LIMITS) -> ConvertResult:
    rep = analyze_jar(path, limits)
    if rep.verdict == "odrzucony":
        raise ModToolError(
            "Konwersja wstrzymana — archiwum nie przeszło walidacji: "
            + "; ".join(rep.security_errors))
    if rep.verdict == "niepotrzebny" and not force:
        raise ModToolError(
            f"„{rep.name}” jest niepotrzebny w Horizonie. " + " ".join(rep.reasons)
            + " (użyj --force, jeśli mimo to chcesz wyciągnąć dane/assety)")
    if rep.content_files == 0:
        raise ModToolError(
            f"„{rep.name}” nie ma danych/assetów do przeniesienia. "
            + " ".join(rep.reasons))

    mod_id = sanitize_mod_id(rep.mod_id or "mod")
    cache_key = hashlib.sha256(
        f"{rep.sha256}:{CONVERTER_VERSION}".encode()).hexdigest()
    out_dir.mkdir(parents=True, exist_ok=True)
    out_path = out_dir / f"{mod_id}.hmod"

    if cache_dir is not None and not force:
        cached = cache_dir / cache_key / f"{mod_id}.hmod"
        meta_file = cache_dir / cache_key / "meta.json"
        if cached.is_file() and meta_file.is_file():
            shutil.copyfile(cached, out_path)
            meta = json.loads(meta_file.read_text(encoding="utf-8"))
            return ConvertResult(str(out_path), True, rep,
                                 meta.get("included_files", 0),
                                 meta.get("skipped_files", 0),
                                 ["Wynik z cache (ten sam SHA-256 pliku źródłowego)."])

    included: list[tuple[str, bytes]] = []
    skipped = 0
    notes: list[str] = []
    if rep.nested_jars:
        notes.append(
            f"Zagnieżdżone jary ({len(rep.nested_jars)}) pominięto — ich kod "
            "i treść nie trafiają do .hmod.")
    if rep.custom_recipe_types or rep.custom_loot_types:
        notes.append(
            "Pliki z niestandardowymi typami receptur/lootu przeniesiono, ale "
            "Horizon może ich nie obsłużyć bez portu moda.")
    with open_zip(path) as zf:
        chk = check_archive(zf, limits)
        if not chk.ok:
            raise ModToolError("Walidacja archiwum: " + "; ".join(chk.errors))
        for info in chk.entries:
            name = info.filename
            if name.endswith("/"):
                continue
            parts = name.split("/")
            is_content = len(parts) >= 3 and parts[0] in ("assets", "data")
            if is_content and Path(name).suffix.lower() in EXECUTABLE_SUFFIXES:
                skipped += 1
                notes.append(f"Pominięto plik wykonywalny w treści: {name} "
                             "(Horizon odrzuca takie pakiety).")
            elif is_content:
                included.append((name, zf.read(name)))
            else:
                skipped += 1
        # Ikona: tylko poprawny mały PNG (limit Horizona: 512x512, 256 KiB).
        if rep.icon_entry and rep.icon_entry in zf.NameToInfo:
            icon = zf.read(rep.icon_entry)
            if icon[:8] == b"\x89PNG\r\n\x1a\n" and len(icon) <= 256 * 1024:
                included.append(("icon.png", icon))
            else:
                notes.append("Ikona pominięta (nie PNG albo > 256 KiB).")

    included.append(("horizon-mod.toml", build_manifest(rep).encode("utf-8")))
    included.sort(key=lambda kv: kv[0])

    # Deterministyczny zip: stała data, posortowane wpisy.
    with zipfile.ZipFile(out_path, "w", zipfile.ZIP_DEFLATED) as zf:
        for name, data in included:
            zi = zipfile.ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
            zi.compress_type = zipfile.ZIP_DEFLATED
            zi.external_attr = 0o644 << 16
            zf.writestr(zi, data)

    result = ConvertResult(str(out_path), False, rep,
                           len(included), skipped, notes)
    if cache_dir is not None:
        slot = cache_dir / cache_key
        slot.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(out_path, slot / f"{mod_id}.hmod")
        (slot / "meta.json").write_text(json.dumps({
            "source_sha256": rep.sha256,
            "converter_version": CONVERTER_VERSION,
            "mod_id": mod_id,
            "verdict": rep.verdict,
            "included_files": result.included_files,
            "skipped_files": result.skipped_files,
        }, ensure_ascii=False, indent=2), encoding="utf-8")
    return result


# ---------------------------------------------------------------------------
# Analiza .mrpack (Modrinth modpack) — bez pobierania plików
# ---------------------------------------------------------------------------

@dataclass
class MrpackReport:
    path: str
    sha256: str
    name: str | None = None
    version_id: str | None = None
    minecraft: str | None = None
    loader: str | None = None
    files_total: int = 0
    by_category: dict[str, int] = field(default_factory=dict)
    overrides_files: int = 0
    security_errors: list[str] = field(default_factory=list)
    warnings: list[str] = field(default_factory=list)
    sample: dict[str, list[str]] = field(default_factory=dict)

    def to_dict(self) -> dict:
        return self.__dict__.copy()


def analyze_mrpack(path: Path, limits: Limits = DEFAULT_LIMITS) -> MrpackReport:
    rep = MrpackReport(path=str(path), sha256=sha256_file(path))
    with open_zip(path) as zf:
        chk = check_archive(zf, limits)
        rep.security_errors = chk.errors
        rep.warnings.extend(chk.warnings)
        names = [i.filename for i in chk.entries if not i.filename.endswith("/")]
        rep.overrides_files = sum(
            1 for n in names if n.startswith(("overrides/", "client-overrides/",
                                               "server-overrides/")))
        raw = read_small(zf, "modrinth.index.json")
        if not raw:
            raise ModToolError(
                "To nie wygląda na .mrpack: brak modrinth.index.json w archiwum.")
        index = json.loads(raw.decode("utf-8", "replace"))
    rep.name = index.get("name")
    rep.version_id = index.get("versionId")
    deps = index.get("dependencies") or {}
    rep.minecraft = deps.get("minecraft")
    for key in ("fabric-loader", "quilt-loader", "forge", "neoforge"):
        if key in deps:
            rep.loader = f"{key} {deps[key]}"
    files = index.get("files") or []
    rep.files_total = len(files)
    for f in files:
        fpath = f.get("path", "")
        base = Path(fpath).name
        if fpath.startswith("resourcepacks/"):
            cat = "resourcepacki (działają w Horizonie)"
        elif fpath.startswith("shaderpacks/"):
            cat = "shaderpacki (format Iris/OptiFine obsługiwany częściowo)"
        elif fpath.startswith("mods/"):
            known = known_category(None, base)
            cat = {"perf": "mody wydajnościowe (niepotrzebne)",
                   "zoom": "zoom Java (zastąpiony)",
                   "library": "biblioteki (niepotrzebne same w sobie)",
                   None: "mody do analizy pojedynczo (jar)"}[known]
        else:
            cat = "inne pliki"
        rep.by_category[cat] = rep.by_category.get(cat, 0) + 1
        rep.sample.setdefault(cat, [])
        if len(rep.sample[cat]) < 5:
            rep.sample[cat].append(base)
    return rep


# ---------------------------------------------------------------------------
# Analiza i instalacja .hmod
# ---------------------------------------------------------------------------

@dataclass
class HmodReport:
    path: str
    sha256: str
    mod_id: str | None = None
    name: str | None = None
    version: str | None = None
    kind: str = "content"          # content | native | wasm
    api: str | None = None
    side: str | None = None
    verdict: str = "zgodny"
    reasons: list[str] = field(default_factory=list)
    warnings: list[str] = field(default_factory=list)
    security_errors: list[str] = field(default_factory=list)

    def to_dict(self) -> dict:
        return self.__dict__.copy()


def analyze_hmod(path: Path, limits: Limits = DEFAULT_LIMITS) -> HmodReport:
    rep = HmodReport(path=str(path), sha256=sha256_file(path))
    with open_zip(path) as zf:
        chk = check_archive(zf, limits)
        rep.security_errors = chk.errors
        rep.warnings.extend(chk.warnings)
        names = [i.filename for i in chk.entries if not i.filename.endswith("/")]
        raw = read_small(zf, "horizon-mod.toml")
        if not raw:
            raise ModToolError(
                "To nie jest poprawny .hmod: brak horizon-mod.toml w korzeniu archiwum.")
        if tomllib is None:
            raise ModToolError("Wymagany Python 3.11+ (tomllib).")
        try:
            manifest = tomllib.loads(raw.decode("utf-8", "replace"))
        except Exception as e:
            raise ModToolError(f"horizon-mod.toml nie jest poprawnym TOML-em: {e}")
    rep.mod_id = manifest.get("id")
    rep.name = manifest.get("name") or rep.mod_id
    rep.version = str(manifest.get("version")) if manifest.get("version") else None
    rep.api = manifest.get("api")
    rep.side = manifest.get("side", "client")
    if not rep.mod_id or not re.fullmatch(r"[a-z0-9_]{1,64}", str(rep.mod_id)):
        rep.security_errors.append(
            f"niepoprawne id moda w manifeście: {rep.mod_id!r} (wymagane [a-z0-9_], 1-64)")
    if rep.api != "0.2":
        rep.warnings.append(
            f"api = {rep.api!r}, a dokumentacja Horizona wymaga \"0.2\" — "
            "mod może nie zostać wczytany przez bieżący build.")
    if "native" in manifest or ("Cargo.toml" in names and
                                any(n.startswith("src/") for n in names)):
        rep.kind = "native"
        rep.warnings.append(
            "MOD NATYWNY: launcher Horizona skompiluje jego kod Rust na Twoim "
            "komputerze. Nie jest piaskownicą — działa z Twoimi uprawnieniami. "
            "Instaluj tylko od zaufanych autorów.")
    elif "wasm" in manifest or "mod.wasm" in names:
        rep.kind = "wasm"
        rep.reasons.append("Mod WebAssembly: działa w piaskownicy Horizona.")
    else:
        rep.kind = "content"
        rep.reasons.append("Mod content: tylko dane i assety, bez kodu.")
    if rep.security_errors:
        rep.verdict = "odrzucony"
    return rep


BACKUP_DIR_NAME = ".horizon-mody-backups"


def backup_config_files(instance: Path, relative_names: list[str],
                        now: datetime.datetime | None = None) -> Path | None:
    """Kopiuje istniejące pliki konfiguracyjne przed zmianą.

    Kopia trafia do <instancja>/.horizon-mody-backups/<data-godzina>/ z
    zachowaniem ścieżek względnych. Zwraca folder kopii albo None, gdy nie
    było czego kopiować. Błąd kopii wstrzymuje zmianę (ModToolError).
    """
    existing = [name for name in relative_names
                if (instance / name).is_file()]
    if not existing:
        return None
    stamp = (now or datetime.datetime.now()).strftime("%Y%m%d-%H%M%S")
    dest_root = instance / BACKUP_DIR_NAME / stamp
    suffix = 2
    while dest_root.exists():
        dest_root = instance / BACKUP_DIR_NAME / f"{stamp}-{suffix}"
        suffix += 1
    try:
        for name in existing:
            target = dest_root / name
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(instance / name, target)
    except OSError as e:
        raise ModToolError(
            f"Nie udało się zrobić kopii zapasowej ustawień ({e}). "
            "Zmiana została wstrzymana, nic nie nadpisano.")
    return dest_root


def _mods_txt_path(instance: Path) -> Path:
    return instance / "horizon-mods.txt"


def set_mod_enabled(instance: Path, mod_id: str, enabled: bool,
                    _backup: bool = True) -> None:
    """Ustawia linię mod.<id>:true/false w horizon-mods.txt, zachowując resztę."""
    mod_id = sanitize_mod_id(mod_id)
    instance.mkdir(parents=True, exist_ok=True)
    if _backup:
        backup_config_files(instance, ["horizon-mods.txt"])
    txt = _mods_txt_path(instance)
    lines = txt.read_text(encoding="utf-8").splitlines() if txt.is_file() else []
    prefix = f"mod.{mod_id}:"
    new_line = f"mod.{mod_id}:{'true' if enabled else 'false'}"
    out, replaced = [], False
    for line in lines:
        if line.strip().startswith(prefix):
            if not replaced:
                out.append(new_line)
                replaced = True
            # duplikaty pomijamy
        else:
            out.append(line)
    if not replaced:
        out.append(new_line)
    txt.write_text("\n".join(out) + "\n", encoding="utf-8")


def install_hmod(instance: Path, hmod_path: Path, enable: bool = True,
                 allow_native: bool = False) -> HmodReport:
    rep = analyze_hmod(hmod_path)
    if rep.verdict == "odrzucony":
        raise ModToolError("Instalacja wstrzymana: " + "; ".join(rep.security_errors))
    if rep.kind == "native" and not allow_native:
        raise ModToolError(
            "To mod natywny (kod Rust kompilowany na Twoim komputerze, bez "
            "piaskownicy). Jeśli ufasz autorowi, ponów z --allow-native.")
    subdir = "horizon-native-mods" if rep.kind == "native" else "horizon-mods"
    dest_dir = instance / subdir
    dest_dir.mkdir(parents=True, exist_ok=True)
    dest = dest_dir / f"{sanitize_mod_id(rep.mod_id or 'mod')}.hmod"
    backup = backup_config_files(
        instance, ["horizon-mods.txt", f"{subdir}/{dest.name}"])
    shutil.copyfile(hmod_path, dest)
    set_mod_enabled(instance, rep.mod_id or "mod", enable, _backup=False)
    if backup is not None:
        rep.reasons.append(f"Poprzednie ustawienia zapisano w kopii: {backup}")
    rep.reasons.append(f"Zainstalowano do {dest} i "
                       + ("włączono." if enable else "zostawiono wyłączony."))
    return rep


def list_installed(instance: Path) -> list[dict]:
    enabled: dict[str, bool] = {}
    txt = _mods_txt_path(instance)
    if txt.is_file():
        for line in txt.read_text(encoding="utf-8").splitlines():
            m = re.match(r"\s*mod\.([a-z0-9_]+):(true|false)\s*$", line)
            if m:
                enabled[m.group(1)] = m.group(2) == "true"
    result = []
    for subdir, kind in (("horizon-mods", "content/wasm"),
                         ("horizon-native-mods", "native")):
        folder = instance / subdir
        if folder.is_dir():
            for f in sorted(folder.glob("*.hmod")):
                result.append({
                    "plik": str(f), "folder": subdir, "rodzaj": kind,
                    "id": f.stem, "wlaczony": enabled.get(f.stem, False),
                })
    return result


# ---------------------------------------------------------------------------
# Wbudowany zoom (od 1.2.0): własny mod osadzony w launcherze
# ---------------------------------------------------------------------------

BUILTIN_ZOOM_MOD_ID = "horizon_plus_zoom"
BUILTIN_ZOOM_VERSION = "1.4.1"
BUILTIN_ZOOM_KEY = "C"
BUILTIN_ZOOM_START = 4.0
BUILTIN_ZOOM_MIN = 1.25
BUILTIN_ZOOM_TECHNICAL_MAX = 1e30  # sufit factor f32, nie limit zooma
BUILTIN_ZOOM_DEFAULT_MAX = 0  # 0 = bez limitu
BUILTIN_ZOOM_SCROLL_STEP = 1.25
_ZOOMMOD_DIR = Path(__file__).resolve().parent / "windows-app" / "zoommod"


def _normalize_zoom_max(value: int) -> int:
    return value if value == 0 or 2 <= value <= 1_000_000_000 else 0


def zoom_log_after_scroll(current_log: float, steps: float, max_zoom: int = 0) -> float:
    """Ta sama logika co w zoommod/src/lib.rs: stan logarytmiczny,
    domyślnie bez limitu — każdy krok przybliża bardziej."""
    import math
    max_zoom = _normalize_zoom_max(max_zoom)
    start = min(BUILTIN_ZOOM_START, max_zoom) if max_zoom else BUILTIN_ZOOM_START
    if not (math.isfinite(current_log) and math.isfinite(steps)):
        return math.log(start)
    z = max(math.log(BUILTIN_ZOOM_MIN),
            current_log + steps * math.log(BUILTIN_ZOOM_SCROLL_STEP))
    return min(z, math.log(max_zoom)) if max_zoom else z


def zoom_factor_from_log(log_factor: float) -> float:
    import math
    if math.isnan(log_factor) or log_factor == -math.inf:
        return BUILTIN_ZOOM_MIN
    if log_factor >= math.log(BUILTIN_ZOOM_TECHNICAL_MAX):
        return BUILTIN_ZOOM_TECHNICAL_MAX
    return max(BUILTIN_ZOOM_MIN, math.exp(log_factor))


def zoom_factor_after_scroll(current: float, steps: float, max_zoom: int = 0) -> float:
    import math
    if not math.isfinite(current) or current <= 0:
        current = BUILTIN_ZOOM_START
    return zoom_factor_from_log(
        zoom_log_after_scroll(math.log(current), steps, max_zoom))


def builtin_zoom_package(max_zoom: int = 0) -> bytes:
    """Pakuje osadzone źródło moda zoomu do deterministycznego .hmod."""
    buf = io.BytesIO()
    files = sorted(p for p in _ZOOMMOD_DIR.rglob("*") if p.is_file())
    with zipfile.ZipFile(buf, "w", zipfile.ZIP_DEFLATED) as zf:
        for path in files:
            info = zipfile.ZipInfo(path.relative_to(_ZOOMMOD_DIR).as_posix(),
                                   date_time=(2026, 12, 17, 0, 0, 0))
            info.compress_type = zipfile.ZIP_DEFLATED
            data = path.read_bytes()
            rel = path.relative_to(_ZOOMMOD_DIR).as_posix()
            max_zoom = _normalize_zoom_max(max_zoom)
            if rel == "src/lib.rs":
                data = data.replace(b"pub const MAX: f64 = 0.0;",
                                    f"pub const MAX: f64 = {max_zoom}.0;".encode())
            zf.writestr(info, data)
    return buf.getvalue()


def _is_our_zoom_package(data: bytes) -> bool:
    try:
        with zipfile.ZipFile(io.BytesIO(data)) as zf:
            text = zf.read("horizon-mod.toml").decode("utf-8", "replace")
    except (zipfile.BadZipFile, KeyError):
        return False
    return f'id = "{BUILTIN_ZOOM_MOD_ID}"' in text and "Horizon Plus Zoom" in text


def builtin_zoom_status(instance: Path, max_zoom: int = 0) -> dict:
    dest = instance / "horizon-native-mods" / f"{BUILTIN_ZOOM_MOD_ID}.hmod"
    pkg = builtin_zoom_package(max_zoom)
    installed = dest.is_file()
    up_to_date = installed and dest.read_bytes() == pkg
    foreign = installed and not up_to_date and not _is_our_zoom_package(dest.read_bytes())
    enabled = False
    txt = instance / "horizon-mods.txt"
    if txt.is_file():
        for line in txt.read_text(encoding="utf-8", errors="replace").splitlines():
            m = re.match(r"\s*mod\.([a-z0-9_]+):(true|false)\s*$", line)
            if m and m.group(1) == BUILTIN_ZOOM_MOD_ID:
                enabled = m.group(2) == "true"
    return {"installed": installed, "enabled": enabled, "up_to_date": up_to_date,
            "foreign": foreign, "path": str(dest), "max_zoom": _normalize_zoom_max(max_zoom)}


def install_builtin_zoom(instance: Path, max_zoom: int = 0) -> dict:
    """Instaluje/aktualizuje wbudowany zoom i włącza go. Idempotentne;
    cudzych plików nie nadpisuje."""
    st = builtin_zoom_status(instance, max_zoom)
    if st["foreign"]:
        raise ModToolError(
            f"W instancji jest inny plik {st['path']}, który nie jest zoomem "
            "z tego launchera. Nie nadpisuję cudzych modów.")
    dest = Path(st["path"])
    if not st["up_to_date"]:
        backup_config_files(instance, ["horizon-mods.txt",
                                       f"horizon-native-mods/{BUILTIN_ZOOM_MOD_ID}.hmod"])
        dest.parent.mkdir(parents=True, exist_ok=True)
        tmp = dest.with_suffix(".hmod.tmp")
        tmp.write_bytes(builtin_zoom_package(max_zoom))
        tmp.replace(dest)
    set_mod_enabled(instance, BUILTIN_ZOOM_MOD_ID, True)
    return builtin_zoom_status(instance, max_zoom)


# ---------------------------------------------------------------------------
# Presety: daleki widok (LOD) + zoom
# ---------------------------------------------------------------------------

# Wartości zgodne z dokumentacją Horizona: LOD 64/128/256/512/1024 chunków,
# renderDistance w options.txt. Zoom jest wbudowany w launcher (od 1.2.0):
# przytrzymaj C i kręć kółkiem — każde kręcenie przybliża bardziej,
# bez limitu (zoom_max_x = 0).
PRESETS: dict[str, dict] = {
    "wydajnosc": {
        "opis": "Maksymalne FPS: skromny render distance, LOD 64, wbudowany zoom bez limitu (C + kółko).",
        "render_distance": 8, "lod_distance": 64, "zoom_max_x": 0,
    },
    "zbalansowany": {
        "opis": "Polecany start: render 12 + LOD 256 (przykład z dokumentacji Horizona), wbudowany zoom bez limitu (C + kółko).",
        "render_distance": 12, "lod_distance": 256, "zoom_max_x": 0,
    },
    "daleki-widok": {
        "opis": "Daleko widać: render 16 + LOD 512, wbudowany zoom bez limitu (C + kółko). Wymaga mocniejszego GPU.",
        "render_distance": 16, "lod_distance": 512, "zoom_max_x": 0,
    },
    "maksymalny": {
        "opis": "LOD 1024 chunków i wbudowany zoom bez limitu (C + kółko). "
                "Na zintegrowanym GPU Horizon sam ograniczy daleki teren.",
        "render_distance": 16, "lod_distance": 1024, "zoom_max_x": 0,
    },
}


def _merge_key_value_file(path: Path, updates: dict[str, str]) -> None:
    """Aktualizuje plik formatu klucz:wartość, zachowując pozostałe linie."""
    lines = path.read_text(encoding="utf-8").splitlines() if path.is_file() else []
    remaining = dict(updates)
    out = []
    for line in lines:
        key = line.split(":", 1)[0].strip() if ":" in line else None
        if key in remaining:
            out.append(f"{key}:{remaining.pop(key)}")
        else:
            out.append(line)
    for key, value in remaining.items():
        out.append(f"{key}:{value}")
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text("\n".join(out) + "\n", encoding="utf-8")


def apply_preset(instance: Path, preset_name: str) -> dict:
    if preset_name not in PRESETS:
        raise ModToolError(
            f"Nieznany preset {preset_name!r}. Dostępne: {', '.join(PRESETS)}")
    preset = PRESETS[preset_name]
    instance.mkdir(parents=True, exist_ok=True)
    backup = backup_config_files(
        instance, ["options.txt", "horizon-graphics.txt",
                   "horizon-preset.json"])
    _merge_key_value_file(instance / "horizon-graphics.txt",
                          {"lodDistance": str(preset["lod_distance"])})
    _merge_key_value_file(instance / "options.txt",
                          {"renderDistance": str(preset["render_distance"])})
    record = {
        "preset": preset_name,
        "render_distance_chunki": preset["render_distance"],
        "lod_distance_chunki": preset["lod_distance"],
        "zoom_bez_limitu": preset["zoom_max_x"] == 0,
        "zoom_uwaga": ("Zoom bez limitu: przytrzymaj C i kręć kółkiem — każde "
                       "kręcenie przybliża bardziej. Zoom powiększa tylko "
                       "to, co gra już rysuje — daleki teren daje LOD, nie zoom."),
        "opis": preset["opis"],
        "kopia_zapasowa": str(backup) if backup is not None else None,
    }
    (instance / "horizon-preset.json").write_text(
        json.dumps(record, ensure_ascii=False, indent=2), encoding="utf-8")
    return record


# ---------------------------------------------------------------------------
# Raporty po polsku + CLI
# ---------------------------------------------------------------------------

def format_jar_report(rep: JarReport) -> str:
    lines: list[str] = []
    lines.append(f"Plik: {rep.path}")
    lines.append(f"SHA-256: {rep.sha256}")
    lines.append(f"Mod: {rep.name} (id: {rep.mod_id}, wersja: {rep.version or '?'}, "
          f"loader: {rep.loader or 'nieznany'})")
    lines.append(f"Werdykt: {VERDICT_PL.get(rep.verdict, rep.verdict)}")
    for r in rep.reasons:
        lines.append(f"  - {r}")
    lines.append(f"Treść (assets/data): {rep.content_files} {_pliki(rep.content_files)}; "
          f"kod Java (.class): {rep.code_files}")
    if rep.data_categories:
        lines.append("  data/: " + ", ".join(f"{k}={v}" for k, v in
                                      sorted(rep.data_categories.items())))
    if rep.assets_categories:
        lines.append("  assets/: " + ", ".join(f"{k}={v}" for k, v in
                                        sorted(rep.assets_categories.items())))
    if rep.namespaces:
        lines.append(f"  namespace'y: {', '.join(rep.namespaces)}")
    if rep.nested_jars:
        lines.append("  zagnieżdżone jary: " + ", ".join(
            f"{j.get('nazwa') or j.get('id') or j['plik']}"
            f" (kod: {j['kod_klas']}, treść: {j['tresc_plikow']})"
            for j in rep.nested_jars))
    if rep.custom_recipe_types:
        lines.append("  niestandardowe typy receptur: "
                     + ", ".join(rep.custom_recipe_types))
    if rep.custom_loot_types:
        lines.append("  niestandardowe typy lootu: "
                     + ", ".join(rep.custom_loot_types))
    for w in rep.warnings:
        lines.append(f"  ! {w}")
    for e in rep.security_errors:
        lines.append(f"  !! BŁĄD BEZPIECZEŃSTWA: {e}")


    return "\n".join(lines)

def format_mrpack_report(rep: MrpackReport) -> str:
    lines: list[str] = []
    lines.append(f"Plik: {rep.path}")
    lines.append(f"SHA-256: {rep.sha256}")
    lines.append(f"Modpack: {rep.name} {rep.version_id or ''} "
          f"(Minecraft {rep.minecraft or '?'}, {rep.loader or 'loader ?'})")
    lines.append(f"Plików w manifeście: {rep.files_total}; overrides: {rep.overrides_files}")
    for cat, count in sorted(rep.by_category.items(), key=lambda kv: -kv[1]):
        sample = ", ".join(rep.sample.get(cat, []))
        lines.append(f"  - {cat}: {count}" + (f" (np. {sample})" if sample else ""))
    lines.append("Uwaga: to analiza manifestu bez pobierania. Właściwą konwersję paczki "
          "robi launcher Horizona (Modpacks -> Import -> Port); ten raport mówi "
          "wcześniej, czego się spodziewać.")
    for w in rep.warnings:
        lines.append(f"  ! {w}")
    for e in rep.security_errors:
        lines.append(f"  !! BŁĄD BEZPIECZEŃSTWA: {e}")


    return "\n".join(lines)

def format_hmod_report(rep: HmodReport) -> str:
    lines: list[str] = []
    lines.append(f"Plik: {rep.path}")
    lines.append(f"SHA-256: {rep.sha256}")
    lines.append(f"Mod Horizona: {rep.name} (id: {rep.mod_id}, wersja: {rep.version or '?'}, "
          f"rodzaj: {rep.kind}, api: {rep.api or '?'}, side: {rep.side})")
    lines.append(f"Werdykt: {VERDICT_PL.get(rep.verdict, rep.verdict)}")
    for r in rep.reasons:
        lines.append(f"  - {r}")
    for w in rep.warnings:
        lines.append(f"  ! {w}")
    for e in rep.security_errors:
        lines.append(f"  !! BŁĄD BEZPIECZEŃSTWA: {e}")


    return "\n".join(lines)

def print_jar_report(rep: JarReport) -> None:
    print(format_jar_report(rep))


def print_mrpack_report(rep: MrpackReport) -> None:
    print(format_mrpack_report(rep))


def print_hmod_report(rep: HmodReport) -> None:
    print(format_hmod_report(rep))


def analyze_any(path: Path):
    suffix = path.suffix.lower()
    if suffix == ".jar":
        return analyze_jar(path)
    if suffix == ".mrpack":
        return analyze_mrpack(path)
    if suffix == ".hmod":
        return analyze_hmod(path)
    raise ModToolError(
        f"Nieobsługiwane rozszerzenie {suffix!r}. Obsługuję: .jar, .mrpack, .hmod")


def main(argv: list[str] | None = None) -> int:
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8", errors="replace")
        except (AttributeError, ValueError):
            pass
    parser = argparse.ArgumentParser(
        prog="horizon_mods",
        description="Polski menedżer/konwerter modów dla Horizona (prototyp).")
    parser.add_argument("--version", action="version",
                        version=f"horizon_mods {TOOL_VERSION}")
    sub = parser.add_subparsers(dest="cmd", required=True)

    p = sub.add_parser("analizuj", aliases=["analyze"],
                       help="Raport zgodności dla .jar/.mrpack/.hmod")
    p.add_argument("plik")
    p.add_argument("--json", action="store_true", help="Wynik jako JSON")

    p = sub.add_parser("konwertuj", aliases=["convert"],
                       help="Konwertuj dane/assety z .jar do .hmod (z cache SHA-256)")
    p.add_argument("plik")
    p.add_argument("--out", default=".", help="Folder wynikowy (domyślnie .)")
    p.add_argument("--cache", default=None,
                   help="Folder cache konwersji (domyślnie: <out>/.horizon-cache)")
    p.add_argument("--force", action="store_true",
                   help="Konwertuj mimo werdyktu 'niepotrzebny' / pomiń cache")

    p = sub.add_parser("instaluj", aliases=["install"],
                       help="Zainstaluj .hmod do folderu instancji Horizona")
    p.add_argument("plik")
    p.add_argument("--instancja", required=True,
                   help="Folder gry instancji (ten z options.txt)")
    p.add_argument("--wylaczony", action="store_true",
                   help="Zainstaluj, ale zostaw wyłączony")
    p.add_argument("--allow-native", action="store_true",
                   help="Zezwól na mod natywny (kod Rust, bez piaskownicy)")

    p = sub.add_parser("wlacz", aliases=["enable"], help="Włącz mod po id")
    p.add_argument("mod_id")
    p.add_argument("--instancja", required=True)

    p = sub.add_parser("wylacz", aliases=["disable"], help="Wyłącz mod po id")
    p.add_argument("mod_id")
    p.add_argument("--instancja", required=True)

    p = sub.add_parser("lista", aliases=["list"], help="Lista modów w instancji")
    p.add_argument("--instancja", required=True)

    p = sub.add_parser("preset", help="Zastosuj preset LOD/zoom do instancji")
    p.add_argument("nazwa", choices=sorted(PRESETS))
    p.add_argument("--instancja", required=True)

    sub.add_parser("gui", help="Uruchom graficzny instalator (horizon-mody.exe)")

    args = parser.parse_args(argv)
    try:
        if args.cmd in ("analizuj", "analyze"):
            rep = analyze_any(Path(args.plik))
            if args.json:
                print(json.dumps(rep.to_dict(), ensure_ascii=False, indent=2))
            elif isinstance(rep, JarReport):
                print_jar_report(rep)
            elif isinstance(rep, MrpackReport):
                print_mrpack_report(rep)
            else:
                print_hmod_report(rep)
        elif args.cmd in ("konwertuj", "convert"):
            out = Path(args.out)
            cache = Path(args.cache) if args.cache else out / ".horizon-cache"
            result = convert_jar(Path(args.plik), out, cache, force=args.force)
            print_jar_report(result.report)
            print(f"Wynik: {result.hmod_path} "
                  f"({'cache' if result.from_cache else 'świeża konwersja'}; "
                  f"przeniesiono {result.included_files} plików, "
                  f"pominięto {result.skipped_files})")
            for n in result.notes:
                print(f"  ! {n}")
        elif args.cmd in ("instaluj", "install"):
            rep = install_hmod(Path(args.instancja), Path(args.plik),
                               enable=not args.wylaczony,
                               allow_native=args.allow_native)
            print_hmod_report(rep)
        elif args.cmd in ("wlacz", "enable"):
            set_mod_enabled(Path(args.instancja), args.mod_id, True)
            print(f"Włączono mod.{sanitize_mod_id(args.mod_id)}")
        elif args.cmd in ("wylacz", "disable"):
            set_mod_enabled(Path(args.instancja), args.mod_id, False)
            print(f"Wyłączono mod.{sanitize_mod_id(args.mod_id)}")
        elif args.cmd in ("lista", "list"):
            mods = list_installed(Path(args.instancja))
            if not mods:
                print("Brak modów .hmod w tej instancji.")
            for m in mods:
                print(f"{'[x]' if m['wlaczony'] else '[ ]'} {m['id']} "
                      f"({m['rodzaj']}, {m['folder']}/)")
        elif args.cmd == "gui":
            import os
            exe = Path(__file__).resolve().parent / "dist" / "horizon-mody.exe"
            if sys.platform.startswith("win") and exe.is_file():
                os.startfile(exe)  # type: ignore[attr-defined]
                print(f"Uruchomiono {exe}")
            else:
                print("Graficzny instalator to plik dist/horizon-mody.exe "
                      "(Windows x64). Zbuduj go skryptem "
                      "packaging/build-exe.sh albo "
                      "packaging/windows/build-windows.ps1.")
        elif args.cmd == "preset":
            record = apply_preset(Path(args.instancja), args.nazwa)
            print(json.dumps(record, ensure_ascii=False, indent=2))
            print("Zapisano lodDistance w horizon-graphics.txt i renderDistance "
                  "w options.txt (pozostałe ustawienia zachowane).")
    except ModToolError as e:
        print(f"Błąd: {e}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
