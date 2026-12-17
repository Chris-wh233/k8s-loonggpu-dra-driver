"""Run from the repository root on the idle single-node cluster. Requires PyYAML."""
import json
import itertools
import subprocess
import time
import uuid
from pathlib import Path

import yaml


def kubectl(*args, data=None):
    return subprocess.check_output(["kubectl", *args], text=True, input=data)


def example(name):
    return list(yaml.safe_load_all(Path("example", name + ".yaml").read_text()))


def check(label, docs, expected, *, shared=False):
    """Use a fresh namespace per case. None means the scheduler must reject it."""
    ns = "lg-e2e-" + uuid.uuid4().hex[:10]
    kubectl("create", "namespace", ns)
    try:
        kubectl("-n", ns, "create", "-f", "-", data=yaml.safe_dump_all(docs))
        pods = [d for d in docs if d["kind"] == "Pod"]
        if shared:
            kubectl("-n", ns, "wait", "--for=condition=Ready", "pod", "--all", "--timeout=45s")
            claims = json.loads(kubectl("-n", ns, "get", "resourceclaims", "-o", "json"))["items"]
            if len(claims) != 1 or len(claims[0]["status"]["reservedFor"]) != len(pods):
                raise RuntimeError("expected all pods to reserve one claim")
        shared_paths = None
        for pod in pods:
            name = pod["metadata"]["name"]
            for _ in range(45):
                obj = json.loads(kubectl("-n", ns, "get", "pod", name, "-o", "json"))
                status = obj["status"]
                if expected is None:
                    if obj["spec"].get("nodeName"):
                        raise RuntimeError(f"{label} unexpectedly scheduled")
                    if any(c.get("reason") == "Unschedulable" and
                           "cannot allocate all claims" in c.get("message", "")
                           for c in status.get("conditions", [])):
                        break
                elif status["phase"] == ("Running" if shared else "Succeeded"):
                    for container in pod["spec"]["containers"]:
                        logs = kubectl("-n", ns, "logs", name, "-c", container["name"])
                        actual = {line.split()[0] for line in logs.splitlines() if " driver=" in line}
                        if actual not in expected or "PASS" not in logs.splitlines() or "kcd=true" not in logs.splitlines():
                            raise RuntimeError(logs)
                        if shared:
                            if shared_paths is not None and actual != shared_paths:
                                raise RuntimeError("different render nodes for shared claim")
                            shared_paths = actual
                    break
                elif status["phase"] == "Failed":
                    raise RuntimeError(str(status))
                time.sleep(1)
            else:
                raise RuntimeError(f"{label} timed out: {status}")
        print("PASS", label, expected or "unschedulable", flush=True)
    finally:
        kubectl("-n", ns, "delete", "pod", "--all", "--timeout=45s")
        kubectl("-n", ns, "delete", "resourceclaim", "--all", "--timeout=45s")
        kubectl("delete", "namespace", ns, "--wait=false")


def inventory():
    cards = json.loads(subprocess.check_output(["bin/discover"]))["Devices"]
    published = [d for item in json.loads(kubectl("get", "resourceslices", "-o", "json"))["items"]
                 if item["spec"]["driver"] == "gpu.loongson.cn"
                 for d in item["spec"].get("devices", [])]
    if not cards or sorted(d["name"] for d in published) != sorted(c["Name"] for c in cards):
        raise RuntimeError("need matching local and published inventory")
    return {d["name"]: (next(c for c in cards if c["Name"] == d["name"]), d)
            for d in published}


def capacity(cards):
    for key, field in (("memory", "Memory"), ("computeUnits", "CU"), ("simdUnits", "SIMD")):
        maximum = max(c[field] for c, _ in cards.values())
        if maximum <= 0:
            print("SKIP unavailable", key)
            continue
        for threshold in (maximum, maximum + 1):
            docs = example("capacity")
            request = docs[0]["spec"]["spec"]["devices"]["requests"][0]
            caps = "device.capacity['gpu.loongson.cn']"
            request["exactly"]["selectors"][0]["cel"]["expression"] = (
                f"'{key}' in {caps} && {caps}.{key}.compareTo(quantity('{threshold}')) >= 0")
            candidates = [{c["Render"]["Path"]} for c, _ in cards.values() if c[field] >= threshold]
            check(f"{key} >= {threshold}", docs, candidates or None)


def topology(cards):
    for name in ("same-numa", "same-pcie"):
        docs = example(name)
        attr = docs[0]["spec"]["devices"]["constraints"][0]["matchAttribute"]
        key = attr.removeprefix("gpu.loongson.cn/")
        pairs = []
        for (a, x), (b, y) in itertools.combinations(cards.values(), 2):
            if key in x["attributes"] and x["attributes"][key] == y["attributes"].get(key):
                pairs.append({a["Render"]["Path"], b["Render"]["Path"]})
        check(name, docs, pairs or None)


if __name__ == "__main__":
    cards = inventory()
    singles = [{c["Render"]["Path"]} for c, _ in cards.values()]
    check("single GPU", example("single-gpu"), singles)
    for name in ("shared-containers", "shared-pods"):
        check(name, example(name), singles, shared=True)
    capacity(cards)
    topology(cards)
