package main

import (
	r "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"loongson.cn/k8s-loonggpu-dra-driver/pkg/consts"
	"loongson.cn/k8s-loonggpu-dra-driver/pkg/loonggpu"
	"os"
	"path/filepath"
	"testing"
)

func TestLifecycle(t *testing.T) {
	c := &Config{flags: &Flags{nodeName: "node", cdiRoot: t.TempDir(), kubeletPluginsDirectoryPath: t.TempDir()}}
	g := loonggpu.GPU{Name: "gpu-0", Product: "LG210", Card: loonggpu.Node{Path: "/dev/dri/card0", Major: 226}, Render: loonggpu.Node{Path: "/dev/dri/renderD129", Major: 226, Minor: 129}, KCD: loonggpu.Node{Path: "/dev/kcd", Major: 237}}
	scan := func() (loonggpu.Inventory, error) { return loonggpu.Inventory{Devices: []loonggpu.GPU{g}}, nil }
	s, err := newState(c, scan)
	if err != nil {
		t.Fatal(err)
	}
	claim := &r.ResourceClaim{}
	claim.UID = "abcd"
	claim.Status.Allocation = &r.AllocationResult{}
	d := &claim.Status.Allocation.Devices
	d.Results = []r.DeviceRequestAllocationResult{{Driver: consts.DriverName, Pool: "node", Device: g.Name, Request: "gpu"}}
	d.Config = []r.DeviceAllocationConfiguration{{Source: r.AllocationConfigSourceClass, DeviceConfiguration: r.DeviceConfiguration{Opaque: &r.OpaqueDeviceConfiguration{Driver: consts.DriverName, Parameters: runtime.RawExtension{Raw: []byte(`{"apiVersion":"gpu.resource.loongson.cn/v1alpha1","kind":"GpuConfig","access":"graphics"}`)}}}}}
	for range 2 {
		ds, err := s.Prepare(claim)
		if err != nil || len(ds) != 1 {
			t.Fatal(ds, err)
		}
	}
	cp, err := s.load()
	if err != nil {
		t.Fatal(err)
	}
	if len(edits(cp.V1.PreparedClaims["abcd"])[0].ContainerEdits.DeviceNodes) != 2 {
		t.Fatal("graphics exposed KCD")
	}
	if err = s.cdi.DeleteClaimSpecFile("abcd"); err != nil {
		t.Fatal(err)
	}
	s, err = newState(c, scan)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(c.flags.cdiRoot + "/*abcd*")
	if len(files) != 1 {
		t.Fatal(files)
	}
	g.Render.Minor++
	if _, err = s.Prepare(claim); err == nil {
		t.Fatal("device changed")
	}
	for range 2 {
		if err = s.Unprepare("abcd"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = os.Stat(files[0]); !os.IsNotExist(err) {
		t.Fatal("leftover CDI")
	}
	if err = os.WriteFile(filepath.Join(c.DriverPluginPath(), DriverPluginCheckpointFile), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = newState(c, scan); err == nil {
		t.Fatal("corrupt checkpoint accepted")
	}
}
