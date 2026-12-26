package main

import (
	"os"
	"testing"
)

func TestGuide(t *testing.T) {
	a := testApp(t)
	a.gameDir = os.Getenv("TEST_GAME")
	bk, err := a.openBook()
	if err != nil {
		t.Fatal(err)
	}
	g, err := a.openGuide()
	if err != nil {
		t.Fatal(err)
	}
	find := func(hero int, name string) guideEffect {
		for _, e := range g.list(bk, hero, nil) {
			if e.Name == name {
				return e
			}
		}
		t.Fatal("missing", name)
		return guideEffect{}
	}
	// Weapon skills are not the character's skill, except for the cursed sword's special blow.
	e := find(8, "Improved Skill Attack Power")
	if v := e.Cells; v[0].V != "non" || v[1].V != "oui" || v[2].V != "partie" || v[2].List[0][1] != "non" || v[2].List[8][1] != "oui" || v[3].V != "non" {
		t.Error("Executor", v)
	}
	if v := find(8, "Improved Jump Attacks").Cells[3]; v.V != "partie" || v.List[4][1] != "oui" {
		t.Error("the beast's jump", v)
	}
	if v := find(8, "[Executor] Attack power up while Ultimate Art is active").Cells[3]; v.V != "oui" {
		t.Error("the beast is the Ultimate Art", v)
	}
	if v := find(5, "Improved Skill Attack Power").Cells; v[2].V != "non" || v[3].V != "non" {
		t.Error("Raider", v)
	}
	if v := find(3, "Improved Melee Attack Power").Cells; v[0].V != "non" {
		t.Error("Ironeye's arrows are not melee", v)
	}
	if v := find(9, "Physical Attack Up").Cells; v[2].V != "non" {
		t.Error("Scholar's burst is magic only", v)
	}
	if v := find(9, "Magic Attack Power Up").Cells; v[2].V != "oui" {
		t.Error("Scholar's burst is magic", v)
	}
	for h := 1; h <= 10; h++ {
		x := g.heroes[h]
		if x.kind != heroWeapon[h] {
			t.Error(heroNames[h], "weapon type", x.kind, heroWeapon[h])
		}
		if len(x.weapon) == 0 || len(x.Stats) != 9 || x.Text[0][0] == "" || x.Text[1][0] == "" {
			t.Error("incomplete", heroNames[h], len(x.weapon), x.Stats, x.Text)
		}
	}
}
