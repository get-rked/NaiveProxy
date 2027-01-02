from __future__ import annotations

import io
import json
import os
import re
from pathlib import Path
import shutil
import socket
import socketserver
import threading
import subprocess
import sys
import tarfile
import tempfile
import unittest


PROJECT = Path(__file__).resolve().parents[1]
SCRIPT = PROJECT / "naiveproxy-manager.sh"
BASH = Path(os.environ.get("BASH_BIN", shutil.which("bash") or "bash"))


def build_manager(target: Path) -> None:
    # sudo resets PATH in the live Caddy integration job.
    compiler = shutil.which("go")
    if not compiler:
        candidates = sorted(Path("/opt/hostedtoolcache/go").glob("*/x64/bin/go"))
        compiler = str(candidates[-1]) if candidates else None
    if not compiler and Path("/usr/local/go/bin/go").is_file():
        compiler = "/usr/local/go/bin/go"
    if not compiler:
        raise RuntimeError("Go is required to exercise the real manager")
    subprocess.run([compiler, "build", "-o", str(target), "./cmd/manager-bridge"],
                   cwd=PROJECT / "panel", check=True, timeout=300)


def setUpModule():
    tmp = tempfile.TemporaryDirectory(prefix="np-test-manager-")
    unittest.addModuleCleanup(tmp.cleanup)
    binary = Path(tmp.name) / "manager"
    build_manager(binary)
    os.environ["NAIVEPROXY_MANAGER_BRIDGE_BIN"] = str(binary)
    unittest.addModuleCleanup(os.environ.pop, "NAIVEPROXY_MANAGER_BRIDGE_BIN", None)


def to_msys(path: Path) -> str:
    value = str(path.resolve()).replace("\\", "/")
    if len(value) >= 3 and value[1] == ":":
        return f"/{value[0].lower()}{value[2:]}"
    return value


def base_plan(**overrides: object) -> dict:
    plan = {
        "schema_version": 1,
        "manager_version": "0.1.0",
        "server": {
            "domain": "proxy.example.com",
            "listen_port": 443,
            "http3": False,
            "auto_https_redirects": True,
        },
        "tls": {
            "mode": "acme",
            "acme_email": "ops@example.com",
            "certificate": "",
            "private_key": "",
        },
        "decoy": {
            "mode": "static",
            "upstream": "",
            "redirect": "",
            "title": "Web Service",
            "root": "/opt/NaiveProxy/www",
        },
        "privacy": {
            "probe_mode": "secret_domain",
            "probe_secret": "probe.example.com",
            "hide_ip": True,
            "hide_via": True,
            "exclude_activity_error_log": True,
        },
        "pac": {"enabled": False, "path": ""},
        "egress": {
            "target_ports_mode": "web",
            "target_ports": [80, 443],
            "acl_mode": "hardened",
            "acl_custom": [],
            "upstream": "",
            "dial_timeout": "30s",
            "max_idle_conns": 256,
            "max_idle_conns_per_host": 8,
        },
        "firewall": {"manage_ufw": True, "open_http_port": True},
        "install_mode": "quick",
        "server_build_mode": "source_patched",
        "upstream_versions": {
            "caddy_core": "v2.11.4",
            "server_release": "v2.11.2-naive",
            "forwardproxy_commit": "d62c80d3dd2c706b6b87579844d2397bddd18317",
            "recommended_client_release": "v150.0.7871.63-1",
        },
    }
    for dotted_key, value in overrides.items():
        target = plan
        parts = dotted_key.split("__")
        for part in parts[:-1]:
            target = target[part]
        target[parts[-1]] = value
    return plan


