package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

type wish struct {
	Hero   int32    `json:"hero"`
	Styles []string `json:"styles"` // most wanted first
	Weapon int      `json:"weapon"`
	Lord   int      `json:"lord"` // -1: none
	Deep   bool     `json:"deep"`
	Every  bool     `json:"every"` // also vessels not owned yet
	Vase   int32    `json:"vase"`  // only this vessel, owned or not; 0: any
	Lock   []uint32 `json:"lock"`  // relics the player insists on
	With   []string `json:"with"`  // what the friend already does to enemies: poison, rot, frost, stance
}

func (q wish) clean() wish {
	if q.Hero < 1 || int(q.Hero) >= len(heroNames) {
		q.Hero = 8
	}
	var l []string
	for _, s := range q.Styles {
		for _, x := range styles {
			if x.ID == s && len(l) < 3 && !strings.Contains(strings.Join(l, " ")+" ", s+" ") {
				l = append(l, s)
			}
		}
	}
	if q.Styles = l; len(l) == 0 {
		q.Styles = heroStyle[q.Hero]
	}
	if q.Weapon == 0 {
		q.Weapon = heroWeapon[q.Hero]
	}
	if len(q.Lock) > 6 {
		q.Lock = q.Lock[:6]
	}
	if len(q.With) > 4 {
		q.With = nil
	}
	if q.Lord < 0 || q.Lord >= len(lordForms) {
		q.Lord = -1
	}
	return q
}

// chooser scores relics for one wish.
type chooser struct {
	bk   *relicBook
	q    wish
	w    map[string]float64
	lord []form
	g    *guide // nil: no correction by the character's own attacks
	memo map[int32]*scored

	malus map[string]string // drawbacks the player refuses
	wants map[string]bool   // quantities that make up for those accepted on condition
	hunt  bool              // look for sets that make up for a drawback
}

type scored struct {
	*effect
	pts    float64
	serves int    // which chosen styles it is made for, one bit each
	why    string // set when it does nothing for this wish
}

var styleShare = []float64{1, .75, .55}

// What each style must bring to deserve its name.
var styleCore = map[string]string{"dex": "dex", "str": "str", "int": "int spell sorc magic", "fai": "fai spell inc holy", "end": "end st strec hitst", "hit": "hithp hitfp hitst succ regain addaff", "bleed": "bleed", "poison": "poison rot", "frost": "frost",
	"crit": "crit stance thrust", "guard": "guardc guard", "hero": "cool ult ultx hskill hult hpass hatk", "tank": "vig hp def defaff regen flask", "dps": "all melee phys weapon ramp", "team": "team"}

func newChooser(bk *relicBook, q wish, weak [][]form) *chooser {
	c := &chooser{bk: bk, q: q, w: map[string]float64{}, memo: map[int32]*scored{}}
	for k, v := range common {
		c.w[k] = v
	}
	for i, id := range q.Styles {
		for _, s := range styles {
			if s.ID == id {
				for k, v := range s.w {
					c.w[k] += v * styleShare[i]
				}
			}
		}
	}
	// Casters do not care about a melee weapon, ranged characters do about their bow.
	if q.Weapon == 51 {
		c.w["ranged"] += .9
		c.w["melee"] = .1
	}
	if q.Weapon == 57 {
		c.w["sorc"] += .3
	}
	if q.Weapon == 61 {
		c.w["inc"] += .3
	}
	for _, k := range q.With { // the enemy is already in that state, whoever put it there
		switch k {
		case "poison", "rot", "frost":
			c.w["vs"+k] += .75
		case "stance":
			c.w["crit"] += .35
		}
	}
	if q.Lord >= 0 && q.Lord < len(weak) {
		c.lord = weak[q.Lord]
		for i, k := range []string{"magic", "fire", "lightning", "holy"} {
			best := math.Inf(-1)
			for _, f := range c.lord {
				best = max(best, float64(f.Hurt[4+i]))
			}
			c.w["im"+k] += max(-1, best*.12)
			if best > 0 {
				c.w[k] += best * .012
			}
		}
		for i, k := range []string{"poison", "rot", "bleed", "frost"} {
			low, best := 999, false
			for _, f := range c.lord {
				low = min(low, f.Fill[i])
				best = best || f.Best == i
			}
			m := 1.0
			switch {
			case low >= 999:
				m = .08
			case best || low < 200:
				m = 1.35
			case low >= 400:
				m = .7
			}
			c.w[k] *= m
			if _, ok := c.w["vs"+k]; ok {
				c.w["vs"+k] *= m
			}
		}
	}
	return c
}

