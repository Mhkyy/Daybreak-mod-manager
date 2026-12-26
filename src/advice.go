package main

import (
	"math"
	"sort"
	"strings"
)

// Advice drawn from the player's own relics: what to change in the build worn now, what to look for,
// and which relics are of no use. The figures are the game's; the ranking is the launcher's opinion.

func (c *chooser) of(l []relic, pick [6]int) (all []*scored) {
	for _, p := range pick {
		if p > 0 {
			for _, e := range l[p-1].Eff {
				all = append(all, c.effect(e))
			}
		}
	}
	return
}

// guess finds the styles a set of relics already serves, the strongest first.
func (bk *relicBook) guess(hero int32, eff []int32) []string {
	type one struct {
		id string
		v  float64
	}
	var l []one
	for _, s := range styles {
		core := map[string]bool{}
		for _, k := range strings.Fields(styleCore[s.ID]) {
			core[k] = true
		}
		v := 0.0
		for _, id := range eff {
			e := bk.effects[id]
			if e == nil || e.Bad || e.Hero != 0 && e.Hero != hero {
				continue
			}
			for _, g := range e.Gains {
				if core[g.kind] && g.v > 0 {
					v += min(1, g.v*s.w[g.kind]/8)
				}
			}
		}
		if v >= .9 {
			l = append(l, one{s.ID, v})
		}
	}
	sort.SliceStable(l, func(a, b int) bool { return l[a].v > l[b].v })
	var out []string
	for i := 0; i < len(l) && i < 2; i++ {
		out = append(out, l[i].id)
	}
	return out
}

type changeView struct {
	At   int        `json:"at"`
	Out  *relicView `json:"out"` // nil: the slot was empty
	In   relicView  `json:"in"`
	Used bool       `json:"used"`
}

type improveView struct {
	Name    string       `json:"name"` // the preset it comes from, if any
	Index   int          `json:"index"`
	Now     *buildView   `json:"now"`
	After   *buildView   `json:"after"`
	Changes []changeView `json:"changes"`
	Empty   int          `json:"empty"`
}

const worthChange = 2.5 // below this, two relics are as good as each other

