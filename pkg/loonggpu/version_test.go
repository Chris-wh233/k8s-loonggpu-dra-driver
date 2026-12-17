package loonggpu

import (
	"debug/elf"
	"os"
	"path/filepath"
	"testing"
)

func TestModuleVersion(t *testing.T) {
	root := t.TempDir()
	module := filepath.Join(root, "module/loonggpu")
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	check := func(v, src string) {
		t.Helper()
		got, source := driverVersion(root, root+"/dkms")
		if got != v || source != src {
			t.Fatalf("got %q from %q, want %q from %q", got, source, v, src)
		}
	}
	check("", "")
	notePath := filepath.Join(module, "notes", buildNote)
	write(notePath, []byte("invalid"))
	check("", "")
	write(module+"/version", []byte("1.2.3\n"))
	check("1.2.3", "sysfs")
	write(module+"/version", nil)
	// Use a local ELF fixture so tests need neither GPU hardware nor DKMS.
	f, err := elf.Open("/bin/sh")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	section := f.Section(buildNote)
	if section == nil {
		t.Skip("shell has no GNU build ID")
	}
	note, err := section.Data()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("/bin/sh")
	if err != nil {
		t.Fatal(err)
	}
	write(root+"/dkms/1.0.2/kernel/arch/module/loonggpu.ko", data)
	write(notePath, note)
	check("1.0.2", "dkms-build-id")
	note[16] ^= 1
	write(notePath, note)
	check("", "")
	note[16] ^= 1
	write(notePath, note)
	write(root+"/dkms/1.0.3/kernel/arch/module/loonggpu.ko", data)
	check("", "")
}
