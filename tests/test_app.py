from __future__ import annotations

from datetime import datetime, timezone
import importlib.util
import io
from pathlib import Path
import re
import struct
from types import SimpleNamespace
import tempfile
import unittest
from unittest.mock import patch


class FileStorage:
    def __init__(self, stream, filename):
        self.stream = stream
        self.filename = filename

    def save(self, destination):
        Path(destination).write_bytes(self.stream.read())


def small_pak(payload=b"test data"):
    return payload + struct.pack("<IIQQ20s", 0x5A6F12E1, 3, 0, len(payload), bytes(20))


@unittest.skipUnless(importlib.util.find_spec("flask"), "Flask is not installed")
class ConfigAndStatusTests(unittest.TestCase):
    def test_official_server_limits_are_enforced(self):
        self.assertEqual(app.NUMERIC_RANGES["BaseCampWorkerMaxNum"], (1, 50))
        self.assertEqual(app.NUMERIC_RANGES["BaseCampMaxNumInGuild"], (1, 512))
        self.assertEqual(app.NUMERIC_RANGES["ServerReplicatePawnCullDistance"], (5000, 15000))

    def test_randomizer_choices_match_current_server_options(self):
        self.assertEqual(app.CHOICE_FIELDS["RandomizerType"], {"None", "Region", "All"})

    def test_pvp_additional_drop_accepts_an_item_id(self):
        self.assertIn("AdditionalDropItemWhenPlayerKillingInPvPMode", app.STRING_FIELDS)
        self.assertNotIn("AdditionalDropItemWhenPlayerKillingInPvPMode", app.CHOICE_FIELDS)

    def test_steamcmd_refreshes_app_metadata_before_updating(self):
        entrypoint = Path(__file__).parents[1] / "docker" / "palworld-entrypoint.sh"
        text = entrypoint.read_text(encoding="utf-8")
        self.assertIn("refresh_steamcmd_app_info", text)
        self.assertIn('refresh_steamcmd_app_info "${steamcmd_network_mode}" && run_steamcmd', text)

    def test_embedded_python_blocks_in_shell_scripts_compile(self):
        """``bash -n`` never looks inside a heredoc, so compile the blocks here.

        A one-character indentation slip in write_status() made every Docker
        game container exit before the server started, and neither `bash -n`
        in CI nor any test noticed. Confirmed on a real Debian host.
        """
        root = Path(__file__).parents[1]
        for name in ("docker/palworld-entrypoint.sh", "install.sh"):
            lines = (root / name).read_text(encoding="utf-8").splitlines()
            blocks = 0
            for index, line in enumerate(lines):
                if not re.search(r"<<-?\s*'?PY'?", line):
                    continue
                end = next((j for j in range(index + 1, len(lines)) if lines[j].strip() == "PY"), None)
                self.assertIsNotNone(end, f"{name}: unterminated PY heredoc at line {index + 1}")
                with self.subTest(file=name, line=index + 1):
                    compile("\n".join(lines[index + 1:end]), f"{name}:{index + 1}", "exec")
                blocks += 1
            self.assertGreater(blocks, 0, f"{name}: no PY heredocs found")

    @classmethod
    def setUpClass(cls):
        global app
        import app

    def test_deployment_managed_settings_are_not_returned(self):
        with patch.object(app, "parse_default_palworld_settings", return_value={"AdminPassword": '"secret"', "ServerName": '"Test"'}), patch.object(
            app, "parse_palworld_settings", return_value={"RCONPort": "25575", "ServerName": '"Current"'}
        ):
            self.assertEqual(app.get_panel_settings(), {"ServerName": '"Current"'})

    def test_deployment_managed_settings_cannot_be_saved(self):
        errors = app.validate_config_changes({"AdminPassword": "new-secret"})
        self.assertEqual(errors, ["管理员密码 由部署配置管理，不能在面板中修改"])

    def test_config_save_preserves_managed_values_but_filters_response(self):
        with tempfile.TemporaryDirectory() as directory:
            config = Path(directory) / "PalWorldSettings.ini"
            config.write_text(
                '[/Script/Pal.PalGameWorldSettings]\nOptionSettings=(AdminPassword="secret",RCONPort=25575,ServerName="Old")\n',
                encoding="utf-8",
            )
            lock = config.with_name(f".{config.name}.lock")
            with patch.object(app, "PALWORLD_CONFIG", config), patch.object(app, "CONFIG_LOCK_PATH", lock), patch.object(
                app, "parse_default_palworld_settings", return_value={}
            ), patch.object(app, "backup_config_file"):
                result = app.update_palworld_settings({"ServerName": "New"})

            saved = app.parse_palworld_settings(config.read_text(encoding="utf-8"))
            self.assertEqual(saved["AdminPassword"], '"secret"')
            self.assertEqual(saved["RCONPort"], "25575")
            self.assertEqual(saved["ServerName"], '"New"')
            self.assertNotIn("AdminPassword", result)
            self.assertNotIn("RCONPort", result)

    def test_integer_config_values_reject_fractions(self):
        self.assertIn("最大玩家数 必须是整数", app.validate_config_changes({"ServerPlayerMaxNum": "12.5"}))
        self.assertEqual(app.validate_config_changes({"ServerPlayerMaxNum": "12.0"}), [])
        self.assertEqual(app.validate_config_changes({"ExpRate": "1.5"}), [])

    def test_save_upload_uses_save_limit_and_cleans_staging(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            imports = root / "imports"
            imports.mkdir()
            upload = FileStorage(stream=io.BytesIO(b"12345"), filename="save.zip")
            with patch.object(app, "SAVE_IMPORT_DIR", imports), patch.object(app, "SAVE_UPLOAD_MAX_BYTES", 4), patch.object(
                app, "ensure_save_dirs"
            ):
                with self.assertRaisesRegex(ValueError, "存档文件太大"):
                    app.upload_save_slot(upload, "test")
            self.assertEqual(list(imports.iterdir()), [])

    def test_successful_save_upload_cleans_staging(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            imports = root / "imports"
            imports.mkdir()
            upload = FileStorage(stream=io.BytesIO(b"zip"), filename="save.zip")
            with patch.object(app, "SAVE_IMPORT_DIR", imports), patch.object(app, "ensure_save_dirs"), patch.object(
                app, "safe_extract_zip"
            ), patch.object(app, "uploaded_save_payload_root", side_effect=lambda path: path), patch.object(
                app, "import_slot", return_value={"id": "test"}
            ):
                result = app.upload_save_slot(upload, "test")
            self.assertEqual(result["id"], "test")
            self.assertEqual(list(imports.iterdir()), [])

    def test_mod_status_does_not_create_game_directories_during_install(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            game = root / "palworld"
            paks = game / "Pal" / "Content" / "Paks"
            with (
                patch.object(app, "PALWORLD_DIR", game),
                patch.object(app, "MOD_LIBRARY_ROOT", root / "library"),
                patch.object(app, "MOD_PAK_DIR", paks / "~mods"),
                patch.object(app, "OFFICIAL_MOD_WORKSHOP_DIR", paks / "Mods" / "Workshop"),
                patch.object(app, "get_server_status", return_value={"running": False}),
                patch.object(app, "acquire_save_operation_lock"),
                patch.object(app, "release_save_operation_lock"),
            ):
                self.assertEqual(app.get_mod_status()["mods_count"], 0)
                with self.assertRaisesRegex(ValueError, "等待 Palworld 安装"):
                    app.start_mod_deployment()
                self.assertFalse(game.exists())

    def test_successful_mod_upload_cleans_staging(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            library = app.ModLibrary(root / "library", root / "game", root / "game/mods", root / "game/old", 1024)
            upload = FileStorage(stream=io.BytesIO(small_pak()), filename="test.pak")
            result = library.upload(upload, "", "", "")
            self.assertEqual(result["id"], "test")
            self.assertFalse(result["enabled"])
            self.assertFalse(result["needs_restart"])
            self.assertFalse(library.game_root.exists())
            self.assertEqual(list((library.root / "imports").iterdir()), [])

    def test_restart_for_mods_leaves_stopped_server_stopped(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            game = root / "game"
            game.mkdir()
            library = app.ModLibrary(root / "library", game, game / "mods", game / "old", 1024)
            library.upload(FileStorage(io.BytesIO(small_pak()), "test.pak"), "", "", "")
            library.enable("test", True)
            job = {"id": "application", "was_running": False, "steps": [], "running": True}
            with (
                patch.object(app, "mod_library", return_value=library),
                patch.object(app, "MOD_LIBRARY_ROOT", library.root),
                patch.object(app, "ACTIVE_SAVEGAMES_DIR", game / "saves"),
                patch.object(app, "get_server_status", return_value={"running": False}),
                patch.object(app, "mod_game_is_stopped", return_value=True),
                patch.object(app, "_service_action_unlocked") as service_action,
                patch.object(app, "release_save_operation_lock"),
                patch.object(app, "audit_event"),
            ):
                app.run_mod_deployment(job, None)
            service_action.assert_not_called()
            self.assertFalse(job["server_running"])
            self.assertTrue(job["success"])
            self.assertTrue((library.pak_dir / "test.pak").exists())
            self.assertEqual(library.pending(library.catalog()), set())

    def test_switch_save_slot_leaves_stopped_server_stopped(self):
        world_id = "A" * 32
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            slot = root / "slot"
            slot.mkdir()
            game_user = root / "GameUserSettings.ini"
            with patch.object(app, "slot_path", return_value=slot), patch.object(
                app, "slot_savegames_dir", return_value=slot
            ), patch.object(app, "read_json", return_value={"id": "slot", "is_new": True, "world_id": world_id}), patch.object(
                app, "find_world_dirs", return_value=[]
            ), patch.object(app, "GAME_USER_SETTINGS", game_user), patch.object(
                app, "get_server_status", return_value={"running": False, "container_running": False}
            ), patch.object(app, "game_is_stopped", return_value=True), patch.object(
                app, "backup_current_save", side_effect=ValueError("当前存档目录为空，无法备份")
            ), patch.object(
                app, "remove_children"
            ), patch.object(app, "write_dedicated_server_name"), patch.object(app, "fix_save_ownership"), patch.object(
                app, "write_json"
            ), patch.object(app, "set_recorded_active_slot"), patch.object(app, "service_action") as service_action:
                result = app.switch_save_slot("slot")
        service_action.assert_not_called()
        self.assertFalse(result["running"])

    def test_status_skips_rcon_when_player_list_is_disabled(self):
        with patch.object(app, "parse_palworld_settings", return_value={"bShowPlayerList": "False"}), patch.object(
            app, "get_online_players", return_value={"players": [], "source": "none", "query_ok": False, "error": "disabled", "fallback_used": False}
        ), patch.object(app, "get_game_version", return_value="v1"):
            info = app.get_server_info()
        self.assertFalse(info["player_list_enabled"])
        self.assertFalse(info["players_query_ok"])
        self.assertEqual(info["online_players"], [])

    def test_player_cache_is_separated_by_policy(self):
        app._player_response_cache = (0.0, False, {})
        with patch.object(app, "get_rest_players", side_effect=RuntimeError("unavailable")), patch.object(
            app, "rcon_command", return_value="Alice,123"
        ) as rcon:
            disabled = app.get_online_players(False)
            enabled = app.get_online_players(True)
        self.assertEqual(disabled["source"], "none")
        self.assertEqual(enabled["source"], "rcon")
        rcon.assert_called_once_with("ShowPlayers")

    def test_rcon_api_returns_command_output(self):
        result = SimpleNamespace(success=True, acknowledged=True, response="Welcome to Pal Server", message="")
        with app.app.test_client() as client, patch.object(app, "execute_panel_rcon_command", return_value=result):
            response = client.post("/api/rcon", json={"command": "Info"})
        self.assertEqual(response.status_code, 200)
        self.assertEqual(response.json["response"], "Welcome to Pal Server")
        self.assertTrue(response.json["acknowledged"])

    def test_showplayers_allows_no_response_but_info_does_not(self):
        with patch.object(app, "execute_rcon_command", return_value=SimpleNamespace()) as execute:
            app.execute_panel_rcon_command("ShowPlayers")
            app.execute_panel_rcon_command("Info")
        self.assertTrue(execute.call_args_list[0].kwargs["allow_no_response"])
        self.assertFalse(execute.call_args_list[1].kwargs["allow_no_response"])

    def test_rcon_api_allows_showplayers_without_response(self):
        result = SimpleNamespace(
            success=True,
            acknowledged=False,
            response="",
            message="Command sent; this Palworld command did not return an RCON response",
        )
        with app.app.test_client() as client, patch.object(app, "execute_panel_rcon_command", return_value=result) as execute:
            response = client.post("/api/rcon", json={"command": "ShowPlayers"})
        self.assertEqual(response.status_code, 200)
        self.assertTrue(response.json["success"])
        self.assertFalse(response.json["acknowledged"])
        self.assertIn("did not return", response.json["message"])
        execute.assert_called_once_with("ShowPlayers")

    def test_rcon_api_rejects_non_ascii_broadcast(self):
        with app.app.test_client() as client, patch.object(app, "execute_panel_rcon_command") as execute:
            response = client.post("/api/rcon", json={"command": "Broadcast 请问"})
        self.assertEqual(response.status_code, 400)
        self.assertFalse(response.json["success"])
        self.assertIn("ASCII", response.json["message"])
        execute.assert_not_called()

    def test_rcon_api_reports_unacknowledged_command(self):
        result = SimpleNamespace(success=False, acknowledged=False, response="", message="The server did not acknowledge the command")
        with app.app.test_client() as client, patch.object(app, "execute_panel_rcon_command", return_value=result):
            response = client.post("/api/rcon", json={"command": "Info"})
        self.assertEqual(response.status_code, 502)
        self.assertFalse(response.json["success"])
        self.assertEqual(response.json["message"], "The server did not acknowledge the command")

    def test_service_action_reports_operation_busy(self):
        with patch.object(app, "save_operation_lock", side_effect=app.SaveOperationBusy("busy")), patch.object(
            app, "_service_action_unlocked"
        ) as unlocked:
            success, message = app.service_action("restart")
        self.assertFalse(success)
        self.assertEqual(message, "busy")
        unlocked.assert_not_called()

    def test_docker_update_duplicate_claim_is_rejected(self):
        with patch.object(app, "using_docker_backend", return_value=True), patch.object(
            app, "acquire_save_operation_lock", side_effect=app.SaveOperationBusy("busy")
        ), patch.object(app.threading, "Thread") as thread:
            success, message = app.start_update_service()
        self.assertFalse(success)
        self.assertEqual(message, "busy")
        thread.assert_not_called()

    def test_stale_update_reconciles_when_target_marker_is_current(self):
        update_status = {
            "running": True,
            "request_id": "request-1",
            "requested_at": "2026-08-11T12:00:00+00:00",
            "target_manifest": "target",
            "initially_running": True,
        }
        marker = {"request_id": "request-1", "update_success": True, "updated_at": "2026-08-11T12:01:00+00:00"}
        with patch.object(app, "parse_steam_manifest", return_value={"buildid": "1", "manifest": "target"}), patch.object(
            app, "read_docker_install_marker", return_value=marker
        ), patch.object(app, "docker_container_running", return_value=True), patch.object(app, "write_json") as write:
            result = app.reconcile_docker_update_status(update_status)
        self.assertFalse(result["running"])
        self.assertTrue(result["success"])
        write.assert_called_once()

    def test_marker_from_older_request_is_ignored(self):
        update_status = {
            "running": True,
            "request_id": "request-2",
            "requested_at": app.iso_now(),
            "started_at": app.iso_now(),
            "target_manifest": "target",
            "initially_running": True,
        }
        marker = {"request_id": "request-1", "phase": "failed", "update_success": False}
        with patch.object(app, "parse_steam_manifest", return_value={"manifest": "old"}), patch.object(
            app, "read_docker_install_marker", return_value=marker
        ), patch.object(app, "docker_container_running", return_value=True), patch.object(app, "write_json") as write:
            result = app.reconcile_docker_update_status(update_status)
        self.assertTrue(result["running"])
        write.assert_not_called()

    def test_status_exposes_effective_upload_limits(self):
        server_status = {"running": False}
        with app.app.test_client() as client, patch.object(app, "get_server_status", return_value=server_status):
            response = client.get("/api/status")
        self.assertEqual(response.status_code, 200)
        self.assertEqual(response.json["upload_limits"]["save_upload_max_bytes"], app.SAVE_UPLOAD_MAX_BYTES)
        self.assertEqual(response.json["upload_limits"]["mod_upload_max_bytes"], app.MOD_UPLOAD_MAX_BYTES)

    def test_log_stream_emits_repeated_text_at_new_position(self):
        snapshots = [["same"], ["same", "same"]]
        with patch.object(app, "get_server_log", side_effect=snapshots), patch.object(
            app.time, "monotonic", side_effect=[0, 0, 1, 3]
        ), patch.object(app.time, "sleep"):
            events = list(app.get_server_log_stream(max_seconds=2))
        self.assertEqual(events.count("data: same\n\n"), 2)

    def test_stale_running_update_is_reclaimed(self):
        stale = {
            "running": True,
            "started_at": "2026-01-01T00:00:00+0000",
            "steps": [{"name": "detect", "status": "done"}],
        }
        with patch.object(app, "write_json") as write_json:
            result = app.reconcile_systemd_update_status(stale, service_active=False)
        self.assertFalse(result["running"])
        self.assertEqual(result["phase"], "failed")
        self.assertIn("后台更新进程已退出", result["message"])
        write_json.assert_called_once()

    def test_running_update_with_a_live_worker_is_left_alone(self):
        with patch.object(app, "write_json") as write_json:
            result = app.reconcile_systemd_update_status(
                {"running": True, "started_at": "2026-01-01T00:00:00+0000"}, service_active=True
            )
        self.assertTrue(result["running"])
        write_json.assert_not_called()

    def test_just_started_update_survives_the_grace_window(self):
        with patch.object(app, "write_json") as write_json:
            result = app.reconcile_systemd_update_status({"running": True, "started_at": app.iso_now()}, service_active=False)
        self.assertTrue(result["running"])
        write_json.assert_not_called()

    def test_starting_the_update_service_does_not_block(self):
        """A blocking start timed out at 20s while the update kept running."""
        with patch.object(app, "using_docker_backend", return_value=False), patch.object(
            app, "systemctl_query", return_value=("inactive", "", 3)
        ), patch.object(app, "read_update_status", return_value={"update_available": True, "running": False}), patch.object(
            app, "systemctl", return_value=("", "", 0)
        ) as systemctl:
            ok, _message = app.start_update_service()
        self.assertTrue(ok)
        systemctl.assert_called_once()
        self.assertEqual(systemctl.call_args.args[0], "--no-block")

    def test_transitional_service_states_count_as_busy(self):
        for state in ("active", "activating", "reloading", "deactivating"):
            self.assertTrue(app.service_state_is_busy(state), state)
        for state in ("inactive", "failed", "unknown", "", "  "):
            self.assertFalse(app.service_state_is_busy(state), state)

    def test_activating_update_is_not_reclaimed_as_failed(self):
        """A oneshot spends its whole run in 'activating'; that is not death."""
        stale = {"running": True, "started_at": "2026-01-01T00:00:00+0000", "steps": []}
        with patch.object(app, "read_json", return_value=stale), patch.object(
            app, "systemctl_query", side_effect=[("activating", "", 0), ("inactive", "", 3), ("inactive", "", 3)]
        ), patch.object(app, "write_json") as write_json, patch.object(app, "tail_text", return_value=[]), patch.object(
            app, "using_docker_backend", return_value=False
        ):
            result = app.read_update_status()
        self.assertTrue(result["running"])
        self.assertTrue(result["service_active"])
        write_json.assert_not_called()

    def test_game_is_stopped_rejects_transitional_and_unknown_states(self):
        """Only inactive/failed mean "safe to touch the save files"."""
        with patch.object(app, "using_docker_backend", return_value=False):
            for state, expected in (
                ("inactive", True),
                ("failed", True),
                ("active", False),
                ("activating", False),
                ("deactivating", False),
                ("unknown", False),
                ("", False),
            ):
                with patch.object(app, "systemctl_query", return_value=(state, "", 0)):
                    self.assertIs(app.game_is_stopped(), expected, f"state={state!r}")

    def test_game_is_stopped_uses_container_state_on_docker(self):
        """Docker readiness (RCON) is not the same thing as "not running"."""
        with patch.object(app, "using_docker_backend", return_value=True), patch.object(
            app, "docker_container_running", return_value=True
        ):
            self.assertFalse(app.game_is_stopped())
        with patch.object(app, "using_docker_backend", return_value=True), patch.object(
            app, "docker_container_running", return_value=False
        ):
            self.assertTrue(app.game_is_stopped())

    def test_parse_iso_timestamp_accepts_strftime_offsets(self):
        # iso_now() emits "+0800"; Python 3.10's fromisoformat rejects that form
        # and used to turn every updater timestamp into 0.0.
        expected = datetime(2026, 10, 29, 12, 24, 12, tzinfo=timezone.utc).timestamp()
        self.assertAlmostEqual(app.parse_iso_timestamp("2026-10-29T20:24:12+0800"), expected, places=0)
        self.assertGreater(app.parse_iso_timestamp("2026-10-29T20:24:12+00:00"), 0)
        self.assertGreater(app.parse_iso_timestamp("2026-10-29T12:24:12Z"), 0)
        self.assertGreater(app.parse_iso_timestamp(app.iso_now()), 0)
        self.assertEqual(app.parse_iso_timestamp(None), 0.0)
        self.assertEqual(app.parse_iso_timestamp(""), 0.0)
        self.assertEqual(app.parse_iso_timestamp("not a timestamp"), 0.0)


class LogTailTests(unittest.TestCase):
    def test_small_log_matches_a_full_read(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "small.log"
            path.write_text("\n".join(f"line{i}" for i in range(200)) + "\n", encoding="utf-8")
            self.assertEqual(app.tail_text(path, 5), [f"line{i}" for i in range(195, 200)])

    def test_large_log_is_read_as_a_bounded_window(self):
        # tail_text() used to read the whole file; update.log grows for the life
        # of the panel and the status endpoint polls it continuously.
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "big.log"
            with path.open("w", encoding="utf-8") as handle:
                for index in range(40000):
                    handle.write(f"row {index:06d} " + "x" * 40 + "\n")
            expected = path.read_text(encoding="utf-8").splitlines()[-10:]
            result = app.tail_text(path, 10)
            self.assertEqual(result, expected)
            self.assertTrue(result[0].startswith("row "), "the window started mid-line")

    def test_missing_log_is_empty(self):
        with tempfile.TemporaryDirectory() as directory:
            self.assertEqual(app.tail_text(Path(directory) / "absent.log", 10), [])


class ModToggleTests(unittest.TestCase):
    def test_disabling_a_mod_leaves_similarly_named_mods_alone(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            game = root / "game"
            pak_dir = game / "mods"
            pak_dir.mkdir(parents=True)
            (pak_dir / "CoolMod.pak").write_bytes(b"one")
            (pak_dir / "coolmod_extra.pak").write_bytes(b"another")
            library = app.ModLibrary(root / "library", game, pak_dir, game / "old", 1024)
            meta = library.enable("coolmod", False)
            self.assertTrue(meta["needs_restart"])
            self.assertTrue((pak_dir / "CoolMod.pak").exists())
            catalog = library.catalog()
            library.prepare(catalog, "transaction", False)
            library.swap()
            library.commit_deployment(catalog, "transaction")
            library.clear_transaction()
            self.assertEqual(sorted(path.name for path in pak_dir.iterdir()), ["coolmod_extra.pak"])
            self.assertEqual(library.pending(library.catalog()), set())

    def test_failed_readiness_restores_the_prior_pak_revision(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            game = root / "game"
            pak_dir = game / "mods"
            pak_dir.mkdir(parents=True)
            original = small_pak(b"original pak")
            (pak_dir / "test.pak").write_bytes(original)
            library = app.ModLibrary(root / "library", game, pak_dir, game / "old", 1024)
            library.upload(FileStorage(io.BytesIO(small_pak(b"replacement")), "test.pak"), "", "", "test")
            job = {"id": "failed", "was_running": True, "steps": [], "running": True}
            with (
                patch.object(app, "mod_library", return_value=library),
                patch.object(app, "MOD_LIBRARY_ROOT", library.root),
                patch.object(app, "get_server_status", return_value={"running": True}),
                patch.object(app, "ACTIVE_SAVEGAMES_DIR", game / "saves"),
                patch.object(app, "rcon_command", return_value="Complete Save"),
                patch.object(app, "stop_for_mod_deployment") as stop,
                patch.object(app, "start_after_mod_deployment", side_effect=[RuntimeError("readiness failed"), None]),
                patch.object(app, "release_save_operation_lock"),
                patch.object(app, "audit_event"),
            ):
                app.run_mod_deployment(job, None)
            self.assertFalse(job["success"])
            self.assertTrue(job["rolled_back"])
            self.assertEqual(stop.call_count, 2)
            self.assertEqual((pak_dir / "test.pak").read_bytes(), original)
            self.assertEqual(library.pending(library.catalog()), {"test"})


    def test_rollback_retry_preserves_a_restored_pak_directory(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            game = root / "game"
            pak_dir = game / "mods"
            pak_dir.mkdir(parents=True)
            (pak_dir / "test.pak").write_bytes(small_pak())
            library = app.ModLibrary(root / "library", game, pak_dir, game / "old", 1024)
            catalog = library.catalog()
            library.prepare(catalog, "transaction", False)
            library.swap()
            import shutil

            shutil.rmtree(pak_dir)
            (library.transaction / "previous").rename(pak_dir)
            library.rollback()
            self.assertEqual((pak_dir / "test.pak").read_bytes(), small_pak())
            self.assertFalse(library.transaction.exists())

    def test_legacy_workshop_payload_migrates_outside_the_game(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            game = root / "game"
            old = game / "old"
            package = old / "legacyentry"
            package.mkdir(parents=True)
            (package / "Info.json").write_text('{"PackageName":"LegacyEntry","Version":"1"}')
            (package / "legacy.pak").write_bytes(small_pak())
            library = app.ModLibrary(root / "library", game, game / "mods", old, 1024)
            catalog = library.catalog()
            self.assertEqual(library.pending(catalog), {"legacyentry"})
            library.prepare(catalog, "migration", False)
            library.swap()
            library.commit_deployment(catalog, "migration")
            library.clear_transaction()
            entry = library.catalog()["mods"]["legacyentry"]
            self.assertFalse(package.exists())
            self.assertTrue((library.package_path(entry) / "legacy.pak").is_file())
            self.assertFalse(library.listing()[0][0]["can_enable"])
            self.assertEqual(library.pending(library.catalog()), set())


class TreeStatsTests(unittest.TestCase):
    def test_one_walk_returns_size_and_newest_mtime(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "sub").mkdir()
            (root / "a.txt").write_text("x" * 100, encoding="utf-8")
            (root / "sub" / "b.bin").write_bytes(b"y" * 50)
            size, newest, symlink = app.tree_stats(root)
        self.assertEqual(size, 150)
        self.assertIsNotNone(newest)
        self.assertFalse(symlink)

    def test_stats_are_computed_once_per_request(self):
        # dir_size() + latest_mtime() + has_symlink() used to scan the same tree
        # two to four times per status response.
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "sub").mkdir()
            (root / "sub" / "f").write_text("x", encoding="utf-8")
            calls = []
            real_scandir = app.os.scandir

            def counting(path):
                calls.append(str(path))
                return real_scandir(path)

            with app.app.test_request_context("/api/saves/status"), patch.object(app.os, "scandir", counting):
                app.dir_size(root)
                app.latest_mtime(root)
                app.tree_stats(root)
        self.assertEqual(len(calls), 2, calls)  # root and its one subdirectory

    def test_symlinks_are_detected(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "a.txt").write_text("x", encoding="utf-8")
            try:
                (root / "link").symlink_to(root / "a.txt")
            except (OSError, NotImplementedError):
                self.skipTest("symlinks need privileges on this platform")
            self.assertTrue(app.has_symlink(root))


class LogStreamLimitsTests(unittest.TestCase):
    def setUp(self):
        app._log_stream_clients = 0
        self.addCleanup(setattr, app, "_log_stream_clients", 0)

    def test_concurrent_streams_are_capped(self):
        def one_shot():
            yield "data: x" + chr(10) + chr(10)

        with patch.object(app, "get_server_log_stream", one_shot), patch.object(app, "LOG_STREAM_MAX_CLIENTS", 2):
            with app.app.test_request_context("/api/log/stream"):
                first = app.api_log_stream()
                second = app.api_log_stream()
                third = app.app.make_response(app.api_log_stream())
                self.assertEqual(third.status_code, 503)
                self.assertIn("Retry-After", third.headers)
                list(first.response)
                list(second.response)
                fourth = app.app.make_response(app.api_log_stream())
                self.assertNotEqual(fourth.status_code, 503, "finished streams must release their slot")
                list(fourth.response)
        self.assertEqual(app._log_stream_clients, 0)


if __name__ == "__main__":
    unittest.main()
