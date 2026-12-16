package inventory

import (
	"loongson.cn/k8s-loonggpu-dra-driver/pkg/loonggpu"
	"testing"
)

func TestDevices(t *testing.T) {
	ds := Devices([]loonggpu.GPU{{Name: "b", KCD: loonggpu.Node{Path: "/dev/kcd"}, CU: 8}, {Name: "a", NUMA: -1}})
	if ds[0].Name != "a" || *ds[0].Attributes["kcd"].BoolValue || !*ds[1].Attributes["kcd"].BoolValue {
		t.Fatal(ds)
	}
	if _, ok := ds[0].Attributes["numaNode"]; ok {
		t.Fatal("unknown NUMA")
	}
	if _, ok := ds[0].Capacity["computeUnits"]; ok {
		t.Fatal("unknown CU")
	}
}