class NaiveProxyManagerTestCase(unittest.TestCase):
    def setUp(self) -> None:
        if not BASH.exists():
            self.skipTest(f"Git Bash not found: {BASH}")
        self.temp = Path(tempfile.mkdtemp(prefix="naiveproxy-manager-test-"))
        self.plan_path = self.temp / "settings.json"
        self.users_path = self.temp / "users.tsv"
        self.write_plan(base_plan())
        self.write_users(
            [
                ("alice", "Abcdefghijk1_234"),
                ("bob", "Zyxwvutsrqp9_876"),
            ]
        )

    def tearDown(self) -> None:
        shutil.rmtree(self.temp, ignore_errors=True)

    def write_plan(self, plan: dict) -> None:
        self.plan_path.write_text(
            json.dumps(plan, ensure_ascii=False, indent=2) + "\n",
            encoding="utf-8",
        )

    def write_users(self, users: list[tuple[str, str]]) -> None:
        self.users_path.write_text(
            "".join(f"{username}\t{password}\n" for username, password in users),
            encoding="utf-8",
        )

    def run_manager(
        self,
        *arguments: str,
        check: bool = True,
        extra_env: dict[str, str] | None = None,
        input_data: str | None = None,
    ) -> subprocess.CompletedProcess[str]:
        env = os.environ.copy()
        env["NAIVEPROXY_MANAGER_TEST_MODE"] = "1"
        if extra_env:
            env.update(extra_env)
        command = [str(BASH), to_msys(SCRIPT), *arguments]
        return subprocess.run(
            command,
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            input=input_data,
            check=check,
            env=env,
            timeout=60,
        )

    def render_config(self, panel_basepath: str = "") -> str:
        args = [
            "--internal-render-config",
            to_msys(self.plan_path),
            to_msys(self.users_path),
        ]
        if panel_basepath:
            args.append(panel_basepath)
        result = self.run_manager(*args)
        return result.stdout

    def test_panel_user_change_request_validation_is_strict(self) -> None:
        valid_create = self.run_manager(
            "--internal-validate-panel-user-change",
            input_data=json.dumps({
                "operation": "users.create",
                "payload": {"username": "alice", "password": "Abcdefghijk1_234"},
            }),
        )
        self.assertEqual(valid_create.stdout.strip(), "users.create\talice")

        valid_delete = self.run_manager(
            "--internal-validate-panel-user-change",
            input_data=json.dumps({
                "operation": "users.delete",
                "payload": {"username": "alice"},
            }),
        )
        self.assertEqual(valid_delete.stdout.strip(), "users.delete\talice")

        invalid_requests = [
            {"operation": "users.create", "payload": {"username": "bad user", "password": "Abcdefghijk1_234"}},
            {"operation": "users.create", "payload": {"username": "alice", "password": "short"}},
            {"operation": "users.delete", "payload": {"username": "alice", "password": "not-allowed"}},
            {"operation": "shell.exec", "payload": {"username": "alice"}},
            {"operation": "users.rotate", "payload": {"username": "alice", "password": "Abcdefghijk1_234", "extra": True}},
        ]
        for request in invalid_requests:
            with self.subTest(request=request):
                result = self.run_manager(
                    "--internal-validate-panel-user-change",
                    input_data=json.dumps(request),
                    check=False,
                )
                self.assertNotEqual(result.returncode, 0)
                self.assertNotIn("Abcdefghijk1_234", result.stdout + result.stderr)

    def test_project_identity_uses_manager_names(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        self.assertIn("NaiveProxy Server Manager", (PROJECT / "panel/internal/clientconfig/config.go").read_text(encoding="utf-8"))
        self.assertIn("NAIVEPROXY_MANAGER_", source)
        self.assertNotIn("NAIVE_WIZARD_", source)
        self.assertNotIn("naiveproxy-server-wizard", source)
        self.assertNotIn("naiveproxy-wizard", source)

    def test_install_layout_repairs_install_root_traversal_permissions(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        layout = source.split("install_layout() {", 1)[1].split("\n}", 1)[0]
        self.assertIn('chown root:root -- "$INSTALL_ROOT"', layout)
        self.assertIn('chmod 0755 -- "$INSTALL_ROOT"', layout)

    def test_client_bundle_does_not_lock_install_root(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        bundle = source.split("replace_client_bundle() {", 1)[1].split("\n}", 1)[0]
        self.assertIn('install -d -m 0755 -o root -g root -- "$parent"', bundle)
        self.assertNotIn('install -d -m 0700 -o root -g root -- "$parent"', bundle)
        self.assertIn('chmod 0755 -- "$parent"', bundle)

    def test_default_installation_paths_use_opt_root(self) -> None:
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
            f"source {to_msys(SCRIPT)!r}; "
            "printf '%s\\n' \"$INSTALL_ROOT\" \"$CONFIG_DIR\" \"$STATE_DIR\" "
            "\"$BACKUP_ROOT\" \"$WEB_ROOT\" \"$LOG_DIR\" \"$OUTPUT_DIR\" "
            "\"$CADDY_BIN\" \"$SELF_INSTALL_PATH\" \"$BUILD_ROOT\""
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=True,
            timeout=30,
        )
        self.assertEqual(
            result.stdout.splitlines(),
            [
                "/opt/NaiveProxy",
                "/opt/NaiveProxy/config",
                "/opt/NaiveProxy/data",
                "/opt/NaiveProxy/backups",
                "/opt/NaiveProxy/www",
                "/opt/NaiveProxy/logs",
                "/opt/NaiveProxy/clients",
                "/opt/NaiveProxy/bin/caddy",
                "/opt/NaiveProxy/bin/naiveproxy-manager",
                "/opt/NaiveProxy/.build",
            ],
        )

    def test_version(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        versions = re.findall(r"^readonly APP_VERSION='(\d+\.\d+\.\d+)'$", source, re.MULTILINE)
        self.assertEqual(len(versions), 1, "Expected one valid APP_VERSION declaration")
        result = self.run_manager("--version")
        self.assertEqual(result.returncode, 0)
        self.assertEqual(result.stdout.strip(), f"NaiveProxy Manager {versions[0]}")

    def test_bash_syntax(self) -> None:
        result = subprocess.run(
            [str(BASH), "-n", to_msys(SCRIPT)],
            text=True,
            capture_output=True,
            check=False,
        )
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_bridge_unit_supports_runtime_directory_and_netlink_checks(self) -> None:
        unit_path = self.temp / "naiveproxy-manager-bridge.service"
        self.run_manager("--internal-render-bridge-unit", to_msys(unit_path))
        unit = unit_path.read_text(encoding="utf-8")
        self.assertIn("RuntimeDirectory=naiveproxy-manager naiveproxy-manager-panel", unit)
        read_write_paths = next(
            line for line in unit.splitlines() if line.startswith("ReadWritePaths=")
        )
        self.assertNotIn("/run/naiveproxy-manager", read_write_paths)
        self.assertIn(
            "RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK",
            unit,
        )

    def test_settings_and_users_validate(self) -> None:
        result = self.run_manager(
            "--internal-validate-settings",
            to_msys(self.plan_path),
            to_msys(self.users_path),
        )
        self.assertEqual(result.stdout.strip(), "OK")

    def test_json_boolean_strings_are_rejected(self) -> None:
        self.write_plan(base_plan(server__http3="false"))
        result = self.run_manager(
            "--internal-validate-settings",
            to_msys(self.plan_path),
            to_msys(self.users_path),
            check=False,
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("JSON boolean", result.stderr)

    def test_existing_tls_source_paths_are_loaded_from_manifest(self) -> None:
        self.write_plan(
            base_plan(
                tls__mode="existing",
                tls__acme_email="",
                tls__certificate="/root/source-fullchain.pem",
                tls__private_key="/root/source-privkey.pem",
            )
        )
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1 NAIVEPROXY_MANAGER_TEST_MODE=1; "
            f"source {to_msys(SCRIPT)!r}; "
            f"load_settings {to_msys(self.plan_path)!r}; "
            "printf '%s\\n%s' \"$SOURCE_CERT_PATH\" \"$SOURCE_KEY_PATH\""
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=True,
            timeout=30,
        )
        self.assertEqual(
            result.stdout,
            "/root/source-fullchain.pem\n/root/source-privkey.pem",
        )

    def test_listener_port_and_target_ports_are_independent(self) -> None:
        self.write_plan(base_plan(server__listen_port=8443))
        config = self.render_config()
        self.assertIn("https_port 8443", config)
        self.assertIn(":8443, proxy.example.com, probe.example.com {", config)
        self.assertIn("ports 80 443", config)
        for port in (0, 80, 8787, 65536, -1):
            self.write_plan(base_plan(server__listen_port=port))
            result = self.run_manager("--internal-validate-settings", str(self.plan_path),
                                      str(self.users_path), check=False)
            self.assertNotEqual(result.returncode, 0, port)

    def test_managed_port_firewall_migration(self) -> None:
        script = r"""
export NAIVEPROXY_MANAGER_SOURCE_ONLY=1
source "$1"
CURRENT_BACKUP=$2
ufw(){
  case "$1" in
    status) echo 'Status: active' ;;
    show) printf "%s\n" "ufw allow 443/tcp comment 'naiveproxy-manager'" "ufw allow 443/udp comment 'external'" "ufw allow 80/tcp" ;;
    *) printf "%s " "$@" >>"$CURRENT_BACKUP/log" ;;
  esac
}
LISTEN_PORT=8443 PREVIOUS_LISTEN_PORT=443 HTTP3_ENABLED=true
apply_firewall
"""
        subprocess.run([str(BASH), "-c", script, "_", str(SCRIPT), str(self.temp)], check=True)
        self.assertEqual((self.temp / "firewall.added").read_text().splitlines(), ["8443/tcp", "8443/udp"])
        self.assertEqual((self.temp / "firewall.removed").read_text().splitlines(), ["443/tcp"])
        self.assertNotIn("443/udp", (self.temp / "log").read_text().split())

    def test_update_accepts_panel_password_alphabet(self) -> None:
        password = "Abcdef12345._~!$()*+,=@%/-"
        payload = ("alice\t" + password + "\r\nbob\t" + password).encode()
        self.users_path.write_bytes(payload)
        self.run_manager("--internal-validate-settings", to_msys(self.plan_path), to_msys(self.users_path))
        self.assertEqual(self.users_path.read_bytes(), payload)

    def test_bad_account_reports_only_location_and_reason(self) -> None:
        for record in ("privateUser\tsecret:invalid", "privateUser\t\tsecretprivate", "privateUser secretprivate"):
            self.users_path.write_bytes(("alice\tValidPassword9\n\n" + record).encode())
            result = self.run_manager("--internal-validate-settings", to_msys(self.plan_path),
                                      to_msys(self.users_path), check=False)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("строка 3", result.stderr)
            for value in ("privateUser", "secret", "ValidPassword9"):
                self.assertNotIn(value, result.stdout + result.stderr)

    def test_duplicate_username_is_rejected(self) -> None:
        self.write_users(
            [
                ("same", "Abcdefghijk1_234"),
                ("same", "Zyxwvutsrqp9_876"),
            ]
        )
        result = self.run_manager(
            "--internal-validate-settings",
            to_msys(self.plan_path),
            to_msys(self.users_path),
            check=False,
        )
        self.assertNotEqual(result.returncode, 0)

    def test_default_config_is_authenticated_and_hardened(self) -> None:
        config = self.render_config()
        self.assertIn("order forward_proxy first", config)
        self.assertIn("protocols h1 h2", config)
        self.assertNotIn("protocols h1 h2 h3", config)
        self.assertIn(":443, proxy.example.com, probe.example.com {", config)
        self.assertNotIn(":443, proxy.example.com {", config)
        self.assertIn("admin unix//run/naiveproxy-live/admin.sock|0600", config)
        self.assertIn("grace_period 20s", config)
        self.assertNotIn("admin 127.0.0.1", config)
        self.assertEqual(config.count("basic_auth "), 2)
        self.assertIn('basic_auth "alice" "Abcdefghijk1_234"', config)
        self.assertIn('probe_resistance "probe.example.com"', config)
        self.assertIn("ports 80 443", config)
        self.assertIn('hardened_acl "proxy.example.com" "probe.example.com"', config)
        self.assertIn("169.254.0.0/16", config)
        self.assertIn("192.0.2.0/24", config)
        self.assertIn("198.51.100.0/24", config)
        self.assertIn("203.0.113.0/24", config)
        self.assertIn("240.0.0.0/4", config)
        self.assertIn("100::/64", config)
        self.assertNotIn("::ffff:0:0/96", config)
        self.assertIn("fc00::/7", config)
        self.assertIn("exclude http.handlers.forward_proxy", config)
        self.assertIn("root * \"/opt/NaiveProxy/www\"", config)
        self.assertIn("file_server", config)
        self.assertIn("img-src * data: blob:;", config)

    def test_custom_html_decoy_is_routed_by_dns_name(self) -> None:
        config_root = self.temp / "managed-config"
        site_root = config_root / "decoys" / "proxy.example.com"
        site_root.mkdir(parents=True)
        (site_root / "index.html").write_text(
            "<!doctype html><h1>Custom decoy</h1>", encoding="utf-8"
        )
        result = self.run_manager(
            "--internal-render-config",
            to_msys(self.plan_path),
            to_msys(self.users_path),
            extra_env={"NAIVEPROXY_MANAGER_CONFIG_DIR": str(config_root)},
        )
        config = result.stdout
        self.assertIn("@decoy_site_0", config)
        self.assertIn("sandbox; default-src", config)
        self.assertIn("img-src * data: blob:;", config)
        self.assertIn("connect-src 'none'", config)
        self.assertIn("script-src 'none'", config)
        self.assertIn("form-action 'none'", config)
        self.assertIn("host proxy.example.com", config)
        self.assertIn("not method CONNECT", config)
        self.assertIn(
            f'root * "{config_root / "decoys" / "proxy.example.com"}"',
            config,
        )
        self.assertLess(config.index("@decoy_site_0"), config.index("forward_proxy {"))

    def test_h2_only_config_disables_h3(self) -> None:
        self.write_plan(base_plan(server__http3=False))
        config = self.render_config()
        self.assertIn("protocols h1 h2", config)
        self.assertNotIn("protocols h1 h2 h3", config)

    def test_reverse_proxy_is_after_forward_proxy(self) -> None:
        self.write_plan(
            base_plan(
                decoy__mode="reverse_proxy",
                decoy__upstream="https://www.example.org",
            )
        )
        config = self.render_config()
        self.assertLess(config.index("forward_proxy {"), config.index("reverse_proxy "))
        self.assertNotIn("file_server", config)
        self.assertIn("img-src * data: blob:;", config)
        self.assertIn("sandbox; default-src", config)

    def test_renderer_rejects_upstream_without_acl(self) -> None:
        self.write_plan(
            base_plan(
                egress__upstream="https://hop-user:hop-pass@next.example.com:443",
                egress__target_ports_mode="unrestricted",
                egress__target_ports=[],
                egress__acl_mode="plugin_default",
            )
        )
        result = self.run_manager(
            "--internal-render-config", to_msys(self.plan_path), to_msys(self.users_path), check=False
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("mandatory hardened ACL", result.stderr)

    def test_hardened_acl_matches_vendored_policy(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        vendor = (SCRIPT.parent / "vendor/forwardproxy/acl.go").read_text(encoding="utf-8")
        self.assertIn('manager_local ranges "$1"', source)
        manager = (PROJECT / "panel/internal/manager/caddy.go").read_text()
        shell = manager.split("var hardened = []string{", 1)[1].split("\n}", 1)[0]
        go = vendor.split("var hardenedDenyCIDRs = []string{", 1)[1].split("\n}", 1)[0]
        import re
        shell_ranges = set(re.findall(r'"([^"]+)"', shell))
        go_ranges = set(re.findall(r'"([^"]+)"', go))
        self.assertEqual(shell_ranges, go_ranges)
        config = self.render_config()
        for value in shell_ranges:
            self.assertIn(value, config)
        self.assertIn("100:0:0:1::/64", shell_ranges)
        self.assertIn("3fff::/20", shell_ranges)
        self.assertIn("5f00::/16", shell_ranges)

    def test_acl_presets_are_nested_and_keep_mandatory_ranges(self) -> None:
        counts = {"basic": 26, "balanced": 31, "maximum": 34}
        sets = {}
        for preset, count in counts.items():
            self.write_plan(base_plan(egress__acl_preset=preset))
            config = self.render_config()
            self.assertIn("acl_preset " + preset, config)
            line = next(line for line in config.splitlines() if line.strip().startswith("deny 0.0.0.0/8"))
            ranges = set(line.split()[1:])
            self.assertEqual(len(ranges), count)
            for value in ("10.0.0.0/8", "169.254.0.0/16", "fc00::/7", "64:ff9b::/96", "198.18.0.0/15", "168.63.129.16/32"):
                self.assertIn(value, ranges)
            sets[preset] = ranges
        self.assertTrue(sets["basic"] < sets["balanced"] < sets["maximum"])
        self.write_plan(base_plan(egress__acl_preset="disabled"))
        result = self.run_manager("--internal-render-config", to_msys(self.plan_path), to_msys(self.users_path), check=False)
        self.assertNotEqual(result.returncode, 0)

    def test_verified_public_addresses_persist_in_acl(self) -> None:
        self.write_plan(base_plan(server__protected_addresses=["192.0.2.11", "2001:db8::11"]))
        config = self.render_config()
        self.assertIn('hardened_acl "proxy.example.com" "probe.example.com" "192.0.2.11" "2001:db8::11"', config)
        self.assertIn('deny "proxy.example.com" "probe.example.com" "192.0.2.11" "2001:db8::11"', config)
        self.write_plan(base_plan(server__protected_addresses=["not-an-address"]))
        result = self.run_manager(
            "--internal-render-config", to_msys(self.plan_path), to_msys(self.users_path), check=False
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertNotIn("hardened_acl ", result.stdout)

    def test_atomic_install_cannot_mask_failed_copy(self) -> None:
        dest = self.temp / "protected-file"
        dest.write_text("unchanged", encoding="utf-8")
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
            f"source {to_msys(SCRIPT)!r}; "
            "install(){ return 19; }; "
            f"if install_file_atomically missing {to_msys(dest)!r} 0600 root root; then exit 99; else exit 17; fi"
        )
        result = subprocess.run([str(BASH), "-lc", code], capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, 17, result.stdout + result.stderr)
        self.assertEqual(dest.read_text(encoding="utf-8"), "unchanged")

    def test_caddy_egress_firewall_is_scoped_and_mandatory(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        unit = source.split("render_service_unit() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("ExecStartPre=+/usr/sbin/nft -f", unit)
        self.assertIn("ExecStopPost=-+/usr/sbin/nft delete table inet naiveproxy_egress", unit)
        firewall = source.split("render_egress_firewall() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("meta skuid {uid} jump guard", firewall)
        self.assertIn("chain guard", firewall)
        self.assertIn("ct direction reply return", firewall)
        self.assertIn("fib daddr type local counter reject", firewall)
        self.assertNotIn("tcp dport 40000 return", firewall)
        self.assertNotIn("ip daddr 127.0.0.1 return", firewall)
        self.assertNotIn("flush ruleset", firewall)

    def test_allowlist_ends_with_deny_all(self) -> None:
        self.write_plan(
            base_plan(
                egress__acl_mode="allowlist",
                egress__acl_custom=["example.com", "*.example.net"],
            )
        )
        config = self.render_config()
        self.assertIn("allow example.com *.example.net", config)
        self.assertIn("deny all", config)

    def test_client_bundle_contains_native_and_sing_box_variants(self) -> None:
        self.write_plan(base_plan(server__http3=True))
        output = self.temp / "bundle"
        output.mkdir()
        self.run_manager(
            "--internal-render-clients",
            to_msys(self.plan_path),
            to_msys(self.users_path),
            to_msys(output),
        )
        native_h2 = json.loads(
            (output / "native-001-alice-h2.json").read_text(encoding="utf-8")
        )
        native_h3 = json.loads(
            (output / "native-001-alice-h3.json").read_text(encoding="utf-8")
        )
        sing_h2 = json.loads(
            (output / "sing-box-001-alice-h2.json").read_text(encoding="utf-8")
        )
        sing_h3 = json.loads(
            (output / "sing-box-001-alice-h3.json").read_text(encoding="utf-8")
        )
        for profile in (sing_h2, sing_h3):
            self.assertEqual(profile["outbounds"][0]["extra_headers"], {"User-Agent": "sing-box"})
        self.assertEqual((output / "clients.txt").read_text().splitlines()[0], "NaiveProxy Server Manager")
        self.assertTrue(native_h2["proxy"].startswith("https://"))
        self.assertTrue(native_h3["proxy"].startswith("quic://"))
        self.assertTrue(sing_h3["outbounds"][0]["quic"])
        self.assertEqual(sing_h3["outbounds"][0]["tls"]["server_name"], "proxy.example.com")

    def test_client_urls_percent_encode_manual_password(self) -> None:
        password = "LongPassword@/==99"
        self.write_users([("encoded-user", password)])
        output = self.temp / "bundle"
        output.mkdir()
        self.run_manager(
            "--internal-render-clients",
            to_msys(self.plan_path),
            to_msys(self.users_path),
            to_msys(output),
        )
        native = json.loads(
            (output / "native-001-encoded-user-h2.json").read_text(encoding="utf-8")
        )
        self.assertIn("%40%2F%3D%3D", native["proxy"])

    def test_sanitized_report_has_no_credentials_or_upstream_secret(self) -> None:
        secret = "VerySecretPassword99"
        self.write_users([("report-user", secret)])
        self.write_plan(
            base_plan(
                egress__upstream="https://private-user:private-pass@next.example.com",
                egress__target_ports_mode="unrestricted",
                egress__target_ports=[],
                egress__acl_mode="plugin_default",
            )
        )
        output = self.temp / "bundle"
        output.mkdir()
        self.run_manager(
            "--internal-render-clients",
            to_msys(self.plan_path),
            to_msys(self.users_path),
            to_msys(output),
        )
        report = (output / "install-report.json").read_text(encoding="utf-8")
        self.assertNotIn(secret, report)
        self.assertNotIn("private-pass", report)
        self.assertIn('"upstream_configured": true', report)

    def test_h2_only_bundle_has_no_h3_files(self) -> None:
        self.write_plan(base_plan(server__http3=False))
        output = self.temp / "bundle"
        output.mkdir()
        self.run_manager(
            "--internal-render-clients",
            to_msys(self.plan_path),
            to_msys(self.users_path),
            to_msys(output),
        )
        self.assertFalse(any("-h3.json" in path.name for path in output.iterdir()))

    def test_static_site_escapes_title_and_has_multiple_assets(self) -> None:
        output = self.temp / "site"
        output.mkdir()
        self.run_manager(
            "--internal-render-site",
            to_msys(output),
            "<Proxy & Service>",
        )
        index = (output / "index.html").read_text(encoding="utf-8")
        self.assertIn("&lt;Proxy &amp; Service&gt;", index)
        self.assertTrue((output / "about.html").is_file())
        self.assertTrue((output / "assets" / "site.css").is_file())
        self.assertTrue((output / "assets" / "site.js").is_file())
        source = SCRIPT.read_text(encoding="utf-8")
        self.assertIn("assets.chmod(0o755)", source)

    def test_generator_produces_unique_valid_users(self) -> None:
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
            f"source {to_msys(SCRIPT)!r}; "
            "create_generated_users 40 alpha; "
            "validate_user_arrays; "
            "printf '%s\\n' \"${#USERNAMES[@]}\"; "
            "printf '%s\\n' \"${PASSWORDS[@]}\" | sort -u | wc -l"
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=True,
            timeout=30,
        )
        lines = [line.strip() for line in result.stdout.splitlines() if line.strip()]
        self.assertEqual(lines, ["40", "40"])

    def test_update_staging_is_separate_from_bridge_runtime(self) -> None:
        env = dict(os.environ, NAIVEPROXY_MANAGER_SOURCE_ONLY="1")
        env.pop("NAIVEPROXY_MANAGER_RUNTIME_DIR", None)
        def runtime(command):
            return subprocess.check_output(
                [str(BASH), "-c", 'source "$1" "$2"; printf "%s" "$RUNTIME_DIR"', "_", to_msys(SCRIPT), command],
                env=env, text=True, timeout=10)
        self.assertEqual(runtime("--internal-panel-user-change"), "/run/naiveproxy-manager")
        self.assertEqual(runtime("--apply-manifest"), "/run/naiveproxy-install")
        self.assertEqual(runtime("--apply-quick"), "/run/naiveproxy-install")

    def test_default_runtime_paths_pass_safety_guard(self) -> None:
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1 NAIVEPROXY_MANAGER_TEST_MODE=1; "
            f"source {to_msys(SCRIPT)!r}; "
            "assert_runtime_paths; printf OK"
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=True,
            timeout=30,
        )
        self.assertEqual(result.stdout, "OK")

    def test_clean_install_creates_service_identity_before_transaction(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        apply_body = source.split("apply_installation() {", 1)[1].split(
            "\n}", 1
        )[0]
        calls = [line.strip() for line in apply_body.splitlines()]
        self.assertLess(
            calls.index("ensure_service_identity"),
            calls.index("begin_transaction"),
        )
        self.assertLess(
            calls.index("ensure_panel_identity"),
            calls.index("begin_transaction"),
        )

    def test_candidate_build_is_not_hidden_in_command_substitution(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        self.assertNotIn("=$(prepare_candidate_binary)", source)
        self.assertNotIn("=$(prepare_source_built_caddy", source)

    def test_uninstall_tracks_removed_firewall_rules_for_rollback(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        remove_body = source.split("remove_all_managed_ufw_rules() {", 1)[
            1
        ].split("\n}", 1)[0]
        self.assertIn('remove_managed_ufw_rule "$rule"', remove_body)
        self.assertNotIn("ufw --force delete", remove_body)

    def test_append_generated_users_survives_strict_mode(self) -> None:
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
            f"source {to_msys(SCRIPT)!r}; "
            "USERNAMES=(existing); PASSWORDS=(ExistingPassword99); "
            "append_generated_users 2 alpha; "
            "printf '%s' \"${#USERNAMES[@]}\""
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=True,
            timeout=30,
        )
        self.assertEqual(result.stdout, "3")

    def test_no_standalone_post_increment_under_errexit(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        self.assertNotRegex(source, r"(?m)^\s*\(\([^)]*\+\+\)\)\s*$")

    def test_quick_install_asks_only_for_two_domains_and_starts_without_users(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        quick = source.split("collect_quick_configuration() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("prompt_domain", quick)
        self.assertIn("prompt_probe_domain", quick)
        self.assertIn("USERNAMES=()", quick)
        self.assertIn("PASSWORDS=()", quick)
        self.assertNotIn("create_generated_users", quick)
        self.assertIn("HTTP3_ENABLED='false'", quick)
        self.assertNotIn("prompt_count", quick)
        self.assertNotIn("prompt_acme_email", quick)

    def test_installer_and_management_command_have_separate_menus(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        installer = source.split("interactive_main() {", 1)[1].split("\n}", 1)[0]
        manager = source.split("management_main() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("Установка / обновление", installer)
        self.assertIn("Выход", installer)
        self.assertNotIn("Добавить пользователей", installer)
        self.assertIn("Управление пользователями", manager)
        self.assertIn("Очистка от мусора", manager)
        self.assertNotIn("Добавить пользователей", manager)
        self.assertIn("Диагностика", manager)
        self.assertIn("Настройки панели", manager)
        self.assertIn("Изменить basePath", source)
        self.assertIn("Изменить данные администратора", source)
        self.assertIn("Удаление", manager)
        self.assertIn("Выход", manager)
        self.assertNotIn("print_banner", manager)
        self.assertIn("print_banner", installer)
        for removed in ("Перенастроить сервер", "Пересоздать клиентские файлы", "Обновить/rebuild Caddy", "Откатить последнюю операцию", "Дополнительные настройки"):
            self.assertNotIn(removed, manager)
        self.assertIn('basename -- "$0")" == \'naiveproxy-manager\'', source)

    def test_dns_validation_checks_proxy_and_probe_domains(self) -> None:
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1 NAIVEPROXY_MANAGER_TEST_MODE=1; "
            f"source {to_msys(SCRIPT)!r}; "
            "DOMAIN=proxy.example.com; PROBE_SECRET=probe.example.com; "
            "resolve_public_ipv4(){ printf '192.0.2.10'; }; "
            "dig(){ if [[ \"$2\" == A ]]; then printf '192.0.2.10\\n'; fi; "
            "printf '%s\\n' \"$3\" >> \"$DNS_LOG\"; }; "
            "validate_dns"
        )
        log = self.temp / "dns-domains.txt"
        env = os.environ.copy()
        env["DNS_LOG"] = str(log)
        result = subprocess.run(
            [str(BASH), "-lc", code],
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=True,
            env=env,
            timeout=30,
        )
        self.assertIn("Обе DNS-записи ведут на текущий VPS", result.stderr)
        self.assertEqual(
            set(log.read_text(encoding="utf-8").splitlines()),
            {"proxy.example.com", "probe.example.com"},
        )

    def test_upstream_hop_is_rejected_when_hardened_acl_is_required(self) -> None:
        self.write_plan(
            base_plan(
                egress__upstream="https://hop-user:hop-pass@next.example.com:443",
                egress__target_ports_mode="unrestricted",
                egress__target_ports=[],
                egress__acl_mode="plugin_default",
            )
        )
        result = self.run_manager(
            "--internal-validate-settings",
            to_msys(self.plan_path),
            to_msys(self.users_path),
            check=False,
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("hardened ACL", result.stderr)

    def test_management_command_is_in_transaction_and_uninstall_allowlist(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        safe_remove = source.split("safe_remove_managed_target() {", 1)[1].split("\n}", 1)[0]
        transaction = source.split("begin_transaction() {", 1)[1].split("\n}", 1)[0]
        rollback = source.split("rollback_transaction() {", 1)[1].split("\n}", 1)[0]
        uninstall = source.split("uninstall_flow() {", 1)[1].split("\n}", 1)[0]
        self_copy = source.split("install_self_copy() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("readlink -f", self_copy)
        self.assertIn("MANAGEMENT_COMMAND_PATH", safe_remove)
        self.assertIn("snapshot_target 'management-command'", transaction)
        self.assertIn("restore_target 'management-command'", rollback)
        self.assertIn('safe_remove_managed_target "$MANAGEMENT_COMMAND_PATH"', uninstall)

    def test_default_proxy_smoke_is_skipped_for_restrictive_profiles(self) -> None:
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
            f"source {to_msys(SCRIPT)!r}; "
            "UPSTREAM_URL=''; TARGET_PORTS_MODE=custom; TARGET_PORTS='80 8080'; "
            "ACL_MODE=hardened; "
            "can_run_default_proxy_health_check && exit 10; "
            "TARGET_PORTS='80 443'; ACL_MODE=allowlist; "
            "can_run_default_proxy_health_check && exit 11; "
            "ACL_MODE=hardened; can_run_default_proxy_health_check"
        )
        subprocess.run(
            [str(BASH), "-lc", code],
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=True,
            timeout=30,
        )


    def test_panel_status_contains_only_sanitized_metadata(self) -> None:
        self.write_plan(base_plan())
        self.write_users([("alice", "proxy-password-should-not-leak")])
        target = self.temp / "panel-status.json"
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
            f"source {to_msys(SCRIPT)!r}; "
            f"render_panel_status {to_msys(self.plan_path)!r} "
            f"{to_msys(self.users_path)!r} {to_msys(target)!r}"
        )
        subprocess.run(
            [str(BASH), "-lc", code],
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=True,
            timeout=30,
        )
        status = json.loads(target.read_text(encoding="utf-8"))
        self.assertEqual(status["server"]["domain"], "proxy.example.com")
        self.assertEqual(status["connections"][0]["id"], "primary")
        self.assertEqual(status["connections"][0]["domain"], "proxy.example.com")
        self.assertEqual(status["connections"][0]["port"], 443)
        self.assertEqual(status["connections"][0]["protocols"], ["http2"])
        self.assertEqual(status["user_count"], 1)
        self.assertTrue(status["users_configured"])
        self.assertNotIn("proxy-password-should-not-leak", target.read_text(encoding="utf-8"))
        self.assertNotIn("probe_secret", target.read_text(encoding="utf-8"))

    def test_panel_service_cannot_read_proxy_credentials(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        identity = source.split("ensure_panel_identity() {", 1)[1].split("\n}", 1)[0]
        unit = source.split("render_panel_service_unit() {", 1)[1].split("\n}", 1)[0]
        install = source.split("install_candidate_config() {", 1)[1].split("\n}", 1)[0]
        validation = source.split("validate_live_candidate() {", 1)[1].split("\n}", 1)[0]
        self.assertNotIn("--groups \"$SERVICE_GROUP\"", identity)
        self.assertNotIn("SupplementaryGroups=", unit)
        self.assertIn('"$SETTINGS_FILE" 0600 root root', install)
        self.assertIn('"$USERS_FILE" 0600 root root', install)
        self.assertIn('"$PANEL_STATUS_FILE" 0640 root "$PANEL_GROUP"', install)
        self.assertIn('test -r "$PANEL_STATUS_FILE"', validation)
        self.assertIn('test -r "$USERS_FILE"', validation)
        self.assertIn('chmod 0711 "$CONFIG_DIR"', source)


    def test_install_health_checks_panel_through_caddy_tls(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        health = source.split("run_local_health_checks() {", 1)[1].split("\n}", 1)[0]
        route_check = source.split("wait_for_panel_public_route() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("wait_for_panel_public_route", health)
        self.assertLess(health.index("wait_for_tls_and_decoy"), health.index("wait_for_panel_public_route"))
        self.assertIn("journalctl -u \"$SERVICE_NAME\"", route_check)
        self.assertIn('https://${DOMAIN}:${LISTEN_PORT}/${PANEL_BASEPATH}/api/health', route_check)
        self.assertIn('--resolve "${DOMAIN}:${LISTEN_PORT}:127.0.0.1"', route_check)

    def test_tls_check_reports_letsencrypt_exact_domain_rate_limit(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        rate_limit = source.split("report_acme_rate_limit() {", 1)[1].split("\n}", 1)[0]
        tls_check = source.split("wait_for_tls_and_decoy() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("too many certificates", rate_limit)
        self.assertIn("|| return 0", rate_limit)
        self.assertIn("retry after", rate_limit)
        self.assertIn("HTTP 429", rate_limit)
        self.assertIn("report_acme_rate_limit", tls_check)
        self.assertIn("attempt % 5 == 0", tls_check)
        self.assertIn("Не удаляйте хранилище Caddy", rate_limit)

    def test_panel_service_unit_is_loopback_only_and_hardened(self) -> None:
        target = self.temp / "naiveproxy-panel.service"
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
            f"source {to_msys(SCRIPT)!r}; "
            f"render_panel_service_unit {to_msys(target)!r}; "
            f"cat {to_msys(target)!r}"
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=True,
            timeout=30,
        )
        unit = result.stdout
        self.assertIn("User=naiveproxy-panel", unit)
        self.assertIn("Group=naiveproxy-panel", unit)
        self.assertIn("127.0.0.1:8787", unit)
        self.assertIn("ReadWritePaths=/opt/NaiveProxy/panel-data/auth", unit)
        self.assertIn("ReadOnlyPaths=/opt/NaiveProxy/panel-data\n", unit)
        self.assertNotIn("ReadOnlyPaths=/opt/NaiveProxy/panel-data/panel-status.json", unit)
        self.assertNotIn("SupplementaryGroups=naiveproxy", unit)
        self.assertIn("NoNewPrivileges=true", unit)
        self.assertIn("ProtectSystem=strict", unit)
        self.assertNotIn("0.0.0.0:8787", unit)

    def test_panel_artifacts_are_in_transaction_and_uninstall_allowlist(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        safe_remove = source.split("safe_remove_managed_target() {", 1)[1].split("\n}", 1)[0]
        transaction = source.split("begin_transaction() {", 1)[1].split("\n}", 1)[0]
        rollback = source.split("rollback_transaction() {", 1)[1].split("\n}", 1)[0]
        uninstall = source.split("uninstall_flow() {", 1)[1].split("\n}", 1)[0]
        self.assertIn('"$PANEL_STATE_DIR"', safe_remove)
        self.assertIn('"$PANEL_BIN"', safe_remove)
        self.assertIn('"$PANEL_SERVICE_FILE"', safe_remove)
        self.assertIn("snapshot_target 'panel-state'", transaction)
        self.assertIn("snapshot_target 'panel-binary'", transaction)
        self.assertIn("snapshot_target 'panel-unit'", transaction)
        self.assertIn("restore_target 'panel-state'", rollback)
        self.assertIn("restore_target 'panel-binary'", rollback)
        self.assertIn("restore_target 'panel-unit'", rollback)
        self.assertIn('safe_remove_managed_target "$PANEL_STATE_DIR"', uninstall)
        self.assertIn('safe_remove_managed_target "$PANEL_BIN"', uninstall)
        self.assertIn('safe_remove_managed_target "$PANEL_SERVICE_FILE"', uninstall)

    def test_systemd_candidate_has_service_suffix(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        service_body = source.split("install_candidate_service() {", 1)[
            1
        ].split("\n}", 1)[0]
        self.assertIn("XXXXXX.service", service_body)

    def test_quick_reconfigure_preserves_existing_users(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        quick_body = source.split("collect_quick_configuration() {", 1)[
            1
        ].split("\n}", 1)[0]
        self.assertIn('if [[ "$existing" == \'true\' ]]', quick_body)
        self.assertIn("validate_user_arrays", quick_body)

    def test_decoy_url_rejects_embedded_credentials(self) -> None:
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
            f"source {to_msys(SCRIPT)!r}; "
            "is_valid_decoy_url 'https://user:secret@example.com' && exit 12; "
            "is_valid_decoy_url 'https://example.com/site'"
        )
        subprocess.run(
            [str(BASH), "-lc", code],
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=True,
            timeout=30,
        )

    def test_upstream_url_is_prompted_without_echo(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        upstream_body = source.split("collect_upstream() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn("UPSTREAM_URL=$(prompt_secret", upstream_body)

    def test_probe_domain_is_prompted_without_echo(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        probe_body = source.split("collect_probe_and_pac() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn("PROBE_SECRET=$(prompt_secret", probe_body)

    def test_sensitive_inputs_use_permission_guard(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        settings_body = source.split("load_settings() {", 1)[1].split(
            "\n}", 1
        )[0]
        users_body = source.split("load_users() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn("assert_sensitive_file_security", settings_body)
        self.assertIn("assert_sensitive_file_security", users_body)
    def test_legacy_prebuilt_mode_is_migrated_on_settings_load(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        settings_body = source.split("load_settings() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn('if [[ "$SERVER_BUILD_MODE" == \'upstream_prebuilt\' ]]; then', settings_body)
        self.assertIn("SERVER_BUILD_MODE='source_patched'", settings_body)


    def test_failed_rollback_keeps_transaction_marker(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        rollback_body = source.split("rollback_transaction() {", 1)[
            1
        ].split("\n}", 1)[0]
        failed_branch = rollback_body.split("if (( failed != 0 )); then", 1)[1]
        self.assertIn("return 1", failed_branch)
        self.assertLess(
            rollback_body.index('rm -f -- "$TRANSACTION_FILE"'),
            rollback_body.index("TRANSACTION_ARMED=0"),
        )

    def test_restore_and_firewall_rollback_do_not_mask_stale_state(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        restore_body = source.split("restore_target() {", 1)[1].split(
            "\n}", 1
        )[0]
        firewall_body = source.split("rollback_firewall_rules() {", 1)[
            1
        ].split("\n}", 1)[0]
        begin_body = source.split("begin_transaction() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn("safe_remove_managed_target", restore_body)
        self.assertIn("|| return 1", restore_body)
        self.assertIn("FIREWALL_RULES_ADDED=()", firewall_body)
        self.assertIn("FIREWALL_RULES_REMOVED=()", begin_body)

    def test_cleanup_requires_process_local_claim(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        runtime_body = source.split("cleanup_runtime_dir() {", 1)[1].split(
            "\n}", 1
        )[0]
        build_body = source.split("cleanup_build_area() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn("RUNTIME_CLAIMED == 1", runtime_body)
        self.assertIn("BUILD_CLAIMED == 1", build_body)
        cleanup_body = source.split("cleanup_all() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn("cleanup_runtime_dir || failed=1", cleanup_body)
        self.assertIn("cleanup_build_area || failed=1", cleanup_body)
        self.assertIn("exit 1", cleanup_body)

    def test_firewall_transaction_is_write_ahead(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        add_body = source.split("add_managed_ufw_rule() {", 1)[1].split(
            "\n}", 1
        )[0]
        remove_body = source.split("remove_managed_ufw_rule() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertLess(add_body.index("firewall.added"), add_body.index("ufw allow"))
        self.assertLess(
            remove_body.index("firewall.removed"),
            remove_body.index("ufw --force delete"),
        )

    def test_commit_disarms_only_after_marker_and_status_updates(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        commit_body = source.split("commit_transaction() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertLess(
            commit_body.index('rm -f -- "$TRANSACTION_FILE"'),
            commit_body.index("TRANSACTION_COMMITTED=1"),
        )
        self.assertLess(
            commit_body.index("printf '%s"),
            commit_body.index("TRANSACTION_ARMED=0"),
        )

    def test_drift_checks_permissions_and_secret_artifacts(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        write_body = source.split("write_manifest() {", 1)[1].split(
            "\n}", 1
        )[0]
        verify_body = source.split("verify_manifest_drift() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn('"$MANAGED_KEY"', write_body)
        self.assertIn('"$OUTPUT_DIR"', write_body)
        self.assertIn('"$CONFIG_DIR"', write_body)
        self.assertIn("add_resource(config_root)", write_body)
        self.assertIn("stat.st_uid", verify_body)
        self.assertIn("stat.st_gid", verify_body)
        self.assertIn("stat.st_mode", verify_body)

    def test_dns_rejects_any_foreign_a_record(self) -> None:
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1 NAIVEPROXY_MANAGER_TEST_MODE=1; "
            f"source {to_msys(SCRIPT)!r}; "
            "DOMAIN=proxy.example.com; "
            "resolve_public_ipv4(){ printf '192.0.2.10'; }; "
            "dig(){ if [[ \"$2\" == A ]]; then "
            "printf '192.0.2.10\\n198.51.100.20\\n'; fi; }; "
            "validate_dns"
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=False,
            timeout=30,
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("посторонний IPv4", result.stderr)

    def test_update_snapshot_retention_keeps_manual_and_incomplete_backups(self) -> None:
        root = self.temp / "retention"
        root.mkdir(mode=0o700)
        names = [f"transaction-202612{day:02d}T010101Z-abcdef" for day in range(1, 5)]
        for name in names + ["transaction-20261205T010101Z-abcdef", "panel-users-transaction-20261201T010101Z-abcdef", "a" * 32]:
            path = root / name
            path.mkdir(mode=0o700)
            (path / "payload").mkdir()
            (path / "present.list").write_text("config\n")
            if name != "transaction-20261205T010101Z-abcdef":
                (path / "status").write_text("committed\n")
        old = root / "panel-users-transaction-20261202T010101Z-abcdef"
        old.mkdir(mode=0o700)
        (old/"payload").mkdir(mode=0o700)
        files = ["panel-users","panel-user-policy","panel-settings","panel-caddyfile"]
        (old/"service.state").write_text("service_active=1\n")
        (old/"status").write_text("committed\n")
        (old/"present.list").write_text("\n".join(files)+"\n")
        for item in files:
            (old/"payload"/item).write_text("snapshot")
        marker = self.temp / "transaction.json"
        code = (
            f"export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; source {to_msys(SCRIPT)!r}; "
            f"BACKUP_ROOT={to_msys(root)!r}; TRANSACTION_FILE={to_msys(marker)!r}; "
            f"CURRENT_BACKUP={to_msys(root / names[-1])!r}; LOCK_ACQUIRED=1; "
            'touch "$TRANSACTION_FILE"; '
            'if prune_completed_update_snapshots; then exit 10; fi; '
            f"test -d {to_msys(old)!r} || exit 11; "
            'rm "$TRANSACTION_FILE"; prune_completed_update_snapshots "$CURRENT_BACKUP"; '
            'prune_completed_update_snapshots'
        )
        subprocess.run([str(BASH), "-lc", code], check=True, timeout=30, capture_output=True)
        self.assertEqual({p.name for p in root.iterdir()}, set(names[2:] + [
            "transaction-20261205T010101Z-abcdef",
            "panel-users-transaction-20261201T010101Z-abcdef", "a" * 32]))

    @unittest.skipUnless(shutil.which("flock") and sys.platform.startswith("linux"), "uses flock")
    def test_guard_recovers_only_the_original_abandoned_change(self):
        code = r"""
export NAIVEPROXY_MANAGER_SOURCE_ONLY=1
source "$1"
LOCK_FILE=$2/lock
TRANSACTION_FILE=$2/transaction.json
out="$2/observed"
recover_incomplete_transaction(){ [[ "$LOCK_ACQUIRED" == 1 ]]; echo recovered >>"$out"; }
printf original >"$TRANSACTION_FILE"
digest=$(sha256sum "$TRANSACTION_FILE")
digest=${digest%% *}
(
  exec 8>"$LOCK_FILE"
  flock 8
  (exec 8>&-; recover_if_abandoned "$digest") &
  guard=$!
  sleep 0.1
  [[ ! -e "$out" ]]
  printf newer >"$TRANSACTION_FILE"
  exec 8>&-
  wait "$guard"
)
[[ ! -e "$out" ]]
printf original >"$TRANSACTION_FILE"
(recover_if_abandoned "$digest")
[[ "$(cat "$out")" == recovered ]]
rm "$TRANSACTION_FILE"
(recover_if_abandoned "$digest")
[[ "$(cat "$out")" == recovered ]]
"""
        result = subprocess.run([str(BASH), "-c", code, "_", str(SCRIPT), str(self.temp)],
                                capture_output=True, text=True, timeout=15)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    @unittest.skipUnless(shutil.which("openssl") and sys.platform.startswith("linux"), "uses OpenSSL and GNU utilities")
    def test_signed_bundle_is_checked_even_in_conditional(self):
        # Isolated staging paths. Only the key owner check is stubbed for non-root CI.
        manager = self.temp / "installer.sh"
        manager.write_text(SCRIPT.read_text().replace("/etc/naiveproxy-release.pem", str(self.temp / "pub.pem"))
                           .replace("/var/cache/naiveproxy-releases", str(self.temp / "releases")))
        code = r"""
export NAIVEPROXY_MANAGER_SOURCE_ONLY=1
source "$1"
cd "$2"
BUILD_ROOT="$2/build"
mkdir "$BUILD_ROOT"
stat(){ if [[ "$1" == -c && "$2" == %u ]]; then echo 0; else command stat "$@"; fi; }
openssl genrsa -out private.pem 2048 2>/dev/null
openssl rsa -in private.pem -pubout -out pub.pem 2>/dev/null
export NAIVEPROXY_MANAGER_PINNED_RELEASE=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
commit=$NAIVEPROXY_MANAGER_PINNED_RELEASE
arch=$(uname -m)
mkdir -p "releases/$commit-$arch"
cd "releases/$commit-$arch"
cp "$1" naiveproxy-manager.sh
printf '%s %s\n' "$commit" "$arch" >release
touch caddy-candidate caddy-candidate.cronet.so naiveproxy-panel naiveproxy-manager-bridge
sha256sum release naiveproxy-manager.sh caddy-candidate caddy-candidate.cronet.so naiveproxy-panel naiveproxy-manager-bridge >SHA256SUMS
openssl dgst -sha256 -sign "$2/private.pem" -out SHA256SUMS.sig SHA256SUMS
stage_offline_release || exit 10
[[ -x "$OFFLINE_DIR/naiveproxy-panel" && "$OFFLINE_COMMIT" == "$commit" ]] || exit 11
OFFLINE_DIR=''
printf bad >>naiveproxy-panel
if stage_offline_release; then exit 12; fi
: >naiveproxy-panel
printf bad >SHA256SUMS.sig
if stage_offline_release; then exit 13; fi
"""
        result = subprocess.run([str(BASH), "-c", code, "_", str(manager), str(self.temp)],
                                capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_build_cache_cleanup_precedes_installation(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        builder = source.split("prepare_panel_binary() {", 1)[1].split("\n}", 1)[0]
        self.assertIn('npm_config_cache="${build_dir}/npm-cache"', builder)
        self.assertLess(builder.index('"${frontend_dir}/node_modules"'), builder.index('"$go_bin" test ./...'))
        self.assertLess(builder.index('"$go_bin" build -trimpath'), builder.index('rm -rf --one-file-system -- "$source_root"'))
        apply = source.split("apply_installation() {", 1)[1].split("\n}", 1)[0]
        self.assertLess(apply.index("commit_transaction"), apply.index("prune_completed_update_snapshots"))
        stage = source.split("stage_installed_binary() {", 1)[1].split("\n}", 1)[0]
        self.assertNotIn("mktemp", stage)
        self.assertIn("""printf '%s' "$CADDY_BIN" """.strip(), stage)

    def test_installed_binary_reuse_checks_requested_version(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        stage_body = source.split("stage_installed_binary() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn("CADDY_CORE_VERSION", stage_body)
        self.assertNotIn("v2.11.2", stage_body)
        self.assertIn("caddy_has_user_accounting", stage_body)

    def test_caddy_user_accounting_check_requires_both_directives(self) -> None:
        runtime = self.temp / "runtime"
        runtime.mkdir()
        supports = self.temp / "caddy-supports-accounting"
        supports.write_text(
            "#!/usr/bin/env bash\n"
            'if [[ "$1" == "adapt" ]]; then\n'
            '  grep -q "policy_file" "$3" && grep -q "usage_file" "$3"\n'
            "  exit $?\n"
            "fi\n"
            'if [[ "$1" == "list-modules" ]]; then echo http.handlers.forward_proxy; exit 0; fi\n'
            "exit 1\n",
            encoding="utf-8",
        )
        supports.chmod(0o700)
        rejects = self.temp / "caddy-missing-usage"
        rejects.write_text(
            "#!/usr/bin/env bash\n"
            'if [[ "$1" == "adapt" ]]; then grep -q "usage_file" "$3" && exit 1; exit 0; fi\n'
            'if [[ "$1" == "list-modules" ]]; then echo http.handlers.forward_proxy; exit 0; fi\n'
            "exit 1\n",
            encoding="utf-8",
        )
        rejects.chmod(0o700)
        env = os.environ.copy()
        env.update(
            {
                "NAIVEPROXY_MANAGER_SOURCE_ONLY": "1",
                "NAIVEPROXY_MANAGER_TEST_MODE": "1",
                "NAIVEPROXY_MANAGER_RUNTIME_DIR": str(runtime),
            }
        )
        prefix = (
            f"source {to_msys(SCRIPT)!r}; "
            "LOCK_ACQUIRED=1; ensure_runtime_dir; "
        )
        good = subprocess.run(
            [str(BASH), "-lc", prefix + f"caddy_has_user_accounting {to_msys(supports)!r}"],
            env=env,
            text=True,
            capture_output=True,
            check=False,
            timeout=30,
        )
        self.assertEqual(good.returncode, 0, good.stderr)
        bad = subprocess.run(
            [str(BASH), "-lc", prefix + f"caddy_has_user_accounting {to_msys(rejects)!r}"],
            env=env,
            text=True,
            capture_output=True,
            check=False,
            timeout=30,
        )
        self.assertNotEqual(bad.returncode, 0)

    def test_caddy_cli_sets_managed_environment_without_global_changes(self) -> None:
        fake = self.temp / "caddy-env-check"
        fake.write_text(
            "#!/usr/bin/env bash\n"
            '[[ "$HOME" == "$EXPECTED_CADDY_HOME" && "$XDG_DATA_HOME" == "$HOME" && "$XDG_CONFIG_HOME" == "$HOME" ]] || exit 21\n'
            '[[ "$1" == version ]] || exit 22\n'
            'printf "v2.11.4\\n"\n'
            'exit "${EXPECTED_EXIT:-0}"\n'.replace("\\$", "$"),
            encoding="utf-8",
        )
        fake.chmod(0o700)
        home = self.temp / "managed-caddy"
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
            f"source {to_msys(SCRIPT)!r}; "
            "unset HOME XDG_DATA_HOME XDG_CONFIG_HOME; "
            f"CADDY_DATA_DIR={to_msys(home)!r}; export EXPECTED_CADDY_HOME=\"$CADDY_DATA_DIR\"; "
            f"caddy_cli {to_msys(fake)!r} version; "
            '[[ ! -v HOME && ! -v XDG_DATA_HOME && ! -v XDG_CONFIG_HOME ]]; '
            "export EXPECTED_EXIT=19; "
            f"if caddy_cli {to_msys(fake)!r} version; then exit 99; else [[ $? == 19 ]]; fi"
        )
        result = subprocess.run([str(BASH), "-lc", code], capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(result.stdout.splitlines(), ["v2.11.4", "v2.11.4"])

    @unittest.skipUnless(sys.platform.startswith("linux"), "uses /proc/PID/exe")
    def test_skip_restart_only_for_unchanged_live_services(self) -> None:
        sock = self.temp / "panel.sock"
        code = r"""
export NAIVEPROXY_MANAGER_SOURCE_ONLY=1
source "$1"
CURRENT_BACKUP="$2/backup"
old="$CURRENT_BACKUP/payload"
CONFIG_DIR="$2/config"
SERVICE_FILE="$2/unit"
PANEL_SERVICE_FILE="$2/panel-unit"
BRIDGE_SERVICE_FILE="$2/bridge-unit"
BRIDGE_SOCKET_PATH="$2/panel.sock"
CADDY_CONFIG="$CONFIG_DIR/Caddyfile"
USERS_FILE="$CONFIG_DIR/users.tsv"
ADMIN_RECOVERY_PUBLIC_KEY="$CONFIG_DIR/admin-recovery.pub.pem"
PANEL_AUTH_FILE="$2/panel-state/auth/panel-auth.json"
mkdir -p "$CONFIG_DIR" "$2/panel-state/auth" "$old"
for file in "$SERVICE_FILE" "$PANEL_SERVICE_FILE" "$BRIDGE_SERVICE_FILE" "$CADDY_CONFIG" "$USERS_FILE" "$CONFIG_DIR/egress.nft" "$ADMIN_RECOVERY_PUBLIC_KEY" "$PANEL_AUTH_FILE"; do
  printf initial >"$file"
done
cp -a "$2/"{unit,panel-unit,bridge-unit,config,panel-state} "$old/"
CADDY_BIN=$(readlink "/proc/$$/exe")
PANEL_BIN="$CADDY_BIN"
BRIDGE_BIN="$CADDY_BIN"
SERVICE_WAS_ACTIVE=1
PANEL_SERVICE_WAS_ACTIVE=1
BRIDGE_SERVICE_WAS_ACTIVE=1
test_pid=$$
systemctl() {
  case "$1" in
    show) echo "$test_pid" ;;
    is-active) return 0 ;;
    *) return 1 ;;
  esac
}
can_keep_caddy "$CADDY_BIN" || exit 10
can_keep_manager_service panel || exit 11
can_keep_manager_service bridge || exit 12
for file in "$SERVICE_FILE" "$CADDY_CONFIG" "$USERS_FILE" "$CONFIG_DIR/egress.nft"; do
  printf changed >"$file"
  if can_keep_caddy "$CADDY_BIN"; then exit 13; fi
  printf initial >"$file"
done
if TLS_MODE=existing can_keep_caddy "$CADDY_BIN"; then exit 14; fi
if can_keep_caddy /bin/false; then exit 15; fi
if SERVICE_WAS_ACTIVE=0 can_keep_caddy "$CADDY_BIN"; then exit 16; fi
if PANEL_BIN=/bin/false can_keep_manager_service panel; then exit 17; fi
if BRIDGE_SOCKET_PATH="$2/missing" can_keep_manager_service bridge; then exit 18; fi
printf changed >"$PANEL_AUTH_FILE"
if can_keep_manager_service panel; then exit 19; fi
test_pid=0
if can_keep_caddy "$CADDY_BIN" || can_keep_manager_service bridge; then exit 20; fi
"""
        with socket.socket(socket.AF_UNIX) as listener:
            listener.bind(str(sock))
            result = subprocess.run([str(BASH), "-c", code, "_", to_msys(SCRIPT), to_msys(self.temp)],
                                    capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_auto_parallelism_and_verified_tool_cache(self) -> None:
        code = r"""
export NAIVEPROXY_MANAGER_SOURCE_ONLY=1
source "$1"
[[ $(build_jobs 1000000 8) == 1 && $(build_jobs 2097152 8) == 2 ]]
[[ $(build_jobs 4194304 8) == 4 && $(build_jobs 8388608 2) == 2 ]]
CACHE_ROOT="$2/cache"
mkdir "$CACHE_ROOT"
calls=0
download_file() { calls=$((calls+1)); printf hello >"$2"; }
sha=$(printf hello | sha256sum | cut -d' ' -f1)
verified_tool example "$2/first" "$sha"
verified_tool example "$2/second" "$sha"
[[ $calls == 1 ]]
printf corrupt >"$CACHE_ROOT/$sha"
verified_tool example "$2/third" "$sha"
[[ $calls == 2 && $(cat "$2/third") == hello ]]
"""
        result = subprocess.run([str(BASH), "-c", code, "_", to_msys(SCRIPT), to_msys(self.temp)],
                                capture_output=True, text=True, timeout=10)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_go_fetch_retries_only_transient_failures(self) -> None:
        tool = self.temp / "tool"
        calls = self.temp / "calls"
        tool.write_text(
            "#!/bin/bash\n"
            'echo "$GODEBUG $GOPROXY" >> "$1/calls"\n'
            'if [[ $2 == timeout ]]; then exec sleep 4; fi\n'
            'if [[ $2 == recover && $GODEBUG == *http2client=0 ]]; then exit 0; fi\n'
            'echo "stream error: stream ID 171; INTERNAL_ERROR" >&2\n'
            'if [[ $2 == checksum ]]; then echo "checksum mismatch" >&2; fi\n'
            'exit 19\n',
            encoding="utf-8",
        )
        tool.chmod(0o700)
        for mode, status, count in (("recover", 0, 2), ("network", 19, 2),
                                    ("checksum", 19, 1), ("timeout", 124, 1)):
            with self.subTest(mode=mode):
                calls.write_text("", encoding="utf-8")
                limit = "0.2s" if mode == "timeout" else "3s"
                code = (
                    "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
                    f"source {to_msys(SCRIPT)!r}; "
                    "export GODEBUG=netdns=go GOPROXY=https://private.invalid; "
                    "sleep() { :; }; "
                    f"run_go_fetch {to_msys(self.temp)!r} test {limit} "
                    f"{to_msys(tool)!r} {to_msys(self.temp)!r} {mode}"
                )
                result = subprocess.run([str(BASH), "-c", code], capture_output=True, text=True, timeout=8)
                self.assertEqual(result.returncode, status, result.stderr)
                expected = ["netdns=go https://private.invalid", "netdns=go,http2client=0 https://private.invalid"]
                self.assertEqual(calls.read_text(encoding="utf-8").splitlines(), expected[:count])
                self.assertFalse(list(self.temp.glob("go-fetch.*")))

    def test_xcaddy_build_passes_private_environment_to_child(self) -> None:
        build = self.temp / "build"
        build.mkdir()
        fake_caddy = self.temp / "candidate"
        fake_caddy.write_text(
            "#!/usr/bin/env bash\n"
            '[[ "$HOME" == "$EXPECTED_BUILD_HOME" && -d "$HOME" ]] || exit 21\n'
            '[[ "$XDG_DATA_HOME" == "$HOME" && "$XDG_CONFIG_HOME" == "$HOME" ]] || exit 22\n'
            '[[ ! -v NAIVEPROXY_LIVE_SOCKET && "$1" == version ]] || exit 23\n'
            'printf "candidate version\\n"\n'
            'exit "${EXPECTED_EXIT:-0}"\n',
            encoding="utf-8",
        )
        fake_caddy.chmod(0o700)
        fake_xcaddy = self.temp / "xcaddy"
        fake_xcaddy.write_text(
            "#!/usr/bin/env bash\n"
            '[[ "$1" == build ]] || exit 24\n'
            'exec "$2" version\n',
            encoding="utf-8",
        )
        fake_xcaddy.chmod(0o700)
        command = f"xcaddy_build {to_msys(build)!r} {to_msys(fake_xcaddy)!r} build {to_msys(fake_caddy)!r}"
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
            f"source {to_msys(SCRIPT)!r}; "
            "unset HOME XDG_DATA_HOME XDG_CONFIG_HOME; "
            f"export EXPECTED_BUILD_HOME={to_msys(build / 'build-home')!r}; "
            "export NAIVEPROXY_LIVE_SOCKET=/live/socket; "
            f"{command}; "
            '[[ ! -v HOME && ! -v XDG_DATA_HOME && ! -v XDG_CONFIG_HOME ]]; '
            '[[ "$NAIVEPROXY_LIVE_SOCKET" == /live/socket ]]; '
            "export EXPECTED_EXIT=19; "
            f"if {command}; then exit 99; else [[ $? == 19 ]]; fi"
        )
        result = subprocess.run([str(BASH), "-lc", code], capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        self.assertEqual(result.stdout.splitlines(), ["candidate version", "candidate version"])
        source = SCRIPT.read_text(encoding="utf-8")
        self.assertIn('xcaddy_build "$build_dir" "$xcaddy_bin" build', source)

    def test_caddy_module_check_avoids_pipefail_sigpipe(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        helper = source.split("caddy_has_forwardproxy() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn("modules=$(", helper)
        self.assertNotIn("list-modules --versions 2>/dev/null |", source)

    def test_alpn_check_does_not_capture_nul_bytes_in_bash_variable(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        helper = source.split("verify_h2_alpn() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn('mktemp "${RUNTIME_DIR}/openssl-alpn.', helper)
        self.assertNotIn("output=$(timeout", helper)

    def test_atomic_install_preserves_existing_parent_mode(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        helper = source.split("install_file_atomically() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn('[[ -e "$parent" || -L "$parent" ]]', helper)
        self.assertIn('[[ -d "$parent" && ! -L "$parent" ]]', helper)
        self.assertNotIn('install -d -m 0755 -- "$parent"\n  temp=', helper)

    def test_apt_waits_for_fresh_server_package_lock(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        dependencies = source.split("install_dependencies() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertEqual(dependencies.count("DPkg::Lock::Timeout=300"), 2)

    def test_source_build_pins_goroot_to_downloaded_toolchain(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        build = source.split("prepare_source_built_caddy() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn('export GOROOT="${build_dir}/toolchain/go"', build)
        self.assertIn('export PATH="${GOROOT}/bin:${PATH}"', build)

    def test_standalone_installer_downloads_pinned_forwardproxy_source(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        pin_line = next(
            (line for line in source.splitlines() if line.startswith("readonly FORWARDPROXY_SOURCE_REF=")),
            "",
        )
        source_ref = pin_line.split("'", 2)[1] if pin_line.count("'") >= 2 else ""
        self.assertRegex(source_ref, r"^[0-9a-f]{40}$")
        self.assertIn(
            'https://codeload.github.com/get-rked/NaiveProxy/tar.gz/${FORWARDPROXY_SOURCE_REF}',
            source,
        )

        archive_path = self.temp / "repository-source.tar.gz"
        archive_root = f"NaiveProxy-{source_ref}/vendor/forwardproxy"
        with tarfile.open(archive_path, "w:gz") as archive:
            for name, content in (
                ("go.mod", "module github.com/caddyserver/forwardproxy\\n"),
                ("forwardproxy.go", "package forwardproxy\\n"),
            ):
                payload = content.encode("utf-8")
                entry = tarfile.TarInfo(f"{archive_root}/{name}")
                entry.size = len(payload)
                archive.addfile(entry, io.BytesIO(payload))

        standalone_dir = self.temp / "standalone"
        standalone_dir.mkdir()
        build_dir = self.temp / "build"
        build_dir.mkdir()
        env = os.environ.copy()
        env.update({
            "NAIVEPROXY_MANAGER_SOURCE_ONLY": "1",
            "NAIVEPROXY_MANAGER_TEST_MODE": "1",
            "TEST_ARCHIVE": str(archive_path),
            "TEST_BUILD_DIR": str(build_dir),
        })
        code = (
            f"source {to_msys(SCRIPT)!r}; "
            f"SCRIPT_DIR={to_msys(standalone_dir)!r}; "
            'download_file() { cp -- "$TEST_ARCHIVE" "$2"; }; '
            'resolve_forwardproxy_module "$TEST_BUILD_DIR"; '
            'printf "%s\\n" "$FORWARDPROXY_MODULE_DIR"'
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=True,
            env=env,
            timeout=30,
        )
        module_dir = Path(result.stdout.strip().splitlines()[-1])
        self.assertTrue((module_dir / "go.mod").is_file())
        self.assertTrue((module_dir / "forwardproxy.go").is_file())
        self.assertIn("forwardproxy-source", str(module_dir))

    def test_source_build_reserves_disk_for_cache_and_temporary_swap(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        build = source.split("prepare_source_built_caddy() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn("required_free_kib=5242880", build)
        self.assertIn("required_free_kib=3145728", build)
        self.assertLess(
            build.index("required_free_kib=5242880"),
            build.index('fallocate -l 2G "$BUILD_SWAP_FILE"'),
        )

    def test_status_is_not_full_network_diagnosis(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        main_body = source.split("\nmain() {", 1)[1].split("\n}", 1)[0]
        status_branch = main_body.split("--status)", 1)[1].split(
            "--diagnose)", 1
        )[0]
        self.assertIn("show_installation_status", status_branch)
        self.assertNotIn("diagnose_installation", status_branch)



    def test_panel_route_is_scoped_and_precedes_forward_proxy(self) -> None:
        basepath = "aBcdEF0123456789_aBcdEF0123456789"
        self.write_users([("alice", "Abcdefghijk1_234")])
        config = self.render_config(basepath)
        panel_route = config.index(f'handle_path "/{basepath}/*"')
        proxy_route = config.index("forward_proxy {")
        self.assertLess(panel_route, proxy_route)
        self.assertIn("reverse_proxy 127.0.0.1:8787", config)
        self.assertIn("header_up X-Real-IP {remote_host}", config)
        self.assertIn(f'redir "/{basepath}/" 308', config)


    def test_prepare_plan_artifacts_keeps_files_in_parent_shell(self) -> None:
        runtime = self.temp / "runtime"
        runtime.mkdir()
        env = os.environ.copy()
        env.update({
            "NAIVEPROXY_MANAGER_SOURCE_ONLY": "1",
            "NAIVEPROXY_MANAGER_TEST_MODE": "1",
            "NAIVEPROXY_MANAGER_RUNTIME_DIR": str(runtime),
        })
        code = (
            f"source {to_msys(SCRIPT)!r}; "
            "ensure_runtime_dir() { :; }; "
            "write_plan_json() { printf '%s\\n' plan >$1; }; "
            "write_users_file() { printf '%s\\n' users >$1; }; "
            "render_caddyfile() { printf '%s\\n' '{' '}'; }; "
            "prepare_plan_artifacts; "
            "test -s $PREPARED_PLAN_FILE && "
            "test -s $PREPARED_USERS_FILE && "
            "test -s $PREPARED_CADDY_FILE"
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            env=env,
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=False,
            timeout=30,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(len(list(runtime.glob("plan.*"))), 1)
        self.assertEqual(len(list(runtime.glob("users.*"))), 1)
        self.assertEqual(len(list(runtime.glob("Caddyfile.*"))), 1)

    def test_plan_artifacts_are_not_created_in_process_subshells(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        self.assertNotIn("mapfile -t artifacts < <(prepare_plan_artifacts)", source)
        helper = source.split("prepare_plan_artifacts() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("PREPARED_PLAN_FILE=$(mktemp", helper)
        self.assertNotIn("printf '%s\\n%s\\n%s\\n'", helper)


    def test_cleanup_all_preserves_manager_exit_status(self) -> None:
        env = os.environ.copy()
        env["NAIVEPROXY_MANAGER_SOURCE_ONLY"] = "1"
        code = (
            f"source {to_msys(SCRIPT)!r}; "
            "trap cleanup_all EXIT; "
            "exit 23"
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            env=env,
            text=True,
            capture_output=True,
            check=False,
            timeout=30,
        )
        self.assertEqual(result.returncode, 23, result.stderr)

    def test_cleanup_all_does_not_remove_parent_runtime_from_subshell(self) -> None:
        runtime = self.temp / "runtime-subshell-cleanup"
        env = os.environ.copy()
        env.update({
            "NAIVEPROXY_MANAGER_SOURCE_ONLY": "1",
            "NAIVEPROXY_MANAGER_TEST_MODE": "1",
            "NAIVEPROXY_MANAGER_RUNTIME_DIR": str(runtime),
        })
        code = (
            f"source {to_msys(SCRIPT)!r}; "
            "LOCK_ACQUIRED=1; ensure_runtime_dir; "
            "( cleanup_all ); "
            '[[ -d "$RUNTIME_DIR" && -f "$RUNTIME_DIR/.owner" ]]'
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            env=env,
            text=True,
            capture_output=True,
            check=False,
            timeout=30,
        )
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_runtime_dir_revalidates_stale_claim(self) -> None:
        runtime = self.temp / "runtime-stale-claim"
        env = os.environ.copy()
        env.update({
            "NAIVEPROXY_MANAGER_SOURCE_ONLY": "1",
            "NAIVEPROXY_MANAGER_TEST_MODE": "1",
            "NAIVEPROXY_MANAGER_RUNTIME_DIR": str(runtime),
        })
        code = (
            f"source {to_msys(SCRIPT)!r}; "
            "LOCK_ACQUIRED=1; ensure_runtime_dir; "
            'rm -rf -- "$RUNTIME_DIR"; '
            "ensure_runtime_dir; "
            '[[ -d "$RUNTIME_DIR" && -f "$RUNTIME_DIR/.owner" ]]'
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            env=env,
            text=True,
            capture_output=True,
            check=False,
            timeout=30,
        )
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_runtime_dir_adopts_empty_systemd_directory(self) -> None:
        runtime = self.temp / "runtime-systemd"
        runtime.mkdir(mode=0o750)
        env = os.environ.copy()
        env.update({
            "NAIVEPROXY_MANAGER_SOURCE_ONLY": "1",
            "NAIVEPROXY_MANAGER_TEST_MODE": "1",
            "NAIVEPROXY_MANAGER_RUNTIME_DIR": str(runtime),
        })
        code = (
            f"source {to_msys(SCRIPT)!r}; "
            "LOCK_ACQUIRED=1; "
            "ensure_runtime_dir; "
            'test "$RUNTIME_CLAIMED" = 1 && '
            'grep -Fxq "$APP_ID" "$RUNTIME_DIR/.owner"'
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            env=env,
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=False,
            timeout=30,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((runtime / ".owner").read_text(encoding="utf-8"), "naiveproxy-manager\n")
        self.assertEqual((runtime / ".owner").stat().st_mode & 0o777, 0o600)

    def test_runtime_dir_refuses_to_adopt_nonempty_unmarked_directory(self) -> None:
        runtime = self.temp / "runtime-unmarked-nonempty"
        runtime.mkdir(mode=0o750)
        sentinel = runtime / "keep-me"
        sentinel.write_text("do not delete", encoding="utf-8")
        env = os.environ.copy()
        env.update({
            "NAIVEPROXY_MANAGER_SOURCE_ONLY": "1",
            "NAIVEPROXY_MANAGER_TEST_MODE": "1",
            "NAIVEPROXY_MANAGER_RUNTIME_DIR": str(runtime),
        })
        code = (
            f"source {to_msys(SCRIPT)!r}; "
            "LOCK_ACQUIRED=1; "
            "ensure_runtime_dir"
        )
        result = subprocess.run(
            [str(BASH), "-lc", code],
            env=env,
            text=True,
            encoding="utf-8",
            errors="replace",
            capture_output=True,
            check=False,
            timeout=30,
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("содержит неизвестные файлы", result.stderr)
        self.assertEqual(sentinel.read_text(encoding="utf-8"), "do not delete")

    def test_panel_basepath_extraction_matches_rendered_route(self) -> None:
        basepath = "aBcdEF0123456789_aBcdEF0123456789"
        self.write_users([("alice", "Abcdefghijk1_234")])
        config = self.render_config(basepath)
        path = self.temp / "Caddyfile"
        path.write_text(config)
        command = [os.environ["NAIVEPROXY_MANAGER_BRIDGE_BIN"], "--local", "basepath", str(path)]
        self.assertEqual(subprocess.check_output(command, text=True).strip(), basepath)
        path.write_text(config + config)
        self.assertNotEqual(subprocess.run(command,capture_output=True).returncode, 0)

    def test_panel_route_rejects_untrusted_basepath(self) -> None:
        self.write_users([])
        result = self.run_manager(
            "--internal-render-config",
            to_msys(self.plan_path),
            to_msys(self.users_path),
            "../not-a-secret",
            check=False,
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("invalid panel base path", result.stderr)

    def test_empty_user_list_retains_closed_live_handler(self) -> None:
        self.write_users([])
        config = self.render_config()
        self.assertIn("forward_proxy {", config)
        self.assertIn("live_users", config)
        self.assertNotIn("basic_auth ", config)
        self.assertIn("probe_resistance ", config)
        self.assertIn("file_server", config)

    def test_empty_user_list_is_valid(self) -> None:
        self.write_users([])
        result = self.run_manager(
            "--internal-validate-settings",
            to_msys(self.plan_path),
            to_msys(self.users_path),
        )
        self.assertEqual(result.stdout.strip(), "OK")

    def test_transport_toggles_control_server_and_exports(self) -> None:
        self.assertNotIn("uot_v2", self.render_config())
        self.write_plan(base_plan(server__uot=True, server__tfo=False))
        self.assertIn("uot_v2", self.render_config())
        output = self.temp / "transport"
        output.mkdir()
        self.run_manager(
            "--internal-render-clients",
            to_msys(self.plan_path),
            to_msys(self.users_path),
            to_msys(output),
        )
        shadow = (output / "shadowrocket-001-alice.uri").read_text()
        self.assertIn("?padding=1&uot=2#alice", shadow)
        self.assertIn("?padding=1&uot=2#alice", (output / "naive-001-alice.uri").read_text())
        self.assertNotIn("tfo=", shadow)
        outbound = json.loads((output / "sing-box-001-alice-h2.json").read_text())["outbounds"][0]
        self.assertEqual(outbound["udp_over_tcp"], {"enabled": True, "version": 2})
        self.assertNotIn("tcp_fast_open", outbound)

    def test_client_bundle_exports_shadowrocket_and_naive_qr_links(self) -> None:
        self.write_users([("alice", "Abcdefghijk1_234")])
        output = self.temp / "bundle"
        output.mkdir()
        self.run_manager(
            "--internal-render-clients",
            to_msys(self.plan_path),
            to_msys(self.users_path),
            to_msys(output),
        )
        import base64
        shadow = (output / "shadowrocket-001-alice.uri").read_text(encoding="utf-8").strip()
        scheme, remainder = shadow.split("://", 1)
        self.assertEqual(scheme, "http2")
        encoded, query = remainder.split("?", 1)
        decoded = base64.b64decode(encoded).decode("utf-8")
        self.assertEqual(decoded, "alice:Abcdefghijk1_234@proxy.example.com:443")
        self.assertTrue(query.startswith("padding=1&tfo=1#alice"))
        naive = (output / "naive-001-alice.uri").read_text(encoding="utf-8").strip()
        self.assertTrue(naive.startswith("naive+https://alice:Abcdefghijk1_234@proxy.example.com:443?padding=1&tfo=1#alice"))
        self.assertEqual((output / "naive-001-alice.png").read_bytes()[:8], b"\x89PNG\r\n\x1a\n")
        self.assertEqual((output / "shadowrocket-001-alice.png").read_bytes()[:8], b"\x89PNG\r\n\x1a\n")

    def test_empty_client_bundle_does_not_create_credentials_or_qr(self) -> None:
        self.write_users([])
        output = self.temp / "bundle"
        output.mkdir()
        self.run_manager(
            "--internal-render-clients",
            to_msys(self.plan_path),
            to_msys(self.users_path),
            to_msys(output),
        )
        report = (output / "clients.txt").read_text(encoding="utf-8")
        self.assertIn("No client accounts are configured.", report)
        self.assertFalse(any(path.suffix == ".png" for path in output.iterdir()))

    def test_root_bridge_service_is_isolated_and_transactional(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        unit = source.split("render_bridge_service_unit() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("User=root", unit)
        self.assertIn("Group=${PANEL_GROUP}", unit)
        self.assertIn("RuntimeDirectoryMode=0750", unit)
        self.assertIn("RuntimeDirectoryPreserve=restart", unit)
        self.assertIn("ReadWritePaths=${INSTALL_ROOT}", unit)
        self.assertIn("/etc/systemd/system", unit)
        self.assertIn("${STATE_DIR}", unit)
        self.assertIn("${BACKUP_ROOT}", unit)
        self.assertIn("InaccessiblePaths=/etc/shadow /etc/gshadow /etc/ssh", unit)
        self.assertNotIn("PANEL_AUTH_FILE", unit)
        self.assertIn("RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6", unit)
        self.assertIn("IPAddressDeny=any", unit)
        self.assertIn("IPAddressAllow=localhost", unit)
        self.assertIn("CapabilityBoundingSet=CAP_CHOWN CAP_DAC_READ_SEARCH", unit)
        self.assertIn("SupplementaryGroups=${SERVICE_GROUP}", unit)
        self.assertIn("InaccessiblePaths=/etc/shadow /etc/gshadow /etc/ssh", unit)
        self.assertIn("TimeoutStopSec=90s", unit)
        self.assertIn("KillMode=control-group", unit)
        caddy_unit = source.split("render_service_unit() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("TimeoutStopSec=35s", caddy_unit)
        self.assertIn("KillMode=control-group", caddy_unit)
        self.assertIn("-manager-command ${SELF_INSTALL_PATH}", unit)
        self.assertIn("-clients-dir ${OUTPUT_DIR}", unit)
        self.assertIn("NoNewPrivileges=true", unit)
        self.assertIn("RestrictSUIDSGID=true", unit)
        self.assertIn('snapshot_target \'bridge-binary\' "$BRIDGE_BIN"', source)
        self.assertIn('snapshot_target \'bridge-unit\' "$BRIDGE_SERVICE_FILE"', source)
        self.assertIn('restore_target \'bridge-binary\' "$BRIDGE_BIN"', source)
        self.assertIn('restore_target \'bridge-unit\' "$BRIDGE_SERVICE_FILE"', source)
        self.assertIn('systemctl restart "$BRIDGE_SERVICE_NAME"', source)
        transaction = source.split("begin_panel_user_transaction() {", 1)[1].split("\n}\n\nrestore_panel_user_target", 1)[0]
        self.assertIn('snapshot_target \'panel-settings\' "$SETTINGS_FILE"', transaction)
        self.assertIn('snapshot_target \'panel-users\' "$USERS_FILE"', transaction)
        self.assertIn('snapshot_target \'panel-caddyfile\' "$CADDY_CONFIG"', transaction)
        self.assertNotIn("$CONFIG_DIR", transaction)
        self.assertNotIn("$MANAGED_KEY", transaction)
        drift = source.split("verify_panel_user_drift() {", 1)[1].split("\n}\n\ninstall_panel_user_manifest", 1)[0]
        self.assertIn("assert_sensitive_file_security", drift)
        self.assertNotIn("$MANAGED_KEY", drift)
        self.assertNotIn("$CADDY_DATA_DIR", drift)
        apply = source.split("apply_panel_user_state() {", 1)[1].split("\n}\n\nvalidate_panel_user_change_request", 1)[0]
        self.assertIn("validate_panel_user_candidate", apply)
        self.assertIn("run_panel_user_health_checks", apply)
        self.assertNotIn("validate_live_candidate", apply)
        self.assertIn("install_panel_user_manifest", apply)
        self.assertIn("live_user_change", apply)
        self.assertNotIn("systemctl restart", apply)
        reset = source.split("panel_user_reset_traffic() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("live_user_change users.reset-traffic", reset)
        self.assertNotIn("systemctl restart", reset)


    def test_connection_apply_with_stale_exports_and_no_external_dns(self) -> None:
        root = self.temp / "server"
        for name in ("config", "clients", "panel-data", "data", "run"):
            (root / name).mkdir(parents=True)
        (root / "config/settings.json").write_bytes(self.plan_path.read_bytes())
        (root / "config/users.tsv").write_text("")
        opts = {"user_agent":"Test/1", "mtu":1390, "keepalive":30, "bbr":True, "quic":False}
        script = r"""
export NAIVEPROXY_MANAGER_SOURCE_ONLY=1 NAIVEPROXY_MANAGER_TEST_MODE=1
export NAIVEPROXY_MANAGER_INSTALL_ROOT="$2" NAIVEPROXY_MANAGER_RUNTIME_DIR="$2/run"
export NAIVEPROXY_MANAGER_CADDY_BIN=/bin/true
source "$1"
noninteractive_guard(){ :; }
caddy_has_forwardproxy(){ :; }
dig(){ exit 98; }
service_is_active(){ return 0; }
systemctl(){ echo "$1 $2" >>"$INSTALL_ROOT/calls"; }
run_panel_user_health_checks(){ echo health >>"$INSTALL_ROOT/calls"; [[ "$FAIL_HEALTH" != fail ]]; }
socket_lines(){ :; }
# The isolated transaction must never invoke the runner's firewall.
ufw(){
  case "$1" in
    status) echo 'Status: active' ;;
    show) echo "ufw allow 443/tcp comment 'naiveproxy-manager'" ;;
    *) printf '%s ' "$@" >>"$INSTALL_ROOT/ufw-events" ;;
  esac
}
FAIL_HEALTH=${3:-ok}
trap 'handle_error $? $LINENO "$BASH_COMMAND"' ERR
install_file_atomically(){ cp "$1" "$2"; chmod "$3" "$2"; }
install(){ if [[ "$1" == -d ]]; then mkdir -p -- "${!#}"; else command install "$@"; fi; }
chown(){ :; }
if [[ ! -e "$MANIFEST_FILE" ]]; then
  render_caddyfile "$SETTINGS_FILE" "$USERS_FILE" aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa >"$CADDY_CONFIG"
  render_panel_status "$SETTINGS_FILE" "$USERS_FILE" "$PANEL_STATUS_FILE"
  echo obsolete >"$OUTPUT_DIR/old.uri"
  write_manifest "$MANIFEST_FILE"
  rm "$OUTPUT_DIR/old.uri"
fi
panel_connection_change_command
verify_manifest_drift
"""
        for uot in (False, True):
            payload = {"domain":"proxy.example.com","http3":False,"uot":uot,
                       "tfo":False,"client_options":json.dumps(opts)}
            if uot:
                payload["listen_port"] = 8443
            result = subprocess.run([str(BASH), "-c", script, "_", str(SCRIPT), str(root)],
                input=json.dumps({"operation":"connection.update","payload":payload}),
                text=True, capture_output=True, timeout=30)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertTrue(json.loads(result.stdout)["ok"])
            status = json.loads((root / "panel-data/panel-status.json").read_text())
            self.assertEqual(status["server"]["client"], opts)
            self.assertEqual(status["server"]["uot"], uot)
            self.assertEqual(status["server"]["listen_port"], 8443 if uot else 443)
            self.assertEqual(status["connections"][0]["port"], 8443 if uot else 443)
            calls = root / "calls"
            if uot:
                self.assertEqual(calls.read_text().splitlines(), ["restart naiveproxy-caddy.service", "health"])
            else:
                self.assertFalse(calls.exists())

        events = (root / "ufw-events").read_text()
        self.assertIn("allow 8443/tcp", events)
        self.assertIn("--force delete allow 443/tcp", events)
        self.assertNotIn("8443/udp", events)
        before = (root / "config/settings.json").read_bytes()
        payload["uot"] = False
        payload["listen_port"] = 443
        def apply_again():
            return subprocess.run([str(BASH), "-c", script, "_", str(SCRIPT), str(root), "fail"],
                input=json.dumps({"operation":"connection.update","payload":payload}),
                text=True, capture_output=True, timeout=30)
        failed = apply_again()
        self.assertEqual(failed.returncode, 66, failed.stderr)
        self.assertEqual((root / "config/settings.json").read_bytes(), before)
        self.assertIn("uot_v2", (root / "config/Caddyfile").read_text())
        self.assertEqual(calls.read_text().splitlines()[-1], "restart naiveproxy-caddy.service")
        (root / "config/Caddyfile").write_text("external edit")
        drift = apply_again()
        self.assertEqual(drift.returncode, 62, drift.stderr)
        self.assertEqual((root / "config/Caddyfile").read_text(), "external edit")

    def test_panel_connection_updates_are_dns_validated_and_transactional(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        parser = source.split("parse_panel_connection_change_request() {", 1)[1].split(
            "\n}", 1
        )[0]
        apply = source.split("apply_panel_connection_state() {", 1)[1].split(
            "\n}", 1
        )[0]
        command = source.split("panel_connection_change_command() {", 1)[1].split(
            "\n}", 1
        )[0]
        self.assertIn("manager_local connection.update", parser)
        binary = os.environ["NAIVEPROXY_MANAGER_BRIDGE_BIN"]
        for payload in ('"http3":"false"', '"http3":true,"http3":false', '"http3":null'):
            raw = '{"operation":"connection.update","payload":{"domain":"proxy.example.com",' + payload + '}}'
            self.assertNotEqual(subprocess.run([binary, "--local", "connection.update"],input=raw,
                                               text=True, capture_output=True).returncode, 0)
        self.assertIn("validate_connection_dns", apply)
        self.assertNotIn("validate_dns", apply)
        cli = source.split("change_panel_domains_flow() {", 1)[1].split("\n}", 1)[0]
        self.assertLess(cli.index("validate_dns"), cli.index("apply_panel_connection_state"))
        for required in (
            "verify_manifest_drift",
            "begin_transaction",
            "install_candidate_config",
            "validate_panel_user_candidate",
            "apply_firewall",
            "wait_for_tls_and_decoy",
            "run_panel_user_health_checks",
            "replace_client_bundle",
            "install_manifest",
            "commit_transaction",
        ):
            self.assertIn(required, apply)
        self.assertLess(command.index("PREVIOUS_DOMAIN=$DOMAIN"), command.index("DOMAIN=" + "${PANEL_CONNECTION_REQUEST_FIELDS[0]}"))

    def test_panel_connection_updates_are_exposed_only_through_manager_bridge(self) -> None:
        routes = (PROJECT / "panel" / "routes.go").read_text(encoding="utf-8")
        handler = (PROJECT / "panel" / "connections.go").read_text(encoding="utf-8")
        client = (PROJECT / "panel" / "manager_client.go").read_text(encoding="utf-8")
        bridge = (PROJECT / "panel" / "cmd" / "manager-bridge" / "main.go").read_text(encoding="utf-8")
        self.assertIn(
            'POST /api/connection/update", s.auth.require(s.auth.csrf(http.HandlerFunc(s.updateConnection)))',
            routes,
        )
        self.assertIn('(panelServices{manager: s.manager}).UpdateConnection', handler)
        self.assertRegex(client, r'(?m)^\s*"connection\.update":\s*true,\s*$')
        self.assertIn('case "connection.update":', bridge)
        self.assertIn('b.runConnectionChange(id, encoded)', bridge)


    def test_vite_dist_check_with_pipefail(self):
        dist = self.temp / ("panel build " + "x" * 100) / "web" / "dist"
        assets = dist / "assets"
        assets.mkdir(parents=True)
        index = dist / "index.html"
        index.write_text("<html></html>")
        script = """
export NAIVEPROXY_MANAGER_SOURCE_ONLY=1
source "$1"
set -o pipefail
verify_vite_dist "$2"
"""

        def check(missing=None):
            result = subprocess.run([str(BASH), "-c", script, "_", str(SCRIPT), str(dist)],
                                    capture_output=True, text=True, timeout=15)
            self.assertNotIn("Broken pipe", result.stderr)
            if missing is None:
                self.assertEqual(result.returncode, 0, result.stderr)
            else:
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(missing, result.stderr)

        css = assets / "main.css"
        js = assets / "main.js"
        css.write_text("body{}")
        js.touch()
        check("*.js")
        js.write_text("export {}")
        check()
        # More output than a pipe buffer if the entire directory is printed.
        for i in range(1024):
            (assets / f"chunk-{i}.js").write_text("export {}")
        check()
        css.write_text("")
        check("*.css")
        css.unlink()
        check("*.css")
        index.unlink()
        check("index.html")

    def test_installer_uses_migrated_panel_release_for_install_and_update(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        self.assertRegex(source, r"readonly PANEL_SOURCE_REF='refs/heads/[A-Za-z0-9._/-]+'")
        self.assertIn('codeload.github.com/get-rked/NaiveProxy/tar.gz/${PREPARED_PANEL_COMMIT}', source)
        panel_builder = source.split("prepare_panel_binary() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("PANEL_SOURCE_REF", panel_builder)
        self.assertIn('"$node_bin" "$npm_bin" install', panel_builder)
        self.assertIn('"$node_bin" "$npm_bin" run build', panel_builder)
        self.assertIn('"$node_bin" "$npm_bin" test ||', panel_builder)
        self.assertLess(panel_builder.index('"$node_bin" "$npm_bin" test ||'),
                        panel_builder.index('"$node_bin" "$npm_bin" run build'))
        self.assertIn('verified_tool "https://nodejs.org/', panel_builder)
        self.assertIn('"$node_archive" "$node_sha"', panel_builder)
        helper = source.split("verified_tool() {", 1)[1].split("\n}", 1)[0]
        self.assertIn('verify_download "$file" "$digest"', helper)
        self.assertIn('sha256sum "$cached"', helper)
        self.assertIn("Vite", panel_builder)
        self.assertIn('"$go_bin" test ./... -count=1 ||', panel_builder)
        self.assertLess(panel_builder.index('"$go_bin" test ./... -count=1 ||'),
                        panel_builder.index('"$go_bin" build -trimpath'))
        self.assertIn('"$go_bin" build -trimpath', panel_builder)
        self.assertEqual(panel_builder.count('"$go_bin" build -trimpath'), 2)

        interactive_install = source.split("run_install_flow() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("prepare_panel_binary", interactive_install)
        self.assertLess(interactive_install.index("prepare_panel_binary"),
                        interactive_install.index("apply_installation"))

        noninteractive_update = source.split("apply_noninteractive_loaded_plan() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("prepare_panel_binary", noninteractive_update)
        self.assertLess(noninteractive_update.index("prepare_panel_binary"),
                        noninteractive_update.index("apply_installation"))
        self.assertNotIn("stage_installed_panel_binary", noninteractive_update)
        self.assertIn("prepare_panel_auth_candidate", noninteractive_update)

    def test_failed_panel_tests_stop_build_even_in_conditional_context(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        builder = source.split("prepare_panel_binary() {", 1)[1].split("\n}", 1)[0]
        # Execute the real production command groups with fake toolchains.
        # A failing test followed by a successful build must never succeed.
        frontend = builder.split("  info 'Устанавливаю зависимости frontend.'\n", 1)[1].split(
            '  [[ -s "${source_dir}/web/dist/index.html" ]]', 1)[0]
        backend = builder.split('    cd "$source_dir" ||', 1)[1].split(
            '  PREPARED_PANEL_CANDIDATE=', 1)[0]
        backend = '  (\n    cd "$source_dir" ||' + backend
        prefix = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
            f"source {to_msys(SCRIPT)!r}; "
            f"build_dir={to_msys(self.temp)!r}; source_dir=$build_dir; frontend_dir=$build_dir; "
            "node_root=$build_dir; node_bin=bash; npm_bin=$build_dir/fake-tool; "
            "go_bin=$build_dir/fake-tool; go_env=(); "
        )
        fake = self.temp / "fake-tool"
        fake.write_text(
            "#!/usr/bin/env bash\n"
            'printf "tool:%s\\n" "$1"\n'
            'if [[ "$1" == test ]]; then exit 17; fi\n'
            'exit 0\n', encoding="utf-8")
        fake.chmod(0o700)
        for label, group in (("frontend", frontend), ("backend", backend)):
            with self.subTest(stage=label):
                code = prefix + "\nexercise() {\n" + group + "\nprintf 'UNSAFE_CONTINUATION\\n'\n}\n" + (
                    "if exercise; then exit 99; else exit 17; fi\n")
                result = subprocess.run([str(BASH), "-lc", code], capture_output=True,
                                        text=True, timeout=30)
                self.assertEqual(result.returncode, 17, result.stdout + result.stderr)
                self.assertIn("tool:test", result.stdout)
                self.assertNotIn("tool:build", result.stdout)
                self.assertNotIn("tool:run", result.stdout)
                self.assertNotIn("UNSAFE_CONTINUATION", result.stdout)
                self.assertNotIn("пройдены", result.stdout)

    def test_installation_rejects_unverified_panel_before_transaction(self) -> None:
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
            f"source {to_msys(SCRIPT)!r}; "
            "ensure_service_identity(){ echo UNSAFE_MUTATION; }; "
            "ensure_panel_identity(){ echo UNSAFE_MUTATION; }; "
            "begin_transaction(){ echo UNSAFE_TRANSACTION; }; "
            "update_progress(){ :; }; "
            "if apply_installation dummy dummy dummy dummy; then exit 99; else exit 17; fi"
        )
        result = subprocess.run([str(BASH), "-lc", code], capture_output=True, text=True, timeout=30)
        self.assertEqual(result.returncode, 17, result.stdout + result.stderr)
        self.assertNotIn("UNSAFE_", result.stdout)

    def test_panel_update_preserves_existing_admin_auth_state(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        auth = source.split("prepare_panel_auth_candidate() {", 1)[1].split("\n}", 1)[0]
        self.assertIn('if [[ -f "$PANEL_AUTH_FILE" && ! -L "$PANEL_AUTH_FILE" ]]', auth)
        self.assertIn('install -m 0600 -o root -g root -- "$PANEL_AUTH_FILE" "$PANEL_AUTH_CANDIDATE"', auth)
        transaction = source.split("begin_transaction() {", 1)[1].split("\n}", 1)[0]
        rollback = source.split("rollback_transaction() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("snapshot_target 'panel-state'", transaction)
        self.assertIn("restore_target 'panel-state'", rollback)


    def test_update_layout_and_client_export_preserve_routing_file(self) -> None:
        root = self.temp / "installed"
        state = root / "panel-data"
        state.mkdir(parents=True)
        routing = state / "client-routing.json"
        # Test both a deliberately empty table and a customized ordered table.
        configs = [
            {"routing_version": 2, "enabled": False, "rules": [], "block_torrent": False},
            {"routing_version": 2, "enabled": True, "rules": [
                {"action": "proxy", "kind": "domain", "value": "custom.example.org"},
                {"action": "block", "kind": "geo", "value": "by"},
            ], "block_torrent": False, "direct_dns": "8.8.8.8", "proxy_dns": "9.9.9.9"},
        ]
        # Exercise the actual filesystem functions in a disposable directory;
        # strip ownership options to allow running as an unprivileged CI user.
        code = r'''
install(){
  local -a args=()
  while (( $# )); do
    case "$1" in
      -o|-g) shift 2 ;;
      *) args+=("$1"); shift ;;
    esac
  done
  command install "${args[@]}"
}
chown(){ :; }
stage_client_bundle(){ printf 'test export\n' >"$3/client.txt"; }
install_layout
replace_client_bundle "$SETTINGS_FILE" "$USERS_FILE"
'''
        env = dict(os.environ, NAIVEPROXY_MANAGER_SOURCE_ONLY="1",
                   NAIVEPROXY_MANAGER_TEST_MODE="1",
                   NAIVEPROXY_MANAGER_INSTALL_ROOT=to_msys(root),
                   NAIVEPROXY_MANAGER_PANEL_STATE_DIR=to_msys(state))
        for config in configs:
            with self.subTest(config=config):
                raw = (json.dumps(config, indent=2) + "\n").encode()
                routing.write_bytes(raw)
                routing.chmod(0o600)
                command = f"source {to_msys(SCRIPT)!r};\n" + code
                result = subprocess.run([str(BASH), "-lc", command], env=env,
                                        capture_output=True, text=True, timeout=30)
                self.assertEqual(result.returncode, 0, result.stderr)
                self.assertEqual(routing.read_bytes(), raw)
                self.assertTrue((root / "clients" / "client.txt").is_file())

    def test_cli_migration_and_cleanup_boundaries(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        self.assertIn("/usr/local/bin/naiveproxy-manager", source)
        manager = source.split("management_main() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("cli_users_flow", manager)
        self.assertNotIn("acquire_lock", manager)
        locked = source.split("management_locked_action() {", 1)[1].split("\n}", 1)[0]
        self.assertLess(locked.index("acquire_lock"), locked.index('"$@"'))
        self.assertIn("exec 9>&-", locked)
        self.assertIn("LOCK_ACQUIRED=0", locked)
        self.assertNotIn("add_users_flow()", source)
        self.assertNotIn("rotate_user_flow()", source)
        cleanup = source.split("cleanup_managed_garbage() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("cleanup_build_area", cleanup)
        self.assertIn("cleanup_runtime_dir", cleanup)
        self.assertNotIn("BACKUP_ROOT", cleanup)
        uninstall = source.split("uninstall_flow() {", 1)[1].split("\n}", 1)[0]
        self.assertIn('safe_remove_managed_target "$OUTPUT_DIR"', uninstall)
        self.assertNotIn('safe_remove_managed_target "$BACKUP_ROOT"', uninstall)
        self.assertIn('remove_legacy_management_link', uninstall)
        health = source.split("diagnose_installation() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("manager_local diagnose", health)
        checks = (PROJECT / "panel/internal/manager/diagnostics.go").read_text()
        for check in ('probe("dns")', 'probe("alpn")', 'probe("listeners")', 'connect(plan, users, policy)',
                      'sock.cli("health", nil)', '"api/status", "401"', 'diagnostics.local', 'verify_hostname'):
            self.assertIn(check, checks)

    def test_legacy_cli_link_removed_only_when_managed(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            env = dict(os.environ)
            env["NAIVEPROXY_MANAGER_SOURCE_ONLY"] = "1"
            env["NAIVEPROXY_MANAGER_LEGACY_MANAGEMENT_PATH"] = to_msys(Path(tmp) / "old")
            env["NAIVEPROXY_MANAGER_MANAGEMENT_PATH"] = to_msys(Path(tmp) / "new")
            env["NAIVEPROXY_MANAGER_SELF_PATH"] = to_msys(Path(tmp) / "manager")
            code = (
                f"source {to_msys(SCRIPT)!r}; "
                'touch "$SELF_INSTALL_PATH"; ln -s "$SELF_INSTALL_PATH" "$LEGACY_MANAGEMENT_COMMAND_PATH"; '
                'remove_legacy_management_link; [[ ! -L "$LEGACY_MANAGEMENT_COMMAND_PATH" ]]; '
                'ln -s /unrelated "$LEGACY_MANAGEMENT_COMMAND_PATH"; remove_legacy_management_link; '
                '[[ -L "$LEGACY_MANAGEMENT_COMMAND_PATH" ]]'
            )
            subprocess.run([str(BASH), "-lc", code], env=env, check=True, timeout=30)


    @unittest.skipUnless(hasattr(socketserver, "UnixStreamServer"), "Unix socket required")
    def test_cli_uses_same_bridge_operations_and_waits_for_completion(self) -> None:
        received = []
        class Handler(socketserver.StreamRequestHandler):
            def handle(self):
                req = json.loads(self.rfile.readline())
                received.append(req)
                if req["operation"] == "operation.status":
                    data = {"status": "succeeded"}
                elif req["operation"] == "users.update":
                    data = {"status": "updated"}
                else:
                    data = {"operation_id": "a" * 64, "status": "accepted"}
                self.wfile.write((json.dumps({"ok": True, "data": data}) + "\n").encode())
        with tempfile.TemporaryDirectory() as tmp:
            path = str(Path(tmp) / "bridge.sock")
            with socketserver.UnixStreamServer(path, Handler) as server:
                thread = threading.Thread(target=server.serve_forever, daemon=True)
                thread.start()
                try:
                    code = (
                        "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
                        f"source {to_msys(SCRIPT)!r}; BRIDGE_SOCKET_PATH={path!r}; "
                        "cli_bridge users.create alice TestPassword123 2027-01-01T00:00:00Z 1073741824 true; "
                        "cli_bridge users.rename alice bob ''; "
                        "cli_bridge users.rotate bob NewPassword12345; "
                        "cli_bridge users.update bob '' 0 false; "
                        "cli_bridge users.update bob __keep__ __keep__ true; "
                        "cli_bridge users.reset-traffic bob; cli_bridge users.delete bob"
                    )
                    subprocess.run([str(BASH), "-lc", code], check=True, timeout=30, capture_output=True)
                finally:
                    server.shutdown()
                    thread.join(timeout=3)
        ops = [req["operation"] for req in received]
        self.assertEqual(ops, ["users.create", "operation.status", "users.rename", "operation.status", "users.rotate", "operation.status", "users.update", "users.update", "users.reset-traffic", "operation.status", "users.delete", "operation.status"])
        self.assertEqual(received[0]["payload"], {"username": "alice", "password": "TestPassword123", "expires_at": "2027-01-01T00:00:00Z", "traffic_limit_bytes": 1073741824, "disabled": True})
        self.assertEqual(received[2]["payload"], {"username": "alice", "new_username": "bob"})
        self.assertEqual(received[6]["payload"], {"username": "bob", "expires_at": "", "traffic_limit_bytes": 0, "disabled": False})
        self.assertEqual(received[7]["payload"], {"username": "bob", "disabled": True})

    def test_uninstall_preserves_service_identity_ids_for_backups(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        self.assertIn("service-identities.tsv", source)
        self.assertIn('userdel "$user"', source)
        self.assertIn('groupdel "$group"', source)
        self.assertIn("ensure_managed_identity", source)
        body = source.split("uninstall_flow() {", 1)[1].split("\n}", 1)[0]
        self.assertLess(body.index("commit_transaction"), body.index("remove_managed_service_identities"))

    def test_healthcheck_does_not_mask_early_failed_command(self) -> None:
        code = (
            "export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; "
            f"source {to_msys(SCRIPT)!r}; "
            "load_settings(){ :; }; read_panel_basepath(){ :; }; "
            'manager_local(){ [[ "$1" == diagnose ]] || exit 99; return 17; }; '
            'if diagnose_installation --cli; then exit 90; else [[ $? == 17 ]]; fi; '
            'diagnose_installation --menu'
        )
        subprocess.run([str(BASH), "-lc", code], check=True, timeout=30, text=True, capture_output=True)

    def test_decoy_publication_checked_before_commit(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        apply = source.split("apply_panel_decoy_state() {", 1)[1].split("\n}", 1)[0]
        self.assertIn('install -d -m 0750 -o root -g "$SERVICE_GROUP" -- "$decoy_root" "$decoy_dir"', apply)
        for unrelated in ("begin_transaction", "replace_client_bundle", "install_candidate_config", "run_panel_user_health_checks", "verify_manifest_drift"):
            self.assertNotIn(unrelated, apply)
        rollback = source.split("rollback_decoy_transaction() {", 1)[1].split("\n}", 1)[0]
        self.assertNotIn("BRIDGE_SERVICE_NAME", rollback)
        self.assertNotIn("PANEL_SERVICE_NAME", rollback)
        self.assertLess(apply.index("verify_published_decoy"), apply.index("commit_transaction"))
        verify = source.split("verify_published_decoy() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("cmp -s", verify)
        self.assertIn("--resolve", verify)

    def test_cli_navigation_returns_to_parent_and_releases_lock(self) -> None:
        # Use a file-backed menu script since menu runs in a command substitution.
        # Exercise main -> settings -> DNS -> back -> panel data -> back ->
        # users -> edit -> back -> users -> back -> diagnostics -> cleanup -> exit.
        choices = self.temp / "choices"
        choices.write_text("2\n1\n4\n2\n6\n1\n3\n5\n4\n3\n4\n5\n6\n")
        trace = self.temp / "trace"
        code = r'''
require_root(){ :; }
require_tty(){ :; }
assert_runtime_paths(){ :; }
acquire_lock(){ [[ "$LOCK_ACQUIRED" == 0 ]]; LOCK_ACQUIRED=1; printf 'lock\n' >>"$TRACE"; }
ensure_runtime_dir(){ :; }
recover_incomplete_transaction(){ :; }
cleanup_runtime_dir(){ :; }
cleanup_build_area(){ :; }
load_settings(){ DOMAIN=proxy.example.com; PROBE_SECRET=probe.example.com; }
load_users(){ :; }
show_panel_credentials(){ [[ "$LOCK_ACQUIRED" == 1 ]]; printf 'credentials\n' >>"$TRACE"; }
diagnose_installation(){ [[ "$LOCK_ACQUIRED" == 1 && "$1" == --menu ]]; printf 'health\n' >>"$TRACE"; }
cleanup_managed_garbage(){ [[ "$LOCK_ACQUIRED" == 1 ]]; printf 'cleanup\n' >>"$TRACE"; }
uninstall_flow(){ [[ "$LOCK_ACQUIRED" == 1 ]]; printf 'cancel uninstall\n' >>"$TRACE"; }
cli_bridge(){ [[ "$LOCK_ACQUIRED" == 0 && "$1" == users.list ]]; }
prompt_value(){ printf 'alice'; }
print_banner(){ printf 'unexpected banner\n' >>"$TRACE"; }
menu(){
  local next
  printf '%s\n' "$1" >>"$TRACE"
  next=$(head -n1 "$CHOICES")
  sed -i '1d' "$CHOICES"
  [[ -n "$next" ]]
  printf '%s' "$next"
}
management_main
[[ "$LOCK_ACQUIRED" == 0 && ! -s "$CHOICES" ]]
'''
        env = dict(os.environ, NAIVEPROXY_MANAGER_SOURCE_ONLY="1", NAIVEPROXY_MANAGER_TEST_MODE="1",
                   CHOICES=to_msys(choices), TRACE=to_msys(trace))
        command = f"source {to_msys(SCRIPT)!r}; SETTINGS_FILE={to_msys(self.plan_path)!r}; USERS_FILE={to_msys(self.users_path)!r};\n" + code
        subprocess.run([str(BASH), "-lc", command], env=env, check=True, timeout=30, capture_output=True)
        self.assertEqual(trace.read_text().splitlines(), [
            "Управление NaiveProxy", "Настройки панели", "lock", "DNS-записи",
            "Настройки панели", "lock", "credentials", "Настройки панели",
            "Управление NaiveProxy", "Управление пользователями", "Изменение пользователя",
            "Управление пользователями", "Управление NaiveProxy", "lock", "health",
            "Управление NaiveProxy", "lock", "cleanup", "Управление NaiveProxy",
            "lock", "cancel uninstall", "Управление NaiveProxy",
        ])

    def test_public_cli_dispatch_noninteractive(self) -> None:
        # Run the real argument parser with side effects replaced by recorders.
        code = r'''
cli_installed_guard(){ :; }
noninteractive_guard(){ :; }
cli_bridge(){ printf '%s\n' "$@"; }
change_panel_domains_flow(){ printf '%s\n' "$@"; }
change_port_flow(){ printf 'port:%s' "$1"; }
change_panel_basepath_flow(){ printf 'basepath:%s\n' "$1"; }
change_panel_admin_flow(){ printf 'admin:%s\n' "$1"; }
uninstall_flow(){ printf 'uninstall:%s:%s\n' "$1" "$2"; }
diagnose_installation(){ printf 'diagnose\n'; return 1; }
cleanup_managed_garbage(){ printf 'cleanup\n'; }
show_installation_status(){ printf 'status\n'; }
generate_password(){ printf 'GeneratedPass12345'; }
cli_update_command(){ printf 'update:%s\n' "$1"; }
cli_dispatch "$@"
'''
        def invoke(*args, data=None, check=True):
            cmd = f"export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; source {to_msys(SCRIPT)!r};\n" + code
            return subprocess.run([str(BASH), "-lc", cmd, "_", *args], input=data, text=True, capture_output=True, check=check, timeout=30)
        self.assertEqual(invoke("users","update","alice","--limit-gb","1.5").stdout.splitlines(), ["users.update","alice","__keep__","1610612736","__keep__"])
        self.assertEqual(invoke("users","enable","alice").stdout.splitlines(), ["users.update","alice","__keep__","__keep__","false"])
        self.assertEqual(invoke("users","update","alice","--expires","none","--disabled").stdout.splitlines(), ["users.update","alice","","__keep__","true"])
        self.assertEqual(invoke("users","password","alice","--password-stdin",data="NewPassword12345\n").stdout.splitlines(), ["users.rotate","alice","NewPassword12345"])
        self.assertIn("Пароль: GeneratedPass12345",invoke("users","add","alice").stdout)
        self.assertEqual(invoke("users","delete","alice","--yes").stdout.splitlines(), ["users.delete","alice"])
        self.assertEqual(invoke("users","rename","alice","bob").stdout.splitlines(), ["users.rename","alice","bob",""])
        self.assertEqual(invoke("users","list","--json").stdout.splitlines(), ["users.list","--json"])
        self.assertEqual(invoke("panel","set-domains","--probe","NEW.example.com","--yes").stdout.splitlines(), ["--yes","","new.example.com"])
        self.assertEqual(invoke("panel","set-port","8443","--yes").stdout.strip(), "port:8443")
        self.assertNotEqual(invoke("panel","set-port","8787","--yes",check=False).returncode,0)
        self.assertEqual(invoke("panel","rotate-basepath","--yes").stdout.strip(), "basepath:--yes")
        self.assertEqual(invoke("panel","reset-admin","--yes").stdout.strip(), "admin:--yes")
        self.assertEqual(invoke("uninstall","--yes").stdout.strip(), "uninstall:--yes:")
        self.assertEqual(invoke("uninstall","--accept-drift","--yes").stdout.strip(), "uninstall:--yes:--accept-drift")
        self.assertEqual(invoke("status").stdout.strip(), "status")
        self.assertEqual(invoke("update","--check").stdout.strip(), "update:--check")
        self.assertEqual(invoke("update","--yes").stdout.strip(), "update:--yes")
        self.assertEqual(invoke("cleanup").stdout.strip(), "cleanup")
        self.assertEqual(invoke("diagnose",check=False).returncode,1)
        for args in [("users","delete","alice"),("users","update","alice"),("users","update","alice","--limit-gb","-1"),("users","update","alice","--enabled","--disabled"),("panel","set-domains","--proxy","proxy.example.com"),("uninstall",),("cleanup","--unknown")]:
            p=invoke(*args,check=False)
            self.assertNotEqual(p.returncode,0,args)
            self.assertEqual(p.stdout,"",args)
        self.assertIn("users list",invoke("users","--help").stdout)

    def test_stable_update_pins_commit_and_rejects_downgrade(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        runner = source.split("run_stable_update() {", 1)[1].split("\n}", 1)[0]
        self.assertLess(runner.index("manager_local update"),runner.index("manager_local download"))
        self.assertIn('verify "$allow_switch" "$requested" "$source_ref"',runner)
        self.assertIn('manager_local download "$requested" "$source_ref"',runner)
        update = (PROJECT / "panel/internal/manager/update.go").read_text()
        self.assertIn('checkTarget(a[5], head, ref, a[6])',update)
        self.assertIn('readonly UPDATE_SOURCE_SCHEMA=',update)
        self.assertIn('readonly UPDATE_SOURCE_SCHEMA=1', source)
        self.assertIn('NAIVEPROXY_MANAGER_PINNED_RELEASE="$requested"', runner)
        self.assertIn('--apply-manifest "$SETTINGS_FILE" "$USERS_FILE" --yes', runner)
        self.assertIn('write_update_status "$requested" failed error', runner)

    def test_history_storage_is_separate_from_config_rollback(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        begin = source.split("begin_transaction() {",1)[1].split("\n}",1)[0]
        self.assertNotIn("HISTORY_DIR",begin)
        self.assertIn('HISTORY_DIR="${INSTALL_ROOT}/history"', source)
        self.assertIn('safe_remove_managed_target "$HISTORY_DIR"',source)
        self.assertIn('ReadWritePaths=${PANEL_AUTH_DIR} ${HISTORY_DIR}',source)

    def test_update_command_is_root_cli_and_preserves_channel(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        cli = source.split("cli_update_command() {", 1)[1].split("\n}", 1)[0]
        self.assertIn("cli_installed_guard", cli)
        self.assertIn('manager_local update "$PANEL_STATE_DIR" "$PANEL_SOURCE_REF"', cli)
        update = (PROJECT / "panel/internal/manager/update.go").read_text()
        self.assertLess(update.index('if mode == "--check"'), update.index('exec.Command("systemd-run"'))
        self.assertIn('"--unit=naiveproxy-stable-update", "--collect", "--wait", "--pipe"',update)
        self.assertIn('self, "--internal-update-stable", head, ref, flag',update)

    def test_update_source_validation_and_explicit_branch_switch(self) -> None:
        code = r'''
valid_update_source_ref refs/heads/main
valid_update_source_ref refs/heads/feature/test
for bad in refs/tags/main refs/heads/../main refs/heads/-bad refs/heads/test..test 'refs/heads/a b' 'refs/heads/*'; do
  if valid_update_source_ref "$bad"; then exit 10; fi
done
update_relation_allowed ahead refs/heads/main refs/heads/main 0
update_relation_allowed diverged refs/heads/main refs/heads/feature/test 1
update_relation_allowed behind refs/heads/feature/test refs/heads/main 1
if update_relation_allowed behind refs/heads/main refs/heads/main 1; then exit 11; fi
if update_relation_allowed diverged refs/heads/main refs/heads/feature/test 0; then exit 12; fi
if update_relation_allowed unknown refs/heads/main refs/heads/feature/test 1; then exit 13; fi
'''
        command = f"export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; source {to_msys(SCRIPT)!r};\n" + code
        subprocess.run([str(BASH), "-lc", command], check=True, timeout=30, capture_output=True)


    def test_live_audit_files_are_not_config_drift(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        write = source.split("write_manifest() {",1)[1].split("\n}",1)[0]
        verify = source.split("verify_manifest_drift() {",1)[1].split("\n}",1)[0]
        for name in ("audit.lock","audit.jsonl","audit.jsonl.1"):
            self.assertIn(name,write)
            self.assertIn(name,verify)


    def test_audit_rotation_files_are_excluded_but_normal_config_drift_is_detected(self) -> None:
        source = SCRIPT.read_text(encoding="utf-8")
        def embedded_python(function: str) -> str:
            body = source.split(function + "() {", 1)[1]
            return body.split("<<'PY'\n", 1)[1].split("\nPY\n", 1)[0]

        config = self.temp / "audit-config"
        config.mkdir()
        panel = self.temp / "audit-panel"
        panel.mkdir()
        managed = config / "managed.json"
        managed.write_text("original", encoding="utf-8")
        names = ("audit.lock", "audit-policy.json", "audit.jsonl",
                 "audit.jsonl.1", "audit.jsonl.2", "audit.jsonl.32")
        for name in names:
            (config / name).write_text("live audit", encoding="utf-8")
        manifest = self.temp / "audit-manifest.json"
        subprocess.run(
            [sys.executable, "-c", embedded_python("write_manifest"),
             str(manifest), "test", str(config), str(config), str(panel)],
            check=True, capture_output=True, text=True,
        )
        data = json.loads(manifest.read_text(encoding="utf-8"))
        self.assertIn(str(managed), data["resources"])
        for name in names:
            path = config / name
            self.assertNotIn(str(path), data["resources"])
            # Older manifests may already list these files. Rotation/removal
            # must not turn them into configuration drift.
            data["resources"][str(path)] = {"kind": "file"}
            path.unlink()
        manifest.write_text(json.dumps(data), encoding="utf-8")

        def verify() -> subprocess.CompletedProcess[str]:
            return subprocess.run(
                [sys.executable, "-c", embedded_python("verify_manifest_drift"),
                 str(manifest), str(config)],
                capture_output=True, text=True,
            )

        result = verify()
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
        managed.write_text("changed", encoding="utf-8")
        result = verify()
        self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
        self.assertIn(str(managed), result.stdout)

if __name__ == "__main__":
    unittest.main(verbosity=2)
