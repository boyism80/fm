// Command exe-icon writes resources/fm.ico as the object files that go build links into the Windows programs.
// Run it at the repo root after changing the icon: go run ./tools/exe-icon
package main

import (
	"bytes"
	"encoding/binary"
	"log"
	"os"
	"path/filepath"
)

const (
	iconPath = "resources/fm.ico"
	objName  = "rsrc_windows_amd64.syso"

	typeIcon      = 3
	typeGroupIcon = 14
	langNeutral   = 0

	icoHeaderSize = 6
	icoEntrySize  = 16

	dirSize       = 16
	dirEntrySize  = 8
	dataEntrySize = 16
	subdirFlag    = 1 << 31

	coffHeaderSize  = 20
	coffSectionSize = 40
	coffRelocSize   = 10
	machineAMD64    = 0x8664
	relocAddr32NB   = 3
	classStatic     = 3
	// Initialized data that can be read.
	sectionFlags = 0x40000040
)

type resource struct {
	kind uint32
	id   uint32
	data []byte
}

// iconResources gives every picture of the icon file, then the group that lists them.
func iconResources(ico []byte) []resource {
	count := int(binary.LittleEndian.Uint16(ico[4:]))
	group := bytes.NewBuffer(bytes.Clone(ico[:icoHeaderSize]))
	var resources []resource
	for i := range count {
		entry := ico[icoHeaderSize+i*icoEntrySize:][:icoEntrySize]
		size := binary.LittleEndian.Uint32(entry[8:])
		offset := binary.LittleEndian.Uint32(entry[12:])
		id := uint32(i + 1)
		resources = append(resources, resource{typeIcon, id, ico[offset : offset+size]})
		// A group entry is a file entry with the id of the picture in place of its offset.
		group.Write(entry[:12])
		binary.Write(group, binary.LittleEndian, uint16(id))
	}
	return append(resources, resource{typeGroupIcon, 1, group.Bytes()})
}

// section lays out the tree of type, id and language, then the data. It also gives the places that hold an address.
func section(resources []resource) (body []byte, addresses []uint32) {
	var kinds [][]resource
	for _, r := range resources {
		if len(kinds) == 0 || kinds[len(kinds)-1][0].kind != r.kind {
			kinds = append(kinds, nil)
		}
		kinds[len(kinds)-1] = append(kinds[len(kinds)-1], r)
	}

	idDirs := uint32(dirSize + dirEntrySize*len(kinds))
	langDirs := idDirs + uint32(dirSize*len(kinds)+dirEntrySize*len(resources))
	dataEntries := langDirs + uint32((dirSize+dirEntrySize)*len(resources))
	data := dataEntries + uint32(dataEntrySize*len(resources))

	var out bytes.Buffer
	put := func(values ...uint32) { binary.Write(&out, binary.LittleEndian, values) }
	directory := func(entries int) { put(0, 0, 0, uint32(entries)<<16) }

	directory(len(kinds))
	next := idDirs
	for _, kind := range kinds {
		put(kind[0].kind, next|subdirFlag)
		next += uint32(dirSize + dirEntrySize*len(kind))
	}
	next = langDirs
	for _, kind := range kinds {
		directory(len(kind))
		for _, r := range kind {
			put(r.id, next|subdirFlag)
			next += dirSize + dirEntrySize
		}
	}
	for i := range resources {
		directory(1)
		put(langNeutral, dataEntries+uint32(i*dataEntrySize))
	}
	next = data
	for _, r := range resources {
		addresses = append(addresses, uint32(out.Len()))
		put(next, uint32(len(r.data)), 0, 0)
		next += uint32(aligned(len(r.data)))
	}
	for _, r := range resources {
		out.Write(r.data)
		out.Write(make([]byte, aligned(len(r.data))-len(r.data)))
	}
	return out.Bytes(), addresses
}

func aligned(size int) int { return (size + 7) &^ 7 }

func object(body []byte, addresses []uint32) []byte {
	name := [8]byte{'.', 'r', 's', 'r', 'c'}
	relocs := uint32(coffHeaderSize + coffSectionSize + len(body))
	symbols := relocs + uint32(coffRelocSize*len(addresses))

	var out bytes.Buffer
	put := func(values ...any) {
		for _, value := range values {
			binary.Write(&out, binary.LittleEndian, value)
		}
	}
	// File header: machine, sections, time, symbol table, symbols, optional header size, flags.
	put(uint16(machineAMD64), uint16(1), uint32(0), symbols, uint32(1), uint16(0), uint16(0))
	// Section header: name, virtual size and address, size, data, relocations, lines, their counts, flags.
	put(name, uint32(0), uint32(0), uint32(len(body)), uint32(coffHeaderSize+coffSectionSize), relocs, uint32(0),
		uint16(len(addresses)), uint16(0), uint32(sectionFlags))
	out.Write(body)
	for _, address := range addresses {
		put(address, uint32(0), uint16(relocAddr32NB))
	}
	// The one symbol, the section itself: name, value, section, type, class, extra records. Then an empty string table.
	put(name, uint32(0), int16(1), uint16(0), uint8(classStatic), uint8(0))
	put(uint32(4))
	return out.Bytes()
}

func main() {
	ico, err := os.ReadFile(iconPath)
	if err != nil {
		log.Fatal(err)
	}
	programs, err := filepath.Glob("cmd/*/main.go")
	if err != nil {
		log.Fatal(err)
	}
	obj := object(section(iconResources(ico)))
	for _, program := range programs {
		if err := os.WriteFile(filepath.Join(filepath.Dir(program), objName), obj, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
