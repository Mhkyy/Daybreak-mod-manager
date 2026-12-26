package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestScripts(t *testing.T) {
	enc, _ := os.ReadFile(U + "mod/regulation.bin")
	raw, _ := decryptReg(enc)
	d := t.TempDir()
	for _, p := range []string{"mod/regulation.bin", "mod/action/script/c0000.hks", "tools/ChanceSetter.ini", "Daybreak Launcher - 2.1.9.me3", "mod/event/common.emevd.dcx", "mod/event/common_func.emevd.dcx", "mod/menu/01_common_h.tpf.dcx", "mod/msg/engus/menu_dlc01.msgbnd.dcx", "mod/msg/engus/item_dlc01.msgbnd.dcx"} {
		x, e := os.ReadFile(U + p)
		if e != nil {
			t.Fatal(e)
		}
		os.MkdirAll(filepath.Dir(d+"/"+p), 0755)
		os.WriteFile(d+"/"+p, x, 0644)
	}
	db, e := findDaybreak(d)
	if e != nil {
		t.Fatal(e)
	}
	s := defaults()
	s.Mods = make([]bool, len(mods))
	for i := range s.Mods {
		s.Mods[i] = true
	}
	s.Off = []int{6, 7}
	p, e := db.write(s, raw, nil)
	if e != nil {
		t.Fatal(e)
	}
	fmt.Println(p)
	z, _ := os.ReadFile(d + "/launcher_data/build/regulation.bin")
	zr, e := decryptReg(z)
	if e != nil {
		t.Fatal(e)
	}
	r, e := openReg(zr)
	if e != nil {
		t.Fatal(e)
	}
	o, _ := openReg(raw)
	diff := []string{}
	for n, a := range o.params {
		if b := r.params[n]; !bytes.Equal(a.b, b.b) {
			diff = append(diff, fmt.Sprint(n, " ", len(a.ids), "->", len(b.ids)))
		}
	}
	fmt.Println("tables changed:", diff, len(o.params), len(r.params))
	for i, id := range r.params["SpEffectParam"].ids {
		if id > 9977000 && id <= 9977010 {
			q := r.params["SpEffectParam"]
			if v := i32(q.b, q.offs[i]); v != maskIcon {
				t.Fatal("icon", id, v)
			}
		}
	}
	lg := r.params["UserDispLogParam"]
	ol := o.params["UserDispLogParam"]
	for i, id := range ol.ids {
		for j, k := range lg.ids {
			if k == id && !bytes.Equal(ol.b[ol.offs[i]:ol.offs[i]+32], lg.b[lg.offs[j]:lg.offs[j]+32]) {
				t.Fatal("row moved", id)
			}
		}
	}
	at, tx, _ := timerMarks(o.params["PlayAreaCreateCommonParam"])
	for i := range at {
		c := clockAt(at[i])
		fmt.Printf("%02d:%02d:%02d %s\n", c.h, c.m, c.s, tx[i])
	}
	os.MkdirAll("/tmp/built", 0755)
	for _, f := range []string{"event/common.emevd.dcx", "event/common_func.emevd.dcx", "msg/engus/menu_dlc01.msgbnd.dcx"} {
		x, _ := os.ReadFile(d + "/launcher_data/build/" + f)
		x, e = undcx(x)
		if e != nil {
			t.Fatal(e)
		}
		os.WriteFile("/tmp/built/"+filepath.Base(f), x, 0644)
	}
	c, k := 0, o.params["LockCamParam"]
	k2 := r.params["LockCamParam"]
	for i := range k.ids {
		if f32(k.b, k.offs[i]) != f32(k2.b, k2.offs[i]) {
			c++
			if k.ids[i] == 4510 || k.ids[i] == 4640 {
				fmt.Println("cam", k.ids[i], f32(k.b, k.offs[i]), f32(k2.b, k2.offs[i]), f32(k2.b, k2.offs[i]+8), f32(k2.b, k2.offs[i]+20))
			}
		}
	}
	fmt.Println("cams", c)
}

func TestWeak(t *testing.T) {
	enc, _ := os.ReadFile(U + "mod/regulation.bin")
	raw, _ := decryptReg(enc)
	r, _ := openReg(raw)
	w, e := weaknesses(r)
	if e != nil {
		t.Fatal(e)
	}
	for _, l := range w {
		for _, f := range l {
			fmt.Println(len(f.line()), f.line())
			for _, s := range f.sheet() {
				fmt.Println("      ", len(s[0]), s[0], "|", len(s[1]), s[1])
			}
		}
	}
	keep := lordForms
	defer func() { lordForms = keep }()
	for i, id := range []int32{75000210, 75110010, 75200120, 75400100, 75610010, 76001010, 49010010, 75800000, 76200210, 76100010} { // Everdark versions
		lordForms = append([][]form{}, keep...)
		lordForms[i] = []form{{npc: id}}
		x, _ := weaknesses(r)
		if !reflect.DeepEqual(x[i][0].Hurt, w[i][0].Hurt) || !reflect.DeepEqual(x[i][0].Fill, w[i][0].Fill) {
			t.Error("Everdark differs", i)
		}
	}
}

func TestIcons(t *testing.T) {
	b, _ := os.ReadFile(U + "mod/" + iconSheet)
	raw, _ := undcx(b)
	old := bytes.Clone(raw)
	if e := shrinkIcons(raw); e != nil {
		t.Fatal(e)
	}
	n := 0
	for i := range raw {
		if raw[i] != old[i] {
			n++
		}
	}
	t.Log("bytes changed", n, "of", len(raw))
	if n > 28*28*16+30*30*16 {
		t.Error("too much changed")
	}
	out := image.NewRGBA(image.Rect(0, 0, 560, 130))
	for k, x := range [][]byte{old, raw} {
		tx, _ := readTPF(x)
		for _, q := range tx {
			if q.name == iconAtlas {
				d, _ := decodeDDSMax(q.dds, 1<<14)
				for j, s := range [][3]int{{640, 720, 112}, {1360, 928, 130}} {
					for y := 0; y < s[2]; y++ {
						for z := 0; z < s[2]; z++ {
							p := d.pix[((s[1]+y)*d.w+s[0]+z)*4:]
							a := int(p[3])
							g := func(c byte) uint8 { return uint8((int(c)*a + 90*(255-a)) / 255) }
							out.SetRGBA(k*280+j*140+z, y, color.RGBA{g(p[0]), g(p[1]), g(p[2]), 255})
						}
					}
				}
			}
		}
	}
	w, _ := os.Create("/tmp/icones.png")
	png.Encode(w, out)
	w.Close()
}

func TestSheet(t *testing.T) {
	file, _ := os.ReadFile(U + "mod/" + iconSheet)
	old, _ := undcx(file)
	raw := bytes.Clone(old)
	if e := shrinkIcons(raw); e != nil {
		t.Fatal(e)
	}
	b, e := patchKrak(file, old, raw)
	if e != nil {
		t.Fatal(e)
	}
	same, e := patchKrak(file, old, old)
	if e != nil || !bytes.Equal(same, file) {
		t.Error("an unchanged sheet should give the same file", e)
	}
	n := 0
	for at := 0; at < len(old); at += krakBlock {
		if end := min(at+krakBlock, len(old)); !bytes.Equal(old[at:end], raw[at:end]) {
			n++
		}
	}
	t.Log("blocks compressed again", n, "of", (len(old)+krakBlock-1)/krakBlock, "size", len(file), len(b))
	if !bytes.Equal(b[0x24:0x4c], file[0x24:0x4c]) {
		t.Error("format changed")
	}
}
