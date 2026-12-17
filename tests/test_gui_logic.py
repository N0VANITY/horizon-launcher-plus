#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""Testy logiki GUI (bez wyświetlania): instancje, instalacja, presety."""

import io
import json
import subprocess
import sys
import tempfile
import unittest
import zipfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent.parent))
import gui_logic as gl  # noqa: E402
import horizon_mods as hm  # noqa: E402
from test_horizon_mods import CONTENT_FILES, fabric_meta, make_zip  # noqa: E402


def make_instance(root: Path, name: str = "inst") -> Path:
    inst = root / name
    inst.mkdir(parents=True)
    (inst / "options.txt").write_text("renderDistance:12\nfov:0.5\n",
                                      encoding="utf-8")
    return inst


class DiscoverInstancesTest(unittest.TestCase):
    def test_wykrywanie_appdata_i_instances(self):
        with tempfile.TemporaryDirectory() as td:
            appdata = Path(td) / "AppData" / "Roaming"
            main = make_instance(appdata, "horizon")
            second = make_instance(appdata / "horizon" / "instances", "Moja")
            (appdata / "horizon" / "instances" / "pusty").mkdir(parents=True)
            launcher = appdata / "horizon-launcher"
            launcher.mkdir(parents=True)
            (launcher / "instances.json").write_text(json.dumps(
                [{"name": "Moja instancja", "path": str(second)}]),
                encoding="utf-8")
            env = {"APPDATA": str(appdata)}
            found = gl.discover_instances(env=env, home=Path(td) / "home")
            paths = [str(c.path) for c in found]
            self.assertIn(str(main), paths)
            self.assertIn(str(second), paths)
            self.assertEqual(len(found), 2)
            self.assertEqual(found[0].name, "Horizon (główna)")
            self.assertEqual(found[1].name, "Moja instancja")
            self.assertTrue(all(c.has_options for c in found))

    def test_brak_instancji_pusta_lista(self):
        with tempfile.TemporaryDirectory() as td:
            env = {"APPDATA": str(Path(td) / "brak")}
            self.assertEqual(
                gl.discover_instances(env=env, home=Path(td)), [])

    def test_validate_instance(self):
        with tempfile.TemporaryDirectory() as td:
            d = Path(td)
            inst = make_instance(d)
            self.assertEqual(gl.validate_instance(inst)[0], "ok")
            empty = d / "empty"
            empty.mkdir()
            self.assertEqual(gl.validate_instance(empty)[0], "ostrzezenie")
            self.assertEqual(gl.validate_instance(d / "nie-ma")[0], "blad")
            plik = d / "plik.txt"
            plik.write_text("x")
            self.assertEqual(gl.validate_instance(plik)[0], "blad")


class AnalyzeFileTest(unittest.TestCase):
    def test_raport_jar_i_hmod(self):
        with tempfile.TemporaryDirectory() as td:
            d = Path(td)
            jar = make_zip(d / "testmod.jar",
                           {"fabric.mod.json": fabric_meta(), **CONTENT_FILES})
            analysis = gl.analyze_file(jar)
            self.assertEqual(analysis.verdict, "dziala")
            self.assertTrue(analysis.installable)
            self.assertIn("DZIAŁA", analysis.report_text)
            with self.assertRaises(hm.ModToolError):
                gl.analyze_file(d / "cos.zip")
            with self.assertRaises(hm.ModToolError):
                gl.analyze_file(d / "nie-ma.jar")


class InstallFlowTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = Path(self.tmp.name)
        self.instance = make_instance(self.dir)

    def tearDown(self):
        self.tmp.cleanup()

    def test_instalacja_jar_jednym_przyciskiem_i_cache(self):
        jar = make_zip(self.dir / "testmod.jar", {
            "fabric.mod.json": fabric_meta(
                entrypoints={"main": ["com.example.TestMod"]}),
            "com/example/TestMod.class": b"\xca\xfe\xba\xbe",
            **CONTENT_FILES,
        })
        asked = []
        outcome = gl.install_file(
            self.instance, jar,
            confirm=lambda t, b: asked.append(t) or True)
        self.assertEqual(outcome.status, "zainstalowano", outcome.message)
        self.assertTrue(asked)  # częściowy mod wymaga potwierdzenia
        self.assertTrue(
            (self.instance / "horizon-mods" / "testmod.hmod").is_file())
        mods = gl.installed_mods(self.instance)
        self.assertEqual(mods[0]["id"], "testmod")
        self.assertTrue(mods[0]["wlaczony"])
        # Druga instalacja tego samego pliku korzysta z cache.
        outcome2 = gl.install_file(self.instance, jar,
                                   confirm=lambda t, b: True)
        self.assertIn("cache", outcome2.message)

    def test_odmowa_czesciowego_anuluje(self):
        jar = make_zip(self.dir / "testmod.jar", {
            "fabric.mod.json": fabric_meta(
                entrypoints={"main": ["com.example.TestMod"]}),
            "com/example/TestMod.class": b"\xca\xfe\xba\xbe",
            **CONTENT_FILES,
        })
        outcome = gl.install_file(self.instance, jar,
                                  confirm=lambda t, b: False)
        self.assertEqual(outcome.status, "anulowano")
        self.assertFalse((self.instance / "horizon-mods").exists())

    def test_niepotrzebny_i_wymaga_portu(self):
        sodium = make_zip(self.dir / "sodium.jar", {
            "fabric.mod.json": fabric_meta(mod_id="sodium"),
            "assets/sodium/lang/en_us.json": "{}",
        })
        outcome = gl.install_file(self.instance, sodium)
        self.assertEqual(outcome.status, "niepotrzebny")
        code = make_zip(self.dir / "code.jar", {
            "fabric.mod.json": fabric_meta(
                mod_id="code", entrypoints={"main": ["x.Y"]}),
            "x/Y.class": b"\xca\xfe\xba\xbe",
        })
        outcome = gl.install_file(self.instance, code)
        self.assertEqual(outcome.status, "blad")
        self.assertIn("portu", outcome.message)

    def _native_hmod(self):
        return make_zip(self.dir / "natywny.hmod", {
            "horizon-mod.toml": (
                'id = "natywny"\nname = "Natywny"\nversion = "0.1.0"\n'
                'api = "0.2"\n[native]\nminecraft = "26.3"\n'),
            "Cargo.toml": '[package]\nname="natywny"\nversion="0.1.0"\n',
            "src/lib.rs": "// test\n",
        })

    def test_native_wymaga_osobnego_potwierdzenia(self):
        hmod = self._native_hmod()
        outcome = gl.install_file(self.instance, hmod)  # brak confirm
        self.assertEqual(outcome.status, "anulowano")
        outcome = gl.install_file(self.instance, hmod,
                                  confirm=lambda t, b: False)
        self.assertEqual(outcome.status, "anulowano")
        self.assertFalse(
            (self.instance / "horizon-native-mods").exists())
        seen = {}
        outcome = gl.install_file(
            self.instance, hmod,
            confirm=lambda t, b: seen.update(title=t, body=b) or True)
        self.assertEqual(outcome.status, "zainstalowano")
        self.assertIn("NATYWNY", seen["body"])
        self.assertTrue((self.instance / "horizon-native-mods"
                         / "natywny.hmod").is_file())

    def _mrpack(self):
        index = {"formatVersion": 1, "game": "minecraft", "versionId": "1.0",
                 "name": "Pack", "dependencies": {"minecraft": "26.3"},
                 "files": []}
        return make_zip(self.dir / "pack.mrpack",
                        {"modrinth.index.json": json.dumps(index)})

    def test_mrpack_bez_cli_wymaga_launchera(self):
        outcome = gl.install_file(self.instance, self._mrpack(), cli=None)
        self.assertEqual(outcome.status, "wymaga_launchera")
        self.assertIn("launcher", outcome.message.lower())

    def test_mrpack_delegowany_do_cli(self):
        calls = []

        def fake_runner(cmd, capture_output, text, timeout):
            calls.append(cmd)
            return subprocess.CompletedProcess(cmd, 0, stdout="import ok",
                                               stderr="")

        outcome = gl.install_file(
            self.instance, self._mrpack(), cli=Path("horizon-launcher.exe"),
            confirm=lambda t, b: True, runner=fake_runner)
        self.assertEqual(outcome.status, "zainstalowano")
        self.assertEqual(calls[0][1:], ["modpack", "import",
                                        str(self.dir / "pack.mrpack")])

    def test_mrpack_blad_cli(self):
        def fake_runner(cmd, capture_output, text, timeout):
            return subprocess.CompletedProcess(cmd, 1, stdout="",
                                               stderr="boom")

        outcome = gl.install_file(
            self.instance, self._mrpack(), cli=Path("horizon-launcher.exe"),
            confirm=lambda t, b: True, runner=fake_runner)
        self.assertEqual(outcome.status, "blad")
        self.assertIn("boom", outcome.details)

    def test_toggle_i_lista(self):
        hmod = make_zip(self.dir / "greeter.hmod", {
            "horizon-mod.toml": (
                'id = "greeter"\nname = "Greeter"\nversion = "0.1.0"\n'
                'api = "0.2"\n'),
            "data/greeter/recipes/x.json": "{}",
        })
        gl.install_file(self.instance, hmod)
        msg = gl.toggle_mod(self.instance, "greeter", False)
        self.assertIn("Wyłączono", msg)
        self.assertFalse(gl.installed_mods(self.instance)[0]["wlaczony"])


