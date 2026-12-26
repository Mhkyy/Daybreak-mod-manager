package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each new mod alone: it must be loaded by the game, and change only what it says.
func TestComfort(t *testing.T) {
	a := testApp(t)
	at := func(id string) int {
		for i, m := range mods {
			if m.ID == id {
				return i
			}
		}
		t.Fatal(id)
		return 0
	}
	build := func(id string) (string, string) {
		d := t.TempDir()
		for _, p := range []string{"mod/regulation.bin", "mod/action/script/c0000.hks", "Daybreak Launcher - 2.1.9.me3", "mod/event/common.emevd.dcx", "mod/event/common_func.emevd.dcx", "mod/menu/01_common_h.tpf.dcx", "mod/msg/engus/menu_dlc01.msgbnd.dcx", "mod/msg/engus/item_dlc01.msgbnd.dcx"} {
			x, err := os.ReadFile(U + p)
			if err != nil {
				t.Fatal(err)
			}
			os.MkdirAll(filepath.Dir(d+"/"+p), 0755)
			os.WriteFile(d+"/"+p, x, 0644)
		}
		db, err := findDaybreak(d)
		if err != nil {
			t.Fatal(err)
		}
		s := defaults()
		s.Mods = make([]bool, len(mods))
		for i := range s.Mods {
			s.Mods[i] = i == at(id)
		}
		p, err := db.write(s, a.raw, nil)
		if err != nil {
			t.Fatal(id, err)
		}
		prof, _ := os.ReadFile(p)
		if !strings.Contains(string(prof), "launcher_data/build") {
			t.Error(id, "alone is not loaded by the game")
		}
		return d + "/launcher_data/build/", string(prof)
	}
	out0, _ := build("allbosses")
	if _, err := os.Stat(out0 + iconSheet); err != nil {
		t.Error("small icons missing")
	}
	tables := func(out string) map[string]int {
		z, err := os.ReadFile(out + "regulation.bin")
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := decryptReg(z)
		n, _ := openReg(raw)
		o, _ := openReg(a.raw)
		diff := map[string]int{}
		for k, p := range o.params {
			for i := range p.b {
				if p.b[i] != n.params[k].b[i] {
					diff[k]++
				}
			}
		}
		return diff
	}
	out, _ := build("menus")
	if d := tables(out); len(d) != 2 || d["MenuCommonParam"] == 0 || d["ResultMenuPlaySpeedParam"] != 2 {
		t.Error("menus", d)
	}
	out, _ = build("grass")
	if d := tables(out); len(d) != 1 || d["GrassTypeParam"] < 600 {
		t.Error("grass", d)
	}
	out, _ = build("numbers")
	if _, err := os.Stat(out + "regulation.bin"); err == nil {
		t.Error("numbers must only touch texts")
	}
	read := func(p string) map[string][]byte {
		b, _ := os.ReadFile(p)
		b, err := undcx(b)
		if err != nil {
			t.Fatal(err)
		}
		es, err := bnd4(b)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string][]byte{}
		for _, e := range es {
			m[e.name] = e.data
		}
		return m
	}
	was, now := read(U+"mod/msg/engus/item_dlc01.msgbnd.dcx"), read(out+"msg/engus/item_dlc01.msgbnd.dcx")
	n := 0
	for f := range was {
		if !strings.HasPrefix(f, "AttachEffectName") {
			if !bytes.Equal(was[f], now[f]) {
				t.Error("changed", f)
			}
			continue
		}
		x, _ := readFMG(was[f])
		y, _ := readFMG(now[f])
		for k, v := range x {
			if y[k] != v {
				n++
				if !strings.HasPrefix(y[k], strings.TrimRight(v, " \n")) {
					t.Errorf("%q became %q", v, y[k])
				}
				if n%9 == 0 {
					t.Logf("%q", y[k])
				}
			}
		}
		if len(x) != len(y) {
			t.Error(f, len(x), len(y))
		}
	}
	t.Log("names with a number:", n)
}