func (c *chooser) effect(id int32) *scored {
	if s := c.memo[id]; s != nil {
		return s
	}
	e := c.bk.effects[id]
	if e == nil {
		e = &effect{ID: id, Key: -id, Name: fmt.Sprintf("Effet %d", id)}
	}
	s := &scored{effect: e}
	c.memo[id] = s
	switch {
	case e.Hero != 0 && e.Hero != c.q.Hero:
		s.why = "Réservé à " + heroNames[e.Hero]
		return s
	case e.Weapon > 0 && e.Weapon != c.q.Weapon:
		s.why = "Pas ton arme"
		return s
	}
	if e.Marks["hps"] < 0 { // never stops: much worse than a drawback one can play around
		s.pts -= 4.5
	}
	for _, g := range e.Gains {
		for i, id := range c.q.Styles {
			for _, k := range strings.Fields(styleCore[id]) {
				if k == g.kind && g.v > 0 {
					s.serves |= 1 << i
				}
			}
		}
		v := g.v * c.w[g.kind]
		if c.g != nil && v > 0 && !g.est {
			v *= c.g.reach(e.Key, int(c.q.Hero))
		}
		s.pts += v
	}
	return s
}

var ailSource = map[string]string{"vspoison": "poison", "vsrot": "rot", "vsfrost": "frost", "fire": "imfire", "magic": "immagic", "lightning": "imlightning", "holy": "imholy"}

// state is a partly filled vessel.
type state struct {
	pick [6]int // index in the relic list + 1
	pts  float64
	done []*scored
}

// worth is what one relic adds next to the effects already there.
func (c *chooser) worth(have []*scored, r *relic) float64 {
	t := 0.0
	for i, id := range r.Eff {
		e := c.effect(id)
		if e.pts == 0 && e.why != "" {
			continue
		}
		dup := false
		same := func(x *scored) bool {
			return !e.Stack && x.Key == e.Key || e.Only != "" && x.Only == e.Only
		}
		for _, x := range have {
			dup = dup || same(x)
		}
		for _, id2 := range r.Eff[:i] {
			dup = dup || same(c.effect(id2))
		}
		if !dup {
			t += e.pts
		}
	}
	return t
}

// pairs adds what effects gain from each other: hitting a poisoned enemy harder needs some poison.
func (c *chooser) pairs(have []*scored) float64 {
	src, use := map[string]float64{}, map[string]float64{}
	for _, k := range c.q.With {
		src[k] += 1
	}
	for _, e := range have {
		if e.why != "" {
			continue
		}
		near := strings.Contains(e.Name, "in Vicinity") // needs the ailment, does not cause it
		for _, g := range e.Gains {
			if !near {
				src[g.kind] += g.v
			}
			if ailSource[g.kind] != "" {
				use[g.kind] += g.v
			}
		}
	}
	t := 0.0
	for k, v := range use {
		if src[ailSource[k]] >= .5 {
			t += v * .45
		} else if strings.HasPrefix(k, "vs") {
			t -= v * c.w[k] * .5
		}
	}
	return t
}

func (c *chooser) total(have []*scored) float64 {
	t, served := c.pairs(have), 0
	var sum map[string]float64
	for i, e := range have {
		if !c.dead(have, i) {
			t += e.pts
			if e.Bad && e.pts < 0 && e.canOffset() {
				if sum == nil {
					sum = c.sums(have)
				}
				if e.Gains[0].kind == "malus" && e.offsetBy(sum) == 2 { // lost stats already add up by themselves
					t -= e.pts // nothing is left of it
				}
			}
			if e.why == "" {
				served |= e.serves
			}
		}
	}
	for i := range c.q.Styles {
		if served>>i&1 != 0 {
			t += styleBonus // a style the player asked for must not vanish behind the others
		}
	}
	return t
}

// dead tells whether effect i does nothing because of another one already there. When only one effect of a family
// can act and the game's files do not say which, the least useful is the one counted: no promise that may not hold.
func (c *chooser) dead(have []*scored, i int) bool {
	e := have[i]
	for j, x := range have {
		if j == i || x.why != "" {
			continue
		}
		if e.Only != "" && x.Only == e.Only {
			if x.pts < e.pts || x.pts == e.pts && j < i {
				return true
			}
		} else if j < i && !e.Stack && x.Key == e.Key {
			return true
		}
	}
	return false
}

