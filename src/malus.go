package main

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Drawbacks: what each one costs, read from the game's tables, what can cancel it, and which ones the player refuses.

// Levels chosen by the player for a drawback. Anything else: accepted.
const (
	never  = "non"  // no relic with it
	offset = "comp" // only when something else in the build makes up for it
)

var ailmentAt = []struct {
	at   int
	key  string
	word string
}{{508, "r.poison", "Poison"}, {512, "r.rot", "Rot"}, {516, "r.blood", "Blood Loss"}, {520, "r.death", "Death"}, {524, "r.frost", "Frost"}, {840, "r.sleep", "Sleep"}, {844, "r.madness", "Madness"}}

// readMarks notes the constant quantities two effects can add up or cancel. Effects under a condition are left out.
func readMarks(e *effect, b []byte, o int) {
	e.Marks = map[string]float64{}
	if e.Bad {
		for _, a := range ailmentAt {
			if strings.Contains(e.Name, a.word+" Buildup") || strings.Contains(e.Name, a.word+" Blight Buildup") {
				e.Soft = a.key // the tables do not give the size of the buildup: a resistance softens it, no more
			}
		}
	}
	if o < 0 {
		return
	}
	f := func(k int) float64 { return float64(f32(b, o+k)) }
	if v := f(4); v > 0 && v < 100 || f(496) == 100 || i32(b, o+296) > 0 {
		return
	}
	if every, v := f(12), i32(b, o+160); every > 0 && v != 0 && f(156) == 0 && v > -5000 && v < 5000 {
		e.Marks["hps"] = -float64(v) / every
	}
	for k, at := range map[string]int{"runes": 224, "flask": 772, "ult": 908} {
		if v := (f(at) - 1) * 100; v == v && v > -95 && v < 300 && round1(v) != 0 {
			e.Marks[k] = round1(v)
		}
	}
	for _, a := range ailmentAt {
		if v := i32(b, o+a.at); v != 0 && v > -1000 && v < 1000 {
			e.Marks[a.key] = float64(v)
		}
	}
	for i, k := range statKeys {
		if v := int8(b[o+spFields.stats+i]); k != "" && v != 0 {
			e.Marks[k] = float64(v)
		}
	}
}

// sums adds up the constant quantities of the effects that really act.
func (c *chooser) sums(have []*scored) map[string]float64 {
	m := map[string]float64{}
	for i, e := range have {
		if e.why == "" && len(e.Marks) > 0 && !c.dead(have, i) {
			for k, v := range e.Marks {
				m[k] += v
			}
		}
	}
	return m
}

// offsetBy tells how far a drawback is made up for: 2 nothing is left of it, 1 it is softened, 0 not at all.
func (e *scored) offsetBy(sum map[string]float64) int {
	if e.Soft != "" {
		if sum[e.Soft] > 0 {
			return 1
		}
		return 0
	}
	all, some, n := true, false, 0
	for k, v := range e.Marks {
		if v < 0 {
			n++
			all = all && sum[k] > -.01
			some = some || sum[k] > v+.01
		}
	}
	switch {
	case n > 0 && all:
		return 2
	case n > 0 && some:
		return 1
	}
	return 0
}

func (e *effect) canOffset() bool {
	if !e.Bad {
		return false
	}
	for _, v := range e.Marks {
		if v < 0 {
			return true
		}
	}
	return e.Soft != ""
}

// refused counts the drawbacks the player does not want, as the build stands.
func (c *chooser) refused(have []*scored) (n int) {
	if len(c.malus) == 0 {
		return
	}
	var sum map[string]float64
	for _, e := range have {
		if !e.Bad {
			continue
		}
		switch c.malus[e.Name] {
		case never:
			n++
		case offset:
			if c.hunt {
				continue
			}
			if sum == nil {
				sum = c.sums(have)
			}
			if k := e.offsetBy(sum); k == 0 || k == 1 && e.Soft == "" {
				n++
			}
		}
	}
	return
}

const refusal = 60 // no useful passive is worth a drawback the player refuses

func (c *chooser) rate(have []*scored) float64 {
	t := c.total(have) - refusal*float64(c.refused(have))
	if c.hunt {
		for _, e := range have {
			if c.helps(e) {
				t += styleBonus
				break
			}
		}
	}
	return t
}

