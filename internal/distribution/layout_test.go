// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package distribution

import (
	"encoding/binary"
	"testing"
)

// minimalELF builds a tiny little-endian ELF64 file whose section name table
// contains the given section names. It is enough for debug/elf section parsing.
func minimalELF(names ...string) []byte {
	strtab := []byte{0}
	offsets := make([]uint32, 0, len(names))
	for _, name := range names {
		offsets = append(offsets, uint32(len(strtab)))
		strtab = append(strtab, name...)
		strtab = append(strtab, 0)
	}
	shnum := 1 + len(names) + 1
	shoff := uint64(64)
	strtabOff := shoff + uint64(shnum)*64

	out := make([]byte, strtabOff+uint64(len(strtab)))
	copy(out, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(out[16:], 2)               // ET_EXEC
	binary.LittleEndian.PutUint16(out[18:], 183)             // EM_AARCH64
	binary.LittleEndian.PutUint32(out[20:], 1)               // EV_CURRENT
	binary.LittleEndian.PutUint64(out[40:], shoff)           // e_shoff
	binary.LittleEndian.PutUint16(out[52:], 64)              // e_ehsize
	binary.LittleEndian.PutUint16(out[58:], 64)              // e_shentsize
	binary.LittleEndian.PutUint16(out[60:], uint16(shnum))   // e_shnum
	binary.LittleEndian.PutUint16(out[62:], uint16(shnum-1)) // e_shstrndx

	for i, off := range offsets {
		sh := shoff + uint64(i+1)*64
		binary.LittleEndian.PutUint32(out[sh:], off)  // sh_name
		binary.LittleEndian.PutUint32(out[sh+4:], 1)  // SHT_PROGBITS
		binary.LittleEndian.PutUint64(out[sh+48:], 1) // sh_addralign
	}
	shstr := shoff + uint64(shnum-1)*64
	binary.LittleEndian.PutUint32(out[shstr:], 0)   // unnamed section header string table
	binary.LittleEndian.PutUint32(out[shstr+4:], 3) // SHT_STRTAB
	binary.LittleEndian.PutUint64(out[shstr+24:], strtabOff)
	binary.LittleEndian.PutUint64(out[shstr+32:], uint64(len(strtab)))
	binary.LittleEndian.PutUint64(out[shstr+48:], 1)
	copy(out[strtabOff:], strtab)
	return out
}

func TestArchiveNameForHarmonyOSPC(t *testing.T) {
	got := ArchiveName("v0.4.0", "ohos", "arm64")
	if want := "harmony-ops-v0.4.0-ohos-arm64.tar.gz"; got != want {
		t.Fatalf("ArchiveName = %q, want %q", got, want)
	}
}

func TestHasCodeSignature(t *testing.T) {
	if HasCodeSignature(nil) || HasCodeSignature([]byte("not an elf")) {
		t.Fatal("non-ELF input reported as signed")
	}
	if HasCodeSignature(minimalELF(".text", ".rodata")) {
		t.Fatal("ELF without .codesign reported as signed")
	}
	signed := minimalELF(".text", ".rodata", ".codesign")
	if !HasCodeSignature(signed) {
		t.Fatal("ELF with .codesign not detected")
	}
}