func fits(v vessel, slot int, r relicInfo) bool {
	return r.Deep == (slot >= 3) && (v.Slot[slot] == 4 || v.Slot[slot] == r.Color)
}

const beamWidth, beamRelics = 200, 50

const lockBonus, styleBonus = 1e6, 12

func (c *chooser) locked(h uint32) bool {
	for _, x := range c.q.Lock {
		if x == h {
			return true
		}
	}
	return false
}

// fill finds the best sets for one vessel. The normal slots are settled first: they count in every run.
func (c *chooser) fill(v vessel, l []relic, slots int) []state {
	type cand struct {
		i int
		v float64
	}
	beam := []state{{}}
	for s := 0; s < slots; s++ {
		var cs []cand
		for i := range l {
			if fits(v, s, c.bk.relics[l[i].ID]) {
				v := c.worth(nil, &l[i])
				for _, id := range l[i].Eff { // what serves a chosen style must reach the search, however weak it looks alone
					if e := c.effect(id); e.why == "" && e.serves != 0 {
						v += styleBonus
						break
					}
				}
				for _, id := range l[i].Eff {
					e := c.effect(id)
					if c.hunt && c.helps(e) {
						v += 2 * styleBonus
					}
					if m := c.malus[e.Name]; e.Bad && (m == never || m == offset && !c.hunt) {
						v -= refusal
					}
				}
				cs = append(cs, cand{i, v})
			}
		}
		for i, x := range cs {
			if c.locked(l[x.i].Handle) {
				cs[i].v += lockBonus
			}
		}
		sort.SliceStable(cs, func(a, b int) bool { return cs[a].v > cs[b].v })
		cs = cs[:min(len(cs), beamRelics)]
		var next []state
		seen := map[string]bool{}
		for _, st := range beam {
			put := func(x state) {
				k := x.pick
				sort.Ints(k[:])
				if id := fmt.Sprint(k); !seen[id] {
					seen[id] = true
					next = append(next, x)
				}
			}
			any := false
			for _, k := range cs {
				used := false
				for _, p := range st.pick {
					used = used || p == k.i+1
				}
				if used {
					continue
				}
				x := state{pick: st.pick, done: make([]*scored, len(st.done), len(st.done)+4)}
				copy(x.done, st.done)
				x.pick[s] = k.i + 1
				for _, id := range l[k.i].Eff {
					x.done = append(x.done, c.effect(id))
				}
				x.pts = c.rate(x.done)
				for _, p := range x.pick {
					if p > 0 && c.locked(l[p-1].Handle) {
						x.pts += lockBonus
					}
				}
				any = true
				put(x)
			}
			if !any || s >= 3 {
				put(st) // an empty Deep slot can beat a relic that hurts
			}
		}
		sort.SliceStable(next, func(a, b int) bool { return next[a].pts > next[b].pts })
		beam = next[:min(len(next), beamWidth)]
	}
	return beam
}

type effView struct {
	Name  string `json:"name"`
	Info  string `json:"info,omitempty"`
	Rank  string `json:"rank"` // fort, utile, peu, mal, rien
	Note  string `json:"note,omitempty"`
	Gist  string `json:"gist,omitempty"` // the same thing in plain words, with the game's own number when there is one
	order float64
}

type relicView struct {
	Handle uint32    `json:"handle"`
	Name   string    `json:"name"`
	Icon   int       `json:"icon"`
	Color  int8      `json:"color"`
	Deep   bool      `json:"deep"`
	Fav    bool      `json:"fav"`
	Nth    int       `json:"nth"` // place in its own list, newest first
	Of     int       `json:"of"`
	Gain   float64   `json:"gain"`
	Eff    []effView `json:"eff"`
}

type buildView struct {
	Vessel int32         `json:"vessel"`
	Name   string        `json:"name"`
	Icon   int           `json:"icon"`
	Owned  bool          `json:"owned"`
	Slots  [6]int8       `json:"slots"`
	Relics [6]*relicView `json:"relics"`
	Score  int           `json:"score"`
	Why    string        `json:"why"`
	Totals []string      `json:"totals"`
	Sums   []sumView     `json:"sums"`
	Miss   int           `json:"miss"` // locked relics that did not fit
	Costs  []costView    `json:"costs"`
}

