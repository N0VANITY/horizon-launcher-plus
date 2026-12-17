#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Testy horizon_mods.py na syntetycznych fixture'ach.

Żadnych assetów Mojanga ani cudzych modów: wszystkie archiwa budujemy
w locie z wymyślonych danych. Uruchomienie:
    python3 -m unittest discover -s tests -v
"""

import json
import subprocess
import sys
import tempfile
import unittest
import zipfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))
import horizon_mods as hm  # noqa: E402


def make_zip(path: Path, files: dict[str, bytes | str]) -> Path:
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as zf:
        for name, data in files.items():
            zf.writestr(name, data)
    return path


def fabric_meta(mod_id="testmod", entrypoints=None, mixins=None):
    meta = {
        "schemaVersion": 1, "id": mod_id, "version": "1.3.0",
        "name": "Test Mod", "description": "Syntetyczny mod testowy",
        "authors": ["Tester"], "license": "MIT",
    }
    if entrypoints:
        meta["entrypoints"] = entrypoints
    if mixins:
        meta["mixins"] = mixins
    return json.dumps(meta)


CONTENT_FILES = {
    "assets/testmod/models/block/test_block.json": '{"parent":"minecraft:block/cube_all"}',
    "assets/testmod/textures/block/test_block.png": b"\x89PNG\r\n\x1a\nFAKE",
    "assets/testmod/lang/pl_pl.json": '{"block.testmod.test_block":"Testowy blok"}',
    "data/testmod/recipes/test_block.json": '{"type":"minecraft:crafting_shaped"}',
    "data/testmod/loot_tables/blocks/test_block.json": '{"type":"minecraft:block"}',
}


class JarAnalysisTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = Path(self.tmp.name)

    def tearDown(self):
        self.tmp.cleanup()

    def test_content_only_jar_dziala(self):
        jar = make_zip(self.dir / "testmod.jar",
                       {"fabric.mod.json": fabric_meta(), **CONTENT_FILES})
        rep = hm.analyze_jar(jar)
        self.assertEqual(rep.verdict, "dziala")
        self.assertEqual(rep.mod_id, "testmod")
        self.assertEqual(rep.content_files, len(CONTENT_FILES))
        self.assertEqual(rep.code_files, 0)
        self.assertIn("recipes", rep.data_categories)

    def test_code_and_content_czesciowo(self):
        jar = make_zip(self.dir / "testmod.jar", {
            "fabric.mod.json": fabric_meta(
                entrypoints={"main": ["com.example.TestMod"]},
                mixins=["testmod.mixins.json"]),
            "testmod.mixins.json": '{"package":"com.example.mixin"}',
            "com/example/TestMod.class": b"\xca\xfe\xba\xbeFAKE",
            **CONTENT_FILES,
        })
        rep = hm.analyze_jar(jar)
        self.assertEqual(rep.verdict, "czesciowo")
        self.assertEqual(rep.code_files, 1)
        self.assertTrue(rep.mixin_configs)

    def test_code_only_wymaga_portu(self):
        jar = make_zip(self.dir / "codeonly.jar", {
            "fabric.mod.json": fabric_meta(
                mod_id="codeonly", entrypoints={"main": ["com.example.Main"]}),
            "com/example/Main.class": b"\xca\xfe\xba\xbeFAKE",
        })
        rep = hm.analyze_jar(jar)
        self.assertEqual(rep.verdict, "wymaga_portu")

    def test_perf_mod_niepotrzebny(self):
        jar = make_zip(self.dir / "sodium-fabric-0.6.0.jar", {
            "fabric.mod.json": fabric_meta(mod_id="sodium"),
            "net/caffeinemc/Sodium.class": b"\xca\xfe\xba\xbeFAKE",
        })
        rep = hm.analyze_jar(jar)
        self.assertEqual(rep.verdict, "niepotrzebny")

    def test_library_niepotrzebna(self):
        jar = make_zip(self.dir / "fabric-api.jar", {
            "fabric.mod.json": fabric_meta(mod_id="fabric-api"),
            "net/fabricmc/Fabric.class": b"\xca\xfe\xba\xbeFAKE",
        })
        self.assertEqual(hm.analyze_jar(jar).verdict, "niepotrzebny")

    def test_forge_toml(self):
        jar = make_zip(self.dir / "forgemod.jar", {
            "META-INF/mods.toml": (
                'modLoader="javafml"\nlicense="MIT"\n[[mods]]\n'
                'modId="forgemod"\nversion="2.0"\ndisplayName="Forge Mod"\n'),
            "data/forgemod/recipes/x.json": "{}",
            "com/example/F.class": b"\xca\xfe\xba\xbeFAKE",
        })
        rep = hm.analyze_jar(jar)
        self.assertEqual(rep.loader, "forge")
        self.assertEqual(rep.mod_id, "forgemod")
        self.assertEqual(rep.verdict, "czesciowo")


class SecurityTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = Path(self.tmp.name)

    def tearDown(self):
        self.tmp.cleanup()

    def test_path_traversal_odrzucony_i_konwersja_wstrzymana(self):
        jar = make_zip(self.dir / "evil.jar", {
            "fabric.mod.json": fabric_meta(mod_id="evil"),
            "../evil.txt": "x",
            **CONTENT_FILES,
        })
        rep = hm.analyze_jar(jar)
        self.assertEqual(rep.verdict, "odrzucony")
        self.assertTrue(rep.security_errors)
        with self.assertRaises(hm.ModToolError):
            hm.convert_jar(jar, self.dir / "out")

    def test_absolute_path_odrzucony(self):
        jar = make_zip(self.dir / "evil2.jar", {"/etc/passwd": "x"})
        self.assertEqual(hm.analyze_jar(jar).verdict, "odrzucony")

    def test_symlink_odrzucony(self):
        jar_path = self.dir / "link.jar"
        with zipfile.ZipFile(jar_path, "w") as zf:
            zi = zipfile.ZipInfo("assets/testmod/link.png")
            zi.external_attr = 0o120777 << 16
            zi.create_system = 3
            zf.writestr(zi, "/etc/passwd")
            zf.writestr("fabric.mod.json", fabric_meta())
        self.assertEqual(hm.analyze_jar(jar_path).verdict, "odrzucony")

    def test_zip_bomba_ratio(self):
        jar = make_zip(self.dir / "bomb.jar", {
            "fabric.mod.json": fabric_meta(mod_id="bomb"),
            "data/bomb/big.json": b"0" * (5 * 1024 * 1024),  # świetnie się kompresuje
        })
        limits = hm.Limits(max_compression_ratio=50.0)
        rep = hm.analyze_jar(jar, limits)
        self.assertEqual(rep.verdict, "odrzucony")

    def test_limit_rozmiaru(self):
        jar = make_zip(self.dir / "big.jar", {
            "fabric.mod.json": fabric_meta(mod_id="big"),
            "data/big/x.json": b"x" * 10000,
        })
        limits = hm.Limits(max_total_uncompressed=1000)
        self.assertEqual(hm.analyze_jar(jar, limits).verdict, "odrzucony")

    def test_executable_ostrzezenie(self):
        jar = make_zip(self.dir / "exe.jar", {
            "fabric.mod.json": fabric_meta(mod_id="exe"),
            "native/helper.exe": b"MZFAKE",
            **CONTENT_FILES,
        })
        rep = hm.analyze_jar(jar)
        self.assertTrue(any("helper.exe" in w for w in rep.warnings))


class ConvertTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = Path(self.tmp.name)
        self.jar = make_zip(self.dir / "testmod.jar", {
            "fabric.mod.json": fabric_meta(
                entrypoints={"main": ["com.example.TestMod"]}),
            "com/example/TestMod.class": b"\xca\xfe\xba\xbeFAKE",
            **CONTENT_FILES,
        })

    def tearDown(self):
        self.tmp.cleanup()

    def test_konwersja_tylko_content(self):
        result = hm.convert_jar(self.jar, self.dir / "out",
                                self.dir / "cache")
        self.assertFalse(result.from_cache)
        with zipfile.ZipFile(result.hmod_path) as zf:
            names = zf.namelist()
            manifest = zf.read("horizon-mod.toml").decode()
        self.assertIn("horizon-mod.toml", names)
        self.assertIn("assets/testmod/lang/pl_pl.json", names)
        self.assertIn("data/testmod/recipes/test_block.json", names)
        self.assertFalse(any(n.endswith(".class") for n in names))
        self.assertFalse(any(n == "fabric.mod.json" for n in names))
        self.assertIn('id = "testmod"', manifest)
        self.assertIn('api = "0.2"', manifest)
        # Wynik jest poprawnym .hmod content.
        rep = hm.analyze_hmod(Path(result.hmod_path))
        self.assertEqual(rep.kind, "content")
        self.assertEqual(rep.verdict, "zgodny")

    def test_cache_po_sha256(self):
        first = hm.convert_jar(self.jar, self.dir / "out", self.dir / "cache")
        second = hm.convert_jar(self.jar, self.dir / "out2", self.dir / "cache")
        self.assertTrue(second.from_cache)
        self.assertEqual(Path(first.hmod_path).read_bytes(),
                         Path(second.hmod_path).read_bytes())
        # Zmieniony plik źródłowy = inny hash = świeża konwersja.
        make_zip(self.jar, {"fabric.mod.json": fabric_meta(),
                            "data/testmod/recipes/inny.json": "{}"})
        third = hm.convert_jar(self.jar, self.dir / "out3", self.dir / "cache")
        self.assertFalse(third.from_cache)

    def test_deterministyczny_wynik(self):
        a = hm.convert_jar(self.jar, self.dir / "a", None)
        b = hm.convert_jar(self.jar, self.dir / "b", None)
        self.assertEqual(Path(a.hmod_path).read_bytes(),
                         Path(b.hmod_path).read_bytes())

    def test_konwersja_bez_contentu_odrzucona(self):
        jar = make_zip(self.dir / "code.jar", {
            "fabric.mod.json": fabric_meta(
                mod_id="code", entrypoints={"main": ["x.Y"]}),
            "x/Y.class": b"\xca\xfe\xba\xbe",
        })
        with self.assertRaises(hm.ModToolError):
            hm.convert_jar(jar, self.dir / "out")

    def test_perf_mod_konwersja_wymaga_force(self):
        jar = make_zip(self.dir / "sodium.jar", {
            "fabric.mod.json": fabric_meta(mod_id="sodium"),
            "assets/sodium/lang/en_us.json": "{}",
        })
        with self.assertRaises(hm.ModToolError):
            hm.convert_jar(jar, self.dir / "out")
        result = hm.convert_jar(jar, self.dir / "out", force=True)
        self.assertTrue(Path(result.hmod_path).is_file())


class MrpackTest(unittest.TestCase):
    def test_analiza_mrpack(self):
        with tempfile.TemporaryDirectory() as td:
            d = Path(td)
            index = {
                "formatVersion": 1, "game": "minecraft", "versionId": "1.0",
                "name": "Test Pack",
                "dependencies": {"minecraft": "26.3", "fabric-loader": "0.16.0"},
                "files": [
                    {"path": "mods/sodium-fabric-0.6.jar", "hashes": {},
                     "downloads": ["https://example.invalid/sodium.jar"]},
                    {"path": "mods/fabric-api-0.100.jar", "hashes": {},
                     "downloads": ["https://example.invalid/api.jar"]},
                    {"path": "mods/jakis-mod-1.0.jar", "hashes": {},
                     "downloads": ["https://example.invalid/mod.jar"]},
                    {"path": "resourcepacks/ladne.zip", "hashes": {},
                     "downloads": ["https://example.invalid/rp.zip"]},
                ],
            }
            pack = make_zip(d / "pack.mrpack", {
                "modrinth.index.json": json.dumps(index),
                "overrides/config/test.toml": "x=1",
            })
            rep = hm.analyze_mrpack(pack)
            self.assertEqual(rep.name, "Test Pack")
            self.assertEqual(rep.minecraft, "26.3")
            self.assertEqual(rep.files_total, 4)
            self.assertEqual(rep.overrides_files, 1)
            cats = " | ".join(rep.by_category)
            self.assertIn("niepotrzebne", cats)
            self.assertIn("resourcepacki", cats)


class HmodInstallTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = Path(self.tmp.name)
        self.instance = self.dir / "instance"
        self.instance.mkdir()
        (self.instance / "options.txt").write_text("renderDistance:12\n",
                                                   encoding="utf-8")

    def tearDown(self):
        self.tmp.cleanup()

    def _content_hmod(self, mod_id="greeter"):
        return make_zip(self.dir / f"{mod_id}.hmod", {
            "horizon-mod.toml": (
                f'id = "{mod_id}"\nname = "Greeter"\nversion = "0.1.0"\n'
                'api = "0.2"\nside = "both"\ncapabilities = ["registries"]\n'),
            f"data/{mod_id}/recipes/x.json": "{}",
        })

    def _native_hmod(self):
        return make_zip(self.dir / "natywny.hmod", {
            "horizon-mod.toml": (
                'id = "natywny"\nname = "Natywny"\nversion = "0.1.0"\n'
                'api = "0.2"\n[native]\nminecraft = "26.3"\n'),
            "Cargo.toml": '[package]\nname="natywny"\nversion="0.1.0"\n',
            "src/lib.rs": "// test\n",
        })

    def test_instalacja_i_wlaczanie(self):
        hmod = self._content_hmod()
        rep = hm.install_hmod(self.instance, hmod)
        self.assertEqual(rep.kind, "content")
        self.assertTrue((self.instance / "horizon-mods" / "greeter.hmod").is_file())
        mods_txt = (self.instance / "horizon-mods.txt").read_text(encoding="utf-8")
        self.assertIn("mod.greeter:true", mods_txt)
        hm.set_mod_enabled(self.instance, "greeter", False)
        self.assertIn("mod.greeter:false",
                      (self.instance / "horizon-mods.txt").read_text(encoding="utf-8"))
        listed = hm.list_installed(self.instance)
        self.assertEqual(len(listed), 1)
        self.assertFalse(listed[0]["wlaczony"])

    def test_native_wymaga_zgody(self):
        hmod = self._native_hmod()
        rep = hm.analyze_hmod(hmod)
        self.assertEqual(rep.kind, "native")
        self.assertTrue(any("NATYWNY" in w for w in rep.warnings))
        with self.assertRaises(hm.ModToolError):
            hm.install_hmod(self.instance, hmod)
        hm.install_hmod(self.instance, hmod, allow_native=True)
        self.assertTrue(
            (self.instance / "horizon-native-mods" / "natywny.hmod").is_file())

    def test_mods_txt_zachowuje_inne_linie(self):
        (self.instance / "horizon-mods.txt").write_text(
            "# komentarz\nmod.inny:true\n", encoding="utf-8")
        hm.set_mod_enabled(self.instance, "greeter", True)
        text = (self.instance / "horizon-mods.txt").read_text(encoding="utf-8")
        self.assertIn("# komentarz", text)
        self.assertIn("mod.inny:true", text)
        self.assertIn("mod.greeter:true", text)


class PresetTest(unittest.TestCase):
    def test_preset_zbalansowany(self):
        with tempfile.TemporaryDirectory() as td:
            inst = Path(td)
            (inst / "options.txt").write_text(
                "renderDistance:8\nfov:0.5\n", encoding="utf-8")
            (inst / "horizon-graphics.txt").write_text(
                "lodDistance:0\ngpuCulling:auto\n", encoding="utf-8")
            record = hm.apply_preset(inst, "zbalansowany")
            self.assertEqual(record["lod_distance_chunki"], 256)
            self.assertTrue(record["zoom_bez_limitu"])
            graphics = (inst / "horizon-graphics.txt").read_text(encoding="utf-8")
            options = (inst / "options.txt").read_text(encoding="utf-8")
            self.assertIn("lodDistance:256", graphics)
            self.assertIn("gpuCulling:auto", graphics)   # zachowane
            self.assertIn("renderDistance:12", options)
            self.assertIn("fov:0.5", options)            # zachowane
            self.assertTrue((inst / "horizon-preset.json").is_file())

    def test_preset_maksymalny(self):
        with tempfile.TemporaryDirectory() as td:
            record = hm.apply_preset(Path(td), "maksymalny")
            self.assertEqual(record["lod_distance_chunki"], 1024)
            self.assertTrue(record["zoom_bez_limitu"])


class CliTest(unittest.TestCase):
    def test_cli_analizuj_i_konwertuj(self):
        with tempfile.TemporaryDirectory() as td:
            d = Path(td)
            jar = make_zip(d / "testmod.jar",
                           {"fabric.mod.json": fabric_meta(), **CONTENT_FILES})
            script = Path(hm.__file__)
            out = subprocess.run(
                [sys.executable, str(script), "analizuj", str(jar)],
                capture_output=True, text=True, encoding="utf-8")
            self.assertEqual(out.returncode, 0, out.stderr)
            self.assertIn("DZIAŁA", out.stdout)
            out = subprocess.run(
                [sys.executable, str(script), "konwertuj", str(jar),
                 "--out", str(d / "out")],
                capture_output=True, text=True, encoding="utf-8")
            self.assertEqual(out.returncode, 0, out.stderr)
            self.assertTrue((d / "out" / "testmod.hmod").is_file())


class HmodFormatRulesTest(unittest.TestCase):
    """Reguły pakietu .hmod z dokumentacji Horizona (manifest reference)."""

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = Path(self.tmp.name)

    def tearDown(self):
        self.tmp.cleanup()

    def test_backslash_i_duplikat_odrzucone(self):
        jar = self.dir / "bs.jar"
        with zipfile.ZipFile(jar, "w") as zf:
            zf.writestr("fabric.mod.json", fabric_meta(mod_id="bs"))
            # ZipInfo normalizuje backslashe na Windows, więc ustawiamy
            # surową nazwę wpisu dopiero po utworzeniu obiektu.
            entry = zipfile.ZipInfo("assets/bs/lang/pl_pl.json")
            entry.filename = "assets\\bs\\lang\\pl_pl.json"
            zf.writestr(entry, "{}")
        self.assertEqual(hm.analyze_jar(jar).verdict, "odrzucony")
        dup = self.dir / "dup.jar"
        with zipfile.ZipFile(dup, "w") as zf:
            zf.writestr("fabric.mod.json", fabric_meta(mod_id="dup"))
            zf.writestr("data/dup/recipes/x.json", "{}")
            zf.writestr("data/dup/recipes/x.json", "{}")
        self.assertEqual(hm.analyze_jar(dup).verdict, "odrzucony")

    def test_exe_w_tresci_pominiety_przy_konwersji(self):
        jar = make_zip(self.dir / "testmod.jar", {
            "fabric.mod.json": fabric_meta(),
            "assets/testmod/helper.exe": b"MZFAKE",
            **CONTENT_FILES,
        })
        result = hm.convert_jar(jar, self.dir / "out")
        with zipfile.ZipFile(result.hmod_path) as zf:
            self.assertFalse(any(n.endswith(".exe") for n in zf.namelist()))
        self.assertTrue(any("helper.exe" in n for n in result.notes))

    def test_dodatkowe_namespacey_w_manifescie(self):
        jar = make_zip(self.dir / "testmod.jar", {
            "fabric.mod.json": fabric_meta(),
            "assets/testmod/lang/pl_pl.json": "{}",
            "data/inny_mod/recipes/x.json": "{}",
            "assets/minecraft/models/block/stone.json": "{}",
        })
        result = hm.convert_jar(jar, self.dir / "out")
        with zipfile.ZipFile(result.hmod_path) as zf:
            manifest = zf.read("horizon-mod.toml").decode()
        self.assertIn('namespaces = ["inny_mod", "minecraft"]', manifest)

    def test_sanityzacja_wersji(self):
        self.assertEqual(hm.sanitize_version("1.2"), "1.2.0")
        self.assertEqual(hm.sanitize_version("2.0.1-beta"), "2.0.1")
        self.assertEqual(hm.sanitize_version("${file.jarVersion}"), "0.1.0")
        self.assertEqual(hm.sanitize_version(None), "0.1.0")


if __name__ == "__main__":
    unittest.main()


class ExtraSecurityRulesTest(unittest.TestCase):
    def test_nazwy_windows_i_casefold(self):
        with tempfile.TemporaryDirectory() as td:
            d = Path(td)
            for i, bad in enumerate(["data/x/CON.txt", "data/x/plik. /x.json",
                                     "data/x/a:b.json"]):
                jar = make_zip(d / f"bad{i}.jar", {
                    "fabric.mod.json": fabric_meta(mod_id="bad"), bad: "{}"})
                self.assertEqual(hm.analyze_jar(jar).verdict, "odrzucony", bad)
            jar = make_zip(d / "case.jar", {
                "fabric.mod.json": fabric_meta(mod_id="case"),
                "data/case/recipes/X.json": "{}",
                "data/case/recipes/x.json": "{}",
            })
            self.assertEqual(hm.analyze_jar(jar).verdict, "odrzucony")


class BuiltinZoomTest(unittest.TestCase):
    def test_scroll_bez_limitu_kazdy_krok_przybliza(self):
        import math
        log_z = math.log(hm.BUILTIN_ZOOM_START)
        for _ in range(10000):
            nxt = hm.zoom_log_after_scroll(log_z, 1)
            self.assertGreater(nxt, log_z)
            self.assertTrue(math.isfinite(nxt))
            log_z = nxt
        self.assertGreater(log_z, math.log(1_000_000))
        factor = hm.zoom_factor_from_log(log_z)
        self.assertTrue(math.isfinite(factor) and factor > 1_000_000)
        for _ in range(10000):
            nxt = hm.zoom_log_after_scroll(log_z, -1)
            self.assertLess(nxt, log_z)
            log_z = nxt
        self.assertAlmostEqual(log_z, math.log(hm.BUILTIN_ZOOM_START), places=9)
        self.assertEqual(hm.zoom_factor_after_scroll(hm.BUILTIN_ZOOM_MIN, -100),
                         hm.BUILTIN_ZOOM_MIN)
        # Opcjonalny limit tylko po świadomym wyborze.
        self.assertEqual(hm.zoom_log_after_scroll(math.log(4), 10000, 50),
                         math.log(50))
        self.assertEqual(hm.zoom_log_after_scroll(math.log(4), 10000, 1000),
                         math.log(1000))

    def test_pakiet_i_instalacja_idempotentna(self):
        pkg = hm.builtin_zoom_package()
        self.assertEqual(pkg, hm.builtin_zoom_package())
        with zipfile.ZipFile(__import__("io").BytesIO(pkg)) as zf:
            names = zf.namelist()
            src = zf.read("src/lib.rs").decode()
        self.assertIn("horizon-mod.toml", names)
        self.assertIn("src/lib.rs", names)
        self.assertIn("key.keyboard.c", src)
        self.assertIn("pub const MAX: f64 = 0.0;", src)
        self.assertNotIn("MAX_SAFETY", src)
        with tempfile.TemporaryDirectory() as td:
            inst = Path(td)
            st = hm.install_builtin_zoom(inst)
            self.assertTrue(st["installed"] and st["enabled"] and st["up_to_date"])
            self.assertIn("mod.horizon_plus_zoom:true",
                          (inst / "horizon-mods.txt").read_text(encoding="utf-8"))
            self.assertEqual(hm.install_builtin_zoom(inst), st)

    def test_nie_nadpisuje_cudzego_pliku(self):
        with tempfile.TemporaryDirectory() as td:
            inst = Path(td)
            dest = inst / "horizon-native-mods" / "horizon_plus_zoom.hmod"
            dest.parent.mkdir(parents=True)
            dest.write_bytes(b"cudzy mod")
            with self.assertRaises(hm.ModToolError):
                hm.install_builtin_zoom(inst)
            self.assertEqual(dest.read_bytes(), b"cudzy mod")


class BuiltinZoomUsesRegressionTest(unittest.TestCase):
    """Regresja 1.2.2: brak uses.json = Horizon pomija zoom
    („doesn't say what it uses”)."""

    def test_pakiet_ma_uses_json_zgodny_z_pinem(self):
        pkg = hm.builtin_zoom_package()
        with zipfile.ZipFile(__import__("io").BytesIO(pkg)) as zf:
            names = zf.namelist()
            manifest = zf.read("horizon-mod.toml").decode()
            uses = zf.read("uses.json").decode()
        self.assertIn("uses.json", names)
        pin = next(line.split('"')[1] for line in manifest.splitlines()
                   if line.strip().startswith("horizon = "))
        self.assertEqual(len(pin), 40)
        self.assertIn(pin, uses)
        self.assertIn('"schema"', uses)
        self.assertIn('"entries"', uses)
        self.assertIn(f'version = "{hm.BUILTIN_ZOOM_VERSION}"', manifest)

    def test_migracja_starej_paczki_bez_uses(self):
        with tempfile.TemporaryDirectory() as td:
            inst = Path(td)
            dest = inst / "horizon-native-mods" / "horizon_plus_zoom.hmod"
            dest.parent.mkdir(parents=True)
            buf = __import__("io").BytesIO()
            with zipfile.ZipFile(buf, "w") as zf:
                zf.writestr("horizon-mod.toml",
                            'id = "horizon_plus_zoom"\n'
                            'name = "Horizon Plus Zoom (wbudowany)"\n'
                            'version = "1.2.1"\n')
            dest.write_bytes(buf.getvalue())
            st = hm.install_builtin_zoom(inst)
            self.assertTrue(st["up_to_date"] and st["enabled"])
            self.assertNotEqual(dest.read_bytes(), buf.getvalue())
            backups = [p for p in inst.rglob("horizon_plus_zoom.hmod")
                       if p != dest]
            self.assertTrue(any(p.read_bytes() == buf.getvalue()
                                for p in backups))
