package v1alpha1

import (
	r "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"loongson.cn/k8s-loonggpu-dra-driver/pkg/consts"
	"testing"
)

func TestAccess(t *testing.T) {
	cfg := func(req, mode string) r.DeviceAllocationConfiguration {
		return r.DeviceAllocationConfiguration{Source: r.AllocationConfigSourceClass, Requests: []string{req}, DeviceConfiguration: r.DeviceConfiguration{Opaque: &r.OpaqueDeviceConfiguration{Driver: consts.DriverName, Parameters: runtime.RawExtension{Raw: []byte(`{"apiVersion":"gpu.resource.loongson.cn/v1alpha1","kind":"GpuConfig","access":"` + mode + `"}`)}}}}
	}
	cs := []r.DeviceAllocationConfiguration{cfg("a", Compute), cfg("b", Graphics)}
	if v, e := AccessFor(cs, "b/first"); e != nil || v != Graphics {
		t.Fatal(v, e)
	}
	if v, e := AccessFor(cs, "c"); e != nil || v != Graphics {
		t.Fatal("unmatched request must default to graphics")
	}
	cs = append(cs, cfg("b", Compute))
	if _, e := AccessFor(cs, "b"); e == nil {
		t.Fatal("conflict")
	}
	cs[2].Source = r.AllocationConfigSourceClaim
	if _, e := AccessFor(cs, "b"); e == nil {
		t.Fatal("claim override")
	}
}

func TestSelectorOnlyClass(t *testing.T) {
	access, err := AccessFor(nil, "gpu")
	if err != nil || access != Graphics {
		t.Fatalf("got %q, %v", access, err)
	}
}
