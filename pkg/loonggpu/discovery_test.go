package loonggpu

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiscovery(t *testing.T) {
	root := t.TempDir()
	write := func(path, value string) {
		t.Helper()
		path = root + path
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(src, dst string) {
		t.Helper()
		if err := os.Symlink(root+src, root+dst); err != nil {
			t.Fatal(err)
		}
	}
	p := "/devices/0000:08:00.0"
	k := "/class/kcd/kcd"
	n := k + "/topology/nodes/"
	write("/module/loonggpu/version", "1.2.3")
	write("/bus/loonggpu-dc/bind", "")
	link("/module/loonggpu", "/bus/loonggpu-dc/module")
	write(p+"/vendor", "0x0014")
	write(p+"/device", "0x9a10")
	link("/bus/loonggpu-dc", p+"/driver")
	write(p+"/gpu_info", "GPU family: LG210\nDevice ID: 0x9a10\nVRAM size: 1024 MB *")
	write(p+"/drm/card5/dev", "226:5")
	write(p+"/drm/card5-DP-1/status", "connected")
	write(p+"/drm/renderD129/dev", "226:129")
	write("/class/drm/renderD129/dev", "226:129")
	link(p, "/class/drm/renderD129/device")
	s := Scanner{Sys: root, Dev: "/dev", inspect: func(path string) (Node, error) {
		if path == "/dev/kcd" {
			return Node{path, 237, 0}, nil
		}
		if strings.HasSuffix(path, "card5") {
			return Node{path, 226, 5}, nil
		}
		return Node{path, 226, 129}, nil
	}}
	get := func(count int) GPU {
		t.Helper()
		inv, err := s.Discover()
		if err != nil || len(inv.Devices) != count {
			t.Fatalf("%+v %v", inv, err)
		}
		if count == 0 {
			return GPU{}
		}
		return inv.Devices[0]
	}
	if g := get(1); g.Memory != 1<<30 || g.KCD.Path != "" || g.NUMA != -1 {
		t.Fatal(g)
	}
	write(k+"/dev", "237:0")
	write(k+"/topology/generation_id", "3")
	write(n+"0/gpu_id", "0")
	gpu := func(i string) {
		write(n+i+"/gpu_id", "42")
		write(n+i+"/properties", "drm_render_minor 129\ndevice_id 39440\nvendor_id 20\nsimd_count 32\nsimd_per_cu 4\nmem_banks_count 1")
	}
	gpu("1")
	write(n+"1/mem_banks/0/properties", "heap_type 1\nsize_in_bytes 34359738368")
	if g := get(1); g.CU != 8 || g.Memory != 32<<30 || g.KCD.Path != "/dev/kcd" {
		t.Fatal(g)
	}
	gpu("2")
	if get(1).KCD.Path != "" {
		t.Fatal("duplicate KCD match")
	}
	write(p+"/vendor", "0x1002")
	get(0)
	write(p+"/vendor", "0x0014")
	write(p+"/drm/card5/dev", "226:9")
	get(0)
	write(p+"/drm/card5/dev", "226:5")
	write(p+"/gpu_info", "GPU family: NO_GPU\nDevice ID: 0x9a10")
	get(0)
}
