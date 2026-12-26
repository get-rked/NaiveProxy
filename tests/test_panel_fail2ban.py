"""Exercise the standalone installer without changing host jails or services."""
import hashlib
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

SCRIPT = Path(__file__).resolve().parents[1] / "naiveproxy-manager.sh"


class PanelJailTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.stage = Path(tmp.name) / "stage"
        self.root = Path(tmp.name) / "etc"
        self.root.mkdir()
        subprocess.run(["bash", "-c", 'source "$1"; panel_fail2ban_files "$2"',
                        "_", str(SCRIPT), str(self.stage)], check=True,
                       env=dict(os.environ, NAIVEPROXY_MANAGER_SOURCE_ONLY="1"))
        code = SCRIPT.read_text().split("import os, pathlib, subprocess, sys, tempfile, time\nroot = ", 1)[1]
        self.code = "import os, pathlib, subprocess, sys, tempfile, time\nroot = " + code.split("\nPY\n", 1)[0].replace('"/etc/fail2ban"', repr(str(self.root)))
        self.commands = []

    def apply(self, reject=False):
        def fake(args, **kw):
            self.commands.append(args[1:])
            if reject and args[-1] == "-t":
                raise subprocess.CalledProcessError(1, args)
            value = {"journalmatch": "_SYSTEMD_UNIT=naiveproxy-panel.service", "actions": "naiveproxy-panel", "failregex": "NP_PANEL_AUTH_FAILED",
                     "findtime": "600", "bantime": "3600", "maxretry": "5"}.get(args[-1], "")
            return subprocess.CompletedProcess(args, 0, stdout=value)
        with patch("sys.argv", ["-", str(self.stage)]), patch("subprocess.run", fake):
            exec(self.code, {})

    def test_repair(self):
        other = self.root / "jail.local"
        other.write_text("[sshd]\nenabled = true\n")
        self.apply()
        self.assertIn(("reload", "--if-exists", "naiveproxy-panel"), self.commands)
        files = list(self.stage.glob("*/*"))
        self.assertEqual(len(files), 4)
        for src in files:
            dest = self.root / src.relative_to(self.stage)
            dest.unlink()
            self.apply()
            self.assertEqual(dest.read_bytes(), src.read_bytes())
        self.assertEqual(other.read_text(), "[sshd]\nenabled = true\n")
        self.assertNotIn("nftables", (self.root / "jail.d/naiveproxy-panel.local").read_text())

    def test_diagnostic_file_digests(self):
        check = (SCRIPT.parent / "panel/cmd/manager-bridge/panel_ban_check.go").read_text()
        for src in self.stage.glob("*/*"):
            digest = hashlib.sha256(src.read_bytes()).hexdigest()
            self.assertIn(f'"{src.relative_to(self.stage).as_posix()}", "{digest}"', check)

    def test_rollback(self):
        self.apply()
        path = self.root / "filter.d/naiveproxy-panel.conf"
        path.write_text("previous")
        with self.assertRaises(subprocess.CalledProcessError):
            self.apply(reject=True)
        self.assertEqual(path.read_text(), "previous")
