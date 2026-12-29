#!/usr/bin/env bash
# Run with the build toolchain. Pin the entire platform module (including
# libcronet.so) to the same revision as the NaiveClient ABI.
set -euo pipefail
target=${1:?expected destination for libcronet.so}
arch=$(go env GOARCH)
case "$arch" in
  amd64) expected='h1:aE/JycRNXzewRfR801aCoWNvuwaCylQqHSBSNI+QT+g=' ;;
  arm64) expected='h1:B+qkPThRPgPAhtLF/r9DoYAfic++/MjBSZ+trl7LPNk=' ;;
  *) echo "Unsupported Cronet architecture: $arch" >&2; exit 1 ;;
esac
version=v0.0.0-20260831030607-f80ef37265e5
metadata=$(go mod download -json "github.com/sagernet/cronet-go/lib/linux_${arch}@${version}")
python3 -I - "$metadata" "$expected" "$target" <<'PY'
import ctypes
import json
import os
import pathlib
import shutil
import sys

module = json.loads(sys.argv[1])
if module.get("Sum") != sys.argv[2]:
    raise SystemExit("Cronet module checksum mismatch")
source = pathlib.Path(module["Dir"]) / "libcronet.so"
target = pathlib.Path(sys.argv[3]).resolve()
with source.open("rb") as src, target.open("xb") as dst:
    shutil.copyfileobj(src, dst)
os.chmod(target, 0o644)
# Resolve dependencies before the installer stops/replaces the live service.
library = ctypes.CDLL(str(target))
getattr(library, "Cronet_Engine_Create")
PY
