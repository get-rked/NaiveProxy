"""Integration test: invoke the actual installed manager, serve HTML with Caddy.

Run only on a disposable Linux CI runner as root; owns its own temporary
installation and systemd service. Never run on an installed NaiveProxy host.
"""
import json
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time

from test_naiveproxy_manager import SCRIPT, base_plan, build_manager

SERVICE = "naiveproxy-caddy.service"
UNIT = Path("/etc/systemd/system") / SERVICE
DOMAINS = ("proxy.example.com", "probe.example.com")
BASE = "a" * 40


def run(*args, **kwargs):
    return subprocess.run(args, check=True, text=True, **kwargs)


def check_large_export(root,plan):
    # Exercise the actual binary at the supported maximum. No wall-clock
    # threshold: filesystem and CPU speeds differ between runners.
    tmp = root/"load-test"
    tmp.mkdir(mode=0o700)
    before, after = tmp/"before", tmp/"after"
    for folder in (before,after):
        folder.mkdir(mode=0o700)
    accounts = tmp/"accounts"
    manifest = tmp/"manifest"
    accounts.write_text("".join(f"user{i:03d}\tFixturePassword{i:03d}\n" for i in range(1,500)))
    cmd = (str(root/"bin/naiveproxy-manager-bridge"),"--local","clients",str(plan),str(accounts))
    start=time.monotonic()
    run(*cmd,str(before))
    full=time.monotonic()-start
    manifest.write_text(json.dumps({"resources":{str(p):{"sha256":hashlib.sha256(p.read_bytes()).hexdigest()} for p in before.iterdir()}}))
    with accounts.open("a") as f:
        f.write("user500\tFixturePassword500\n")
    start=time.monotonic()
    run(*cmd,str(after),str(before),str(manifest))
    elapsed=time.monotonic()-start
    assert len(list(after.glob("*.png")))==1000
    assert sum((after/p.name).samefile(p) for p in before.glob("*.png"))==998
    print(f"Client export only: full 499 users {full*1000:.0f} ms, incremental 500th {elapsed*1000:.0f} ms, reused 998 of 1000 QR files.",flush=True)