// sumView is one line of the comparison between two builds.
type sumView struct {
	Kind  string  `json:"kind"`
	Name  string  `json:"name"`
	Unit  string  `json:"unit"`
	V     float64 `json:"v"`
	N     int     `json:"n"`
	Value float64 `json:"value"` // for this wish
}

func num(v float64) string {
	s := strings.TrimSuffix(fmt.Sprintf("%.1f", math.Abs(v)), ".0")
	return strings.Replace(s, ".", ",", 1)
}

// view describes a set of relics; nth gives each relic's place in the player's list.
func (c *chooser) view(v vessel, l []relic, pick [6]int, owned bool) buildView {
	bv := buildView{Vessel: v.ID, Name: v.Name, Icon: v.Icon, Owned: owned, Slots: v.Slot}
	var all []*scored
	at := [6]int{}
	for s, p := range pick {
		at[s] = len(all)
		if p > 0 {
			for _, id := range l[p-1].Eff {
				all = append(all, c.effect(id))
			}
		}
	}
	bv.Score = int(math.Round(c.total(all)))
	for s, p := range pick {
		if p == 0 {
			continue
		}
		r := &l[p-1]
		rv := c.relicView(l, p-1)
		rv.Eff = nil
		for i := range r.Eff {
			rv.Eff = append(rv.Eff, c.effView(all, at[s]+i))
		}
		for i := range r.Eff {
			if e := all[at[s]+i]; e.Bad && e.why == "" {
				x := costView{Name: e.Name, Text: c.g.cost(e.effect), At: s}
				x.State, x.Note = c.offsetNote(all, e)
				if e.canOffset() {
					x.By = e.offsetNames()
				}
				bv.Costs = append(bv.Costs, x)
			}
		}
		sort.SliceStable(rv.Eff, func(a, b int) bool { return rv.Eff[a].order > rv.Eff[b].order })
		var rest []*scored
		rest = append(append(rest, all[:at[s]]...), all[at[s]+len(r.Eff):]...)
		rv.Gain = round1(c.total(all) - c.total(rest))
		bv.Relics[s] = &rv
	}
	c.explain(&bv, all)
	return bv
}

func (c *chooser) relicView(l []relic, i int) relicView {
	r, in := &l[i], c.bk.relics[l[i].ID]
	rv := relicView{Handle: r.Handle, Name: in.Name, Icon: in.Icon, Color: in.Color, Deep: in.Deep, Fav: r.Fav}
	for k := range l {
		if x := c.bk.relics[l[k].ID]; x.Color == in.Color && x.Deep == in.Deep {
			rv.Of++
			if k <= i {
				rv.Nth++
			}
		}
	}
	var own []*scored
	for _, id := range r.Eff {
		own = append(own, c.effect(id))
	}
	for k := range own {
		rv.Eff = append(rv.Eff, c.effView(own, k))
	}
	sort.SliceStable(rv.Eff, func(a, b int) bool { return rv.Eff[a].order > rv.Eff[b].order })
	return rv
}

// gist says in French what an effect helps. Only numbers read in the game's tables are shown.
func (e *effect) gist() string {
	var l []string
	for _, g := range e.Gains {
		n := kindNames[g.kind]
		if n[0] == "" || g.kind == "malus" || g.kind == "other" || len(l) == 3 {
			continue
		}
		stat := false
		for _, k := range statKeys {
			stat = stat || k == g.kind
		}
		if !g.est && (stat || n[1] == "%") {
			sign, unit := " +", ""
			if g.v < 0 {
				sign = " −"
			}
			if n[1] == "%" {
				unit = " %"
			}
			l = append(l, n[0]+sign+num(g.v)+unit)
		} else if g.v > 0 {
			l = append(l, n[0])
		}
	}
	return strings.Join(l, ", ")
}

func (c *chooser) effView(all []*scored, i int) effView {
	e := all[i]
	v := effView{Name: e.Name, Info: e.Info, Gist: e.gist(), order: e.pts}
	switch {
	case e.why != "":
		v.Rank, v.Note, v.order = "rien", e.why, -.5
	case c.dead(all, i):
		v.Rank, v.Note, v.order = "rien", "Déjà actif, ne se cumule pas", -.4
		if e.Only != "" {
			v.Note = "Un seul effet de départ de ce type agit"
		}
	case e.Bad || e.pts < -.5:
		v.Rank, v.Gist = "mal", c.g.cost(e.effect)
		if k, n := c.offsetNote(all, e); k > 0 {
			v.Note = n
			if k == 2 {
				v.Rank = "ok"
			}
		}
	case !e.Known:
		v.Rank, v.Note = "peu", "Pas évalué par le launcher"
	case e.pts >= 6:
		v.Rank = "fort"
	case e.pts >= 2:
		v.Rank = "utile"
	default:
		v.Rank = "peu"
	}
	return v
}

