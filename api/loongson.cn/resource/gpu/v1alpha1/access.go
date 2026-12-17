package v1alpha1

import (
	"fmt"
	"slices"
	"strings"

	r "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"loongson.cn/k8s-loonggpu-dra-driver/pkg/consts"
)

const (
	Compute  = "compute"
	Graphics = "graphics"
)

// apply overlays explicitly supplied fields. Do not normalize partial
// configurations before merging: omitted fields inherit lower-priority values.
func (c *GpuConfig) apply(overlay *GpuConfig) {
	if overlay.Access != "" {
		c.Access = overlay.Access
	}
}

// ResolveConfig resolves one allocation result. Keep the two sources separate:
// the scheduler may interleave them. Within a source the last set value wins.
func ResolveConfig(configs []r.DeviceAllocationConfiguration, request string) (*GpuConfig, error) {
	var class, claim GpuConfig
	main, _, _ := strings.Cut(request, "/")
	for i, c := range configs {
		if c.Opaque == nil || c.Opaque.Driver != consts.DriverName {
			continue
		}
		if len(c.Requests) > 0 && !slices.Contains(c.Requests, main) && !slices.Contains(c.Requests, request) {
			continue
		}
		obj, err := runtime.Decode(Decoder, c.Opaque.Parameters.Raw)
		if err != nil {
			return nil, fmt.Errorf("request %s config[%d]: %w", request, i, err)
		}
		cfg, ok := obj.(*GpuConfig)
		if !ok {
			return nil, fmt.Errorf("unexpected config %T", obj)
		}
		switch c.Source {
		case r.AllocationConfigSourceClass:
			if err := cfg.Validate(); err != nil {
				return nil, fmt.Errorf("class config[%d]: %w", i, err)
			}
			class.apply(cfg)
		case r.AllocationConfigSourceClaim:
			if err := cfg.ValidateClaim(); err != nil {
				return nil, fmt.Errorf("claim config[%d]: %w", i, err)
			}
			claim.apply(cfg)
		default:
			return nil, fmt.Errorf("unknown config source %q", c.Source)
		}
	}
	result := DefaultGpuConfig()
	result.apply(&class)
	result.apply(&claim)
	if err := result.Normalize(); err != nil {
		return nil, err
	}
	return result, result.Validate()
}
