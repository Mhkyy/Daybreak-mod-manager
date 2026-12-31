package main

import (
	"image"
	"image/png"
	"math"
	"os"
	"testing"
)

// The two addresses are found in the real game (version 1.3.3.0).
func TestPostureAddresses(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("TEST_GAME") + "/nightreign.exe")
	if err != nil {
		t.Skip("no game here")
	}
	a, err := findPosture(b)
	if err != nil || a.fe != 0x3C14A70 || a.chr != 0x3C0F0A8 {
		t.Fatalf("%x %x %v", a.fe, a.chr, err)
	}
	if _, err := findPosture(b[:1<<20]); err == nil {
		t.Error("a cut file was accepted")
	}
}

// fakeGame lays out the same structures as the game in a small memory.
type fakeGame struct{ b []byte }

const fakeBase = 0x10000

func (f *fakeGame) read(at uint64, to []byte) bool {
	if at < fakeBase || at+uint64(len(to)) > fakeBase+uint64(len(f.b)) {
		return false
	}
	copy(to, f.b[at-fakeBase:])
	return true
}
func (f *fakeGame) p(at, v uint64)       { le.PutUint64(f.b[at-fakeBase:], v) }
func (f *fakeGame) i(at uint64, v int32) { le.PutUint32(f.b[at-fakeBase:], uint32(v)) }
func (f *fakeGame) f(at uint64, v float32) {
	le.PutUint32(f.b[at-fakeBase:], math.Float32bits(v))
}

func TestPosture(t *testing.T) {
	f := &fakeGame{make([]byte, 1<<19)}
	m := memory(f.read)
	const feP, chrP, fe, man, set, list, chr, bag, stat, sa, vec = 0x10100, 0x10108, 0x11000, 0x21000, 0x40000, 0x41000, 0x50000, 0x51000, 0x52000, 0x53000, 0x54000
	if b := m.bossBars(feP); len(b[0].who) != 0 {
		t.Fatal("no game yet")
	}
	f.p(feP, fe)
	f.p(chrP, man)
	for i := uint64(0); i < 3; i++ {
		f.i(fe+feBars+i*feBarSize, -1)
	}
	if b := m.bossBars(feP); len(b[0].who)+len(b[1].who)+len(b[2].who) != 0 {
		t.Fatal("empty bars")
	}
	const h = uint64(0xFFFFFFFF_12300007)
	f.i(fe+feBars+feBarSize, 904750000)
	f.p(fe+feBars+feBarSize+0x10, vec)
	f.p(fe+feBars+feBarSize+0x18, vec+8)
	f.p(vec, h)
	if b := m.bossBars(feP); len(b[0].who) != 0 || len(b[1].who) != 1 || b[1].who[0] != h || b[1].name != 904750000 {
		t.Fatal(b)
	}
	if m.character(chrP, h) != 0 {
		t.Fatal("found nobody")
	}
	for _, group := range []uint64{0x23, 0x60} { // where its number says, then anywhere else
		for i := uint64(0); i < chrSetCount; i++ {
			f.p(man+chrSets+i*8, 0)
		}
		f.p(man+chrSets+group*8, set)
		f.i(set+0x10, 12)
		f.p(set+0x18, list)
		f.p(list+7*16, chr)
		f.p(chr+8, h)
		if c := m.character(chrP, h); c != chr {
			t.Fatalf("%x", c)
		}
	}
	f.p(chr+0x190, bag)
	f.p(bag, stat)
	f.p(bag+0x40, sa)
	f.i(stat+0x140, 900)
	f.f(sa+0x10, 90)
	f.f(sa+0x14, 120)
	s, ok := m.stance(chr, h)
	if v, show := s.fill(); !ok || !show || v != .25 {
		t.Fatal(s, ok, v, show)
	}
	f.f(sa+0x10, -5)
	if s, _ = m.stance(chr, h); true {
		if v, _ := s.fill(); v != 1 {
			t.Error("broken", v)
		}
	}
	f.f(sa+0x14, 0)
	if s, ok = m.stance(chr, h); !ok {
		t.Error("still there")
	} else if _, show := s.fill(); show {
		t.Error("cannot be broken: no bar")
	}
	f.f(sa+0x14, 120)
	f.i(stat+0x140, 0)
	if s, _ = m.stance(chr, h); s.Alive {
		t.Error("dead")
	}
	f.p(chr+8, 1)
	if _, ok = m.stance(chr, h); ok {
		t.Error("someone else took the place")
	}
}

func TestStar(t *testing.T) {
	loadStarFights()
	for _, b := range catalog { // no enemy in both an old and a new fight
		for _, p := range b.Port {
			if id, ok := p[1].(float64); ok && starFights[uint32(id)] != b.Added {
				t.Error("both", b.Name, id)
			}
		}
	}
	f := &fakeGame{make([]byte, 1<<16)}
	m := memory(f.read)
	const c = 0x11000
	for _, x := range []struct {
		name, npc int32
		want      bool
	}{
		{903560000, 35600075, true},  // Godskin Apostle, field boss of Daybreak
		{903560000, 35600020, false}, // the same name in the game's own prison
		{903400301, 0, true},         // Frenzied Duelist, from its name alone
		{903560000, 0, false},        // not sure: no star
		{907900000, 0, false},        // Nameless King
	} {
		f.i(c+0x60, x.npc)
		if got := m.added(x.name, []uint64{c}); got != x.want {
			t.Error(x, got)
		}
	}
	r := starRect(rect{0, 0, 2560, 1440}, 0, postureSet{})
	if r.x+r.w > 612 || r.x < 575 || r.w != 24 || r.y < 1100 || r.y+r.h > 1135 {
		t.Error(r)
	}
}

func TestPostureDraw(t *testing.T) {
	p := postureSet{}.clean()
	if r := barRect(rect{0, 0, 2560, 1440}, 0, p); r != (rect{616, 1155, 1332, 6}) {
		t.Error(r)
	}
	if a, b := barRect(rect{0, 0, 3440, 1440}, 0, p), barRect(rect{440, 0, 2560, 1440}, 0, p); a != b {
		t.Error("ultrawide", a, b)
	}
	if v := (postureSet{Y: math.NaN(), Height: 99}).clean(); v.Y != 0 || v.Height != 4 {
		t.Error(v)
	}
	img := image.NewRGBA(image.Rect(0, 0, 1332, 60))
	for i, fill := range []float64{0, .25, .8, 1} {
		pix := make([]byte, 1332*6*4)
		paintBar(pix, 1332, 6, fill, 0)
		on := 0
		for x := 0; x < 1332; x++ {
			if pix[(2*1332+x)*4] > 150 {
				on++
			}
		}
		if math.Abs(float64(on)-fill*1330) > 1.5 {
			t.Error(fill, on)
		}
		for k := 0; k < len(pix); k += 4 {
			if pix[k] > pix[k+3] {
				t.Fatal("color above alpha")
			}
			o := (k/4/1332+i*14)*img.Stride + k/4%1332*4
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = pix[k], pix[k], pix[k], 255
		}
	}
	if f := os.Getenv("POSTURE_PNG"); f != "" {
		w, _ := os.Create(f)
		png.Encode(w, img)
		w.Close()
	}
	var v barView
	for i := 0; i < 60; i++ {
		v.step(.9, .025)
	}
	if math.Abs(v.shown-.9) > .01 || v.flash != 0 {
		t.Error(v)
	}
	if v.step(0, .025); v.flash < .9 {
		t.Error("no light when it breaks", v)
	}
}
