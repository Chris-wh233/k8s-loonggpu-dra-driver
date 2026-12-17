#!/usr/bin/env bash
# Run on the single-node Loongnix test host with the LoongGPU Chart installed.
set -euo pipefail
cd "$(dirname "$0")/../.."
node=${1:?provide the test node name}
container=k8s-loonggpu-dra-driver
ns="lg-peer-$$"
unit="loonggpu-peer-$$"
peer=peer.dra.example.com
read -r device bdf < <(bin/discover | python3 -c '
import sys,json
cards=json.load(sys.stdin)["Devices"]
if not cards: raise SystemExit("no KCD GPU")
print(cards[0]["Name"],cards[0]["BDF"])')
dir=test/multidriver
k(){ kubectl -n "$ns" "$@"; }
if [[ $PWD != /home/chris/dev/k8s-loonggpu-dra-driver ]]; then
    echo "pod.yaml expects the target host's repository path" >&2
    exit 1
fi
if [[ -n $(kubectl get deviceclass "$peer" --ignore-not-found -o name) ||
      -n $(kubectl get resourceslices --field-selector="spec.driver=$peer" -o name) ]]; then
    echo "test driver already present" >&2
    exit 1
fi
docker exec -w /root/$container -e CGO_ENABLED=0 "$container" go build -buildvcs=false -trimpath -ldflags="-s -w" -o bin/peer ./test/multidriver
kubectl create namespace "$ns"
cleanup(){
    set +e
    k delete -f "$dir/pod.yaml" --ignore-not-found
    k delete resourceclaim two-drivers --ignore-not-found
    kubectl delete deviceclass "$peer" --ignore-not-found
    slices=$(kubectl get resourceslices --field-selector="spec.driver=$peer,spec.nodeName=$node" -o name)
    sudo systemctl stop "$unit"
    for slice in $slices; do kubectl delete "$slice" --ignore-not-found; done
    sudo rmdir "/var/lib/kubelet/plugins/$peer" 2>/dev/null || true
    kubectl delete namespace "$ns" --wait=false
}
trap cleanup EXIT
sudo systemd-run --collect --unit="$unit" "$PWD/bin/peer" "$node" "$device" "$HOME/.kube/config"
sed "s/PCI_BDF/$bdf/" "$dir/claim.yaml" | k create -f -
k create -f "$dir/pod.yaml"
k wait --for=condition=Ready pod/two-drivers --timeout=60s
uid=$(k get resourceclaim two-drivers -o jsonpath='{.metadata.uid}')
k get resourceclaim two-drivers -o json | python3 -c '
import json,sys
results=json.load(sys.stdin)["status"]["allocation"]["devices"]["results"]
actual={(a["request"],a["driver"],a["pool"],a["device"]) for a in results}
expected={(r,d,sys.argv[1],sys.argv[2]) for r,d in [("gpu","gpu.loongson.cn"),("peer","peer.dra.example.com")]}
if actual!=expected: raise SystemExit(str(actual))
' "$node" "$device"
for mode in both gpu peer; do
    logs=$(k logs two-drivers -c "$mode")
    echo "$logs"
    grep -qx PASS <<<"$logs"
    if [[ $mode != gpu ]];then grep -Fq "peer=\"$uid\"" <<<"$logs";fi
    if [[ $mode != peer ]];then grep -qx 'kcd=true' <<<"$logs";fi
done
checkpoint=/var/lib/kubelet/plugins/gpu.loongson.cn/checkpoint.json
sudo python3 - "$checkpoint" "$uid" <<'PY'
import sys,json
alloc=json.load(open(sys.argv[1]))["v1"]["preparedClaims"][sys.argv[2]]
if len(alloc)!=1 or alloc[0]["Requests"]!=["gpu"]: raise SystemExit(str(alloc))
PY
files=("/etc/cdi/dra-peer-$uid.yaml" "/etc/cdi/loongson.cn-gpu_$uid.yaml")
for file in "${files[@]}";do sudo test -f "$file";done
k delete -f "$dir/pod.yaml"
for _ in {1..30};do
    if sudo test ! -e "${files[0]}" && sudo test ! -e "${files[1]}" && ! sudo grep -qF "$uid" "$checkpoint";then
        echo "PASS independent CDI and checkpoint cleanup"
        exit 0
    fi
    sleep 1
done
echo "claim state was not released" >&2
exit 1
