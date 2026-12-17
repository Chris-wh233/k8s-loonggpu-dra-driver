package v1alpha1

import (
	"fmt"
	"slices"
	"strings"

	r "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"loongson.cn/k8s-loonggpu-dra-driver/pkg/consts"
)

// ResolveConfig uses the last matching claim config, then the last class
// config, then the driver default. Validate every applicable config.
func ResolveConfig(configs []r.DeviceAllocationConfiguration, request string) (*GpuConfig, error) {
	var class, claim *GpuConfig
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
		if err := cfg.Validate(); err != nil {
			return nil, err
		}
		switch c.Source {
		case r.AllocationConfigSourceClass:
			class = cfg
		case r.AllocationConfigSourceClaim:
			claim = cfg
		default:
			return nil, fmt.Errorf("unknown config source %q", c.Source)
		}
	}
	result := claim
	if result == nil {
		result = class
	}
	if result == nil {
		result = DefaultGpuConfig()
	}
	if err := result.Normalize(); err != nil {
		return nil, err
	}
	return result, result.Validate()
}
