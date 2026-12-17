#!/usr/bin/env bash
# Requires TokenRequest permission. All ResourceSlice writes use server dry-run.
set -euo pipefail
ns=${1:?provide the Helm release namespace}
pod=$(kubectl -n "$ns" get pods -l app=loonggpu-dra -o jsonpath='{.items[0].metadata.name}')
node=$(kubectl -n "$ns" get pod "$pod" -o jsonpath='{.spec.nodeName}')
slice=$(kubectl get resourceslices -o json | python3 -c 'import sys,json
print(next(s["metadata"]["name"] for s in json.load(sys.stdin)["items"] if s["spec"].get("nodeName")==sys.argv[1] and s["spec"]["driver"]=="gpu.loongson.cn"))' "$node")
# Use only the cluster CA and URL from the caller, never its client credentials.
cluster=$(kubectl config view --minify --flatten --raw -o jsonpath='{.clusters[0].cluster}')
as_plugin() {
  kubectl --kubeconfig=<(printf '{"apiVersion":"v1","kind":"Config","clusters":[{"name":"c","cluster":%s}],"contexts":[{"name":"x","context":{"cluster":"c","user":"sa"}}],"current-context":"x","users":[{"name":"sa","user":{"token":"%s"}}]}' "$cluster" "$token") "$@"
}
create_slice() {
  printf '{"apiVersion":"resource.k8s.io/v1","kind":"ResourceSlice","metadata":{"generateName":"lg-policy-test-"},"spec":{"driver":"%s","nodeName":"%s","pool":{"name":"test","generation":1,"resourceSliceCount":1},"devices":[]}}' "$1" "$2" |
    as_plugin create --dry-run=server -f -
}
expect_denied() {
  local output
  if output=$("$@" 2>&1) || [[ $output != *resourceslices.gpu.loongson.cn* || $output != *LoongGPU* ]]; then
    echo "Expected LoongGPU policy denial, got $output" >&2
    exit 1
  fi
  echo "PASS denied $*"
}
token=$(kubectl -n "$ns" create token loonggpu-dra --duration=10m --bound-object-kind=Pod --bound-object-name="$pod")
create_slice gpu.loongson.cn "$node"
as_plugin annotate --dry-run=server resourceslice "$slice" loonggpu-test=ok
as_plugin delete --dry-run=server resourceslice "$slice"
expect_denied create_slice gpu.loongson.cn other-node.invalid
expect_denied create_slice other.example.com "$node"
token=$(kubectl -n "$ns" create token loonggpu-dra --duration=10m)
expect_denied create_slice gpu.loongson.cn "$node"
expect_denied as_plugin delete --dry-run=server resourceslice "$slice"
