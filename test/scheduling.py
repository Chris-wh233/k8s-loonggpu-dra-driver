"""Run from the repository root on the two-GPU test node. Requires PyYAML."""
import json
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
                        if actual != expected or "PASS" not in logs.splitlines():
                            raise RuntimeError(logs)
                    break
                elif status["phase"] == "Failed":
                    raise RuntimeError(str(status))
                time.sleep(1)
            else:
                raise RuntimeError(f"{label} timed out: {status}")
        print("PASS", label, expected or "unschedulable", flush=True)
    finally:
        kubectl("delete", "namespace", ns, "--timeout=90s")


def capacity():
    lg210 = {"/dev/dri/renderD129"}
    check("capacity combined", example("capacity"), lg210)
    for key, minimum, excessive in (("memory", "32Gi", "33Gi"),
                                     ("computeUnits", "8", "9"),
                                     ("simdUnits", "32", "33")):
        for threshold, expected in ((minimum, lg210), (excessive, None)):
            docs = example("capacity")
            request = docs[0]["spec"]["spec"]["devices"]["requests"][0]
            caps = "device.capacity['gpu.loongson.cn']"
            request["exactly"]["selectors"][0]["cel"]["expression"] = (
                f"'{key}' in {caps} && {caps}.{key}.compareTo(quantity('{threshold}')) >= 0")
            check(f"{key} >= {threshold}", docs, expected)


def topology():
    both = {"/dev/dri/renderD128", "/dev/dri/renderD129"}
    for name in ("same-numa", "same-pcie"):
        check(name, example(name), both)
    # The two cards share NUMA and PCIe root, but have different PCI addresses.
    docs = example("same-pcie")
    docs[0]["spec"]["devices"]["constraints"][0]["matchAttribute"] = (
        "resource.kubernetes.io/pciBusID")
    check("same PCI address", docs, None)


def sharing():
    lg210 = {"/dev/dri/renderD129"}
    check("single GPU", example("single-gpu"), lg210)
    for name in ("shared-containers", "shared-pods"):
        check(name, example(name), lg210, shared=True)


if __name__ == "__main__":
    capacity()
    topology()
    sharing()
