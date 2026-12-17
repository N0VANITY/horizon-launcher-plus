#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Formularz/skrypt zapisu wyników benchmarku FPS (zgodny z BENCHMARK.md).

Zapisuje pojedyncze przebiegi do CSV i JSON oraz liczy mediany i stosunek
B/A (Horizon + warstwa modów wobec czystego Horizona). Używane przez GUI
(zakładka/okno „Benchmark FPS") i z linii komend:

    python benchmark_log.py dodaj --config A --scena wioska --fps 240 \
        --fps-1-low 180 --start 3.1 --swiat 5.0 --wersja-horizona nightly-...
    python benchmark_log.py podsumowanie benchmark-wyniki.csv

Konfiguracje wg BENCHMARK.md: A czysty Horizon, B + warstwa modów,
C preset maksymalny (LOD 1024), D LOD wyłączony.
"""

from __future__ import annotations

import argparse
import csv
import datetime
import json
import statistics
import sys
from dataclasses import asdict, dataclass, field
from pathlib import Path

CONFIGS = {
    "A": "Czysty Horizon (baseline)",
    "B": "Horizon + warstwa modów",
    "C": "Horizon + preset maksymalny (LOD 1024)",
    "D": "Czysty Horizon, LOD wyłączony",
}
SCENES = ("wioska", "las-gory", "jaskinia", "start")

CSV_FIELDS = [
    "data", "konfiguracja", "scena", "powtorzenie", "fps_srednie",
    "fps_1_low", "fps_01_low", "start_s", "ladowanie_swiata_s", "ram_gb",
    "wersja_horizona", "cpu", "gpu", "ram_calkowity_gb", "rozdzielczosc",
    "render_distance", "lod_distance", "mody", "uwagi",
]


class BenchmarkError(Exception):
    """Błąd walidacji wpisu (komunikat po polsku)."""


@dataclass
class BenchmarkEntry:
    konfiguracja: str                       # A | B | C | D
    scena: str                              # wioska | las-gory | jaskinia | start
    fps_srednie: float | None = None
    fps_1_low: float | None = None
    fps_01_low: float | None = None
    start_s: float | None = None
    ladowanie_swiata_s: float | None = None
    ram_gb: float | None = None
    powtorzenie: int = 1
    wersja_horizona: str = ""
    cpu: str = ""
    gpu: str = ""
    ram_calkowity_gb: float | None = None
    rozdzielczosc: str = ""
    render_distance: int | None = None
    lod_distance: int | None = None
    mody: str = ""
    uwagi: str = ""
    data: str = field(default_factory=lambda: datetime.datetime.now()
                      .isoformat(timespec="seconds"))

    def validate(self) -> None:
        if self.konfiguracja not in CONFIGS:
            raise BenchmarkError(
                f"Konfiguracja musi być jedną z: {', '.join(CONFIGS)} "
                f"(otrzymano {self.konfiguracja!r}).")
        if not self.scena.strip():
            raise BenchmarkError("Podaj nazwę sceny (np. wioska).")
        if self.powtorzenie < 1:
            raise BenchmarkError("Numer powtórzenia musi być >= 1.")
        for name in ("fps_srednie", "fps_1_low", "fps_01_low", "start_s",
                     "ladowanie_swiata_s", "ram_gb", "ram_calkowity_gb"):
            value = getattr(self, name)
            if value is not None and value < 0:
                raise BenchmarkError(f"Wartość {name} nie może być ujemna.")
        if self.fps_srednie is not None and self.fps_srednie == 0:
            raise BenchmarkError("FPS średnie musi być większe od 0.")
        if (self.fps_1_low is not None and self.fps_srednie is not None
                and self.fps_1_low > self.fps_srednie):
            raise BenchmarkError(
                "1% low nie może być wyższe od FPS średniego — sprawdź liczby.")
        if self.scena != "start" and self.fps_srednie is None:
            raise BenchmarkError(
                "Dla sceny innej niż „start” podaj FPS średnie.")
        if self.scena == "start" and self.start_s is None \
                and self.ladowanie_swiata_s is None:
            raise BenchmarkError(
                "Dla sceny „start” podaj czas startu albo ładowania świata.")

    def to_row(self) -> dict:
        row = asdict(self)
        return {name: ("" if row.get(name) is None else row.get(name))
                for name in CSV_FIELDS}


def append_csv(path: Path, entry: BenchmarkEntry) -> None:
    entry.validate()
    path.parent.mkdir(parents=True, exist_ok=True)
    new_file = not path.is_file() or path.stat().st_size == 0
    with open(path, "a", newline="", encoding="utf-8-sig") as f:
        writer = csv.DictWriter(f, fieldnames=CSV_FIELDS, delimiter=";")
        if new_file:
            writer.writeheader()
        writer.writerow(entry.to_row())


def append_json(path: Path, entry: BenchmarkEntry) -> None:
    entry.validate()
    path.parent.mkdir(parents=True, exist_ok=True)
    entries: list = []
    if path.is_file() and path.stat().st_size > 0:
        try:
            entries = json.loads(path.read_text(encoding="utf-8"))
            if not isinstance(entries, list):
                entries = []
        except json.JSONDecodeError:
            raise BenchmarkError(
                f"Plik {path} istnieje, ale nie jest poprawnym JSON-em — "
                "nie nadpisuję go. Zmień nazwę albo wybierz inny plik.")
    entries.append(asdict(entry))
    path.write_text(json.dumps(entries, ensure_ascii=False, indent=2),
                    encoding="utf-8")


def save_entry(base_dir: Path, entry: BenchmarkEntry) -> tuple[Path, Path]:
    """Zapisuje wpis do benchmark-wyniki.csv i .json w podanym folderze."""
    csv_path = base_dir / "benchmark-wyniki.csv"
    json_path = base_dir / "benchmark-wyniki.json"
    append_csv(csv_path, entry)
    append_json(json_path, entry)
    return csv_path, json_path


def read_csv(path: Path) -> list[dict]:
    if not path.is_file():
        raise BenchmarkError(f"Nie ma pliku wyników: {path}")
    with open(path, newline="", encoding="utf-8-sig") as f:
        return list(csv.DictReader(f, delimiter=";"))


def _float_or_none(value) -> float | None:
    try:
        return float(str(value).replace(",", ".")) if value not in ("", None) \
            else None
    except ValueError:
        return None


def summarize(rows: list[dict]) -> dict:
    """Mediany FPS per konfiguracja/scena + stosunek B/A (kryteria BENCHMARK.md)."""
    groups: dict[tuple[str, str], dict[str, list[float]]] = {}
    for row in rows:
        key = (row.get("konfiguracja", ""), row.get("scena", ""))
        bucket = groups.setdefault(
            key, {"fps": [], "low1": [], "start": [], "swiat": []})
        for field_name, column in (("fps", "fps_srednie"),
                                   ("low1", "fps_1_low"),
                                   ("start", "start_s"),
                                   ("swiat", "ladowanie_swiata_s")):
            value = _float_or_none(row.get(column))
            if value is not None:
                bucket[field_name].append(value)

    medians: dict[str, dict] = {}
    for (config, scene), bucket in sorted(groups.items()):
        medians[f"{config}/{scene}"] = {
            "przebiegow": max(len(v) for v in bucket.values()),
            "fps_mediana": statistics.median(bucket["fps"])
            if bucket["fps"] else None,
            "fps_1_low_mediana": statistics.median(bucket["low1"])
            if bucket["low1"] else None,
            "start_mediana_s": statistics.median(bucket["start"])
            if bucket["start"] else None,
            "swiat_mediana_s": statistics.median(bucket["swiat"])
            if bucket["swiat"] else None,
        }

    ratios: dict[str, dict] = {}
    scenes = sorted({scene for _, scene in groups})
    for scene in scenes:
        a = medians.get(f"A/{scene}", {})
        b = medians.get(f"B/{scene}", {})
        if a.get("fps_mediana") and b.get("fps_mediana"):
            ratios[scene] = {
                "fps_B_do_A": b["fps_mediana"] / a["fps_mediana"],
                "fps_1_low_B_do_A": (
                    b["fps_1_low_mediana"] / a["fps_1_low_mediana"]
                    if a.get("fps_1_low_mediana")
                    and b.get("fps_1_low_mediana") else None),
            }
    return {"mediany": medians, "stosunek_B_do_A": ratios}


def format_summary(summary: dict) -> str:
    lines = ["Mediany z przebiegów benchmarku:"]
    for key, m in summary["mediany"].items():
        parts = [f"{key}: przebiegów={m['przebiegow']}"]
        if m["fps_mediana"] is not None:
            parts.append(f"FPS={m['fps_mediana']:.1f}")
        if m["fps_1_low_mediana"] is not None:
            parts.append(f"1% low={m['fps_1_low_mediana']:.1f}")
        if m["start_mediana_s"] is not None:
            parts.append(f"start={m['start_mediana_s']:.2f} s")
        if m["swiat_mediana_s"] is not None:
            parts.append(f"świat={m['swiat_mediana_s']:.2f} s")
        lines.append("  " + ", ".join(parts))
    if summary["stosunek_B_do_A"]:
        lines.append("Stosunek B/A (warstwa modów / czysty Horizon; "
                     "kryterium z BENCHMARK.md: FPS >= 0,97, 1% low >= 0,95):")
        for scene, r in summary["stosunek_B_do_A"].items():
            line = f"  {scene}: FPS x{r['fps_B_do_A']:.3f}"
            if r["fps_1_low_B_do_A"] is not None:
                line += f", 1% low x{r['fps_1_low_B_do_A']:.3f}"
            lines.append(line)
    else:
        lines.append("Brak par A i B dla tej samej sceny — nie da się jeszcze "
                     "ocenić parytetu FPS.")
    return "\n".join(lines)


def _parse_number(text: str | None, label: str) -> float | None:
    if text is None or text.strip() == "":
        return None
    try:
        return float(text.strip().replace(",", "."))
    except ValueError:
        raise BenchmarkError(f"„{label}” musi być liczbą (otrzymano {text!r}).")


def entry_from_form(form: dict[str, str]) -> BenchmarkEntry:
    """Buduje wpis z pól formularza GUI (wartości tekstowe, przecinek OK)."""
    def num(key, label):
        return _parse_number(form.get(key), label)

    def integer(key, label):
        value = num(key, label)
        return int(value) if value is not None else None

    entry = BenchmarkEntry(
        konfiguracja=(form.get("konfiguracja") or "A").strip().upper()[:1],
        scena=(form.get("scena") or "").strip(),
        fps_srednie=num("fps_srednie", "FPS średnie"),
        fps_1_low=num("fps_1_low", "FPS 1% low"),
        fps_01_low=num("fps_01_low", "FPS 0,1% low"),
        start_s=num("start_s", "Czas startu (s)"),
        ladowanie_swiata_s=num("ladowanie_swiata_s", "Ładowanie świata (s)"),
        ram_gb=num("ram_gb", "RAM gry (GB)"),
        powtorzenie=integer("powtorzenie", "Powtórzenie") or 1,
        wersja_horizona=(form.get("wersja_horizona") or "").strip(),
        cpu=(form.get("cpu") or "").strip(),
        gpu=(form.get("gpu") or "").strip(),
        ram_calkowity_gb=num("ram_calkowity_gb", "RAM komputera (GB)"),
        rozdzielczosc=(form.get("rozdzielczosc") or "").strip(),
        render_distance=integer("render_distance", "Render distance"),
        lod_distance=integer("lod_distance", "LOD distance"),
        mody=(form.get("mody") or "").strip(),
        uwagi=(form.get("uwagi") or "").strip(),
    )
    entry.validate()
    return entry


def main(argv: list[str] | None = None) -> int:
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(encoding="utf-8", errors="replace")
        except (AttributeError, ValueError):
            pass
    parser = argparse.ArgumentParser(
        prog="benchmark_log",
        description="Zapis wyników benchmarku FPS (BENCHMARK.md).")
    sub = parser.add_subparsers(dest="cmd", required=True)
    p = sub.add_parser("dodaj", help="Dodaj jeden przebieg do CSV+JSON")
    p.add_argument("--folder", default=".", help="Folder wyników")
    p.add_argument("--config", required=True, choices=sorted(CONFIGS))
    p.add_argument("--scena", required=True)
    p.add_argument("--powtorzenie", type=int, default=1)
    p.add_argument("--fps", type=float)
    p.add_argument("--fps-1-low", type=float)
    p.add_argument("--fps-01-low", type=float)
    p.add_argument("--start", type=float)
    p.add_argument("--swiat", type=float)
    p.add_argument("--ram-gb", type=float)
    p.add_argument("--wersja-horizona", default="")
    p.add_argument("--cpu", default="")
    p.add_argument("--gpu", default="")
    p.add_argument("--rozdzielczosc", default="")
    p.add_argument("--render-distance", type=int)
    p.add_argument("--lod-distance", type=int)
    p.add_argument("--mody", default="")
    p.add_argument("--uwagi", default="")
    p = sub.add_parser("podsumowanie", help="Mediany i stosunek B/A z CSV")
    p.add_argument("plik", nargs="?", default="benchmark-wyniki.csv")

    args = parser.parse_args(argv)
    try:
        if args.cmd == "dodaj":
            entry = BenchmarkEntry(
                konfiguracja=args.config, scena=args.scena,
                fps_srednie=args.fps, fps_1_low=args.fps_1_low,
                fps_01_low=args.fps_01_low, start_s=args.start,
                ladowanie_swiata_s=args.swiat, ram_gb=args.ram_gb,
                powtorzenie=args.powtorzenie,
                wersja_horizona=args.wersja_horizona, cpu=args.cpu,
                gpu=args.gpu, rozdzielczosc=args.rozdzielczosc,
                render_distance=args.render_distance,
                lod_distance=args.lod_distance, mody=args.mody,
                uwagi=args.uwagi)
            csv_path, json_path = save_entry(Path(args.folder), entry)
            print(f"Zapisano przebieg {entry.konfiguracja}/{entry.scena} "
                  f"do {csv_path} i {json_path}")
        else:
            print(format_summary(summarize(read_csv(Path(args.plik)))))
    except BenchmarkError as e:
        print(f"Błąd: {e}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
