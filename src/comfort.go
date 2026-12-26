package main

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// ---- the real numbers in the name of each passive ----------------------------------------------

// shortNumber is the one figure worth reading in a passive's name, straight from the game's tables.
// Nothing is returned when the tables hold no single clear number.
func shortNumber(t *effTable, id int32) string {
	o, ok := t.at[id]
	if !ok {
		return ""
	}
	b := t.p.b
	rate := func(k int) float64 {
		v := float64(f32(b, o+k))
		if v != v || v <= 0 || v > 5 {
			return 0
		}
		return round1((v - 1) * 100)
	}
	n := func(v float64) string {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", math.Abs(v)), ".0")
	}
	p := func(v float64) string {
		if v < 0 {
			return "-" + n(v) + "%"
		}
		return "+" + n(v) + "%"
	}
	one := func(l ...float64) float64 { // the same value for every one that is set, else 0
		v := 0.0
		for _, x := range l {
			if x != 0 && v != 0 && x != v {
				return 0
			} else if x != 0 {
				v = x
			}
		}
		return v
	}
	x := readBoost(b, o)
	if v := one(x.rate[:]...); v != 0 {
		return p(v)
	} else if x.any() {
		return ""
	}
	if v := one(rate(28), rate(44), rate(48), rate(52), rate(464)); v != 0 {
		return p(v) + " dmg taken"
	}
	for _, r := range []struct {
		at   int
		unit string
	}{{16, ""}, {20, ""}, {24, ""}, {820, ""}, {224, ""}, {772, ""}, {784, ""}, {908, ""}, {912, ""}, {740, ""}, {744, ""}, {436, " poise dmg taken"}, {904, ""}} {
		if v := rate(r.at); v != 0 {
			return p(v) + r.unit
		}
	}
	heal := func(o int) string {
		for _, h := range []struct {
			at   int
			unit string
			ints bool
		}{{160, " HP", true}, {168, " FP", true}, {180, " stamina", true}, {156, "% HP", false}, {164, "% FP", false}} {
			v := float64(f32(b, o+h.at))
			if h.ints {
				v = float64(i32(b, o+h.at))
			}
			if v != 0 && v == v && math.Abs(v) < 5000 { // negative numbers give, positive ones take
				s := "+"
				if v > 0 {
					s = "-"
				}
				return s + n(v) + h.unit
			}
		}
		return ""
	}
	if s := heal(o); s != "" {
		if every := float64(f32(b, o+12)); every > 0 {
			s += "/" + n(every) + "s"
		}
		return s
	}
	for _, k := range []int{300, 372, 780} { // on a hit, after several hits, on a kill
		if c, ok := t.at[i32(b, o+k)]; ok && i32(b, o+k) > 0 {
			if s := heal(c); strings.HasPrefix(s, "+") { // a loss here is the enemy's
				return s
			}
			if v := one(readBoostRates(b, c)...); v != 0 {
				return p(v)
			}
		}
	}
	return ""
}

func readBoostRates(b []byte, o int) []float64 { x := readBoost(b, o); return x.rate[:] }

const attachText = 28 // text of a passive in AttachEffectParam

func patchNumbers(b *build) error {
	t, err := readEffTable(b.reg)
	if err != nil {
		return err
	}
	a, err := b.reg.param("AttachEffectParam")
	if err != nil {
		return err
	}
	say := map[int]string{}
	for i, id := range a.ids {
		if _, ok := t.at[t.key[id]]; !ok { // an empty copy says nothing about the others
			continue
		}
		text := int(i32(a.b, a.offs[i]+attachText))
		s := shortNumber(t, t.key[id])
		if old, ok := say[text]; ok && old != s {
			s = "" // one name for several strengths: no number rather than a wrong one
		}
		say[text] = s
	}
	b.suffix = map[int]string{}
	for k, s := range say {
		if k > 0 && s != "" {
			b.suffix[k] = " (" + s + ")"
		}
	}
	if len(b.suffix) < 200 {
		return errors.New("cette version de Daybreak a changé les passifs : le mod doit être adapté")
	}
	return nil
}

// withNumber adds the figure to a name, on a new line when the last one is already long.
func withNumber(name, s string) string {
	name = strings.TrimRight(name, " \n")
	if strings.Contains(name, "Randomly") {
		return name
	}
	last := name[strings.LastIndex(name, "\n")+1:]
	if len([]rune(last))+len(s) > 58 {
		return name + "\n" + strings.TrimSpace(s)
	}
	return name + s
}

// ---- faster map and end screen -----------------------------------------------------------------

func patchMenus(b *build) error {
	m, err := b.reg.param("MenuCommonParam")
	if err != nil {
		return err
	}
	bad := errors.New("cette version de Daybreak a changé les menus : le mod doit être adapté")
	o := m.offs[0]
	for _, x := range []struct {
		at       int
		was, now float32
	}{{200, .5, .2}, {76, .2, .1}} { // zoom of the map, cursor jumping to an icon
		if v := f32(m.b, o+x.at); v < x.was*.5 || v > x.was*2 {
			return bad
		}
		le.PutUint32(m.b[o+x.at:], math.Float32bits(x.now))
	}
	r, err := b.reg.param("ResultMenuPlaySpeedParam")
	if err != nil {
		return err
	}
	fast, best := -1, float32(0)
	for i, at := range r.offs { // the quickest speed the screen already offers becomes the first one used
		if v := f32(r.b, at+4); v > best {
			fast, best = i, v
		}
	}
	if fast < 0 || best > 100 || len(r.offs) > 12 {
		return bad
	}
	for i, at := range r.offs {
		r.b[at] = 0
		if i == fast {
			r.b[at] = 1
		}
	}
	b.regChanged = true
	return nil
}

// ---- shorter grass -----------------------------------------------------------------------------

func patchGrass(b *build) error {
	g, err := b.reg.param("GrassTypeParam")
	if err != nil {
		return err
	}
	n := 0
	for _, o := range g.offs { // heights in percent: half as tall, just as dense
		lo, hi := g.b[o+177], g.b[o+178]
		if lo == 0 || hi < lo {
			continue
		}
		g.b[o+177], g.b[o+178] = max(lo/2, 1), max(hi/2, 1)
		n++
	}
	if n < 200 {
		return errors.New("cette version de Daybreak a changé l'herbe : le mod doit être adapté")
	}
	b.regChanged = true
	return nil
}
