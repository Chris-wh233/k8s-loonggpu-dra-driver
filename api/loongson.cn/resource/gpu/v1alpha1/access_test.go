package v1alpha1

import (
	"testing"

	r "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"loongson.cn/k8s-loonggpu-dra-driver/pkg/consts"
)

func TestResolveConfig(t *testing.T) {
	type config = r.DeviceAllocationConfiguration
	cfg := func(source r.AllocationConfigSource, mode string, requests ...string) config {
		raw := `{"apiVersion":"gpu.resource.loongson.cn/v1alpha1","kind":"GpuConfig"`
		if mode != "" {
			raw += `,"access":"` + mode + `"`
		}
		return config{Source: source, Requests: requests, DeviceConfiguration: r.DeviceConfiguration{
			Opaque: &r.OpaqueDeviceConfiguration{Driver: consts.DriverName, Parameters: runtime.RawExtension{Raw: []byte(raw + "}")}}}}
	}
	const class = r.AllocationConfigSourceClass
	const claim = r.AllocationConfigSourceClaim
	compute := cfg(class, Compute)
	graphics := cfg(class, Graphics)
	restrict := cfg(claim, Graphics)
	foreign := cfg(claim, Compute)
	foreign.Opaque.Driver = "other.example.com"
	unknown := cfg(class, "")
	unknown.Opaque.Parameters.Raw = []byte(`{"apiVersion":"gpu.resource.loongson.cn/v1alpha1","kind":"GpuConfig","typo":"bad"}`)
	for _, tc := range []struct {
		name    string
		configs []config
		want    string
	}{
		{"selector only", nil, Graphics},
		{"empty class", []config{cfg(class, "")}, Graphics},
		{"inherit", []config{compute, cfg(claim, ""), cfg(class, "")}, Compute},
		{"class order", []config{graphics, compute}, Compute},
		{"reverse class order", []config{compute, graphics}, Graphics},
		{"claim first", []config{restrict, compute}, Graphics},
		{"claim last", []config{compute, restrict, cfg(claim, "")}, Graphics},
		{"main request", []config{cfg(class, Compute, "a")}, Compute},
		{"subrequest", []config{cfg(class, Compute, "a/first")}, Compute},
		{"sibling request", []config{compute, cfg(claim, Graphics, "a/second")}, Compute},
		{"other request", []config{cfg(class, Compute, "b")}, Graphics},
		{"other driver", []config{compute, foreign}, Compute},
		{"reject escalation", []config{graphics, cfg(claim, Compute)}, ""},
		{"reject masked escalation", []config{cfg(claim, Compute), restrict}, ""},
		{"unknown field", []config{unknown}, ""},
		{"unknown access", []config{cfg(class, "invalid"), compute}, ""},
		{"unknown source", []config{cfg("unknown", "")}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveConfig(tc.configs, "a/first")
			if tc.want == "" {
				if err == nil {
					t.Fatalf("unexpected success: %+v", got)
				}
				return
			}
			if err != nil || got.Access != tc.want {
				t.Fatalf("want %q, got %+v, %v", tc.want, got, err)
			}
		})
	}
}