// explain sums the effects up: totals, then one or two sentences.
func (c *chooser) explain(bv *buildView, all []*scored) {
	sum, pts, count, real := map[string]float64{}, map[string]float64{}, map[string]int{}, map[string]bool{}
	bad := 0
	for i, e := range all {
		if e.why != "" || c.dead(all, i) {
			continue
		}
		if e.Bad {
			bad++
		}
		for _, g := range e.Gains {
			pts[g.kind] += g.v * c.w[g.kind]
			count[g.kind]++
			if kindNames[g.kind][1] == "%" && g.est {
				if _, ok := sum[g.kind]; !ok {
					sum[g.kind] = 0
				}
				continue
			}
			real[g.kind] = true
			if kindNames[g.kind][1] == "%" && g.kind != "malus" && !strings.HasPrefix(g.kind, "def") && g.kind != "cost" && g.kind != "cool" && g.kind != "poise" && g.kind != "lowhp" {
				sum[g.kind] = ((1+sum[g.kind]/100)*(1+g.v/100) - 1) * 100 // rates multiply
			} else if kindNames[g.kind][1] == "%" {
				sum[g.kind] = (1 - (1-sum[g.kind]/100)*(1-g.v/100)) * 100
			} else {
				sum[g.kind] += g.v
			}
		}
	}
	var ks []string
	for k := range sum {
		if k != "malus" && k != "other" && (real[k] || k != "all" && k != "def" && k != "defall" && k != "crit") {
			ks = append(ks, k)
		}
	}
	sort.Slice(ks, func(a, b int) bool {
		if pts[ks[a]] != pts[ks[b]] {
			return pts[ks[a]] > pts[ks[b]]
		}
		return ks[a] < ks[b]
	})
	stat := func(k string) bool {
		for _, s := range statKeys {
			if s == k {
				return true
			}
		}
		return false
	}
	label := func(k string) string {
		n := kindNames[k]
		sign := "+"
		if sum[k] < 0 {
			sign = "−"
		}
		if n[1] == "%" && real[k] {
			return n[0] + " " + sign + num(sum[k]) + " %"
		}
		if stat(k) {
			return n[0] + " " + sign + num(sum[k])
		}
		if count[k] > 1 {
			return fmt.Sprintf("%s ×%d", n[0], count[k])
		}
		return n[0]
	}
	for _, k := range ks {
		s := sumView{Kind: k, Name: kindNames[k][0], Unit: kindNames[k][1], V: round1(sum[k]), N: count[k], Value: round1(pts[k])}
		if !real[k] || s.Unit == "" && !stat(k) { // no figure from the game: how many times it is there
			s.Unit, s.V = "×", float64(count[k])
		}
		bv.Sums = append(bv.Sums, s)
	}
	if bad > 0 {
		bv.Sums = append(bv.Sums, sumView{Kind: "malus", Name: "Malus", Unit: "×", V: float64(bad), N: bad, Value: -float64(bad)})
	}
	var strong, weak []string
	for _, k := range ks {
		if pts[k] > .4 && len(bv.Totals) < 10 {
			bv.Totals = append(bv.Totals, label(k))
			if len(strong) < 3 {
				strong = append(strong, label(k))
			}
		}
		if stat(k) && sum[k] < 0 {
			weak = append(weak, label(k))
			bv.Totals = append(bv.Totals, label(k))
		}
	}
	if len(strong) == 0 {
		bv.Why = "Aucune de tes reliques compatibles avec ce vase ne sert vraiment ce style."
		return
	}
	bv.Why = "Ce qui porte ce build : " + strings.Join(strong, ", ") + "."
	if c.lord != nil {
		if s := c.lordNote(sum); s != "" {
			bv.Why += " " + s
		}
	}
	var miss []string
	for _, s := range styles {
		for _, id := range c.q.Styles {
			got := false
			for _, k := range strings.Fields(styleCore[id]) {
				got = got || sum[k] > 0 || !real[k] && count[k] > 0
			}
			if s.ID == id && !got {
				miss = append(miss, "« "+s.Name+" »")
			}
		}
	}
	if len(miss) > 0 {
		bv.Why += " Rien ici ne sert " + strings.Join(miss, " ni ") + " : tes autres reliques compatibles apportaient moins."
	}
	switch {
	case bad == 1:
		bv.Why += " En échange, tu acceptes un malus."
	case bad > 1:
		bv.Why += fmt.Sprintf(" En échange, tu acceptes %d malus.", bad)
	case len(weak) > 0:
		bv.Why += " Tu perds en échange : " + strings.Join(weak, ", ") + "."
	}
}

