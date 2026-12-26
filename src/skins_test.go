package main

import (
	"os"
	"strings"
	"testing"
)

func TestTogether(t *testing.T) {
	a, b := defaults().clean(), defaults().clean()
	if checkCode(a, 7) != checkCode(b, 7) || checkCode(a, 7) == checkCode(a, 8) {
		t.Error("the letters must follow the settings and the Daybreak version")
	}
	b.Mods[2], b.Off = true, []int{3}
	if checkCode(a, 7) == checkCode(b, 7) {
		t.Error("other settings, same letters")
	}
	r := compareCodes(a, b, 7, 8)
	if r.Same || len(r.Lines) != 3 || !strings.Contains(r.Lines[1], mods[2].Name) {
		t.Error(r)
	}
	if r = compareCodes(a, a, 7, 7); !r.Same {
		t.Error(r)
	}
}

func TestReport(t *testing.T) {
	x := &app{s: defaults(), d: &daybreak{root: `C:\Users\Someone\Desktop\Daybreak`, me3: `Daybreak Launcher.me3`}}
	s := x.report([]string{`open C:\Users\Someone\AppData\save.db2: refused`, "/home/someone/x is missing"})
	if strings.Contains(strings.ToLower(s), "someone") || !strings.Contains(s, "DAY-") {
		t.Error(s)
	}
}

func TestSkins(t *testing.T) {
	d := &daybreak{root: t.TempDir()}
	if l := d.fixLook(look{ID: "brasier"}); l.ID != "aube" {
		t.Error("a skin without its picture must fall back", l)
	}
	real := &daybreak{root: t.TempDir()}
	for _, f := range []string{"01_common_h", "21_common_dlc01_h"} {
		for _, x := range []string{".tpf.dcx", ".sblytbnd.dcx"} {
			putFile(t, U+"mod/menu/"+f+x, real.root+"/mod/menu/"+f+x)
		}
	}
	real.buildSkins()
	for _, s := range skins[1:] {
		if l := real.fixLook(look{ID: s.ID}); l.ID != s.ID || l.Hue != s.Hue {
			t.Error(s.ID, "missing")
		}
	}
}

// Nobody gets up on the path the scripts take without showing the game's victory banner.
func TestRescueNeedsBanner(t *testing.T) {
	b := &build{}
	if err := patchRescue(b); err != nil {
		t.Fatal(err)
	}
	s, err := (&daybreak{root: U}).modFile("event/common_func.emevd.dcx")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range b.inserts {
		if s, err = insertCode(s, x); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []int{90015002, 90015025, 90015407, 90035013, 90045002} {
		banner, set, label := -1, -1, -1
		for e := 0; e < i64(s, 16); e++ {
			o := i64(s, 24) + e*48
			if i64(s, o) != id {
				continue
			}
			for k := 0; k < i64(s, o+8); k++ {
				q := i64(s, 40) + i64(s, o+16) + k*32
				switch [2]int32{i32(s, q), i32(s, q+4)} {
				case [2]int32{2007, 19}:
					banner = k
				case [2]int32{2003, 66}:
					set = k
				case [2]int32{1014, 0}:
					label = k
				}
			}
		}
		if banner < 0 || set < banner || label >= 0 && set != label-1 {
			t.Error(id, banner, set, label)
		}
	}
}

func putFile(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err == nil {
		err = writeFile(to, b)
	}
	if err != nil {
		t.Fatal(err)
	}
}
