package main

import (
	"regexp"
	"strings"
)

// Bosses Daybreak borrows from other FromSoftware games, by model.
var otherGames = map[string]string{
	"c7700": "Dark Souls", "c7720": "Dark Souls Artorias", "c8500": "Dark Souls Manus",
	"c7800": "Dark Souls 2", "c9500": "Dark Souls 2", "c9510": "Dark Souls 2", "c9515": "Dark Souls 2", "c9525": "Dark Souls 2",
	"c1260": "Dark Souls 3", "c1310": "Dark Souls 3", "c6200": "Dark Souls 3 Gael", "c6210": "Dark Souls 3", "c6220": "Dark Souls 3",
	"c7930": "Dark Souls 3", "c8300": "Dark Souls 3", "c8330": "Dark Souls 3", "c8400": "Dark Souls 3 Gundyr",
}

var reParen = regexp.MustCompile(` ?\([^)]*\)`)

// searchText is what to type in an image search to find a boss.
func searchText(b boss, name string) string {
	name = strings.TrimSpace(strings.Split(reParen.ReplaceAllString(name, ""), " / ")[0])
	if len(b.Port) == 0 { // the game's own encounters
		return "Elden Ring Nightreign " + name
	}
	m, _ := b.Port[0][0].(string)
	if g := otherGames[m]; g != "" {
		return g + " " + name + " boss"
	}
	if m >= "c2000" && m < "c5900" || m == "c7100" {
		return "Elden Ring " + name + " boss"
	}
	return name + " FromSoftware boss" // origin unknown: let the name do the work
}
