package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCameraAddress(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("TEST_GAME") + "/nightreign.exe")
	if err != nil {
		t.Skip("no game here")
	}
	if a, err := findPosture(b); err != nil || a.params != 0x3C28880 {
		t.Fatalf("%x %v", a.params, err)
	}
}

// The real table of Daybreak, in a small memory laid out like the game.
func TestLiveCamera(t *testing.T) {
	enc, err := os.ReadFile(U + "mod/regulation.bin")
	if err != nil {
		t.Skip("no Daybreak here")
	}
	raw, _ := decryptReg(enc)
	base := cameraBase(filepath.Dir(filepath.Dir(U + "mod/regulation.bin")))
	i := bytes.Index(raw, []byte("LOCK_CAM_PARAM_ST\x00"))
	if i < 0 || len(base) != 347 {
		t.Fatal(i, len(base))
	}
	start := -1
	for o := i; o > 0 && start < 0; o-- {
		if int(le.Uint32(raw[o:])) == i-o && int(le.Uint32(raw[o+0x10:])) == i-o && le.Uint16(raw[o+0xA:]) == 347 {
			start = o
		}
	}
	if start < 0 {
		t.Fatal("no table")
	}
	table := bytes.Clone(raw[start : i+18])
	f := &fakeGame{make([]byte, 1<<18)}
	const at = 0x20000
	m, writes := memory(f.read), 0
	dir := t.TempDir()
	mk := func() *liveCamera {
		return &liveCamera{read: m, params: 0x10100, file: dir + "/note", game: "a", base: base, write: func(a uint64, b []byte) bool {
			if a < at+0x20c8 || a+uint64(len(b)) > at+0x20c8+347*0x80 || len(b) != 24 {
				t.Fatalf("write at %x", a)
			}
			copy(f.b[a-fakeBase:], b)
			writes++
			return true
		}}
	}
	l, high := mk(), cameraSet{On: true, View: "high"}
	if l.apply(high) || l.fault {
		t.Fatal("nothing is loaded yet")
	}
	f.p(0x10100, 0x11000)
	f.p(0x11000+0x988, 0x12000)
	f.p(0x12000+0x80, 0x12100)
	f.p(0x12100+0x80, at)
	mem := f.b[at-fakeBase : at-fakeBase+len(table)]
	copy(mem, table)
	rows := func() map[int32]camRow {
		tb, ok := m.cameraTable(0x10100)
		r, ok2 := m.camRows(tb)
		if !ok || !ok2 {
			t.Fatal("table not read")
		}
		o := map[int32]camRow{}
		for i, id := range tb.ids {
			o[id] = r[i]
		}
		return o
	}
	if !l.apply(high) || writes < 100 {
		t.Fatal("not applied", writes)
	}
	n := 0
	for id, r := range rows() {
		b := base[id]
		if big := id >= 2000 && id < 10000 && b[0] >= 4.8; !big && r != b {
			t.Errorf("row %d changed", id)
		} else if big {
			n++
			if r[1] < -10 || r[1] < b[1] || r[3] < b[3] || r[0] < b[0] {
				t.Errorf("row %d: %v -> %v", id, b, r)
			}
		}
	}
	t.Log("large bosses:", n, "writes:", writes)
	writes = 0
	if l.apply(high); writes != 0 {
		t.Error("writes again for nothing")
	}
	// another helper of the same game knows the values from before
	l = mk()
	if !l.noted() || !l.apply(cameraSet{View: "high"}) || !bytes.Equal(mem, table) {
		t.Error("not put back")
	}
	// the trial shows on every enemy, even switched off, and stops by itself
	try := cameraSet{View: "wide", Test: time.Now().Unix() + 60}
	l.apply(try)
	if r := rows()[0]; r[0] < 7 || r[1] != -20 {
		t.Error("trial", r)
	}
	try.Test = 1
	if l.apply(try); !bytes.Equal(mem, table) {
		t.Error("trial not put back")
	}
	// exploration is changed only on request, and the player still looks up freely
	l.apply(cameraSet{On: true, All: true, View: "high"})
	if r := rows()[0]; r[1] != -40 || r[3] <= 1.45 || rows()[1080] != base[1080] {
		t.Error(r)
	}
	// anything else than the table we know is left alone
	copy(mem, table)
	mem[len(table)-10] ^= 1
	writes = 0
	if l = mk(); l.apply(high) || writes != 0 {
		t.Error("wrote in an unknown table")
	}
}

func TestCameraSettings(t *testing.T) {
	d := t.TempDir()
	c := readCamera(d)
	if c.On || c.View != "high" {
		t.Error(c)
	}
	writeCamera(d, cameraSet{On: true, View: "wide", Dist: 99, Up: 1, Low: -5, Tilt: 1})
	if c = readCamera(d); c.Dist != 1.1 || c.Up != 1 {
		t.Error(c)
	}
	for _, v := range []string{"mine", "normal", "high", "wide"} {
		if nextView(d); readCamera(d).View != v {
			t.Error(readCamera(d).View, v)
		}
	}
	for _, v := range []string{"high", "wide"} {
		if r := (cameraSet{On: true, View: v}).change(3000, camRow{13, 5, .9, 9, 15, 80}); r != (camRow{13, 5, r[2], 9, 15, 80}) {
			t.Error(v, r)
		}
	}
}
