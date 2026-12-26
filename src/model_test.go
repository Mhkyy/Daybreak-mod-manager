package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestDec(t *testing.T) {
	b := &archives{dir: GD, index: map[uint64]arcFile{}}
	b.add("sd/sd_dlc01", nrKeys["sd\\sd_dlc01"])
	c := map[string]int{}
	for h, f := range b.index {
		_ = f
		pathIdx := h
		ff := b.index[pathIdx]
		x, e := b.readFile(ff)
		if e != nil {
			t.Fatal(e)
		}
		c[string(x[:4])]++
	}
	fmt.Println("decrypted heads", c)
}
func TestModel(t *testing.T) {
	mb := map[string][]byte{}
	for _, n := range []string{"allmaterial", "allmaterial_dlc01"} {
		d, _ := os.ReadFile(U + "mod/material/" + n + ".matbinbnd.dcx")
		d, e := undcx(d)
		if e != nil {
			t.Fatal(e)
		}
		es, _ := bnd4(d)
		for _, x := range es {
			mb[strings.ToLower(strings.TrimSuffix(x.name, ".matbin"))] = x.data
		}
	}
	for _, c := range []string{"c5800", "c9510", "c5300", "c4340", "c4650"} {
		d, _ := os.ReadFile(U + "mod/chr/" + c + ".chrbnd.dcx")
		d, _ = undcx(d)
		es, _ := bnd4(d)
		var tx []texFile
		if h, e := os.ReadFile(U + "mod/chr/" + c + "_h.texbnd.dcx"); e == nil {
			h, _ = undcx(h)
			he, _ := bnd4(h)
			for _, x := range he {
				if strings.HasSuffix(x.name, ".tpf") {
					q, e := readTPF(x.data)
					fmt.Println(len(q), e)
					tx = append(tx, q...)
				}
			}
		}
		for _, x := range es {
			if !strings.HasSuffix(x.name, ".flver") {
				continue
			}
			ms, e := readFLVER(x.data)
			if e != nil {
				t.Fatal(c, e)
			}
			dm := assignTextures(ms, tx, mb, 0)
			for _, m := range dm {
				fmt.Println(c, m.mat, m.mtd[strings.LastIndex(m.mtd, "/")+1:], len(m.index)/3, m.tex != nil)
			}
			os.WriteFile("/tmp/"+c+".jpg", jpg(render(dm, 0.45)), 0644)
		}
	}
}
