"""Produce a single-layer Docker image archive without a daemon in the build container."""
import hashlib
import io
import json
import subprocess
import sys
import tarfile
from pathlib import Path


def add(archive, name, data, mode=0o644):
    entry = tarfile.TarInfo(name)
    entry.mode = mode
    entry.size = len(data)
    archive.addfile(entry, io.BytesIO(data))


def digest(data):
    return hashlib.sha256(data).hexdigest()


def encode(obj):
    return json.dumps(obj, separators=(",", ":")).encode()


layer = io.BytesIO()
with tarfile.open(fileobj=layer, mode="w") as archive:
    for binary in ("gpu-kubeletplugin", "webhook", "probe", "discover"):
        add(archive, binary, Path("bin", binary).read_bytes(), 0o755)
    add(archive, "LICENSE", Path("LICENSE").read_bytes())
    add(archive, "NOTICE", Path("NOTICE").read_bytes())

raw = layer.getvalue()
config = encode({
    "architecture": subprocess.check_output(["go", "env", "GOARCH"], text=True).strip(),
    "os": "linux",
    "config": {"Entrypoint": ["/gpu-kubeletplugin"]},
    "rootfs": {"type": "layers", "diff_ids": ["sha256:" + digest(raw)]},
})
name = digest(config) + ".json"
with tarfile.open("bin/image.tar", "w") as archive:
    add(archive, name, config)
    add(archive, "layer.tar", raw)
    add(archive, "manifest.json", encode([{
        "Config": name, "RepoTags": [sys.argv[1]], "Layers": ["layer.tar"]
    }]))
