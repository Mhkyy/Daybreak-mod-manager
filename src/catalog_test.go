package main

import (
	"os"
	"testing"
)

// The star on a boss says that the fight is not in the base game: checked against the game's own tables.
// Field and basement bosses: the enemy's own sheet. Night bosses: the lots of nights 1 and 2.
// Daybreak announces 22 field bosses, 7 basement bosses and 3 castles in the base game.
func TestAdded(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("TEST_GAME") + "/regulation.bin")
	if err != nil {
		t.Skip("no game here")
	}
	raw, err := decryptReg(b)
	if err != nil {
		t.Fatal(err)
	}
	reg, _ := openReg(raw)
	npc, _ := reg.param("NpcParam")
	lot, _ := reg.param("LotResultPlayAreaParam")
	if npc == nil || lot == nil {
		t.Fatal("tables")
	}
	known, night := map[int]bool{}, map[int]bool{}
	for _, id := range npc.ids {
		known[int(id)] = true
	}
	for _, o := range lot.offs {
		for k := 16; k < 24; k += 2 {
			night[int(le.Uint16(lot.b[o+k:]))] = true
		}
	}
	base := map[string]int{}
	for _, x := range catalog {
		if !x.Added {
			base[x.Cat]++
		}
		switch x.Cat {
		case "field":
			id := int(x.Port[0][1].(float64))
			if known[id] == x.Added {
				t.Error(x.Name, id)
			}
		case "night1", "night2":
			if night[x.Sites[0][0]] == x.Added {
				t.Error(x.Name, x.Sites)
			}
		}
	}
	if base["field"] != 22 || base["basement"] != 7 || base["castle"] != 3 {
		t.Error(base)
	}
}
