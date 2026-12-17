package loonggpu

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
)

const buildNote = ".note.gnu.build-id"

// Only compare complete, nonempty GNU build-ID notes. A DKMS installation
// may have been upgraded since the currently running module was loaded.
func validBuildNote(b []byte) bool {
	if len(b) < 17 || len(b) > 256 || binary.LittleEndian.Uint32(b) != 4 ||
		binary.LittleEndian.Uint32(b[8:]) != 3 || string(b[12:16]) != "GNU\x00" {
		return false
	}
	n := int(binary.LittleEndian.Uint32(b[4:]))
	return n > 0 && 16+((n+3)&^3) == len(b)
}

func matchesBuild(path string, note []byte) bool {
	f, err := elf.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	s := f.Section(buildNote)
	if s == nil || s.Size != uint64(len(note)) {
		return false
	}
	data, err := s.Data()
	return err == nil && bytes.Equal(data, note)
}

// driverVersion prefers the kernel's version. Only a unique DKMS version
// with a matching ELF note is a valid fallback. Never use a directory alone.
func driverVersion(sys, dkms string) (string, string) {
	module := filepath.Join(sys, "module", "loonggpu")
	if v := read(filepath.Join(module, "version")); v != "" {
		return v, "sysfs"
	}
	note, err := os.ReadFile(filepath.Join(module, "notes", buildNote))
	if err != nil || !validBuildNote(note) || dkms == "" {
		return "", ""
	}
	files, _ := filepath.Glob(filepath.Join(dkms, "*", "*", "*", "module", "loonggpu.ko"))
	var version string
	for _, path := range files {
		if !matchesBuild(path, note) {
			continue
		}
		rel, err := filepath.Rel(dkms, path)
		if err != nil {
			continue
		}
		candidate, _, _ := strings.Cut(rel, "/")
		if version != "" && version != candidate {
			return "", ""
		}
		version = candidate
	}
	if version == "" {
		return "", ""
	}
	return version, "dkms-build-id"
}
