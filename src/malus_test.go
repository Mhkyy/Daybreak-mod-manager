package main

import "testing"

func TestMalus(t *testing.T) {
	a, bk, ch := testBook(t)
	a.book = bk
	g, _ := a.withGuide()
	for _, m := range a.maluses(ch, g, firstMalus) {
		t.Logf("%+v", m)
		if m.Text == "" {
			t.Error("no explanation", m.Name)
		}
	}
	name := map[string]int32{}
	for id := range g.now.relics {
		if e := bk.effects[id]; e != nil {
			name[e.Name] = max(name[e.Name], 0)
			if name[e.Name] == 0 || id < name[e.Name] {
				name[e.Name] = id
			}
		}
	}
	mk := func(eff ...string) relic {
		r := relic{ID: ch.Relics[0].ID}
		for _, n := range eff {
			if name[n] == 0 {
				t.Fatal("no passive", n)
			}
			r.Eff = append(r.Eff, name[n])
		}
		return r
	}
	c := newChooser(bk, wish{Hero: 8, Lord: -1, Deep: true}.clean(), nil)
	c.g = g
	c.refuse(firstMalus)
	// a relic of real colour for each slot of a vessel, so that the search can use them
	v, _ := bk.vessel(8000)
	of := func(slot int) (id int32) {
		for k, in := range bk.relics {
			if fits(v, slot, in) && in.Color == v.Slot[slot] {
				return k
			}
		}
		t.Fatal("no relic for slot", slot)
		return
	}
	loss := mk("Continuous HP Loss", "Improved Katana Attack Power", "Improved Melee Attack Power")
	heal := mk("Continuous HP Recovery")
	loss.ID, loss.Handle = of(3), 1
	heal.ID, heal.Handle = of(0), 2
	two := &character{Relics: []relic{loss, heal}, Vessels: map[int32]bool{}}
	c.q.Vase = 8000
	if p := c.propose(two)[0]; p.Relics[3] == nil || p.Relics[0] == nil || p.Costs[0].State != 2 {
		t.Errorf("cure not found: %+v", p)
	} else {
		t.Log(p.Costs, p.Relics[3].Eff)
	}
	alone := &character{Relics: []relic{loss}, Vessels: map[int32]bool{}}
	if p := c.propose(alone)[0]; p.Relics[3] != nil {
		t.Error("drawback proposed without its cure")
	}
	c.refuse(map[string]string{"Continuous HP Loss": never})
	if p := c.propose(two)[0]; p.Relics[3] != nil {
		t.Error("refused drawback proposed")
	}
	c.refuse(nil)
	if p := c.propose(alone)[0]; p.Relics[3] == nil {
		t.Error("accepted drawback left out")
	}
	p, err := c.repair(two, v, [6]int{0, 0, 0, 1}, "Continuous HP Loss")
	if err != nil || p[0] != 2 {
		t.Error("repair", p, err)
	}
	// refusing everything with the real relics: no drawback left anywhere
	all := map[string]string{}
	for _, m := range a.maluses(ch, g, nil) {
		all[m.Name] = never
	}
	for hero := int32(1); hero <= 10; hero++ {
		c := newChooser(bk, wish{Hero: hero, Lord: -1, Deep: true}.clean(), nil)
		c.g = g
		c.refuse(all)
		for _, b := range c.propose(ch) {
			if len(b.Costs) > 0 {
				t.Error(heroNames[hero], b.Costs)
			}
		}
	}
}
