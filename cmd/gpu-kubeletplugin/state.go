package main

import (
	"errors"
	"fmt"
	"slices"
	"sync"

	r "k8s.io/api/resource/v1"
	"k8s.io/dynamic-resource-allocation/kubeletplugin"
	"k8s.io/klog/v2"
	"k8s.io/kubernetes/pkg/kubelet/checkpointmanager"
	cdiapi "tags.cncf.io/container-device-interface/pkg/cdi"
	spec "tags.cncf.io/container-device-interface/specs-go"

	api "loongson.cn/k8s-loonggpu-dra-driver/api/loongson.cn/resource/gpu/v1alpha1"
	"loongson.cn/k8s-loonggpu-dra-driver/pkg/consts"
	"loongson.cn/k8s-loonggpu-dra-driver/pkg/loonggpu"
)

type Allocation struct {
	DeviceName string
	// Preserve the v0.3 JSON field order for checkpoint checksum verification.
	LegacyAccess      string `json:"Access,omitempty"`
	Product, DeviceID string
	Requests          []string
	Card, Render, KCD loonggpu.Node
}
type PreparedClaims map[string][]Allocation
type PreparedDevice struct {
	DeviceName     string
	ContainerEdits *cdiapi.ContainerEdits
}
type PreparedDevices []PreparedDevice
type DeviceState struct {
	sync.Mutex
	pool        string
	allocatable []loonggpu.GPU
	discover    func() (loonggpu.Inventory, error)
	cdi         *CDIHandler
	manager     checkpointmanager.CheckpointManager
}

