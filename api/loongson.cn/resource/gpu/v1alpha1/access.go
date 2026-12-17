package v1alpha1

import (
	"fmt"
	r "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"loongson.cn/k8s-loonggpu-dra-driver/pkg/consts"
	"slices"
	"strings"
)

const (
	Compute  = "compute"
	Graphics = "graphics"
)

func AccessFor(configs []r.DeviceAllocationConfiguration, request string) (string, error) {
	var access string
	main, _, _ := strings.Cut(request, "/")
	for _, c := range configs {
		if c.Opaque == nil || c.Opaque.Driver != consts.DriverName {
			continue
		}
		if len(c.Requests) > 0 && !slices.Contains(c.Requests, main) && !slices.Contains(c.Requests, request) {
			continue
		}
		obj, err := runtime.Decode(Decoder, c.Opaque.Parameters.Raw)
		if err != nil {
			return "", err
		}
		cfg, ok := obj.(*GpuConfig)
		if !ok {
			return "", fmt.Errorf("unexpected config %T", obj)
		}
		switch c.Source {
		case r.AllocationConfigSourceClaim:
			if err := cfg.Validate(); err != nil {
				return "", err
			}
		case r.AllocationConfigSourceClass:
			if cfg.Access == "" {
				continue
			}
			if cfg.Access != Compute && cfg.Access != Graphics {
				return "", fmt.Errorf("invalid access %q", cfg.Access)
			}
			if access != "" && access != cfg.Access {
				return "", fmt.Errorf("conflicting access for %s", request)
			}
			access = cfg.Access
		default:
			return "", fmt.Errorf("unknown config source %s", c.Source)
		}
	}
	if access == "" {
		return DefaultGpuConfig().Access, nil
	}
	return access, nil
}
