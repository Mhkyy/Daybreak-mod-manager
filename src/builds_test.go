package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// A real save, kept out of the sources: TEST_SAVE=path go test .
var testSave = os.Getenv("TEST_SAVE")

func testBook(t *testing.T) (*app, *relicBook, *character) {
	t.Helper()
	b, err := os.ReadFile(testSave)
	if err != nil {
		t.Skip("no save here")
	}
	l, err := parseSave(b)
	if err != nil || len(l) != 1 {
		t.Fatal(len(l), err)
	}
	a := testApp(t)
	bk, err := a.openBook()
	if err != nil {
		t.Fatal(err)
	}
	if reg, err := openReg(a.raw); err == nil {
		a.weak, _ = weaknesses(reg)
	}
	return a, bk, l[0]
}

func TestSave(t *testing.T) {
	_, bk, ch := testBook(t)
	if ch.Name == "" || len(ch.Relics) == 0 {
		t.Fatal(ch.Name, len(ch.Relics))
	}
	for _, r := range ch.Relics {
		if _, ok := bk.relics[r.ID]; !ok {
			t.Error("unknown relic", r.ID)
		}
		for _, e := range r.Eff {
			if bk.effects[e] == nil {
				t.Error("unknown effect", e)
			}
		}
	}
	// The vessels already filled in the game obey the rules used here.
	at := map[uint32]relic{}
	for _, r := range ch.Relics {
		at[r.Handle] = r
	}
	n := 0
	for hero, us := range ch.Presets {
		for _, u := range us {
			for _, v := range bk.vessels {
				if v.ID != u.Vessel {
					continue
				}
				if v.Hero != hero && v.Hero != 11 {
					t.Error("vessel of another hero", u)
				}
				for s, h := range u.Relics {
					if h != 0 {
						if n++; !fits(v, s, bk.relics[at[h].ID]) {
							t.Error("slot rule", u.Name, s)
						}
					}
				}
			}
		}
	}
	t.Log("preset relics checked:", n)
}

func TestPropose(t *testing.T) {
	a, bk, ch := testBook(t)
	unknown := map[string]int{}
	for _, r := range ch.Relics {
		for _, e := range r.Eff {
			if x := bk.effects[e]; !x.Known {
				unknown[x.Name]++
			}
		}
	}
	t.Log("not rated:", unknown)
	for _, q := range []wish{{Hero: 8, Lord: -1, Deep: true}, {Hero: 5, Styles: []string{"str"}, Lord: -1, Deep: true}, {Hero: 1, Styles: []string{"hit"}, Lord: 0}, {Hero: 4, Styles: []string{"end"}, Lord: 3, Deep: true}, {Hero: 7, Styles: []string{"int"}, Lord: -1, Deep: true}, {Hero: 3, Styles: []string{"poison"}, Lord: 4, Deep: true}} {
		q = q.clean()
		c := newChooser(bk, q, a.weak)
		c.g, _ = a.withGuide()
		at := time.Now()
		l := c.propose(ch)
		fmt.Printf("\n#### %s %v lord %d  (%v)\n", heroNames[q.Hero], q.Styles, q.Lord, time.Since(at).Round(time.Millisecond))
		for i, b := range l {
			fmt.Printf("== %s  score %d\n   %s\n   %v\n", b.Name, b.Score, b.Why, b.Totals)
			if i > 0 && os.Getenv("ALL") == "" {
				continue
			}
			for s, r := range b.Relics {
				if r == nil {
					fmt.Println("  ", s, "-")
					continue
				}
				fmt.Printf("   %d c%d %s (%d/%d) %+.1f\n", s, r.Color, r.Name, r.Nth, r.Of, r.Gain)
				for _, e := range r.Eff {
					fmt.Printf("        [%s] %s  %s\n", e.Rank, e.Name, e.Note)
				}
			}
		}
	}
}

func testApp(t *testing.T) *app {
	enc, err := os.ReadFile(U + "mod/regulation.bin")
	if err != nil {
		t.Skip("no Daybreak here")
	}
	raw, err := decryptReg(enc)
	if err != nil {
		t.Fatal(err)
	}
	return &app{raw: raw, d: &daybreak{root: U, me3: U + "Daybreak Launcher - 2.1.9.me3"}}
}

// The fast search must find what trying every combination finds.
func TestExact(t *testing.T) {
	a, bk, ch := testBook(t)
	for _, q := range []wish{{Hero: 8}, {Hero: 3, Styles: []string{"poison"}}, {Hero: 7, Styles: []string{"int", "end"}}, {Hero: 1, Styles: []string{"hit"}, Lord: 2}, {Hero: 2, Styles: []string{"guard"}}, {Hero: 8, Styles: []string{"dex", "bleed", "end"}}, {Hero: 5, Styles: []string{"str", "frost"}}, {Hero: 10, Styles: []string{"fai", "tank", "team"}}, {Hero: 6, Styles: []string{"fai", "poison"}}, {Hero: 9, Styles: []string{"hero", "crit"}}, {Hero: 4, Styles: []string{"dex", "frost", "hit"}}} {
		q = q.clean()
		c := newChooser(bk, q, a.weak)
		for _, v := range bk.usable(ch, q) {
			var in [3][]int
			for s := range in {
				for i, r := range ch.Relics {
					if fits(v, s, bk.relics[r.ID]) {
						in[s] = append(in[s], i)
					}
				}
			}
			best := -1.0
			if len(in[0])*len(in[1])*len(in[2]) > 400000 {
				continue
			}
			for _, x := range in[0] {
				for _, y := range in[1] {
					for _, z := range in[2] {
						if x == y || y == z || x == z {
							continue
						}
						var l []*scored
						for _, i := range []int{x, y, z} {
							for _, e := range ch.Relics[i].Eff {
								l = append(l, c.effect(e))
							}
						}
						best = max(best, c.total(l))
					}
				}
			}
			got := c.fill(v, ch.Relics, 3)[0].pts
			t.Logf("%s %s: exact %.2f, found %.2f", heroNames[q.Hero], v.Name, best, got)
			if got < best-1e-6 {
				t.Error("missed the best set")
			}
		}
	}
}

