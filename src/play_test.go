package main

import "testing"

func TestPlay(t *testing.T) {
	a, bk, ch := testBook(t)
	a.book = bk
	g, _ := a.withGuide()
	arms, err := a.openArms()
	if err != nil || len(arms) < 100 {
		t.Fatal(err, len(arms))
	}
	reg, _ := openReg(a.raw)
	lords, _ := weaknesses(reg)
	for hero := int32(1); hero <= 10; hero++ {
		u := ch.Worn[hero]
		v, ok := bk.vessel(u.Vessel)
		if !ok {
			continue
		}
		c := newChooser(bk, wish{Hero: hero, Lord: -1}.clean(), nil)
		c.g = g
		p := c.play(c.of(ch.Relics, bk.picks(ch, v, u.Relics)), arms, lords)
		t.Log(heroNames[hero], u.Name, "|", p.Short)
		for _, x := range p.Arms {
			t.Log("   arme:", x.Text, x.Mine, x.More)
		}
		for _, x := range append(append(p.Tips, p.Route...), p.Watch...) {
			t.Log("   -", x.Text, x.From)
		}
		t.Log("   bon", p.Good, "mauvais", p.Bad, p.About)
	}
	a.s.Dark = -1
	d, err := a.deepNight()
	if err != nil {
		t.Fatal(err)
	}
	for i, x := range d {
		t.Logf("%d %+v", i+1, x)
		if i > 0 && x.Dmg[0] <= d[i-1].Dmg[0] {
			t.Error("deeper must be harder")
		}
		if x.Everday != []int{25, 33, 40, 50, 66}[i] {
			t.Error("Everdark", x.Everday)
		}
	}
}
