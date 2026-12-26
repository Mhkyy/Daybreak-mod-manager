package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func ranks(t *testing.T, b []byte) map[string][2]int {
	d, _ := saveEntry(b, 0)
	_, at, err := presetBlock(d)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string][2]int{}
	for i := 0; i < presetCount; i++ {
		if r := d[at+i*presetSize:][:presetSize]; r[0] == 1 {
			m[wstr(r[:44], 4)] = [2]int{i, int(r[3])}
		}
	}
	return m
}

// Rebuilding a preset the game wrote must give the game's own bytes.
func TestPresetLikeGame(t *testing.T) {
	if testSave == "" {
		t.Skip("no save here")
	}
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(testSave), "*"))
	for _, f := range files {
		x, _ := os.ReadFile(f)
		d, err := saveEntry(x, 0)
		if err != nil {
			continue
		}
		_, at, err := presetBlock(d)
		if err != nil { // an empty character
			t.Log(filepath.Base(f), err)
			continue
		}
		// Take the newest preset out, as the game leaves a freed place, then put it back.
		for i := 0; i < presetCount; i++ {
			r := d[at+i*presetSize:][:presetSize]
			if r[0] != 1 || r[3] != 0 {
				continue
			}
			want := bytes.Clone(d)
			name, hero, ves := wstr(r[:44], 4), int32(r[1]), i32(r, 44)
			var h [6]uint32
			for k := range h {
				h[k] = le.Uint32(r[48+4*k:])
			}
			when := time.UnixMilli(int64(le.Uint64(r[72:])/10000) - 11644473600000)
			r[0], r[1] = 0, 0
			for k := 0; k < presetCount; k++ {
				if o := d[at+k*presetSize:]; o[0] == 1 {
					o[3]--
				}
			}
			slot, err := putPreset(d, -1, hero, ves, h, name, when)
			if err != nil || slot != i || !bytes.Equal(d, want) {
				t.Error(filepath.Base(f), name, slot, i, err, "differs from the game")
			} else {
				t.Log(filepath.Base(f), "preset", name, "identical to the game's")
			}
			break
		}
	}
}

func TestInject(t *testing.T) {
	a, _, ch := testBook(t)
	src, _ := os.ReadFile(testSave)
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	os.MkdirAll(root+"/Nightreign/1", 0755)
	p := root + "/Nightreign/1/NR0000.db2"
	os.WriteFile(p, src, 0644)
	os.WriteFile(root+"/x.me3", []byte("savefile = \"NR0000.db2\"\n"), 0644)
	book := a.book
	if book == nil {
		book, _ = a.openBook()
	}
	a.d, a.book = &daybreak{root: root, me3: root + "/x.me3"}, book
	if err := a.ready(); err != nil {
		t.Fatal(err)
	}
	ch = a.character(0)
	old := ranks(t, src)
	for hero := int32(1); hero <= 10; hero++ { // a new preset for everybody
		q := wish{Hero: hero, Lord: -1, Deep: hero%2 == 0}.clean()
		v := newChooser(book, q, a.weak).propose(ch)[0]
		bq := buildQuery{Wish: q, Vessel: v.Vessel, At: -1, Name: "Été " + heroNames[hero]}
		for i, r := range v.Relics {
			if r != nil {
				bq.Relics[i] = r.Handle
			}
		}
		if err := a.inject(bq, ch); err != nil {
			t.Fatal(heroNames[hero], err)
		}
		a.ready()
		ch = a.character(0)
		if err := a.inject(bq, ch); err == nil {
			t.Fatal("same build twice")
		}
	}
	b, _ := os.ReadFile(p)
	m := ranks(t, b)
	t.Log(m)
	seen := map[int]bool{}
	for _, x := range m {
		if seen[x[1]] || x[1] >= len(m) {
			t.Fatal("rank used twice")
		}
		seen[x[1]] = true
	}
	for n, x := range old {
		if m[n][0] != x[0] {
			t.Fatal("an existing preset moved", n)
		}
	}
	// Undo gives back the exact file from before the last import.
	if a.undoable() == nil {
		t.Fatal("no undo")
	}
	if err := a.undoImport(); err != nil {
		t.Fatal(err)
	}
	// Replacing: only that preset goes, ranks stay 0..n-1.
	os.WriteFile(p, src, 0644)
	a.saveAt = time.Time{}
	a.ready()
	ch = a.character(0)
	u := ch.Presets[8][1]
	v := newChooser(book, wish{Hero: 8}.clean(), a.weak).propose(ch)[0]
	bq := buildQuery{Wish: wish{Hero: 8, Lord: -1}, Vessel: v.Vessel, At: u.Index, Was: "autre", Name: "Remplace"}
	for i, r := range v.Relics {
		if r != nil {
			bq.Relics[i] = r.Handle
		}
	}
	if a.inject(bq, ch) == nil {
		t.Fatal("stale choice accepted")
	}
	bq.Was = u.Name
	if err := a.inject(bq, ch); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(p)
	t.Log(old, "->", ranks(t, b))
	if len(ranks(t, b)) != len(old) || ranks(t, b)["Remplace"] != [2]int{u.Index, 0} {
		t.Fatal("replace")
	}
	if err := a.undoImport(); err != nil {
		t.Fatal(err)
	}
	if b, _ = os.ReadFile(p); !bytes.Equal(b, src) {
		t.Fatal("undo is not exact")
	}
	// A relic the player does not have, another hero's vessel, a vessel not owned, a bad name.
	x := bq
	x.At, x.Relics[0] = -1, 0xC0ABCDEF
	y := bq
	y.At, y.Vessel = -1, 1000
	z := bq
	z.At, z.Vessel = -1, 19000
	w := bq
	w.At, w.Name = -1, "un nom beaucoup trop long"
	for i, k := range []buildQuery{x, y, z, w} {
		if err := a.inject(k, ch); err == nil {
			t.Error("accepted", i)
		} else {
			t.Log(err)
		}
	}
	if b, _ = os.ReadFile(p); !bytes.Equal(b, src) {
		t.Fatal("a refused import touched the save")
	}
}
