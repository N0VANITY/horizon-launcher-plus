#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Testy formularza/zapisu benchmarku FPS."""

import json
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))
import benchmark_log as bl  # noqa: E402


class BenchmarkLogTest(unittest.TestCase):
    def test_zapis_csv_json_i_podsumowanie(self):
        with tempfile.TemporaryDirectory() as td:
            d = Path(td)
            for config, fps, low in (("A", 240, 180), ("A", 250, 185),
                                     ("B", 238, 178), ("B", 242, 182)):
                bl.save_entry(d, bl.BenchmarkEntry(
                    konfiguracja=config, scena="wioska", fps_srednie=fps,
                    fps_1_low=low, wersja_horizona="nightly-test",
                    render_distance=12, lod_distance=256))
            bl.save_entry(d, bl.BenchmarkEntry(
                konfiguracja="A", scena="start", start_s=3.0,
                ladowanie_swiata_s=5.0))
            rows = bl.read_csv(d / "benchmark-wyniki.csv")
            self.assertEqual(len(rows), 5)
            entries = json.loads(
                (d / "benchmark-wyniki.json").read_text(encoding="utf-8"))
            self.assertEqual(len(entries), 5)
            summary = bl.summarize(rows)
            self.assertEqual(summary["mediany"]["A/wioska"]["fps_mediana"],
                             245)
            ratio = summary["stosunek_B_do_A"]["wioska"]["fps_B_do_A"]
            self.assertAlmostEqual(ratio, 240 / 245, places=3)
            text = bl.format_summary(summary)
            self.assertIn("Stosunek B/A", text)
            self.assertIn("0,97", text)

    def test_formularz_przecinek_i_walidacja(self):
        entry = bl.entry_from_form({
            "konfiguracja": "B", "scena": "las-gory",
            "fps_srednie": "199,5", "fps_1_low": "150",
            "powtorzenie": "2", "gpu": "Test GPU"})
        self.assertEqual(entry.fps_srednie, 199.5)
        self.assertEqual(entry.powtorzenie, 2)
        with self.assertRaises(bl.BenchmarkError):
            bl.entry_from_form({"konfiguracja": "X", "scena": "wioska",
                                "fps_srednie": "100"})
        with self.assertRaises(bl.BenchmarkError):
            bl.entry_from_form({"konfiguracja": "A", "scena": "wioska",
                                "fps_srednie": "abc"})
        with self.assertRaises(bl.BenchmarkError):
            bl.BenchmarkEntry(konfiguracja="A", scena="wioska",
                              fps_srednie=100, fps_1_low=120).validate()
        with self.assertRaises(bl.BenchmarkError):
            bl.BenchmarkEntry(konfiguracja="A", scena="wioska").validate()

    def test_cli_dodaj_i_podsumowanie(self):
        with tempfile.TemporaryDirectory() as td:
            rc = bl.main(["dodaj", "--folder", td, "--config", "A",
                          "--scena", "wioska", "--fps", "200",
                          "--fps-1-low", "150"])
            self.assertEqual(rc, 0)
            self.assertTrue((Path(td) / "benchmark-wyniki.csv").is_file())
            rc = bl.main(["podsumowanie",
                          str(Path(td) / "benchmark-wyniki.csv")])
            self.assertEqual(rc, 0)


if __name__ == "__main__":
    unittest.main()
