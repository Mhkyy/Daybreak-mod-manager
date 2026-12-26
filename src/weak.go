package main

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

// What each Nightlord takes more or less damage from, read from Daybreak's own enemy table.

type form struct {
	Name string `json:"name"` // as shown to the player
	npc  int32
	Hurt []int `json:"hurt"` // % more (or less) damage: see damageKinds
	Fill []int `json:"fill"` // build-up needed: see ailmentKinds, 999 = immune
	Best int   `json:"best"` // the ailment the game itself advertises, -1 if none
}

var damageKinds = []string{"Standard", "Slash", "Strike", "Pierce", "Magic", "Fire", "Lightning", "Holy"}
var ailmentKinds = []string{"Poison", "Rot", "Bleed", "Frost", "Sleep", "Madness"}

const npcHurt, menuAffinity = 420, 44 // field positions
var npcFill = []int{264, 266, 268, 480, 294, 296}

// One or two forms per Nightlord. Everdark versions have the same values (checked in the tests).
var lordForms = [][]form{
	{{Name: "Gladius", npc: 75000020}},
	{{Name: "Adel", npc: 75100020}},
	{{Name: "Gnoster", npc: 75200020}, {Name: "Faurtis", npc: 75300010}},
	{{Name: "Maris", npc: 75400020}},
	{{Name: "Libra", npc: 75600020}},
	{{Name: "Fulghor", npc: 76000010}},
	{{Name: "Caligo", npc: 49000010}},
	{{Name: "Heolstor phase 1", npc: 75800000}, {Name: "Heolstor phase 2", npc: 75802000}},
	{{Name: "Harmonia", npc: 76200010}},
	{{Name: "Straghess phase 1-2", npc: 76100010}, {Name: "Straghess phase 3-4", npc: 76109000}},
}

func weaknesses(reg *regulation) (out [][]form, err error) {
	defer guard(&err)
	p, err := reg.param("NpcParam")
	if err != nil {
		return nil, err
	}
	menu, err := reg.param("NightBossMenuParam")
	if err != nil {
		return nil, err
	}
	at := map[int32]int{}
	for i, id := range p.ids {
		at[id] = p.offs[i]
	}
	for i, fs := range lordForms {
		best := -1
		for k, id := range menu.ids {
			if int(id) == i { // 5 poison ... 11 madness, in the game's own order
				best = map[byte]int{5: 0, 10: 4, 11: 5}[menu.b[menu.offs[k]+menuAffinity]]
				if a := menu.b[menu.offs[k]+menuAffinity]; a != 5 && a != 10 && a != 11 {
					best = -1
				}
			}
		}
		var l []form
		for _, f := range fs {
			o, ok := at[f.npc]
			if !ok {
				return nil, errors.New("cette version de Daybreak a changé les Seigneurs : le mod des faiblesses doit être adapté")
			}
			f.Best = best
			for k := range damageKinds {
				f.Hurt = append(f.Hurt, int(math.Round(float64(f32(p.b, o+npcHurt+k*4)-1)*100)))
			}
			for _, x := range npcFill {
				f.Fill = append(f.Fill, int(le.Uint16(p.b[o+x:])))
			}
			l = append(l, f)
		}
		out = append(out, l)
	}
	return
}

type group struct {
	v     int
	names []string
}

// groups gathers the kinds that share a value: "Slash/Pierce +25%".
func groups(names []string, v []int, keep func(int) bool, less func(a, b int) bool) (g []group) {
	for i, n := range names {
		if !keep(v[i]) {
			continue
		}
		k := 0
		for k < len(g) && g[k].v != v[i] {
			k++
		}
		if k == len(g) {
			g = append(g, group{v: v[i]})
		}
		g[k].names = append(g[k].names, n)
	}
	sort.SliceStable(g, func(a, b int) bool { return less(g[a].v, g[b].v) })
	return
}

func joinGroups(g []group, f string, limit int) string {
	s := ""
	for _, x := range g {
		t := fmt.Sprintf(f, strings.Join(x.names, "/"), x.v)
		if s != "" {
			t = s + ", " + t
		}
		if len(t) > limit {
			break
		}
		s = t
	}
	return s
}

func (f form) up() []group {
	return groups(damageKinds, f.Hurt, func(v int) bool { return v > 0 }, func(a, b int) bool { return a > b })
}

func (f form) down() []group {
	return groups(damageKinds, f.Hurt, func(v int) bool { return v < 0 }, func(a, b int) bool { return a < b })
}

// line is the one-line reminder: the two best damage types, the advertised ailment, the one to avoid.
func (f form) line() string {
	var p []string
	g := f.up()
	if s := joinGroups(g[:min(2, len(g))], "%s %+d%%", 34); s != "" {
		p = append(p, s)
	}
	if f.Best >= 0 && f.Fill[f.Best] < 999 {
		p = append(p, ailmentKinds[f.Best])
	}
	s := f.Name + ": " + strings.Join(p, ", ")
	if d := f.down(); len(d) > 0 {
		s += ". Avoid " + strings.Join(d[0].names[:min(2, len(d[0].names))], "/")
	}
	return s
}