def main():
    if os.geteuid() != 0 or UNIT.exists():
        raise SystemExit("Disposable root CI environment required")
    caddy = Path(os.environ["CADDY_TEST_BINARY"])
    if not caddy.is_file():
        raise SystemExit("Built Caddy not found")
    if subprocess.run(["getent", "passwd", "naiveproxy"], stdout=subprocess.DEVNULL).returncode == 0:
        raise SystemExit("Existing NaiveProxy identity")
    if Path("/usr/sbin/ufw").exists():
        # Exercise only read operations outside a restricted bridge-like unit.
        run("systemd-run", "--quiet", "--collect", "--wait", "--pipe",
            "--property=ProtectSystem=strict", "--property=NoNewPrivileges=true",
            "--property=CapabilityBoundingSet=CAP_CHOWN CAP_DAC_READ_SEARCH CAP_DAC_OVERRIDE",
            "--", "/bin/bash", "-c",
            'export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; source "$1"; BRIDGE_FIREWALL=1; run_ufw status; run_ufw show added',
            "_", str(SCRIPT), stdout=subprocess.DEVNULL)
        print("Verified read-only UFW access from restricted unit.")
    run("groupadd", "--system", "naiveproxy")
    run("useradd", "--system", "--gid", "naiveproxy", "--no-create-home", "--shell", "/usr/sbin/nologin", "naiveproxy")
    try:
        with tempfile.TemporaryDirectory(prefix="np-decoy-ci-", dir="/opt") as tmp:
            root = Path(tmp)
            root.chmod(0o755)
            for name in ("config", "config/tls", "bin", "data", "data/caddy", "www", "clients", "panel-data", "backups"):
                (root / name).mkdir(parents=True, exist_ok=True)
            run("groupadd", "-f", "--system", "naiveproxy-panel")
            run("chown", "naiveproxy:naiveproxy", str(root / "data/caddy"))
            run("chgrp", "naiveproxy", str(root / "config"))
            (root / "config").chmod(0o711)
            cert, key = root / "config/tls/fullchain.pem", root / "config/tls/privkey.pem"
            run("openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "2",
                "-subj", "/CN=proxy.example.com", "-addext", "subjectAltName=DNS:proxy.example.com,DNS:probe.example.com",
                "-keyout", str(key), "-out", str(cert), stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            run("chgrp", "naiveproxy", str(key))
            key.chmod(0o640)
            cert.chmod(0o644)
            build_manager(root / "bin/naiveproxy-manager-bridge")
            binary = root / "bin/caddy"
            shutil.copy2(caddy, binary)
            settings, users, config = (root / "config" / n for n in ("settings.json", "users.tsv", "Caddyfile"))
            settings.write_text(json.dumps(base_plan(server__listen_port=8443, tls__mode="existing", tls__certificate=str(cert), tls__private_key=str(key), decoy__root=str(root / "www"))))
            users.write_text("alice\tDummyPassword12345\n")
            policy = root / "config/users-policy.json"
            policy.write_text('{"users":{}}\n')
            run("chgrp", "naiveproxy", str(policy))
            policy.chmod(0o640)
            for p in (settings, users):
                p.chmod(0o600)
            (root / "www/index.html").write_text("<h1>fallback</h1>")
            stale = root / "clients/old.txt"
            stale.write_text("old")
            env = dict(os.environ, NAIVEPROXY_MANAGER_INSTALL_ROOT=str(root),
                       NAIVEPROXY_MANAGER_RUNTIME_DIR=str(root / "run"),
                       NAIVEPROXY_MANAGER_LOCK_FILE=str(root / "manager.lock"),
                       NAIVEPROXY_MANAGER_MANAGEMENT_PATH=str(root / "manager"),
                       CURL_CA_BUNDLE=str(cert))
            with config.open("w") as f:
                run("bash", str(SCRIPT), "--internal-render-config", str(settings), str(users), BASE, env=env, stdout=f)
            # The panel URL rotation validates a root-only candidate as
            # the service account. Only stdin grants access to the config.
            config.chmod(0o600)
            home = str(root / "data/caddy")
            with config.open("rb") as staged:
                run("runuser", "-u", "naiveproxy", "--", "env", "-u", "NAIVEPROXY_LIVE_SOCKET",
                    f"HOME={home}", f"XDG_DATA_HOME={home}", f"XDG_CONFIG_HOME={home}",
                    str(binary), "adapt", "--config", "-", "--adapter", "caddyfile", "--validate",
                    stdin=staged, stdout=subprocess.DEVNULL)
            run("chgrp", "naiveproxy", str(config))
            config.chmod(0o640)
            firewall = root / "config/egress.nft"
            if subprocess.run(["nft", "list", "table", "inet", "naiveproxy_egress"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0:
                raise SystemExit("Existing NaiveProxy egress table")
            run("bash", "-c", 'export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; source "$1"; render_egress_firewall "$2"', "_", str(SCRIPT), str(firewall), env=env)
            run("nft", "-c", "-f", str(firewall))
            UNIT.write_text(f"""[Unit]
Description=NaiveProxy disposable Decoy integration test
[Service]
User=naiveproxy
Group=naiveproxy
RuntimeDirectory=naiveproxy-live
RuntimeDirectoryMode=0700
Environment=NAIVEPROXY_LIVE_SOCKET=/run/naiveproxy-live/users.sock
Type=notify
Environment=HOME={root}/data/caddy
Environment=XDG_DATA_HOME={root}/data/caddy
Environment=XDG_CONFIG_HOME={root}/data/caddy
ExecStartPre=+/usr/sbin/nft -f {firewall}
ExecStart={binary} run --config {config} --adapter caddyfile
ExecStopPost=-+/usr/sbin/nft delete table inet naiveproxy_egress
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths={root}/data/caddy
""")
            try:
                run("systemctl", "daemon-reload")
                run("systemctl", "start", SERVICE)
                run("nft", "list", "table", "inet", "naiveproxy_egress")
                # Verify a real local listener cannot be reached by the Caddy UID,
                # while the allowed panel port and other users are unaffected.
                import socket
                with socket.socket() as blocked, socket.socket() as allowed:
                    allowed.bind(("127.0.0.1", 8787))
                    allowed.listen()
                    blocked.bind(("127.0.0.1", 0))
                    blocked.listen()
                    blocked_port = blocked.getsockname()[1]
                    print(f"Testing egress from Caddy UID: denied={blocked_port}, permitted=8787", flush=True)
                    connect = "import socket,sys; socket.create_connection(('127.0.0.1',int(sys.argv[1])),2).close()"
                    run("python3", "-c", connect, str(blocked_port))
                    denied = subprocess.run(["runuser", "-u", "naiveproxy", "--", "python3", "-c", connect, str(blocked_port)], capture_output=True)
                    if denied.returncode == 0:
                        run("nft", "list", "table", "inet", "naiveproxy_egress")
                        raise AssertionError(f"Caddy UID reached forbidden listener on 127.0.0.1:{blocked_port}")
                    run("runuser", "-u", "naiveproxy", "--", "python3", "-c", connect, "8787")
                run("bash", "-c", 'export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; source "$1"; write_manifest "$MANIFEST_FILE"; chmod 0600 "$MANIFEST_FILE"', "_", str(SCRIPT), env=env)
                # Reproduce stale unrelated client artifact: Decoy updates must not
                # regenerate clients or fail just because this old entry is gone.
                stale.unlink()
                before_settings = settings.read_bytes()
                before_users = users.read_bytes()
                def fetch(domain):
                    # Type=notify can report ready just before the HTTPS listener
                    # accepts connections. Retry only connection/TLS failures.
                    for attempt in range(20):
                        p = subprocess.run(["curl", "--noproxy", "*", "-fsS", "--connect-timeout", "2", "--max-time", "5", "--cacert", str(cert), "--resolve", f"{domain}:8443:127.0.0.1", f"https://{domain}:8443/"], text=True, capture_output=True)
                        if p.returncode == 0:
                            return p.stdout
                        if p.returncode not in (7, 28, 35, 52, 56):
                            break
                        time.sleep(0.5)
                    subprocess.run(["journalctl", "-u", SERVICE, "-n", "50", "--no-pager"], check=False)
                    raise AssertionError(f"HTTPS fetch failed for {domain}: {p.stderr}")
                def assert_isolated(domain):
                    headers = run("curl", "--noproxy", "*", "-fsS", "--cacert", str(cert), "--resolve", f"{domain}:8443:127.0.0.1", "-D", "-", "-o", "/dev/null", f"https://{domain}:8443/", capture_output=True).stdout.lower()
                    policy = next(line for line in headers.splitlines() if line.startswith("content-security-policy:"))
                    assert "sandbox;" in policy and "script-src 'none'" in policy and "connect-src 'none'" in policy and "form-action 'none'" in policy
                    assert "img-src * data: blob:;" in policy
                    assert "allow-same-origin" not in policy and "allow-scripts" not in policy
                    assert "x-content-type-options: nosniff" in headers
                def publish(domain, html, failpoint=None):
                    payload = json.dumps({"operation": "decoy.update", "payload": {"domain": domain, "html": html}})
                    call_env = env if failpoint is None else dict(env, NAIVEPROXY_MANAGER_FAILPOINT=failpoint)
                    p = subprocess.run(["bash", str(SCRIPT), "--internal-panel-decoy-change"], input=payload, text=True, capture_output=True, env=call_env, timeout=110)
                    if failpoint:
                        assert p.returncode != 0, "Injected failure unexpectedly committed"
                    else:
                        assert p.returncode == 0, p.stderr
                        assert json.loads(p.stdout)["ok"] is True, p.stdout
                first = "<!doctype html><h1>Первый сайт</h1>\n"
                second = "<!doctype html><h1>Другой сайт</h1>\n"
                assert fetch(DOMAINS[0]) == "<h1>fallback</h1>"
                assert_isolated(DOMAINS[0])
                def mainpid():
                    return run("systemctl", "show", "-p", "MainPID", "--value", SERVICE, capture_output=True).stdout
                initial_pid = mainpid()
                admin = Path("/run/naiveproxy-live/admin.sock")
                assert admin.is_socket() and admin.stat().st_mode & 0o777 == 0o600
                publish(DOMAINS[0], first)
                assert mainpid() == initial_pid, "Failed hot reload, systemd fallback used"
                assert fetch(DOMAINS[0]) == first
                assert_isolated(DOMAINS[0])
                assert fetch(DOMAINS[1]) == "<h1>fallback</h1>"
                publish(DOMAINS[1], second, failpoint="config_committed")
                assert fetch(DOMAINS[0]) == first
                assert fetch(DOMAINS[1]) == "<h1>fallback</h1>"
                assert not (root / "data/transaction.json").exists(), "Rollback left a transaction marker"
                publish(DOMAINS[1], second)
                assert fetch(DOMAINS[1]) == second
                assert fetch(DOMAINS[0]) == first
                pid = run("systemctl", "show", "-p", "MainPID", "--value", SERVICE, capture_output=True).stdout
                prefix = "<html><body><!--"
                suffix = "-->updated &amp; verified</body></html>"
                third = prefix + "&" * (2 * 1024 * 1024 - len(prefix) - len(suffix)) + suffix
                assert len(third.encode("utf-8")) == 2 * 1024 * 1024
                publish(DOMAINS[0], third)
                assert fetch(DOMAINS[0]) == third
                assert fetch(DOMAINS[1]) == second
                too_large = json.dumps({"operation": "decoy.update", "payload": {"domain": DOMAINS[0], "html": third + "x"}})
                rejected = subprocess.run(["bash", str(SCRIPT), "--internal-panel-decoy-change"], input=too_large, text=True, capture_output=True, env=env, timeout=110)
                assert rejected.returncode != 0, "Oversized HTML was accepted"
                assert fetch(DOMAINS[0]) == third
                assert run("systemctl", "show", "-p", "MainPID", "--value", SERVICE, capture_output=True).stdout == pid
                assert settings.read_bytes() == before_settings and users.read_bytes() == before_users
                assert not stale.exists()
                assert not (root / "data/transaction.json").exists()
                print("Verified first publication, both domains, update without restart, and unchanged users/settings.")
                # Exercise the actual privileged user command against the live
                # Caddy process, including failure after route/policy writes.
                run("bash", "-c", 'export NAIVEPROXY_MANAGER_SOURCE_ONLY=1; source "$1"; render_panel_status "$SETTINGS_FILE" "$USERS_FILE" "$PANEL_STATUS_FILE"; chmod 0700 "$OUTPUT_DIR"; write_manifest "$MANIFEST_FILE"; chmod 0600 "$MANIFEST_FILE"', "_", str(SCRIPT), env=env)
                routes = root / "config/outbounds.json"
                routes.write_text('{"Default":"direct","Exits":[{"Name":"hop","Type":"naive","Endpoint":"exit.example.org:443","Username":"test","Secret":"local-fixture","Transport":"h3"}],"Groups":[],"Rules":[],"Users":{}}')
                run("chgrp", "naiveproxy", str(routes))
                routes.chmod(0o640)
                def change(op, payload, fail=False, point=None):
                    args = dict(env)
                    if point:
                        args["NAIVEPROXY_MANAGER_FAILPOINT"] = point
                    started=time.monotonic()
                    res = subprocess.run(["bash", str(SCRIPT), "--internal-panel-user-change"],
                        input=json.dumps({"operation": "users."+op, "payload": payload}), text=True,
                        capture_output=True, env=args, timeout=60)
                    print(f"Live users.{op} ({'rollback/reject' if fail else 'commit'}) {(time.monotonic()-started)*1000:.0f} ms",flush=True)
                    assert (res.returncode != 0) == fail, res.stderr
                    assert mainpid() == pid, "User operation restarted Caddy"
                    assert not (root/"data/transaction.json").exists(), res.stderr
                    if not fail:
                        assert json.loads(res.stdout)["ok"]
                bob = dict(username="bob", password="TestPassword12345", outbound="hop", traffic_limit_bytes=128000)
                baseline = [p.read_bytes() for p in (users,config,policy,routes)]
                change("create", bob, True, "user_options_written")
                assert [p.read_bytes() for p in (users,config,policy,routes)] == baseline
                change("create", dict(bob,outbound="missing"), True)
                assert [p.read_bytes() for p in (users,config,policy,routes)] == baseline
                change("create", bob)
                assert json.loads(routes.read_text())["Users"]["bob"]=="hop"
                assert json.loads(policy.read_text())["users"]["bob"]["traffic_limit_bytes"]==128000
                before = policy.read_bytes()
                change("create", dict(bob,traffic_limit_bytes=0), True)
                assert policy.read_bytes()==before
                qr = root/"clients/naive-001-alice.png"
                inode = qr.stat().st_ino
                change("edit",dict(bob,new_username="bob2",outbound="direct"))
                assert json.loads(routes.read_text())["Users"]=={"bob2":"direct"}
                assert qr.stat().st_ino == inode
                change("delete",dict(username="bob2"))
                assert not list((root/"clients").glob("*bob*"))
                assert users.read_bytes()==before_users and qr.stat().st_ino == inode
                assert not list((root/"backups").glob("panel-users-transaction-*"))
                print("Verified live create, edit, duplicate, rollback, QR reuse and delete with unchanged PID.")
                # Model a process acquiring the port immediately after
                # preflight. The rejected reload must preserve both listeners
                # and the old Caddy PID, including after the manager rollback.
                updated = root / "new-settings"
                def render_port(number,destination):
                    run(str(root / "bin/naiveproxy-manager-bridge"), "--local", "connection-plan",
                        str(settings), str(updated), *DOMAINS, "true", "", "false", "true", "", str(number))
                    with destination.open("w") as f:
                        run("bash", str(SCRIPT), "--internal-render-config", str(updated), str(users), BASE, env=env, stdout=f)
                previous_config = config.read_bytes()
                candidate = root / "busy-port-candidate"
                with socket.socket() as busy:
                    busy.bind(("0.0.0.0",0))
                    busy.listen()
                    render_port(busy.getsockname()[1],candidate)
                    run("bash","-ec", """
export NAIVEPROXY_MANAGER_SOURCE_ONLY=1
source "$1"
noninteractive_guard
begin_panel_user_transaction connection
install_file_atomically "$2" "$CADDY_CONFIG" 0640 root "$SERVICE_GROUP"
: >"$CURRENT_BACKUP/restart-caddy"
if apply_caddy_config; then exit 21; fi
[[ "$CONNECTION_ERROR_STAGE" == 70 && ! -e "$CURRENT_BACKUP/restart-caddy" ]]
rollback_panel_user_transaction
""","_",str(SCRIPT),str(candidate),env=env,timeout=60)
                assert previous_config==config.read_bytes() and mainpid()==pid
                assert fetch(DOMAINS[0])==third
                print("Verified rollback without a restart after a port conflict.")
                # Prefer 443. Shared runners can already have a service bound
                # there, so reserve an alternative with both TCP and UDP free.
                port=None
                for candidate_port in (443,9443,10443,11443,12443):
                    try:
                        with socket.socket() as tcp, socket.socket(type=socket.SOCK_DGRAM) as udp:
                            tcp.bind(("0.0.0.0",candidate_port))
                            udp.bind(("0.0.0.0",candidate_port))
                            port=candidate_port
                            break
                    except OSError:
                        continue
                assert port is not None, "No available HTTPS+QUIC port"
                render_port(port,config)
                run(str(binary), "reload", "--address", "unix//run/naiveproxy-live/admin.sock", "--config", str(config), "--adapter", "caddyfile")
                assert mainpid()==pid
                for name in DOMAINS:
                    run("curl", "--noproxy", "*", "-fsS", "--cacert", str(cert), "--retry", "5",
                        "--retry-connrefused", "--max-time", "5", "--resolve", f"{name}:{port}:127.0.0.1",
                        f"https://{name}:{port}/", stdout=subprocess.DEVNULL)
                assert not run("ss", "-Hltn", "sport = :8443", capture_output=True).stdout.strip()
                assert run("ss", "-Hlun", f"sport = :{port}", capture_output=True).stdout.strip()
                print(f"Verified HTTPS migration from 8443 to {port} on both names and UDP/{port} for HTTP/3.")
                check_large_export(root,updated)
            finally:
                subprocess.run(["systemctl", "stop", SERVICE], check=False)
                subprocess.run(["nft", "delete", "table", "inet", "naiveproxy_egress"], check=False, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
                UNIT.unlink(missing_ok=True)
                subprocess.run(["systemctl", "daemon-reload"], check=False)
    finally:
        subprocess.run(["userdel", "naiveproxy"], check=False)
        subprocess.run(["groupdel", "naiveproxy"], check=False)


if __name__ == "__main__":
    main()