class PresetGuiTest(unittest.TestCase):
    def test_preset_choices_i_zastosowanie_z_backupem(self):
        choices = gl.preset_choices()
        self.assertEqual([c["key"] for c in choices],
                         ["wydajnosc", "zbalansowany", "daleki-widok",
                          "maksymalny"])
        self.assertIn("LOD) 256", choices[1]["opis_pelny"])
        self.assertIn("wbudowany zoom bez limitu", choices[1]["opis_pelny"])
        with tempfile.TemporaryDirectory() as td:
            inst = make_instance(Path(td))
            (inst / "horizon-graphics.txt").write_text(
                "lodDistance:0\ngpuCulling:auto\n", encoding="utf-8")
            outcome = gl.apply_preset_gui(inst, "daleki-widok")
            self.assertEqual(outcome.status, "zainstalowano")
            self.assertIn("512", outcome.message)
            self.assertIn("kopia", outcome.details.lower())
            backups = list((inst / hm.BACKUP_DIR_NAME).rglob("options.txt"))
            self.assertEqual(len(backups), 1)
            self.assertIn("renderDistance:12",
                          backups[0].read_text(encoding="utf-8"))
            # Inne ustawienia zachowane po zmianie.
            self.assertIn("fov:0.5",
                          (inst / "options.txt").read_text(encoding="utf-8"))
            self.assertIn("gpuCulling:auto",
                          (inst / "horizon-graphics.txt")
                          .read_text(encoding="utf-8"))


class FindCliTest(unittest.TestCase):
    def test_szukanie_cli_windows(self):
        with tempfile.TemporaryDirectory() as td:
            local = Path(td) / "Local"
            exe = local / "Programs" / "Horizon Launcher" \
                / "horizon-launcher.exe"
            exe.parent.mkdir(parents=True)
            exe.write_bytes(b"MZ")
            found = gl.find_horizon_cli(
                env={"LOCALAPPDATA": str(local)}, which=lambda name: None)
            self.assertEqual(found, exe)
            found = gl.find_horizon_cli(
                env={}, which=lambda name: "/usr/bin/horizon-launcher"
                if name == "horizon-launcher" else None)
            self.assertEqual(found, Path("/usr/bin/horizon-launcher"))
            self.assertIsNone(gl.find_horizon_cli(
                env={}, which=lambda name: None))