func (c *chooser) lordNote(sum map[string]float64) string {
	name := c.lord[0].Name
	if len(c.lord) > 1 {
		name = strings.TrimSuffix(strings.TrimSuffix(name, " 1"), " phase")
		name = strings.TrimSuffix(name, " phase 1-2")
	}
	for i, k := range []string{"immagic", "imfire", "imlightning", "imholy"} {
		for _, f := range c.lord {
			if h := f.Hurt[4+i]; sum[k] > 0 && h > 0 {
				return fmt.Sprintf("Ton arme de départ touche %s sur une faiblesse (+%d %%).", f.Name, h)
			}
		}
	}
	for i, k := range []string{"poison", "rot", "bleed", "frost"} {
		if sum[k] < .5 {
			continue
		}
		low := 999
		for _, f := range c.lord {
			low = min(low, f.Fill[i])
		}
		n := kindNames[k][0]
		if low >= 999 {
			return fmt.Sprintf("Attention : %s ne craint pas l'effet %s.", name, strings.ToLower(n))
		}
		if low < 200 {
			return fmt.Sprintf("%s y est sensible (%s).", name, strings.ToLower(n))
		}
	}
	return ""
}

func (c *character) owns(v vessel) bool {
	return v.ID == v.Hero*1000 || c.Vessels[v.Goods]
}

// usable lists the vessels a character can use.
func (bk *relicBook) usable(ch *character, q wish) (l []vessel) {
	for _, v := range bk.vessels {
		if (v.Hero == q.Hero || v.Hero == 11) && (q.Vase == v.ID || q.Vase == 0 && (q.Every || ch.owns(v))) {
			l = append(l, v)
		}
	}
	return
}

// propose returns the three best sets that are really different from each other.
func (c *chooser) propose(ch *character) (out []buildView) {
	type found struct {
		v  vessel
		st state
	}
	var fs []found
	slots := 3
	if c.q.Deep {
		slots = 6
	}
	for _, r := range ch.Relics {
		if c.locked(r.Handle) && c.bk.relics[r.ID].Deep {
			slots = 6
		}
	}
	help := false
	for _, r := range ch.Relics {
		for _, id := range r.Eff {
			help = help || c.helps(c.effect(id))
		}
	}
	for _, v := range c.bk.usable(ch, c.q) {
		for _, st := range c.fill(v, ch.Relics, slots) {
			fs = append(fs, found{v, st})
		}
		if !help {
			continue
		}
		c.hunt = true // sets built around a cure are only found by looking for it
		l := c.fill(v, ch.Relics, slots)
		c.hunt = false
		for _, st := range l {
			st.pts = c.rate(st.done)
			for _, p := range st.pick {
				if p > 0 && c.locked(ch.Relics[p-1].Handle) {
					st.pts += lockBonus
				}
			}
			fs = append(fs, found{v, st})
		}
	}
	sort.SliceStable(fs, func(a, b int) bool { return fs[a].st.pts > fs[b].st.pts })
	var kept []found
	for _, f := range fs {
		ok := true
		for _, k := range kept {
			common := 0
			for _, a := range f.st.pick {
				for _, b := range k.st.pick {
					if a > 0 && a == b {
						common++
					}
				}
			}
			ok = ok && common <= slots-2
		}
		if ok {
			if kept = append(kept, f); len(kept) == 3 {
				break
			}
		}
	}
	for _, k := range kept {
		v := c.view(k.v, ch.Relics, k.st.pick, ch.owns(k.v))
		v.Miss = len(c.q.Lock)
		for _, p := range k.st.pick {
			if p > 0 && c.locked(ch.Relics[p-1].Handle) {
				v.Miss--
			}
		}
		out = append(out, v)
	}
	return
}