// helps tells whether an effect makes up for a drawback accepted on that condition only.
func (c *chooser) helps(e *scored) bool {
	if e.Bad || e.why != "" {
		return false
	}
	for k, v := range e.Marks {
		if v > 0 && c.wants[k] {
			return true
		}
	}
	return false
}

// refuse gives the chooser the player's choices.
func (c *chooser) refuse(m map[string]string) {
	c.malus, c.wants = m, map[string]bool{}
	for _, e := range c.bk.effects {
		if e.Bad && m[e.Name] == offset {
			for k, v := range e.Marks {
				if v < 0 {
					c.wants[k] = true
				}
			}
			if e.Soft != "" {
				c.wants[e.Soft] = true
			}
		}
	}
}

// Asked by the player: losing health all the time is only fine when something gives it back.
var firstMalus = map[string]string{"Continuous HP Loss": offset}

type malusView struct {
	Name  string `json:"name"`
	Text  string `json:"text"`
	Own   int    `json:"own"`
	Level string `json:"level"`
	By    string `json:"by,omitempty"` // what can make up for it
	Soft  bool   `json:"soft"`
	Worst bool   `json:"worst"`
}

// The launcher's own opinion, for the "avoid the worst" button.
var worstMalus = map[string]string{"Continuous HP Loss": offset, "Near Death Reduces Max HP": never, "Near Death Reduces Attack Power": never, "Reduced Damage Negation After Evading": never, "Repeated Evasions Lower Damage Negation": never, "Reduced Damage Negation for Flask Usages": never, "Taking Damage Causes Death Buildup": never}

var markNames = map[string]string{"hps": "Continuous HP Recovery", "runes": "Increased rune acquisition", "flask": "Improved Flask HP Restoration", "ult": "Ultimate Art Charge",
	"r.poison": "Improved Poison Resistance", "r.rot": "Improved Rot Resistance", "r.blood": "Improved Blood Loss Resistance", "r.death": "Improved Death Blight Resistance", "r.frost": "Improved Frost Resistance", "r.sleep": "Improved Sleep Resistance", "r.madness": "Improved Madness Resistance",
	"vig": "Vigor", "mnd": "Mind", "end": "Endurance", "str": "Strength", "dex": "Dexterity", "int": "Intelligence", "fai": "Faith", "arc": "Arcane"}

func (e *effect) offsetNames() string {
	var l []string
	if e.Soft != "" {
		l = append(l, markNames[e.Soft])
	}
	for k, v := range e.Marks {
		if v < 0 {
			l = append(l, markNames[k])
		}
	}
	if len(l) > 4 {
		return "des passifs de résistance"
	}
	sort.Strings(l)
	return strings.Join(l, " et ")
}

func (g *guide) cost(e *effect) string {
	if g == nil {
		return ""
	}
	l := g.facts(g.now, e.Key, 0)
	for i := range l {
		l[i] = strings.TrimPrefix(small(l[i]), "quand la condition est remplie : ")
	}
	// When it happens is in the drawback's own name and description.
	for _, w := range [][2]string{{"Near Death", "Quand tu frôles la mort, pendant un moment"}, {"After Evading", "Juste après une esquive"}, {"Repeated Evasions", "Quand tu esquives plusieurs fois de suite"}, {"Madness Buildup for Flask", "Chaque fiole fait monter la folie. Jauge pleine"},
		{"Negation for Flask", "Quand tu bois une fiole"}, {"Poison Buildup When Below", "Sous 85 % de tes PV, le poison monte. Une fois empoisonné, à chaque battement"}, {"Rot Buildup When Below", "Sous 85 % de tes PV, la putréfaction monte. Une fois atteint, à chaque battement"}} {
		if strings.Contains(e.Name, w[0]) {
			if len(l) > 0 && strings.HasPrefix(l[0], "seulement") {
				l = l[1:]
			}
			return w[1] + " : " + strings.Join(l, ", ")
		}
	}
	if len(l) == 2 && strings.HasPrefix(l[0], "seulement") {
		return "S" + l[0][1:] + " : " + l[1]
	}
	if s := strings.Join(l, ", "); s != "" {
		return strings.ToUpper(s[:1]) + s[1:]
	}
	for _, a := range ailmentAt {
		if e.Soft == a.key {
			return map[string]string{"r.poison": "Les coups reçus t'empoisonnent peu à peu", "r.rot": "Les coups reçus te putréfient peu à peu", "r.blood": "Les coups reçus te font saigner peu à peu", "r.death": "Les coups reçus remplissent la jauge de mort subite", "r.frost": "Les coups reçus te gèlent peu à peu", "r.sleep": "Les coups reçus t'endorment peu à peu", "r.madness": "Les coups reçus te rendent fou peu à peu"}[a.key]
		}
	}
	return e.Info
}

