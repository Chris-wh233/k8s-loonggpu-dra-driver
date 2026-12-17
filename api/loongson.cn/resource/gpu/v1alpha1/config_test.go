package v1alpha1

import (
	r "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"loongson.cn/k8s-loonggpu-dra-driver/pkg/consts"
	"testing"
)

func TestConfig(t *testing.T) {
	for _, source := range []r.AllocationConfigSource{r.AllocationConfigSourceClass, r.AllocationConfigSourceClaim} {
		opaque := &r.OpaqueDeviceConfiguration{Driver: consts.DriverName}
		configs := []r.DeviceAllocationConfiguration{{Source: source, Requests: []string{"gpu"}, DeviceConfiguration: r.DeviceConfiguration{Opaque: opaque}}}
		opaque.Parameters = runtime.RawExtension{Raw: []byte(`{"apiVersion":"gpu.resource.loongson.cn/v1alpha1","kind":"GpuConfig"}`)}
		if _, err := ResolveConfig(configs, "gpu/first"); err != nil {
			t.Fatal(err)
		}
		opaque.Parameters.Raw = []byte(`{"apiVersion":"gpu.resource.loongson.cn/v1alpha1","kind":"GpuConfig","access":"graphics"}`)
		if _, err := ResolveConfig(configs, "gpu/first"); err == nil {
			t.Fatal("obsolete access accepted")
		}
		if _, err := ResolveConfig(configs, "other"); err != nil {
			t.Fatal(err)
		}
		opaque.Driver = "other.example.com"
		if _, err := ResolveConfig(configs, "gpu"); err != nil {
			t.Fatal(err)
		}
	}
}