// improve starts from the build worn in the game and only changes what is clearly better.
func (c *chooser) improve(ch *character) (v improveView) {
	v.Index = -1
	u, ok := ch.Worn[c.q.Hero]
	if !ok {
		return
	}
	vs, ok := c.bk.vessel(u.Vessel)
	if !ok {
		return
	}
	was := c.bk.picks(ch, vs, u.Relics)
	pick := was
	slots := 3
	if c.q.Deep {
		slots = 6
	}
	n := 0
	for s, p := range was {
		if p > 0 {
			n++
		} else if s < slots {
			v.Empty++
		}
	}
	if n == 0 {
		return
	}
	v.Name, v.Index = u.Name, u.Index
	now := c.view(vs, ch.Relics, was, true)
	v.Now = &now
	score := func(p [6]int) float64 { return c.rate(c.of(ch.Relics, p)) }
	for step := 0; step < 12; step++ {
		base := score(pick)
		best, bp := worthChange, pick
		for s := 0; s < slots; s++ {
			if pick[s] > 0 && c.locked(ch.Relics[pick[s]-1].Handle) {
				continue
			}
			for i, r := range ch.Relics {
				if !fits(vs, s, c.bk.relics[r.ID]) {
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
				if d := score(p) - base; d > best {
					best, bp = d, p
				}
			}
		}
		if bp == pick {
			break
		}
		pick = bp
	}
	// A relic that only moved to another slot is not a change.
	for s := range pick {
		if pick[s] == was[s] {
			continue
		}
		moved := false
		for _, x := range was {
			moved = moved || x == pick[s]
		}
		x := changeView{At: s, Used: moved}
		x.In = c.relicView(ch.Relics, pick[s]-1)
		if was[s] > 0 {
			o := c.relicView(ch.Relics, was[s]-1)
			x.Out = &o
		}
		v.Changes = append(v.Changes, x)
	}
	after := c.view(vs, ch.Relics, pick, true)
	v.After = &after
	return
}

type wanted struct {
	Name string  `json:"name"`
	Gist string  `json:"gist"`
	Info string  `json:"info"`
	Rank string  `json:"rank"`
	Pts  float64 `json:"pts"`  // alone
	Gain float64 `json:"gain"` // added to the build worn now
	Own  int     `json:"own"`
	On   bool    `json:"on"` // already in the build worn now
	Hero bool    `json:"hero"`
}

// strong ranks every passive relics can have for this wish.
func (c *chooser) strong(ch *character) (l []wanted) {
	own, pool := map[string]int{}, map[int32]bool{}
	for _, r := range ch.Relics {
		for _, e := range r.Eff {
			pool[e] = true
			if x := c.bk.effects[e]; x != nil {
				own[x.Name]++
			}
		}
	}
	if c.g != nil {
		for id := range c.g.now.relics {
			pool[id] = true
		}
	}
	var have []*scored
	on := map[string]bool{}
	if u, ok := ch.Worn[c.q.Hero]; ok {
		if v, ok := c.bk.vessel(u.Vessel); ok {
			have = c.of(ch.Relics, c.bk.picks(ch, v, u.Relics))
			for _, e := range have {
				on[e.Name] = true
			}
		}
	}
	base, best := c.total(have), map[string]*scored{}
	for id := range pool {
		e := c.effect(id)
		if e.Bad || !e.Known || e.why != "" || e.pts < 1 {
			continue
		}
		if x := best[e.Name]; x == nil || e.pts > x.pts || e.pts == x.pts && e.ID < x.ID {
			best[e.Name] = e
		}
	}
	for n, e := range best {
		v := c.effView([]*scored{e}, 0)
		g := c.total(append(append([]*scored{}, have...), e)) - base
		l = append(l, wanted{n, v.Gist, e.Info, v.Rank, round1(e.pts), round1(g), own[n], on[n], e.Hero != 0})
	}
	sort.Slice(l, func(a, b int) bool {
		if l[a].Pts != l[b].Pts {
			return l[a].Pts > l[b].Pts
		}
		return l[a].Name < l[b].Name
	})
	// +1, +2, +3 of the same passive are one line: the strongest.
	seen, out := map[string]bool{}, l[:0]
	for _, x := range l {
		n := reTier.ReplaceAllString(x.Name, "")
		if seen[n] {
			for i := range out {
				if reTier.ReplaceAllString(out[i].Name, "") == n {
					out[i].Own += x.Own
					out[i].On = out[i].On || x.On
				}
			}
			continue
		}
		seen[n] = true
		out = append(out, x)
	}
	return out[:min(len(out), 60)]
}

type servesView struct {
	Hero  int32  `json:"hero"`
	Style string `json:"style"`
	Nth   int    `json:"nth"`
}

type sortedRelic struct {
	relicView
	State  string       `json:"state"` // porte, garde, double, rien
	Best   []servesView `json:"best"`
	Where  []string     `json:"where"`            // builds that use it
	Double string       `json:"double,omitempty"` // the relic that does the same or better
}

const sellRank = 10 // outside the first ten of its colour for every character and every style

// sortRelics says who each relic is good for, and which ones could go.
func (a *app) sortRelics(ch *character) (out []sortedRelic) {
	g, _ := a.withGuide()
	n := len(ch.Relics)
	out = make([]sortedRelic, n)
	plain := newChooser(a.book, wish{Hero: 1, Lord: -1}.clean(), nil)
	low := make([]int, n)
	for i := range out {
		out[i].relicView, low[i] = plain.relicView(ch.Relics, i), 1<<30
		out[i].Best, out[i].Where = []servesView{}, []string{}
		for k, e := range out[i].Eff { // "useful" depends on the character: not said here
			out[i].Eff[k].Rank, out[i].Eff[k].Note = "", ""
			if e.Rank == "mal" {
				out[i].Eff[k].Rank = "mal"
			}
		}
	}
	group := map[[2]int8][]int{}
	for i, r := range ch.Relics {
		in := a.book.relics[r.ID]
		k := [2]int8{in.Color, 0}
		if in.Deep {
			k[1] = 1
		}
		group[k] = append(group[k], i)
	}
	for hero := int32(1); hero <= 10; hero++ {
		top := map[int]servesView{}
		for _, s := range styles {
			c := newChooser(a.book, wish{Hero: hero, Styles: []string{s.ID}, Lord: -1}.clean(), nil)
			c.g = g
			for _, l := range group {
				l = append([]int{}, l...)
				v := map[int]float64{}
				for _, i := range l {
					v[i] = c.worth(nil, &ch.Relics[i])
				}
				sort.SliceStable(l, func(a, b int) bool { return v[l[a]] > v[l[b]] })
				for k, i := range l {
					if v[i] <= 0 {
						break
					}
					low[i] = min(low[i], k+1)
					usual := false
					for _, x := range heroStyle[hero] {
						usual = usual || x == s.ID
					}
					if x, ok := top[i]; k < 3 && usual || k < 1 {
						if !ok || k+1 < x.Nth {
							top[i] = servesView{hero, s.Name, k + 1}
						}
					}
				}
			}
		}
		for i, s := range top {
			out[i].Best = append(out[i].Best, s)
		}
	}
	use := map[int]map[string]bool{}
	mark := func(h uint32, name string) {
		for i, r := range ch.Relics {
			if h != 0 && r.Handle == h {
				if use[i] == nil {
					use[i] = map[string]bool{}
				}
				use[i][name] = true
			}
		}
	}
	for hero, u := range ch.Worn {
		for _, h := range u.Relics {
			mark(h, "Porté par "+heroNames[hero])
		}
	}
	for hero, us := range ch.Presets {
		for _, u := range us {
			for _, h := range u.Relics {
				mark(h, "Preset « "+u.Name+" » ("+heroNames[hero]+")")
			}
		}
	}
	for _, b := range a.buildFile().Builds {
		for _, r := range b.Relics {
			mark(ch.find(r), "Build « "+b.Name+" »")
		}
	}
	for i := range out {
		r := &out[i]
		sort.SliceStable(r.Best, func(a, b int) bool { return r.Best[a].Nth < r.Best[b].Nth })
		for n := range use[i] {
			r.Where = append(r.Where, n)
		}
		sort.Strings(r.Where)
		switch {
		case len(r.Where) > 0 || r.Fav:
			r.State = "porte"
		case low[i] > sellRank:
			r.State = "rien"
		default:
			r.State = "garde"
		}
	}
	// A twin that does at least as much, without more drawbacks, makes a relic redundant. That is a fact, not an opinion.
	gone := map[int]bool{}
	for _, l := range group {
		for x := len(l) - 1; x >= 0; x-- { // the oldest first
			i := l[x]
			if out[i].State == "porte" {
				continue
			}
			for _, j := range l {
				if i != j && !gone[j] && a.book.covers(ch.Relics[j].Eff, ch.Relics[i].Eff) {
					out[i].State, gone[i] = "double", true
					out[i].Double = plain.where(ch.Relics, j)
					break
				}
			}
		}
	}
	return
}

func (c *chooser) where(l []relic, i int) string {
	v := c.relicView(l, i)
	var n []string
	for _, e := range v.Eff {
		n = append(n, e.Name)
	}
	return strings.Join(n, ", ")
}

// covers tells whether a relic with effects x does everything one with effects y does, and costs nothing more.
func (bk *relicBook) covers(x, y []int32) bool {
	tier := func(e *effect) (string, int) {
		if m := reTier.FindStringSubmatch(e.Name); m != nil {
			return reTier.ReplaceAllString(e.Name, ""), int(m[1][0] - '0')
		}
		return e.Name, 0
	}
	used := map[int]bool{}
	for _, a := range y {
		e := bk.effects[a]
		if e == nil {
			return false
		}
		if e.Bad {
			continue
		}
		n, t := tier(e)
		ok := false
		for i, b := range x {
			f := bk.effects[b]
			if f == nil || used[i] || ok {
				continue
			}
			m, u := tier(f)
			if a == b || m == n && u > t && strength(f) >= strength(e) {
				ok, used[i] = true, true
			}
		}
		if !ok {
			return false
		}
	}
	for _, b := range x {
		if f := bk.effects[b]; f == nil {
			return false
		} else if f.Bad {
			ok := false
			for _, a := range y {
				ok = ok || a == b
			}
			if !ok {
				return false
			}
		}
	}
	return true
}

func strength(e *effect) float64 {
	t := 0.0
	for _, g := range e.Gains {
		t += math.Abs(g.v)
	}
	return t
}
