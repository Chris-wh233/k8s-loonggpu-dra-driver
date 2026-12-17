// Test-only DRA peer. Publishes one synthetic device and a per-claim CDI
// environment marker. Never imports the LoongGPU discovery or allocation code.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	r "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
	kp "k8s.io/dynamic-resource-allocation/kubeletplugin"
	rs "k8s.io/dynamic-resource-allocation/resourceslice"
	cdi "tags.cncf.io/container-device-interface/pkg/cdi"
	spec "tags.cncf.io/container-device-interface/specs-go"
)

const driver = "peer.dra.example.com"
const kind = "dra.example.com/peer"

type peer struct {
	node, device string
	cache        *cdi.Cache
}

func (p *peer) HandleError(_ context.Context, err error, msg string) { log.Printf("%s: %v", msg, err) }

func (p *peer) prepare(c *r.ResourceClaim) kp.PrepareResult {
	for _, result := range c.Status.Allocation.Devices.Results {
		if result.Driver != driver || result.Pool != p.node || result.Device != p.device {
			continue
		}
		uid := string(c.UID)
		marker := spec.Device{Name: uid, ContainerEdits: spec.ContainerEdits{Env: []string{"DRA_TEST_PEER=" + uid}}}
		file := &spec.Spec{Version: "0.6.0", Kind: kind, Devices: []spec.Device{marker}}
		if err := p.cache.WriteSpec(file, "dra-peer-"+uid); err != nil {
			return kp.PrepareResult{Err: err}
		}
		log.Printf("prepared %s request=%s", uid, result.Request)
		return kp.PrepareResult{Devices: []kp.Device{{Requests: []string{result.Request}, PoolName: p.node, DeviceName: p.device, CDIDeviceIDs: []string{kind + "=" + uid}}}}
	}
	return kp.PrepareResult{Err: fmt.Errorf("peer allocation missing")}
}

func (p *peer) PrepareResourceClaims(_ context.Context, claims []*r.ResourceClaim) (map[types.UID]kp.PrepareResult, error) {
	results := map[types.UID]kp.PrepareResult{}
	for _, c := range claims {
		results[c.UID] = p.prepare(c)
	}
	return results, nil
}
func (p *peer) UnprepareResourceClaims(_ context.Context, claims []kp.NamespacedObject) (map[types.UID]error, error) {
	results := map[types.UID]error{}
	for _, c := range claims {
		results[c.UID] = p.cache.RemoveSpec("dra-peer-" + string(c.UID))
		log.Printf("release %s error=%v", c.UID, results[c.UID])
	}
	return results, nil
}

func run(node, device, kubeconfig string) error {
	cfg, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		return err
	}
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return err
	}
	cache, err := cdi.NewCache(cdi.WithSpecDirs("/etc/cdi"))
	if err != nil {
		return err
	}
	dir := filepath.Join(kp.KubeletPluginsDir, driver)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	h, err := kp.Start(ctx, &peer{node, device, cache}, kp.KubeClient(client), kp.DriverName(driver), kp.NodeName(node), kp.PluginDataDirectoryPath(dir))
	if err != nil {
		return err
	}
	defer h.Stop()
	pool := rs.Pool{Slices: []rs.Slice{{Devices: []r.Device{{Name: device}}}}}
	if err := h.PublishResources(ctx, rs.DriverResources{Pools: map[string]rs.Pool{node: pool}}); err != nil {
		return err
	}
	<-ctx.Done()
	return nil
}

// check runs in the three workload containers. Request scoping must
// distinguish drivers even if pool and device names are identical.
func check(mode string) {
	peerID := os.Getenv("DRA_TEST_PEER")
	name := os.Getenv("DRA_RESOURCE_DRIVER_NAME")
	fmt.Printf("mode=%s peer=%q driver=%q\n", mode, peerID, name)
	if (mode != "gpu") != (peerID != "") {
		log.Fatal("wrong CDI marker")
	}
	if mode == "peer" {
		paths, err := filepath.Glob("/dev/dri/*")
		if err != nil || len(paths) > 0 || name != "" {
			log.Fatal("unexpected DRM or LoongGPU edits")
		}
		if _, err := os.Stat("/dev/kcd"); !os.IsNotExist(err) {
			log.Fatal("unexpected KCD")
		}
		fmt.Println("PASS")
		if os.Getenv("HOLD") == "true" {
			time.Sleep(time.Hour)
		}
		return
	}
	if name != "gpu.loongson.cn" {
		log.Fatal("missing LoongGPU CDI")
	}
	log.Fatal(syscall.Exec("/probe", []string{"probe", "compute"}, os.Environ()))
}
func main() {
	if len(os.Args) == 2 {
		check(os.Args[1])
		return
	}
	if len(os.Args) != 4 {
		log.Fatal("usage: peer NODE DEVICE KUBECONFIG")
	}
	if err := run(os.Args[1], os.Args[2], os.Args[3]); err != nil {
		log.Fatal(err)
	}
}
