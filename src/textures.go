package main

import (
	"path"
	"strconv"
	"strings"
)

// assignTextures finds the colour texture of every visible mesh.
// mask holds the NpcParam display bits: a material named "#10#Cape" is drawn only when bit 10 is set.
func assignTextures(ms []mesh, files []texFile, mats map[string][]byte, mask uint32) (out []drawMesh) {
	cache := map[string]*tex{}
	load := func(name string) *tex {
		if t, ok := cache[name]; ok {
			return t
		}
		cache[name] = nil
		for _, f := range files {
			if f.name == name {
				if t, err := decodeDDS(f.dds); err == nil {
					cache[name] = t
				}
			}
		}
		return cache[name]
	}
	isColour := func(n string) bool { return strings.HasSuffix(n, "_a") || strings.HasSuffix(n, "_d") }
	for i := range ms {
		m := &ms[i]
		name := m.mat
		if strings.HasPrefix(name, "#") {
			if p := strings.Split(name, "#"); len(p) > 2 {
				if n, err := strconv.Atoi(p[1]); err == nil && n < 32 && mask>>uint(n)&1 == 0 {
					continue
				}
				name = p[2]
			}
		}
		low := strings.ToLower(name + " " + m.mtd)
		if strings.Contains(low, "shadow") || strings.Contains(low, "decal") || strings.Contains(low, "[dummy") {
			continue
		}
		var t *tex
		base := strings.ToLower(path.Base(m.mtd))
		base = strings.TrimSuffix(base, path.Ext(base))
		if m.own != "" {
			t = load(m.own)
		}
		if d := mats[base]; d != nil && t == nil {
			_, tn := readMATBIN(d)
			for _, n := range tn {
				if isColour(n) {
					if t = load(n); t != nil {
						break
					}
				}
			}
		}
		if t == nil { // no usable material: compare names
			best, words := 0, strings.FieldsFunc(low, func(r rune) bool { return strings.ContainsRune("_[] ./|", r) })
			for _, f := range files {
				if !isColour(f.name) {
					continue
				}
				s := 0
				for _, w := range words {
					if len(w) > 1 && strings.Contains("_"+f.name+"_", "_"+w+"_") {
						s += 2
					}
				}
				if s > best {
					if c := load(f.name); c != nil {
						best, t = s, c
					}
				}
			}
		}
		dm := drawMesh{mesh: m, tex: t}
		for n, c := range cache { // relief and metal maps go by the same name
			if c == t && t != nil && isColour(n) {
				dm.bump, dm.metal = load(n[:len(n)-1]+"n"), load(n[:len(n)-1]+"m")
				break
			}
		}
		out = append(out, dm)
	}
	return
}