func TestBackups(t *testing.T) {
	b, err := os.ReadFile(testSave)
	if err != nil {
		t.Skip("no save here")
	}
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	p := root + "/Nightreign/1/NR0000.db2"
	os.MkdirAll(root+"/Nightreign/1", 0755)
	os.WriteFile(p, b, 0644)
	d := &daybreak{root: root, me3: root + "/x.me3"}
	os.WriteFile(d.me3, []byte("savefile = \"NR0000.db2\"\n"), 0644)
	first, err := d.addBackup("auto", "")
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := d.addBackup("auto", ""); again != first || len(d.backups()) != 1 {
		t.Fatal("identical save copied twice")
	}
	named, _ := d.addBackup("main", "a garder")
	if err := d.restore(first); err == nil {
		t.Fatal("identical restore should say so")
	}
	b[len(b)-1] ^= 1 // outside the character blocks: still a valid save
	for i := 0; i < 14; i++ {
		b[len(b)-2] = byte(i)
		os.WriteFile(p, b, 0644)
		if _, err := d.addBackup("auto", ""); err != nil {
			t.Fatal(err)
		}
	}
	l := d.backups()
	if len(l) != keepAuto+1 || d.backupNames()[named] != "a garder" {
		t.Fatal(len(l))
	}
	if _, err := d.backupPath("../x.me3"); err == nil {
		t.Fatal("path escape")
	}
	if err := d.restore(named); err != nil {
		t.Fatal(err)
	}
	now, _ := os.ReadFile(p)
	want, _ := os.ReadFile(testSave)
	if string(now) != string(want) || d.backups()[0].Kind != "avant" {
		t.Fatal("restore")
	}
	// A torn file is neither copied nor restored.
	want[5000] ^= 1
	os.WriteFile(p, want, 0644)
	if _, err := d.addBackup("auto", ""); err == nil {
		t.Fatal("broken save copied")
	}
	if len(d.backups()) != keepAuto+1 {
		t.Fatal("a good copy was dropped")
	}
}

// A relic the player insists on is in every proposal.
func TestLock(t *testing.T) {
	a, bk, ch := testBook(t)
	a.book = bk
	for _, i := range []int{0, 57, 121, 200, 300} {
		r := ch.Relics[i]
		q := wish{Hero: 8, Lord: -1, Lock: []uint32{r.Handle}}.clean()
		c := newChooser(bk, q, a.weak)
		c.g, _ = a.withGuide()
		for k, b := range c.propose(ch) {
			in := false
			for _, x := range b.Relics {
				in = in || x != nil && x.Handle == r.Handle
			}
			if !in || b.Miss != 0 {
				t.Error("locked relic missing", i, k, b.Miss)
			}
		}
	}
}

// Melee passives do nothing for Ironeye's arrows: the builds must know it.
func TestReach(t *testing.T) {
	a, bk, _ := testBook(t)
	g, err := a.withGuide()
	if err != nil {
		t.Fatal(err)
	}
	key := func(n string) int32 {
		for id := range g.now.relics {
			if e := bk.effects[id]; e != nil && e.Name == n {
				return e.Key
			}
		}
		t.Fatal(n)
		return 0
	}
	if v := g.reach(key("Improved Melee Attack Power"), 3); v != 0 {
		t.Error("Ironeye melee", v)
	}
	if v := g.reach(key("Improved Melee Attack Power"), 8); v < 1 {
		t.Error("Executor melee", v)
	}
	if v := g.reach(key("Improved Skill Attack Power"), 3); v != 1 {
		t.Error("weapon skills are for everybody", v)
	}
	for _, n := range []string{"Improved Guard Counters", "Improved Initial Standard Attack", "Physical Attack Up"} {
		s := n
		for h := 1; h <= 10; h++ {
			s += fmt.Sprintf(" %s %.2f", heroNames[h][:4], g.reach(key(n), h))
		}
		t.Log(s)
	}
}

func TestGist(t *testing.T) {
	_, bk, _ := testBook(t)
	want := map[string]string{"Dexterity +2": "Dextérité +2", "Improved Skill Attack Power": "Compétences d'arme +", "Starting armament inflicts blood loss": "Saignement"}
	for _, e := range bk.effects {
		if w := want[e.Name]; w != "" && !strings.HasPrefix(e.gist(), w) {
			t.Error(e.Name, e.gist())
		}
		if e.Bad && e.gist() == "Malus" {
			t.Error(e.Name)
		}
	}
	for id, r := range bk.relics {
		if r.Icon <= 0 && r.Name != "" {
			t.Error("no picture", id, r.Name)
		}
	}
}

func TestArt(t *testing.T) {
	a, bk, ch := testBook(t)
	d := &daybreak{root: t.TempDir()}
	if err := os.Symlink(a.d.root+"/mod", d.root+"/mod"); err != nil {
		t.Skip(err)
	}
	d.buildArt(bk)
	for i := 1; i <= 10; i++ {
		if _, err := os.Stat(d.data("vignettes", fmt.Sprintf("hero%d.jpg", i))); err != nil {
			t.Error(err)
		}
	}
	for _, r := range ch.Relics {
		if _, err := os.Stat(d.data("vignettes", fmt.Sprintf("objet%d.png", bk.relics[r.ID].Icon))); err != nil {
			t.Fatal(err)
		}
	}
}