func NewDeviceState(config *Config) (*DeviceState, error) {
	return newState(config, loonggpu.Host().Discover)
}
func newState(config *Config, scan func() (loonggpu.Inventory, error)) (*DeviceState, error) {
	inv, err := scan()
	if err != nil {
		return nil, err
	}
	for _, warning := range inv.Warnings {
		klog.Warning(warning)
	}
	cdi, err := NewCDIHandler(config)
	if err != nil {
		return nil, err
	}
	manager, err := checkpointmanager.NewCheckpointManager(config.DriverPluginPath())
	if err != nil {
		return nil, err
	}
	s := &DeviceState{pool: config.flags.nodeName, allocatable: inv.Devices, discover: scan, cdi: cdi, manager: manager}
	files, err := manager.ListCheckpoints()
	if err != nil {
		return nil, err
	}
	if !slices.Contains(files, DriverPluginCheckpointFile) {
		if err := manager.CreateCheckpoint(DriverPluginCheckpointFile, newCheckpoint()); err != nil {
			return nil, err
		}
	}
	cp, err := s.load()
	if err != nil {
		return nil, err
	}
	if err := cdi.CreateCommonSpecFile(); err != nil {
		return nil, err
	}
	for uid, list := range cp.V1.PreparedClaims {
		if err := validate(list, inv.Devices); err != nil {
			// Keep serving Unprepare even when a previously allocated card is gone.
			klog.Errorf("cannot restore %s: %v", uid, err)
			if err := cdi.DeleteClaimSpecFile(uid); err != nil {
				return nil, err
			}
			continue
		}
		if err := cdi.CreateClaimSpecFile(uid, edits(list)); err != nil {
			return nil, err
		}
	}
	return s, nil
}
func (s *DeviceState) load() (*Checkpoint, error) {
	cp := newCheckpoint()
	if err := s.manager.GetCheckpoint(DriverPluginCheckpointFile, cp); err != nil {
		return nil, err
	}
	if cp.V1 == nil || cp.V1.PreparedClaims == nil {
		return nil, errors.New("invalid checkpoint")
	}
	return cp, nil
}
func find(gpus []loonggpu.GPU, name string) (Allocation, error) {
	for _, g := range gpus {
		if g.Name != name {
			continue
		}
		if g.Card.Path == "" || g.Render.Path == "" || g.KCD.Path == "" {
			return Allocation{}, fmt.Errorf("incomplete DRM/KCD device %s", name)
		}
		return Allocation{DeviceName: g.Name, Product: g.Product, DeviceID: g.DeviceID, Card: g.Card, Render: g.Render, KCD: g.KCD}, nil
	}
	return Allocation{}, fmt.Errorf("device %s not found", name)
}
func validate(list []Allocation, gpus []loonggpu.GPU) error {
	for _, a := range list {
		current, err := find(gpus, a.DeviceName)
		if err != nil {
			return err
		}
		if current.Card != a.Card || current.Render != a.Render || current.KCD != a.KCD || current.Product != a.Product || current.DeviceID != a.DeviceID {
			return fmt.Errorf("device identity changed: %s", a.DeviceName)
		}
	}
	return nil
}
func edits(list []Allocation) PreparedDevices {
	var result PreparedDevices
	for _, a := range list {
		e := &spec.ContainerEdits{}
		for _, n := range []loonggpu.Node{a.Card, a.Render, a.KCD} {
			if n.Path != "" {
				e.DeviceNodes = append(e.DeviceNodes, &spec.DeviceNode{Path: n.Path, HostPath: n.Path, Type: "c", Major: int64(n.Major), Minor: int64(n.Minor), Permissions: "rw"})
			}
		}
		result = append(result, PreparedDevice{a.DeviceName, &cdiapi.ContainerEdits{ContainerEdits: e}})
	}
	return result
}
func (s *DeviceState) Prepare(claim *r.ResourceClaim) ([]kubeletplugin.Device, error) {
	s.Lock()
	defer s.Unlock()
	uid := string(claim.UID)
	if uid == "" || claim.Status.Allocation == nil {
		return nil, errors.New("missing UID or allocation")
	}
	cp, err := s.load()
	if err != nil {
		return nil, err
	}
	list, exists := cp.V1.PreparedClaims[uid]
	if !exists {
		devices := claim.Status.Allocation.Devices
		for _, result := range devices.Results {
			if result.Driver != consts.DriverName {
				continue
			}
			if result.Pool != s.pool || result.Request == "" {
				return nil, fmt.Errorf("invalid pool or request for %s", result.Device)
			}
			if _, err := api.ResolveConfig(devices.Config, result.Request); err != nil {
				return nil, err
			}
			a, err := find(s.allocatable, result.Device)
			if err != nil {
				return nil, err
			}
			i := slices.IndexFunc(list, func(old Allocation) bool { return old.DeviceName == a.DeviceName })
			if i < 0 {
				i = len(list)
				list = append(list, a)
			}
			if !slices.Contains(list[i].Requests, result.Request) {
				list[i].Requests = append(list[i].Requests, result.Request)
			}
		}
		if len(list) == 0 {
			return nil, errors.New("no local allocation")
		}
	}
	inv, err := s.discover()
	if err != nil {
		return nil, err
	}
	if err := validate(list, inv.Devices); err != nil {
		return nil, err
	}
	if err := s.cdi.CreateClaimSpecFile(uid, edits(list)); err != nil {
		return nil, err
	}
	if !exists {
		cp.V1.PreparedClaims[uid] = list
		if err := s.manager.CreateCheckpoint(DriverPluginCheckpointFile, cp); err != nil {
			return nil, errors.Join(err, s.cdi.DeleteClaimSpecFile(uid))
		}
	}
	var prepared []kubeletplugin.Device
	for _, a := range list {
		prepared = append(prepared, kubeletplugin.Device{Requests: a.Requests, PoolName: s.pool, DeviceName: a.DeviceName, CDIDeviceIDs: s.cdi.GetClaimDevices(uid, []string{a.DeviceName})})
	}
	return prepared, nil
}
func (s *DeviceState) Unprepare(uid string) error {
	s.Lock()
	defer s.Unlock()
	cp, err := s.load()
	if err != nil {
		return err
	}
	if err := s.cdi.DeleteClaimSpecFile(uid); err != nil {
		return err
	}
	if _, ok := cp.V1.PreparedClaims[uid]; !ok {
		return nil
	}
	delete(cp.V1.PreparedClaims, uid)
	return s.manager.CreateCheckpoint(DriverPluginCheckpointFile, cp)
}
