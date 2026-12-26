package main

import (
	"testing"
)

func TestProgress(t *testing.T) {
	a, bk, ch := testBook(t)
	at, err := a.openAtlas()
	if err != nil {
		t.Fatal(err)
	}
	p := at.read(bk, ch)
	if !p.Known || len(p.Lords) != 10 || len(p.Quests) != 10 || len(p.Vases) != len(bk.vessels) || len(p.Skins) != 50 {
		t.Fatal(p.Known, len(p.Lords), len(p.Quests), len(p.Vases), len(p.Skins))
	}
	for _, v := range p.Vases {
		if !v.On {
			t.Logf("%s | %s | %s | %v", v.Name, v.How, v.Price, v.Ready)
		}
		// a chalice is the quest's reward: owned means the quest went far enough
		if v.On && v.Hero <= 10 && v.ID%1000 == 2 && p.Quests[v.Hero-1].Chapter < 2 {
			t.Error("chalice without quest", v.Name)
		}
	}
	for _, q := range p.Quests {
		t.Logf("%s %s %d/%d now=%q done=%d", heroNames[q.Hero], q.State, q.Chapter, q.Of, q.Now, len(q.Done))
	}
	for _, l := range p.Lords {
		t.Logf("%+v", l)
	}
	for _, s := range p.Skins {
		if s.On || s.Hero == 9 {
			t.Logf("%+v", s)
		}
	}
	old := *ch
	old.Relics = ch.Relics[5:]
	if n := at.since(bk, &old, ch, p, p); n.Count != 5 || n.Gone != 0 || len(n.Lines) != 0 {
		t.Error(n.Count, n.Gone, n.Lines)
	}
}

func TestImprove(t *testing.T) {
	a, bk, ch := testBook(t)
	g, _ := a.withGuide()
	n := 0
	for hero := int32(1); hero <= 10; hero++ {
		var eff []int32
		for _, h := range ch.Worn[hero].Relics {
			for _, r := range ch.Relics {
				if r.Handle == h {
					eff = append(eff, r.Eff...)
				}
			}
		}
		gs := bk.guess(hero, eff)
		c := newChooser(bk, wish{Hero: hero, Styles: gs, Lord: -1, Deep: true}.clean(), nil)
		c.g = g
		v := c.improve(ch)
		if v.Now == nil {
			continue
		}
		n++
		if v.After.Score < v.Now.Score {
			t.Error(heroNames[hero], "worse", v.Now.Score, v.After.Score)
		}
		used := map[uint32]bool{}
		for _, r := range v.After.Relics {
			if r != nil {
				if used[r.Handle] {
					t.Error("twice the same relic")
				}
				used[r.Handle] = true
			}
		}
		t.Logf("%s preset=%q styles=%v %d -> %d, %d changes, vessel %s", heroNames[hero], v.Name, gs, v.Now.Score, v.After.Score, len(v.Changes), v.Now.Name)
	}
	if n == 0 {
		t.Fatal("nothing worn")
	}
}

func TestSort(t *testing.T) {
	a, bk, ch := testBook(t)
	a.book = bk
	l := a.sortRelics(ch)
	n := map[string]int{}
	for _, r := range l {
		n[r.State]++
		if r.State == "double" && (len(r.Where) > 0 || r.Fav) {
			t.Error("used relic called redundant")
		}
	}
	t.Log(len(l), n)
	c := newChooser(a.book, wish{Hero: 8, Styles: []string{"poison"}, Lord: -1}.clean(), nil)
	c.g, _ = a.withGuide()
	for i, x := range c.strong(ch) {
		if i < 14 {
			t.Logf("%+v", x)
		}
	}
	for _, r := range l {
		if r.State == "double" {
			t.Log(r.Eff, "<=", r.Double)
		}
	}
}
