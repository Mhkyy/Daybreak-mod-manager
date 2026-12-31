package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"
)

func TestCode(t *testing.T) {
	for k := 0; k < 500; k++ {
		s := defaults()
		s.Mods = []bool{k&1 == 0, k&2 == 0, k&4 == 0, k&8 == 0, k&16 == 0, k&32 == 0}
		for i := 0; i < rand.Intn(200); i++ {
			s.Off = append(s.Off, rand.Intn(len(catalog)))
		}
		for i := 0; i < rand.Intn(9); i++ {
			s.Lords = append(s.Lords, rand.Intn(10))
		}
		s.Dark = rand.Intn(103) - 1
		s.Worlds = []int{rand.Intn(6)}
		s = s.clean()
		c := encodeCode(s, 4242)
		d, b, e := decodeCode(c)
		if e != nil || b != 4242 || fmt.Sprint(d) != fmt.Sprint(s) {
			t.Fatal(c, e, s, d)
		}
		if k < 2 {
			fmt.Println(c)
		}
		x := []byte(c)
		x[len(x)/2] = 'Z' + 0
		if string(x) != c {
			if _, _, e := decodeCode(string(x)); e == nil {
				t.Log("typo undetected")
			}
		}
	}
	fmt.Println(encodeCode(defaults(), 1))
	_, _, e := decodeCode("bonjour")
	fmt.Println(e)
}
func TestBuild(t *testing.T) {
	enc, _ := os.ReadFile(U + "mod/regulation.bin")
	raw, e := decryptReg(enc)
	if e != nil {
		t.Fatal(e)
	}
	r, e := openReg(bytes.Clone(raw))
	if e != nil {
		t.Fatal(e)
	}
	pl, e := applyBosses(r, nil)
	fmt.Println("none", pl.Changed, pl.Kept, e, bytes.Equal(r.raw, raw))
	base := pl
	for _, off := range [][]int{{6}, {6, 7, 8, 0, 1, 2, 133, 155}, func() (o []int) {
		for i := range catalog {
			if i%2 == 0 {
				o = append(o, i)
			}
		}
		return
	}(), func() (o []int) {
		for i := range catalog {
			if i != 10 && i != 170 && i != 120 {
				o = append(o, i)
			}
		}
		return
	}()} {
		r, _ := openReg(bytes.Clone(raw))
		pl, e := applyBosses(r, off)
		r2, _ := openReg(bytes.Clone(raw))
		applyBosses(r2, off)
		n := 0
		for _, i := range off {
			if pl.Share[i] > 0 {
				n++
			}
		}
		// invariants: copy numbers stay unique
		lot, _ := r.param("LotResultSmallBaseAndSpot")
		seen := map[[3]int32]int{}
		dup := 0
		for _, o := range lot.offs {
			k := [3]int32{i32(lot.b, o+4), i32(lot.b, o+12), int32(lot.b[o+16])}
			seen[k]++
			if seen[k] > 1 {
				dup++
			}
		}
		fmt.Println(len(off), "changed", pl.Changed, "kept", pl.Kept, "still seen", n, "dup idx", dup, e, "deterministic", bytes.Equal(r.raw, r2.raw))
	}
	fmt.Println("share", base.Share[10], base.Share[155], base.Share[120], len(base.Share))
	for i := range catalog {
		if base.Share[i] == 0 {
			fmt.Println("never seen", catalog[i].Name)
		}
	}
	enc2, e := encryptReg(r.raw)
	if e != nil {
		t.Fatal(e)
	}
	back, e := decryptReg(enc2)
	fmt.Println("roundtrip", bytes.Equal(back, r.raw), len(enc2), e)
	ini, _ := os.ReadFile(U + "tools/ChanceSetter.ini")
	s := defaults()
	s.Lords = []int{0, 3, 9}
	s.Dark = 100
	s.Worlds = []int{0, 2}
	tx, e := chanceINI(string(ini), s)
	fmt.Println(e, len(tx))
	for _, n := range nightlords {
		fmt.Print(n, "=", iniGet(tx, "nightlordChances.depth3", n), " ")
	}
	for _, n := range worlds {
		fmt.Print(n, "=", iniGet(tx, "mapChances", n), " ")
	}
	fmt.Println(iniGet(tx, "everdarkChances.depth1", "Adel"))
	// full write in a copy
	d := t.TempDir()
	os.MkdirAll(d+"/mod/action/script", 0755)
	os.MkdirAll(d+"/tools", 0755)
	cp := func(p string) {
		x, e := os.ReadFile(U + p)
		if e != nil {
			t.Fatal(e)
		}
		os.WriteFile(d+"/"+p, x, 0644)
	}
	cp("mod/regulation.bin")
	cp("mod/action/script/c0000.hks")
	cp("tools/ChanceSetter.ini")
	cp("Daybreak Launcher - 2.1.9.me3")
	os.WriteFile(d+"/tools/ChanceSetter.dll", []byte("x"), 0644)
	db, e := findDaybreak(d)
	if e != nil {
		t.Fatal(e)
	}
	s.Off = []int{6, 7}
	p, e := db.write(s, raw, nil)
	if e != nil {
		t.Fatal(e)
	}
	q, _ := os.ReadFile(p)
	fmt.Println(string(q))
	a, _ := os.ReadFile(d + "/launcher_data/build/action/script/c0000.hks")
	if !bytes.Contains(a, []byte("ExecGiveUp")) {
		t.Error("the player script was not patched")
	}
	z, _ := os.ReadFile(d + "/launcher_data/build/regulation.bin")
	zr, e := decryptReg(z)
	rr, _ := openReg(zr)
	g, _ := rr.param("GameSystemCommonParam")
	fmt.Println(e, f32(g.b, g.offs[0]+0x38c), i32(g.b, g.offs[0]+0x388))
}

