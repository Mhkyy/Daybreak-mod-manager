package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The tests need the real files, which are not provided: TEST_DAYBREAK is the Daybreak folder, TEST_GAME the game's own.
var U = os.Getenv("TEST_DAYBREAK") + "/"
var GD = os.Getenv("TEST_GAME")

func init() {
	oodle = func(src []byte, n int) ([]byte, error) {
		t, _ := os.MkdirTemp("", "o")
		defer os.RemoveAll(t)
		os.WriteFile(t+"/a", src, 0600)
		if o, e := exec.Command(os.Getenv("TEST_OODLE"), GD+"/oo2core_9_win64.dll", t+"/a", fmt.Sprint(n), t+"/b").CombinedOutput(); e != nil {
			return nil, fmt.Errorf("%s %w", o, e)
		}
		return os.ReadFile(t + "/b")
	}
	oodlePack = func(raw []byte) ([]byte, error) {
		t, _ := os.MkdirTemp("", "o")
		defer os.RemoveAll(t)
		os.WriteFile(t+"/a", raw, 0600)
		if o, e := exec.Command(os.Getenv("TEST_OODLE")+"2", GD+"/oo2core_9_win64.dll", t+"/a", "0", t+"/b").CombinedOutput(); e != nil {
			return nil, fmt.Errorf("%s %w", o, e)
		}
		return os.ReadFile(t + "/b")
	}
}

func TestArc(t *testing.T) {
	a := &archives{dir: GD, index: map[uint64]arcFile{}}
	for _, n := range []string{"data0", "data1", "data2", "data3", "dlc01"} {
		if e := a.add(n, nrKeys[n]); e != nil {
			t.Fatal(n, e)
		}
	}
	fmt.Println("index", len(a.index))
	for _, p := range []string{"/chr/c2100.chrbnd.dcx", "/chr/c3100_h.texbnd.dcx", "/chr/c4500.chrbnd.dcx", "/map/mapstudio/m46_60_00_00.msb.dcx", "/map/mapstudio/m48_40_00_00.msb.dcx", "/event/m46_60_00_00.emevd.dcx", "/material/allmaterial.matbinbnd.dcx", "/parts/common_body.tpf.dcx", "/msg/frafr/item_dlc01.msgbnd.dcx", "/msg/engus/item.msgbnd.dcx", "/chr/c5210.chrbnd.dcx", "/chr/c7100.texbnd.dcx", "/chr/c7100_h.texbnd.dcx", "/chr/c4500_l.texbnd.dcx"} {
		f, ok := a.index[pathHash(p)]
		fmt.Println(p, ok, f.bdt, f.siz, f.padded, len(f.ranges))
	}
	b := &archives{dir: GD, index: map[uint64]arcFile{}}
	if e := b.add("sd/sd_dlc01", nrKeys["sd\\sd_dlc01"]); e != nil {
		t.Fatal(e)
	}
	bad, z := 0, 0
	for h, f := range b.index {
		_ = h
		fh, _ := os.Open(filepath.Join(GD, f.bdt))
		buf := make([]byte, 16)
		fh.ReadAt(buf, f.off)
		fh.Close()
		if string(buf[:4]) == "BKHD" {
			z++
		} else {
			bad++
			if bad < 4 {
				fmt.Printf("%q key=%v ranges=%v siz=%d\n", buf, f.key != nil, f.ranges, f.siz)
			}
		}
	}
	fmt.Println("bkhd clear", z, "other", bad)
	for _, f := range b.index {
		if f.key != nil {
			fmt.Println("enc", f.siz, f.ranges[:min(3, len(f.ranges))])
			break
		}
	}
	fmt.Println("sd", len(b.index))
}
