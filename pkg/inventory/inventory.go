package inventory

import (
	"cmp"
	r "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/version"
	"k8s.io/dynamic-resource-allocation/deviceattribute"
	"k8s.io/utils/ptr"
	"loongson.cn/k8s-loonggpu-dra-driver/pkg/loonggpu"
	"slices"
)

func Devices(gpus []loonggpu.GPU) []r.Device {
	devices := make([]r.Device, 0, len(gpus))
	for _, g := range gpus {
		a := map[r.QualifiedName]r.DeviceAttribute{"kcd": {BoolValue: ptr.To(g.KCD.Path != "")}}
		for key, val := range map[r.QualifiedName]string{"type": "loonggpu", "productName": g.Product, "deviceID": g.DeviceID, "drmDeviceID": g.DRMDeviceID, "memorySource": g.MemorySource, "driverVersionFull": g.DriverVersion, "driverVersionSource": g.DriverVersionSource} {
			if val != "" && len(val) <= 64 {
				a[key] = r.DeviceAttribute{StringValue: ptr.To(val)}
			}
		}
		if v, e := version.ParseSemantic(g.DriverVersion); e == nil && len(v.String()) <= 64 {
			a["driverVersion"] = r.DeviceAttribute{VersionValue: ptr.To(v.String())}
		}
		for key, val := range map[r.QualifiedName]int64{"numaNode": g.NUMA, "alu32": g.ALU32, "alu64": g.ALU64} {
			if val >= 0 {
				a[key] = r.DeviceAttribute{IntValue: ptr.To(val)}
			}
		}
		if attr, e := deviceattribute.GetPCIBusIDAttribute(g.BDF); e == nil {
			a[attr.Name] = attr.Value
		}
		if attr, e := deviceattribute.GetPCIeRootAttributeByPCIBusID(g.BDF); e == nil {
			a[attr.Name] = attr.Value
		}
		c := map[r.QualifiedName]r.DeviceCapacity{}
		for key, val := range map[r.QualifiedName]int64{"memory": g.Memory, "computeUnits": g.CU, "simdUnits": g.SIMD} {
			if val > 0 {
				c[key] = r.DeviceCapacity{Value: *resource.NewQuantity(val, resource.BinarySI)}
			}
		}
		devices = append(devices, r.Device{Name: g.Name, Attributes: a, Capacity: c})
	}
	slices.SortFunc(devices, func(a, b r.Device) int { return cmp.Compare(a.Name, b.Name) })
	return devices
}
