// Probe checks the DRM driver and device visibility from inside a workload.
package main

import (
	"fmt"
	"golang.org/x/sys/unix"
	"log"
	"os"
	"path/filepath"
	"time"
	"unsafe"
)

type drmVersion struct {
	Major, Minor, Patch int32
	NameLen             uintptr
	Name                *byte
	DateLen             uintptr
	Date                *byte
	DescLen             uintptr
	Desc                *byte
}

func main() {
	paths, _ := filepath.Glob("/dev/dri/renderD*")
	cards, _ := filepath.Glob("/dev/dri/card*")
	fmt.Printf("renders=%v cards=%v\n", paths, cards)
	if len(paths) == 0 || len(cards) != len(paths) {
		log.Fatal("incomplete DRM devices")
	}
	for _, p := range paths {
		f, err := os.OpenFile(p, os.O_RDWR, 0)
		if err != nil {
			log.Fatal(err)
		}
		var name [128]byte
		v := drmVersion{NameLen: uintptr(len(name)), Name: &name[0]}
		// DRM_IOCTL_VERSION = _IOWR('d', 0x00, struct drm_version).
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, f.Fd(), 0xc0006400|unsafe.Sizeof(v)<<16, uintptr(unsafe.Pointer(&v)))
		if errno != 0 {
			log.Fatal(errno)
		}
		fmt.Printf("%s driver=%s %d.%d.%d\n", p, unix.ByteSliceToString(name[:]), v.Major, v.Minor, v.Patch)
		f.Close()
	}
	k, err := os.OpenFile("/dev/kcd", os.O_RDWR, 0)
	if err == nil {
		k.Close()
	} else if !os.IsNotExist(err) {
		log.Fatal(err)
	}
	fmt.Printf("kcd=%t\n", err == nil)
	if len(os.Args) > 1 && ((os.Args[1] == "compute") != (err == nil)) {
		log.Fatal("unexpected KCD access")
	}
	fmt.Println("PASS")
	if os.Getenv("HOLD") == "true" {
		time.Sleep(time.Hour)
	}
}