class AnalyzerExtraTest(unittest.TestCase):
    def test_zagniezdzony_jar_wykryty_i_obniza_werdykt(self):
        with tempfile.TemporaryDirectory() as td:
            d = Path(td)
            inner_buf = io.BytesIO()
            with zipfile.ZipFile(inner_buf, "w") as inner:
                inner.writestr("fabric.mod.json", fabric_meta(mod_id="innerlib"))
                inner.writestr("com/example/Inner.class", b"\xca\xfe\xba\xbe")
            jar = make_zip(d / "testmod.jar", {
                "fabric.mod.json": json.dumps({
                    **json.loads(fabric_meta()),
                    "jars": [{"file": "META-INF/jars/innerlib.jar"}]}),
                "META-INF/jars/innerlib.jar": inner_buf.getvalue(),
                **CONTENT_FILES,
            })
            rep = hm.analyze_jar(jar)
            self.assertEqual(len(rep.nested_jars), 1)
            self.assertEqual(rep.nested_jars[0]["id"], "innerlib")
            self.assertEqual(rep.nested_jars[0]["kod_klas"], 1)
            self.assertEqual(rep.verdict, "czesciowo")
            self.assertIn("zagnieżdżone jary", hm.format_jar_report(rep))
            result = hm.convert_jar(jar, d / "out")
            self.assertTrue(any("Zagnieżdżone" in n for n in result.notes))
            with zipfile.ZipFile(result.hmod_path) as zf:
                self.assertFalse(any(n.endswith(".jar")
                                     for n in zf.namelist()))

    def test_niestandardowe_typy_receptur_i_lootu(self):
        with tempfile.TemporaryDirectory() as td:
            d = Path(td)
            jar = make_zip(d / "testmod.jar", {
                "fabric.mod.json": fabric_meta(),
                "assets/testmod/lang/pl_pl.json": "{}",
                "data/testmod/recipes/maszyna.json":
                    '{"type":"testmod:maszyna","result":{}}',
                "data/testmod/recipes/zwykla.json":
                    '{"type":"minecraft:crafting_shaped"}',
                "data/testmod/loot_tables/blocks/x.json": json.dumps({
                    "type": "minecraft:block",
                    "pools": [{"rolls": 1, "entries": [
                        {"type": "testmod:specjalny_drop"}]}]}),
            })
            rep = hm.analyze_jar(jar)
            self.assertEqual(rep.custom_recipe_types, ["testmod:maszyna"])
            self.assertEqual(rep.custom_loot_types, ["testmod:specjalny_drop"])
            self.assertEqual(rep.verdict, "czesciowo")

    def test_typy_vanilla_nie_obnizaja_werdyktu(self):
        with tempfile.TemporaryDirectory() as td:
            jar = make_zip(Path(td) / "testmod.jar",
                           {"fabric.mod.json": fabric_meta(), **CONTENT_FILES})
            rep = hm.analyze_jar(jar)
            self.assertEqual(rep.custom_recipe_types, [])
            self.assertEqual(rep.custom_loot_types, [])
            self.assertEqual(rep.verdict, "dziala")


class BackupTest(unittest.TestCase):
    def test_backup_przed_zmiana_mods_txt_i_presetu(self):
        with tempfile.TemporaryDirectory() as td:
            inst = make_instance(Path(td))
            (inst / "horizon-mods.txt").write_text(
                "# komentarz\nmod.inny:true\n", encoding="utf-8")
            hm.set_mod_enabled(inst, "greeter", True)
            backups = list((inst / hm.BACKUP_DIR_NAME)
                           .rglob("horizon-mods.txt"))
            self.assertEqual(len(backups), 1)
            self.assertIn("mod.inny:true",
                          backups[0].read_text(encoding="utf-8"))
            self.assertNotIn("greeter",
                             backups[0].read_text(encoding="utf-8"))
            # Brak plików = brak kopii, bez błędu.
            empty = Path(td) / "empty"
            empty.mkdir()
            self.assertIsNone(
                hm.backup_config_files(empty, ["options.txt"]))


if __name__ == "__main__":
    unittest.main()