// sheet is the full detail, as (title, text) pairs for the status menu.
func (f form) sheet() (o [][2]string) {
	up, down := joinGroups(f.up(), "%s %+d%%", 58-len(f.Name)), joinGroups(f.down(), "%s %+d%%", 52)
	if up == "" {
		up = "no damage weakness"
	}
	if down != "" {
		down = "Resists " + down
	} else {
		down = "No damage resistance"
	}
	o = append(o, [2]string{f.Name + ": " + up, down})
	ail := groups(ailmentKinds, f.Fill, func(v int) bool { return v < 999 }, func(a, b int) bool { return a < b })
	im := groups(ailmentKinds, f.Fill, func(v int) bool { return v >= 999 }, func(a, b int) bool { return a < b })
	low := "Lower builds up faster."
	if len(im) > 0 {
		low += " Immune: " + strings.Join(im[0].names, "/")
	}
	return append(o, [2]string{f.Name + ": " + joinGroups(ail, "%s %d", 58-len(f.Name)), low})
}

const (
	plainEffect  = 540165 // an effect that does nothing by itself: only its icon and text are used
	sheetEffect  = 9977000
	sheetText    = 9977000
	spIcon       = 0
	maskIcon     = 20029 // a dark mask no effect of the game uses, so it can't be taken for a buff
	spCategory   = 318
	spPriority   = 320
	spSave       = 321
	spText2      = 680
	spText1      = 924
	weakLogRow   = 19101
	weakLogText  = 9977101
	weakEvent    = 77201
	localPlayer  = 20000
	logTemplate  = 1700
	spEffectSize = 1024
)

func patchWeak(b *build) error {
	lords, err := weaknesses(b.reg)
	if err != nil {
		return err
	}
	sp, err := b.reg.param("SpEffectParam")
	if err != nil {
		return err
	}
	var model []byte
	for i, id := range sp.ids {
		if id == plainEffect {
			model = sp.b[sp.offs[i] : sp.offs[i]+spEffectSize]
		}
	}
	pa, err := b.reg.param("PlayAreaCreateCommonParam")
	if err != nil {
		return err
	}
	night := int(pa.b[pa.offs[0]+areaClock+4]) // the hour the second circle closes: night is coming
	if model == nil || night < 13 || night > 23 {
		return errors.New("cette version de Daybreak a changé ses tables : le mod des faiblesses doit être adapté")
	}
	code := []instr{
		op(2000, 2, 0),
		op(3, 0, int8(0), int8(1), int8(0), int8(0), flagStarted),
		op(1001, 0, 12.0), // let the expedition's own messages go by
	}
	for i := range lords {
		code = append(code, op(1003, 252, int8(i+1), int8(i))) // go to this Nightlord's label if it is the target
	}
	code = append(code, op(1000, 4, int8(0)))
	line := 0
	for i, fs := range lords {
		row := bytes.Clone(model)
		var texts []int
		for _, f := range fs {
			for _, t := range f.sheet() {
				id := sheetText + i*10 + len(texts) + 1
				b.addText("SpEffectName.fmg", id, t[0])
				b.addText("SpEffectInfo.fmg", id, t[1])
				texts = append(texts, id)
			}
		}
		put := func(o, v int) { le.PutUint32(row[o:], uint32(int32(v))) }
		put(spIcon, maskIcon)
		le.PutUint16(row[spCategory:], 0)
		row[spPriority], row[spSave] = 0, 10 // kept through death, never written to the save file
		put(spText1, texts[0])
		for k := 0; k < 3; k++ {
			put(spText2+k*4, -1)
			if k+1 < len(texts) {
				put(spText2+k*4, texts[k+1])
			}
		}
		b.addRow("SpEffectParam", int32(sheetEffect+i+1), row)

		var say []instr
		for _, f := range fs {
			if err := b.addLog(weakLogRow+line, weakLogText+line, f.line()); err != nil {
				return err
			}
			say = append(say, op(2003, 100, weakLogRow+line, 0, 0, -1), op(1001, 0, 1.0))
			line++
		}
		code = append(code, op(1014, int32(i+1)), op(2004, 8, localPlayer, sheetEffect+i+1))
		code = append(code, say...)
		code = append(code, op(1, 7, int8(0), int8(night), int8(0), int8(0), int8(23), int8(59), int8(59), int8(0)))
		code = append(code, say...)
		code = append(code, op(1, 7, int8(0), int8(0), int8(0), int8(0), int8(12), int8(0), int8(0), int8(0)), op(1000, 4, int8(1)))
	}
	b.events = append(b.events, event{weakEvent, code})
	b.regChanged = true
	return nil
}
