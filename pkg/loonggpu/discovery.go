package loonggpu

import (
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type Node struct {
	Path         string
	Major, Minor uint32
}
type GPU struct {
	DriverVersionSource                                                    string
	Name, BDF, Product, DeviceID, DRMDeviceID, MemorySource, DriverVersion string
	Memory, ALU32, ALU64, NUMA, SIMD, CU                                   int64
	Card, Render, KCD                                                      Node
}
type Inventory struct {
	Devices  []GPU
	Warnings []string
}
type Scanner struct {
	Sys, Dev, DKMS string
	inspect        func(string) (Node, error)
}

func Host() Scanner {
	return Scanner{Sys: "/sys", Dev: "/dev", DKMS: "/var/lib/dkms/loonggpu", inspect: statNode}
}
func statNode(path string) (Node, error) {
	var s unix.Stat_t
	if err := unix.Stat(path, &s); err != nil {
		return Node{}, err
	}
	if s.Mode&unix.S_IFMT != unix.S_IFCHR {
		return Node{}, fmt.Errorf("%s is not a character device", path)
	}
	return Node{path, unix.Major(s.Rdev), unix.Minor(s.Rdev)}, nil
}
func read(path string) string { b, _ := os.ReadFile(path); return strings.TrimSpace(string(b)) }
func (s Scanner) node(path, sys string) (Node, error) {
	n, err := s.inspect(filepath.Join(s.Dev, path))
	if err != nil {
		return Node{}, err
	}
	if fmt.Sprintf("%d:%d", n.Major, n.Minor) != read(sys+"/dev") {
		return Node{}, fmt.Errorf("dev_t mismatch: %s", path)
	}
	return n, nil
}

var renderRE = regexp.MustCompile("^renderD[0-9]+$")
var cardRE = regexp.MustCompile("^card[0-9]+$")
var bdfRE = regexp.MustCompile("^[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}[.][0-7]$")
var idRE = regexp.MustCompile("^0x[0-9a-f]{4}$")

func number(v string) int64 {
	n, e := strconv.ParseInt(v, 10, 64)
	if e != nil {
		return -1
	}
	return n
}
func properties(path, sep string) map[string]string {
	p := map[string]string{}
	for _, line := range strings.Split(read(path), "\n") {
		k, v, ok := strings.Cut(line, sep)
		if ok {
			p[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return p
}
func (s Scanner) drm(render string) (GPU, error) {
	var g GPU
	root := s.Sys + "/class/drm/" + render
	parent, err := filepath.EvalSymlinks(root + "/device")
	if err != nil {
		return g, err
	}
	module, _ := filepath.EvalSymlinks(parent + "/driver/module")
	driver, _ := filepath.EvalSymlinks(parent + "/driver")
	if module != s.Sys+"/module/loonggpu" || (filepath.Base(driver) != "loonggpu-dc" && filepath.Base(driver) != "loonggpu") || read(parent+"/vendor") != "0x0014" {
		return g, fmt.Errorf("not a loonggpu device")
	}
	g.BDF = filepath.Base(parent)
	g.Name = "gpu-" + strings.NewReplacer(":", "-", ".", "-").Replace(g.BDF)
	g.DRMDeviceID = read(parent + "/device")
	p := properties(parent+"/gpu_info", ":")
	g.Product = p["GPU family"]
	g.DeviceID = strings.ToLower(p["Device ID"])
	if !bdfRE.MatchString(g.BDF) || !idRE.MatchString(g.DeviceID) || !idRE.MatchString(g.DRMDeviceID) || g.Product == "" || g.Product == "NO_GPU" {
		return g, fmt.Errorf("invalid GPU identity at %s", parent)
	}
	entries, err := os.ReadDir(parent + "/drm")
	if err != nil {
		return g, err
	}
	var card string
	for _, e := range entries {
		if cardRE.MatchString(e.Name()) {
			if card != "" {
				return g, fmt.Errorf("multiple cards")
			}
			card = e.Name()
		}
		if renderRE.MatchString(e.Name()) && e.Name() != render {
			return g, fmt.Errorf("multiple renders")
		}
	}
	if card == "" {
		return g, fmt.Errorf("missing card")
	}
	g.Card, err = s.node("dri/"+card, parent+"/drm/"+card)
	if err != nil {
		return g, err
	}
	g.Render, err = s.node("dri/"+render, parent+"/drm/"+render)
	if err != nil {
		return g, err
	}
	g.NUMA = number(read(parent + "/numa_node"))
	g.ALU32 = number(p["GPU ALU32"])
	g.ALU64 = number(p["GPU ALU64"])
	f := strings.Fields(p["VRAM size"])
	if len(f) >= 2 && f[1] == "MB" {
		if m := number(f[0]); m > 0 && m < 1<<43 {
			g.Memory = m << 20
			g.MemorySource = "gpu_info"
			if strings.HasSuffix(p["VRAM size"], "*") {
				g.MemorySource = "vbios"
			}
		}
	}
	return g, nil
}
func (s Scanner) Discover() (Inventory, error) {
	var out Inventory
	entries, err := os.ReadDir(s.Sys + "/class/drm")
	if err != nil {
		return out, err
	}
	for _, e := range entries {
		if !renderRE.MatchString(e.Name()) {
			continue
		}
		g, err := s.drm(e.Name())
		if err != nil {
			out.Warnings = append(out.Warnings, e.Name()+": "+err.Error())
			continue
		}
		out.Devices = append(out.Devices, g)
	}
	if len(out.Devices) > 0 {
		version, source := driverVersion(s.Sys, s.DKMS)
		for i := range out.Devices {
			out.Devices[i].DriverVersion = version
			out.Devices[i].DriverVersionSource = source
		}
	}
	root := s.Sys + "/class/kcd/kcd"
	kcd, err := s.node("kcd", root)
	if err == nil {
		for range 3 {
			before := read(root + "/topology/generation_id")
			if before == "" {
				break
			}
			next := Inventory{Devices: append([]GPU(nil), out.Devices...), Warnings: append([]string(nil), out.Warnings...)}
			err = next.topology(root+"/topology/nodes", kcd)
			if err != nil {
				break
			}
			if before == read(root+"/topology/generation_id") {
				return next, nil
			}
		}
	}
	out.Warnings = append(out.Warnings, fmt.Sprintf("KCD unavailable or unstable (%v)", err))
	return out, nil
}
func (out *Inventory) topology(root string, kcd Node) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	matches := map[int64][]string{}
	for _, e := range entries {
		dir := root + "/" + e.Name()
		if number(read(dir+"/gpu_id")) <= 0 {
			continue
		}
		minor := number(properties(dir+"/properties", " ")["drm_render_minor"])
		matches[minor] = append(matches[minor], dir)
	}
	for i := range out.Devices {
		g := &out.Devices[i]
		dirs := matches[int64(g.Render.Minor)]
		if len(dirs) == 0 {
			continue
		}
		p := properties(dirs[0]+"/properties", " ")
		if len(dirs) != 1 || number(p["vendor_id"]) != 20 || fmt.Sprintf("0x%04x", number(p["device_id"])) != g.DeviceID {
			out.Warnings = append(out.Warnings, g.Name+": conflicting KCD identity")
			continue
		}
		g.KCD = kcd
		if n := number(p["simd_count"]); n > 0 {
			g.SIMD = n
			if per := number(p["simd_per_cu"]); per > 0 && n%per == 0 {
				g.CU = n / per
			}
		}
		banks, _ := filepath.Glob(dirs[0] + "/mem_banks/*/properties")
		var total int64
		for _, path := range banks {
			b := properties(path, " ")
			if b["heap_type"] == "1" {
				n := number(b["size_in_bytes"])
				if n <= 0 || n > 1<<63-1-total {
					total = 0
					break
				}
				total += n
			}
		}
		if total > 0 && int64(len(banks)) == number(p["mem_banks_count"]) {
			if g.Memory != 0 && g.Memory != total {
				out.Warnings = append(out.Warnings, g.Name+": KCD memory differs from gpu_info")
			}
			g.Memory = total
			g.MemorySource = "kcd"
		}
	}
	return nil
}