// maluses lists every drawback a relic can carry, those the player owns first.
func (a *app) maluses(ch *character, g *guide, chosen map[string]string) (l []malusView) {
	own, best := map[string]int{}, map[string]*effect{}
	take := func(id int32, mine bool) {
		e := a.book.effects[id]
		if e == nil || !e.Bad || e.Name == "Less Likely to Be Targeted" {
			return
		}
		if mine {
			own[e.Name]++
		}
		if x := best[e.Name]; x == nil || mine {
			best[e.Name] = e
		}
	}
	if g != nil {
		for id := range g.now.relics {
			take(id, false)
		}
	}
	for _, r := range ch.Relics {
		for _, id := range r.Eff {
			take(id, true)
		}
	}
	for n, e := range best {
		v := malusView{Name: n, Text: g.cost(e), Own: own[n], Level: chosen[n], Soft: e.Soft != "", Worst: worstMalus[n] != ""}
		if e.canOffset() {
			v.By = e.offsetNames()
		}
		l = append(l, v)
	}
	sort.Slice(l, func(a, b int) bool {
		if l[a].Worst != l[b].Worst {
			return l[a].Worst
		}
		if (l[a].Own > 0) != (l[b].Own > 0) {
			return l[a].Own > 0
		}
		return l[a].Name < l[b].Name
	})
	return
}

type costView struct {
	Name  string `json:"name"`
	Text  string `json:"text"`
	State int    `json:"state"` // 2 cancelled, 1 softened, 0 nothing
	Note  string `json:"note"`
	By    string `json:"by"`
	At    int    `json:"at"`
}

// offsetNote says in figures what is left of a drawback.
func (c *chooser) offsetNote(have []*scored, e *scored) (int, string) {
	sum := c.sums(have)
	k := e.offsetBy(sum)
	if k == 0 {
		return 0, ""
	}
	var by []string
	for i, x := range have {
		if x.Bad || x.why != "" || c.dead(have, i) {
			continue
		}
		for m, v := range x.Marks {
			if v > 0 && (m == e.Soft || e.Marks[m] < 0) && !strings.Contains(strings.Join(by, "|"), x.Name) {
				by = append(by, x.Name)
			}
		}
	}
	w := "Atténué par "
	if k == 2 {
		w = "Annulé par "
	}
	s := w + strings.Join(by, " et ")
	if v := sum["hps"]; e.Marks["hps"] < 0 {
		switch {
		case v < -.01:
			s += fmt.Sprintf(" : il reste −%s PV par seconde", num(v))
		case v > .01:
			s += fmt.Sprintf(" : tu gagnes même %s PV par seconde", num(v))
		}
	}
	return k, s
}

// repair looks for the one relic to change so that a drawback is made up for.
func (c *chooser) repair(ch *character, v vessel, pick [6]int, name string) ([6]int, error) {
	var bad *scored
	at := -1
	for s, p := range pick {
		if p == 0 {
			continue
		}
		for _, id := range ch.Relics[p-1].Eff {
			if e := c.effect(id); e.Name == name {
				bad, at = e, s
			}
		}
	}
	if bad == nil || !bad.canOffset() {
		return pick, errors.New("aucun passif ne peut compenser ce malus")
	}
	level := bad.offsetBy(c.sums(c.of(ch.Relics, pick)))
	best, bp := 0.0, pick
	for s := range pick {
		if s == at || pick[s] > 0 && c.locked(ch.Relics[pick[s]-1].Handle) {
			continue
		}
		for i, r := range ch.Relics {
			if !fits(v, s, c.bk.relics[r.ID]) {
				continue
			}
			p, skip := pick, false
			for _, x := range pick {
				skip = skip || x == i+1
			}
			if skip {
				continue
			}
			p[s] = i + 1
			have := c.of(ch.Relics, p)
			if k := bad.offsetBy(c.sums(have)); k > level {
				if t := c.rate(have) + 1000*float64(k); t > best {
					best, bp = t, p
				}
			}
		}
	}
	if bp == pick {
		return pick, fmt.Errorf("aucune de tes reliques ne le compense dans ce vase. À chercher : %s", bad.offsetNames())
	}
	return bp, nil
}