func TestMapChoice(t *testing.T) {
	for _, c := range []struct{ great, all, small, event bool }{{true, false, false, true}, {false, true, true, false}, {true, true, false, false}} {
		b := &build{}
		if c.great {
			patchReveal(b)
		}
		if c.all {
			patchAllBosses(b)
		}
		if b.smallIcons != c.small || (len(b.events) == 1) != c.event || (len(b.inserts) == 1) != c.all {
			t.Error(c, b.smallIcons, len(b.events), len(b.inserts))
		}
	}
}

// The base game's Everdark chances come from its own table and reach ChanceSetter's file.
func TestGameDark(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("TEST_GAME") + "/regulation.bin")
	if err != nil {
		t.Skip("no game here")
	}
	raw, err := decryptReg(b)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := openReg(raw)
	if err != nil {
		t.Fatal(err)
	}
	p, err := reg.param("NightBossMenuParam")
	if err != nil {
		t.Fatal(err)
	}
	at := map[int32]int{}
	for i, id := range p.ids {
		at[id] = p.offs[i]
	}
	n := 0
	for id := int32(0); id < 9; id++ {
		dark, ok := at[id+10]
		if !ok {
			continue
		}
		n++
		for d := 0; d < 5; d++ {
			w := func(o int) int { return int(binary.LittleEndian.Uint16(p.b[o+50+2*d:])) }
			if got := 100 * w(dark) / (w(dark) + w(at[id])); got != gameDark[d] {
				t.Error(id, d+1, got)
			}
		}
	}
	if n != 8 {
		t.Error("Everdark rows", n)
	}
	ini, _ := os.ReadFile(U + "tools/ChanceSetter.ini")
	s := defaults()
	s.Dark = darkGame
	tx, err := chanceINI(string(ini), s)
	if err != nil {
		t.Fatal(err)
	}
	for d := 0; d < 5; d++ {
		if got := int(iniGet(tx, fmt.Sprintf("everdarkChances.depth%d", d+1), "Harmonia")); got != gameDark[d] {
			t.Error("ini", d+1, got)
		}
	}
	if strings.Count(tx, "\n") != strings.Count(string(ini), "\n") {
		t.Error("lines changed")
	}
	if back, _, err := decodeCode(encodeCode(s, 1)); err != nil || back.Dark != darkGame {
		t.Error("code", back.Dark, err)
	}
}
