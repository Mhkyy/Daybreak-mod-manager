package main

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// The guide answers "what does this passive boost on my character?" from the game's own tables only.
// Every attack row carries tags (jump attack, weapon skill, character skill...) and every passive
// says which tags, damage types and conditions it needs. Nothing here is estimated.

type strike struct {
	Label string  `json:"label"`
	ids   []int32 // AtkParam_Pc rows. Which row is which attack: names shared by the Smithbox project.
}

type heroMoves struct{ skill, ult []strike }

func st(label string, ids ...int32) strike { return strike{label, ids} }

var moves = []heroMoves{{},
	{[]strike{st("Grappin lancé", 600000000), st("Grappin, attraction", 600000005), st("Coup d'épée après le grappin", 600000016)},
		[]strike{st("Explosion chargée", 700000001), st("Explosion non chargée", 700000006), st("Explosion en l'air", 700000016)}},
	{[]strike{st("Tourbillon chargé", 600000050), st("Tourbillon non chargé", 600000055)},
		[]strike{st("Envol", 700000060), st("Plongeon", 700000050), st("Atterrissage", 700000065)}},
	{[]strike{st("Marquage", 600000110)},
		[]strike{st("Flèche", 700000100), st("Souffle de la flèche", 700000101), st("Impact au sol", 700000102)}},
	{},
	{[]strike{st("Riposte", 600000200), st("Riposte chargée", 600000210), st("Coup de pied au sol", 600000220)},
		[]strike{st("Apparition de la stèle", 700000200)}},
	{nil, []strike{st("Lancement", 700000260)}},
	{[]strike{st("Feu : Whirlwind of Flame", 80000, 80002), st("Magie : Encircling Magic", 80100, 80101), st("Foudre : Lightning Step", 80200, 80201), st("Magie + feu : Wraith Flame", 81000, 81005),
		st("Feu + foudre : Flamebolt", 81100, 81110), st("Magie + foudre : Magic Blade", 81300, 81310), st("Magie + feu + foudre : Gravity Orb", 82000, 82010, 82011, 82012),
		st("Magie + feu + sacré : Affinity Breath", 82100), st("Feu + foudre + sacré : Lightning Rod", 82200, 82201, 82202, 82210), st("Magie + foudre + sacré : Cold Storm", 82300, 82310)},
		[]strike{st("Soulblood Song", 700000300)}},
	{[]strike{st("Attaques légères", 960200, 960210, 960220, 960230, 960240), st("Attaques lourdes", 960300, 960310), st("Attaques lourdes chargées", 960305, 960306, 960315, 960316), st("Attaques en course", 960320, 960325, 960326),
		st("Après une roulade ou un recul", 960330, 960340), st("Attaques sautées", 960350, 960360), st("Contre-attaque en garde", 960380), st("Coups critiques", 960500, 960501, 960510, 960511, 960530, 960550, 960560, 960561),
		st("Coup spécial, lame révélée", 600000350), st("Coup spécial, lame non révélée", 600000355)},
		[]strike{st("Attaques légères", beast+10100, beast+10110, beast+10120, beast+10121), st("Dernière attaque légère", beast+10130), st("Attaques lourdes", beast+10150, beast+10170, beast+10171), st("Attaque après une esquive", beast+10200),
			st("Attaque sautée", beast+10250), st("Attaque spéciale", beast+10450), st("Rugissement", beast+10400), st("Rugissement de transformation", beast+10700)}},
	{[]strike{st("Explosion du bouclier", 600000400)}, nil},
	{nil, []strike{st("Vol", 700000450), st("Impact", 700000460)}},
}

// The beast is a character of its own in the files (PlayerCommonParam points to NPC 100000): its attacks are in AtkParam_Npc.
const beast = 1 << 30

const critGroup = "Coups critiques"

// What a tag means, in the words of the passives that use it.
var tagNames = map[uint8]string{100: "attaques chargées", 102: "attaques sautées", 103: "contre-attaques en garde", 104: "fin d'enchaînement", 105: "tirs à l'arc ou à l'arbalète", 113: "tirs à l'arc ou à l'arbalète", 118: "tirs à l'arc ou à l'arbalète",
	106: "rugissements", 116: "rugissements", 107: "souffles", 108: "pots lancés", 109: "parfums", 110: "sorts chargés", 111: "compétences d'arme chargées", 112: "compétences d'arme", 119: "première attaque d'un enchaînement", 120: "couteaux lancés", 121: "pierres lancées",
	122: "compétence du personnage", 123: "art ultime", 124: "attaques à deux mains", 125: "attaques avec deux armes", 127: "attaques en course", 128: "attaques après une roulade", 129: "attaques après un recul", 130: "attaques au corps à corps", 250: "lancers d'arme", 252: "magma", 253: "tempêtes", 254: "coups de pied"}

var elements = []string{"physiques", "magiques", "de feu", "de foudre", "sacrés"}

type attackRow struct {
	tags map[uint8]bool
	part [5]float64 // share of the weapon's attack used, by damage type
	flat [5]int     // fixed damage, by damage type
}

func readAttack(b []byte, o int) (a attackRow) {
	a.tags = map[uint8]bool{}
	for _, k := range []int{78, 79, 456, 457, 458} {
		if t := b[o+k]; t != 0 {
			a.tags[t] = true
		}
	}
	for i, k := range []int{62, 64, 66, 68, 390} {
		a.part[i] = float64(le.Uint16(b[o+k:]))
	}
	for i, k := range []int{80, 82, 84, 86, 392} {
		a.flat[i] = int(le.Uint16(b[o+k:]))
	}
	return
}

func (a attackRow) hurts() bool {
	for i := range a.part {
		if a.part[i] > 0 || a.flat[i] > 0 {
			return true
		}
	}
	return false
}

// boost is the part of a passive that multiplies damage.
type boost struct {
	rate   [5]float64 // % by damage type
	tags   []uint8    // any of these; none: every attack
	weapon int        // only with this weapon type
	spell  bool
	crit   bool
}

func (x boost) any() bool {
	for _, r := range x.rate {
		if r != 0 {
			return true
		}
	}
	return false
}

func readBoost(b []byte, o int) (x boost) {
	for i, k := range []int{56, 60, 64, 68, 476} {
		if v := float64(f32(b, o+k)); v > 0 && v < 5 {
			x.rate[i] = round1((v - 1) * 100)
		}
	}
	for _, k := range []int{314, 315, 808} {
		if b[o+k] != 0 {
			x.tags = append(x.tags, b[o+k])
		}
	}
	x.weapon, x.spell, x.crit = int(b[o+932]), b[o+344] == 3, le.Uint16(b[o+342:]) == 367
	return
}

// verdicts: oui, arme (only if the weapon deals that type), non, inconnu
func (x boost) on(a attackRow) string {
	if len(x.tags) > 0 {
		hit := false
		for _, t := range x.tags {
			hit = hit || a.tags[t]
		}
		if !hit {
			return "non"
		}
	}
	every := true // raises all five damage types: whatever the attack deals is raised
	for _, r := range x.rate {
		every = every && r != 0
	}
	if every && a.hurts() {
		return "oui"
	}
	fixed := false // an attack with its own damage: whether the weapon adds to it is not written
	for _, n := range a.flat {
		fixed = fixed || n > 0
	}
	v := "non"
	for i, r := range x.rate {
		switch {
		case r == 0:
		case a.flat[i] > 0:
			return "oui"
		case fixed:
			if a.part[i] > 0 {
				v = "inconnu"
			}
		case i == 0 && a.part[0] > 0:
			return "oui"
		case a.part[i] > 0:
			v = "arme"
		}
	}
	return v
}

func pct(v float64) string {
	s := "+"
	if v < 0 {
		s = "−"
	}
	return s + num(v) + " %"
}

func healText(v float64, unit string) string {
	if v < 0 {
		return "rend " + num(v) + unit
	}
	return "fait perdre " + num(v) + unit
}

// small starts a sentence in lower case, except PV and PC.
func small(s string) string {
	if strings.HasPrefix(s, "PV") || strings.HasPrefix(s, "PC") {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// facts writes down what the numbers of an effect say. Fields nobody could check are left out.
func (g *guide) facts(tb *effTable, id int32, depth int) (l []string) {
	o, ok := tb.at[id]
	if !ok {
		return
	}
	b := tb.p.b
	f := func(k int) float64 { return float64(f32(b, o+k)) }
	rate := func(k int) float64 {
		v := f(k)
		if v != v || v < 0 || v > 5 {
			return 0
		}
		return round1((v - 1) * 100)
	}
	say := func(s string, a ...any) { l = append(l, fmt.Sprintf(s, a...)) }
	if v := f(4); v > 0 && v < 100 {
		if v > 80 && v < 85 {
			v = 85
		}
		say("Seulement avec %s %% de tes PV ou moins", num(math.Round(v)))
	}
	if f(496) == 100 {
		say("Seulement avec tous tes PV")
	}
	x := readBoost(b, o)
	if x.any() {
		if x.rate[0] == x.rate[1] && x.rate[1] == x.rate[2] && x.rate[2] == x.rate[3] && x.rate[3] == x.rate[4] {
			say("Dégâts %s", pct(x.rate[0]))
		} else {
			same := map[float64][]string{}
			var ks []float64
			for i, r := range x.rate {
				if r != 0 {
					if same[r] == nil {
						ks = append(ks, r)
					}
					same[r] = append(same[r], elements[i])
				}
			}
			for _, k := range ks {
				say("Dégâts %s %s", strings.Join(same[k], ", "), pct(k))
			}
		}
	}
	for i, k := range statKeys {
		if v := int8(b[o+spFields.stats+i]); k != "" && v != 0 {
			say("%s %+d", kindNames[k][0], v)
		}
	}
	for _, r := range []struct {
		at   int
		name string
	}{{16, "PV max"}, {20, "PC max"}, {24, "Endurance max"}, {820, "Dégâts à la posture"}, {200, "Dégâts à l'endurance d'un ennemi en garde"}, {224, "Runes gagnées"}, {500, "Endurance dépensée par tes attaques"}, {772, "Soin des fioles"}, {784, "Durée des sorts"}, {908, "Charge de l'art ultime"}, {912, "Temps de recharge de la compétence"}, {740, "Coût en PC des compétences d'arme"}, {744, "Coût en PC des sorts"}, {436, "Dégâts reçus par ton équilibre"}, {904, "Endurance perdue en bloquant"}} {
		if v := rate(r.at); v != 0 {
			say("%s %s", r.name, pct(v))
		}
	}
	cut := [5]float64{rate(28), rate(44), rate(48), rate(52), rate(464)}
	if cut[0] != 0 && cut[0] == cut[1] && cut[1] == cut[4] {
		say("Tous les dégâts reçus %s", pct(cut[0]))
	} else if cut[0] == 0 && cut[1] != 0 && cut[1] == cut[2] && cut[2] == cut[3] && cut[3] == cut[4] {
		say("Dégâts élémentaires reçus %s", pct(cut[1]))
	} else {
		for i, v := range cut {
			if v != 0 {
				say("Dégâts %s reçus %s", elements[i], pct(v))
			}
		}
	}
	var res []string
	for _, r := range []struct {
		at   int
		name string
	}{{508, "poison"}, {512, "putréfaction"}, {516, "saignement"}, {520, "mort subite"}, {524, "gelure"}, {840, "sommeil"}, {844, "folie"}} {
		if v := i32(b, o+r.at); v != 0 {
			res = append(res, fmt.Sprintf("%s %+d", r.name, v))
		}
	}
	if len(res) > 0 {
		say("Résistance : %s", strings.Join(res, ", "))
	}
	if v := b[o+934]; v > 0 && v < 5 {
		say("Compétence : %d utilisation de plus", v)
	}
	every := f(12)
	child := func(at int, lead string) {
		k := i32(b, o+at)
		if k <= 0 || k == id || depth > 1 {
			return
		}
		var c []string
		for _, s := range g.facts(tb, k, depth+1) {
			if at != 300 || !strings.HasPrefix(s, "Fait perdre") { // on a hit, a loss is the enemy's
				c = append(c, s)
			}
		}
		if len(c) > 0 {
			for i := range c {
				c[i] = small(c[i])
			}
			say("%s : %s", lead, strings.Join(c, ", "))
		}
	}
	for _, h := range []struct {
		at   int
		unit string
		ints bool
	}{{160, " PV", true}, {156, " % des PV max", false}, {168, " PC", true}, {164, " % des PC max", false}, {180, " d'endurance", true}, {176, " % de l'endurance max", false}} {
		v := f(h.at)
		if h.ints {
			v = float64(i32(b, o+h.at))
		}
		if v != 0 && v == v && math.Abs(v) < 5000 {
			t := healText(v, h.unit)
			t = strings.ToUpper(t[:1]) + t[1:]
			if depth == 0 && every > 0 {
				if every == 1 {
					t += " par seconde"
				} else {
					t += " toutes les " + num(every) + " s"
				}
			}
			say("%s", t)
		}
	}
	child(300, "Quand un coup touche")
	child(372, "Après plusieurs coups d'affilée")
	child(780, "Quand un ennemi meurt")
	child(296, "Quand la condition est remplie")
	return
}

type effTable struct {
	p      *param
	at     map[int32]int
	key    map[int32]int32 // passive id -> effect id
	relics map[int32]bool  // passives that relics can carry
}

func readEffTable(reg *regulation) (*effTable, error) {
	t := &effTable{at: map[int32]int{}, key: map[int32]int32{}, relics: map[int32]bool{}}
	var err error
	if t.p, err = reg.param("SpEffectParam"); err != nil {
		return nil, err
	}
	for i, id := range t.p.ids {
		t.at[id] = t.p.offs[i]
	}
	a, err := reg.param("AttachEffectParam")
	if err != nil {
		return nil, err
	}
	for i, id := range a.ids {
		t.key[id] = i32(a.b, a.offs[i]+12)
	}
	at, err := reg.param("AttachEffectTableParam")
	if err != nil {
		return nil, err
	}
	pool := map[int32][]int32{}
	for i, id := range at.ids {
		if o := at.offs[i]; le.Uint16(at.b[o+8:]) > 0 || int16(le.Uint16(at.b[o+10:])) > 0 { // can really be drawn
			pool[id] = append(pool[id], i32(at.b, o+4))
		}
	}
	r, err := reg.param("EquipParamAntique")
	if err != nil {
		return nil, err
	}
	for i := range r.ids {
		for _, k := range []int{16, 20, 24, 32, 36, 40} {
			for _, e := range pool[i32(r.b, r.offs[i]+k)] {
				t.relics[e] = true
			}
		}
	}
	return t, nil
}

type guideHero struct {
	Weapon, WeaponKind string
	kind               int
	Text               [3][2]string // skill, ultimate art, passive: name and the game's own words
	Stats              []int
	weapon             []attackRow
	skill, ult         []strike
}

type guide struct {
	now, base *effTable // Daybreak, and the game without it (nil if unreadable)
	atk       map[int32]attackRow
	heroes    []guideHero
	arts      []attackRow // every weapon skill
	share     map[int32][11]float64
}

// The heroes' own weapons, as sold to nobody: ids of EquipParamWeapon.
var heroWeaponRow = []int32{0, 3750000, 18750000, 41750000, 1750000, 23750000, 21750000, 33750000, 9750000, 5750000, 11750000}

func (a *app) openGuide() (g *guide, err error) {
	defer guard(&err)
	reg, err := openReg(a.raw)
	if err != nil {
		return nil, err
	}
	g = &guide{atk: map[int32]attackRow{}, share: map[int32][11]float64{}, heroes: make([]guideHero, 11)}
	if g.now, err = readEffTable(reg); err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(filepath.Join(a.gameDir, "regulation.bin")); err == nil {
		if raw, err := decryptReg(b); err == nil {
			if r, err := openReg(raw); err == nil {
				g.base, _ = readEffTable(r)
			}
		}
	}
	var tab [5]*param
	for i, n := range []string{"AtkParam_Pc", "BehaviorParam_PC", "EquipParamWeapon", "HeroParam", "HeroStatusParam"} {
		if tab[i], err = reg.param(n); err != nil {
			return nil, err
		}
	}
	for i, id := range tab[0].ids {
		x := readAttack(tab[0].b, tab[0].offs[i])
		g.atk[id] = x
		if (x.tags[111] || x.tags[112]) && !x.tags[122] && !x.tags[123] && x.hurts() {
			g.arts = append(g.arts, x)
		}
	}
	npc, err := reg.param("AtkParam_Npc")
	if err != nil {
		return nil, err
	}
	for i, id := range npc.ids {
		if id >= 10000 && id < 11000 {
			g.atk[beast+id] = readAttack(npc.b, npc.offs[i])
		}
	}
	text := map[int]string{}
	msg, err := a.d.modFile("msg/engus/menu_dlc01.msgbnd.dcx")
	if err != nil {
		return nil, err
	}
	es, err := bnd4(msg)
	if err != nil {
		return nil, err
	}
	for _, e := range es {
		if n := strings.TrimSuffix(strings.TrimSuffix(e.name, ".fmg"), "_dlc01"); n == "CL_MenuText" {
			m, err := readFMG(e.data)
			if err != nil {
				return nil, err
			}
			for k, v := range m {
				if v != "" {
					text[k] = oneLine(v)
				}
			}
		}
	}
	set := map[int32][]int32{} // weapon move set -> attack rows
	for i, id := range tab[1].ids {
		if o := tab[1].offs[i]; tab[1].b[o+9] == 0 && id >= 100000000 {
			set[(id-100000000)/1000] = append(set[(id-100000000)/1000], i32(tab[1].b, o+12))
		}
	}
	for i, id := range tab[2].ids {
		for h, w := range heroWeaponRow {
			if h > 0 && w == id {
				x, o := &g.heroes[h], tab[2].offs[i]
				x.kind = int(le.Uint16(tab[2].b[o+422:]))
				v := i32(tab[2].b, o+4)
				rows := set[v]
				if v%100 != 0 { // a personal move set only lists what differs from its weapon type
					rows = append(rows, set[v/100*100]...)
				}
				for _, r := range rows {
					if a, ok := g.atk[r]; ok && a.hurts() && !a.tags[101] && !a.tags[111] && !a.tags[112] {
						x.weapon = append(x.weapon, a)
					}
				}
			}
		}
	}
	// Ironeye shoots: his arrows are attacks of their own.
	if a, ok := g.atk[20005000]; ok {
		g.heroes[3].weapon = []attackRow{a}
	}
	for i := range tab[3].ids {
		b, o := tab[3].b, tab[3].offs[i]
		h := int(i32(b, o+8))
		if h < 1 || h > 10 {
			continue
		}
		x := &g.heroes[h]
		for k, at := range [][2]int{{28, 140}, {40, 144}, {124, 148}} {
			x.Text[k] = [2]string{text[int(i32(b, o+at[0]))], text[int(i32(b, o+at[1]))]}
		}
		for j, id := range tab[4].ids { // the last row is the highest level
			if row := i32(b, o+108); id >= row && id < row+100 {
				p := tab[4].offs[j]
				x.Stats = []int{int(le.Uint16(tab[4].b[p+4:]))}
				for k := 6; k < 14; k++ {
					x.Stats = append(x.Stats, int(tab[4].b[p+k]))
				}
			}
		}
		x.skill, x.ult = moves[h].skill, moves[h].ult
		for _, l := range [][]strike{x.skill, x.ult} {
			for _, s := range l {
				for _, r := range s.ids {
					if _, ok := g.atk[r]; !ok {
						return nil, errors.New("les attaques de cette version de Daybreak ont changé : le guide doit être adapté")
					}
				}
			}
		}
	}
	return g, nil
}

type cell struct {
	V    string      `json:"v"` // oui, partie, arme, non, inconnu
	List [][2]string `json:"list,omitempty"`
	Note string      `json:"note,omitempty"`
}

func (g *guide) moveCell(x boost, l []strike, none string) cell {
	if len(l) == 0 {
		if strings.HasPrefix(none, "Aucun dégât") {
			return cell{V: "aucun", Note: none}
		}
		return cell{V: "inconnu", Note: none}
	}
	c := cell{}
	n := map[string]int{}
	for _, s := range l {
		v := ""
		switch {
		case x.crit:
			v = "non"
			if s.Label == critGroup {
				v = "oui"
			}
		case x.weapon > 1:
			v = "inconnu"
		default:
			for _, id := range s.ids {
				w := x.on(g.atk[id])
				if v == "" {
					v = w
				} else if v != w {
					v = "partie"
				}
			}
		}
		n[v]++
		c.List = append(c.List, [2]string{s.Label, v})
	}
	for _, v := range []string{"oui", "arme", "non", "inconnu"} {
		if n[v] == len(l) {
			c.V = v
		}
	}
	if c.V == "" {
		c.V = "partie"
	}
	if c.V == "inconnu" && x.weapon > 1 {
		c.Note = "Les fichiers ne disent pas quel type d'arme compte ici. À tester en jeu."
	}
	return c
}

func (g *guide) weaponCell(x boost, h *guideHero) cell {
	if x.weapon > 1 {
		if x.weapon == h.kind {
			return cell{V: "oui", Note: "C'est le type de son arme de départ."}
		}
		return cell{V: "non", Note: "Son arme de départ est d'un autre type."}
	}
	if x.crit {
		return cell{V: "partie", Note: "Seulement les coups critiques."}
	}
	n := map[string]int{}
	for _, a := range h.weapon {
		n[x.on(a)]++
	}
	switch {
	case len(h.weapon) == 0:
		return cell{V: "inconnu"}
	case n["non"] == len(h.weapon):
		return cell{V: "non"}
	case n["non"] > 0:
		return cell{V: "partie", Note: "Seulement : " + tagList(x.tags) + "."}
	case n["arme"] > 0:
		return cell{V: "arme"}
	}
	return cell{V: "oui"}
}

// artCell looks at every weapon skill of the game at once.
func (g *guide) artCell(x boost) cell {
	if x.weapon > 1 {
		return cell{V: "inconnu", Note: "Les fichiers ne disent pas si ce passif suit la compétence d'arme. À tester en jeu."}
	}
	if x.crit {
		return cell{V: "non"}
	}
	n := map[string]int{}
	for _, a := range g.arts {
		n[x.on(a)]++
	}
	all := len(g.arts)
	switch {
	case all == 0:
		return cell{V: "inconnu"}
	case n["non"] == all:
		return cell{V: "non"}
	case n["oui"] == all:
		return cell{V: "oui"}
	case len(x.tags) == 0:
		return cell{V: "arme", Note: "Selon la compétence et les types de dégâts de ton arme."}
	}
	return cell{V: "partie", Note: "Seulement les compétences qui sont aussi : " + tagList(x.tags) + "."}
}

func tagList(ts []uint8) string {
	var l []string
	for _, t := range ts {
		n := tagNames[t]
		if n == "" {
			n = fmt.Sprintf("étiquette %d", t)
		}
		dup := false
		for _, x := range l {
			dup = dup || x == n
		}
		if !dup {
			l = append(l, n)
		}
	}
	return strings.Join(l, ", ")
}

type guideEffect struct {
	Name  string   `json:"name"`
	Info  string   `json:"info,omitempty"`
	Group string   `json:"group"` // perso, degats, autre, malus
	Facts []string `json:"facts"`
	Only  string   `json:"only,omitempty"`
	Other []string `json:"other,omitempty"` // other strengths under the same name
	Stack string   `json:"stack"`
	From  string   `json:"from"` // same, new, changed
	Base  []string `json:"base,omitempty"`
	Own   int      `json:"own"`
	Cells []cell   `json:"cells,omitempty"`
	IDs   []int32  `json:"-"`
	sort  string
}

// reach compares how much of a character's own attacks a damage passive touches with the average character.
// 1: as useful as for anybody. 0: touches nothing. It only uses the tags, never an opinion.
func (g *guide) reach(key int32, hero int) float64 {
	if v, ok := g.share[key]; ok {
		return v[hero]
	}
	var v [11]float64
	defer func() { g.share[key] = v }()
	for h := range v {
		v[h] = 1
	}
	o, ok := g.now.at[key]
	if !ok {
		return 1
	}
	x := readBoost(g.now.p.b, o)
	if !x.any() || x.spell || x.crit || x.weapon > 1 {
		return 1
	}
	part := func(rows []attackRow) float64 {
		n := 0.0
		for _, a := range rows {
			switch x.on(a) {
			case "oui":
				n++
			case "arme", "inconnu":
				n += .3
			}
		}
		return n / float64(len(rows))
	}
	rows := func(l []strike) (r []attackRow) {
		for _, s := range l {
			for _, id := range s.ids {
				if a := g.atk[id]; a.hurts() {
					r = append(r, a)
				}
			}
		}
		return
	}
	var got [11]float64
	sum := 0.0
	for h := 1; h <= 10; h++ {
		n, w := 0.0, 0.0
		for i, l := range [][]attackRow{g.heroes[h].weapon, rows(g.heroes[h].skill), rows(g.heroes[h].ult)} {
			if len(l) > 0 {
				k := []float64{.6, .25, .15}[i]
				n, w = n+k*part(l), w+k
			}
		}
		if w > 0 {
			got[h] = n / w
		}
		sum += got[h] / 10
	}
	if sum <= 0 { // weapon skills, thrown items: the same for everybody
		return 1
	}
	for h := 1; h <= 10; h++ {
		v[h] = min(got[h]/sum, 1.5)
		for _, t := range x.tags { // weapon skills belong to the weapon, whoever holds it
			if t == 111 || t == 112 {
				v[h] = max(v[h], 1)
			}
		}
	}
	return v[hero]
}

type passiveSheet struct {
	Hero   int          `json:"hero"`
	Name   string       `json:"heroName"`
	Skill  string       `json:"skill"`
	Ult    string       `json:"ult"`
	Effect *guideEffect `json:"effect"`
	Relics []relicView  `json:"relics"`
	Save   bool         `json:"save"`
}

// sheet is everything known about one passive for one character, with the player's relics that carry it.
func (g *guide) sheet(bk *relicBook, hero int, name string, ch *character) *passiveSheet {
	s := &passiveSheet{Hero: hero, Name: heroNames[hero], Skill: g.heroes[hero].Text[0][0], Ult: g.heroes[hero].Text[1][0], Save: ch != nil}
	who := hero
	if m := reHero.FindStringSubmatch(name); m != nil { // somebody else's passive is explained for its owner
		for i, h := range heroNames {
			if h == m[1] {
				who = i
			}
		}
	}
	if who != hero {
		s = &passiveSheet{Hero: who, Name: heroNames[who], Skill: g.heroes[who].Text[0][0], Ult: g.heroes[who].Text[1][0], Save: ch != nil}
	}
	for _, e := range g.list(bk, who, ch) {
		if e.Name == name {
			s.Effect = &e
			break
		}
	}
	if s.Effect == nil || ch == nil {
		return s
	}
	c := newChooser(bk, wish{Hero: int32(hero), Lord: -1}.clean(), nil)
	for i, r := range ch.Relics {
		for _, e := range r.Eff {
			if x := bk.effects[e]; x != nil && x.Name == name && len(s.Relics) < 40 {
				s.Relics = append(s.Relics, c.relicView(ch.Relics, i))
				break
			}
		}
	}
	return s
}

func same(a, b []string) bool { return strings.Join(a, "|") == strings.Join(b, "|") }

var reTier = regexp.MustCompile(` \+(\d)$`)

func (g *guide) list(bk *relicBook, hero int, ch *character) (out []guideEffect) {
	h := &g.heroes[hero]
	own := map[int32]int{}
	if ch != nil {
		for _, r := range ch.Relics {
			for _, e := range r.Eff {
				own[e]++
			}
		}
	}
	// The same name can have several strengths: the one shown is the one the player owns, else the first.
	byName := map[string][]int32{}
	pool := map[int32]bool{}
	for id := range g.now.relics {
		pool[id] = true
	}
	for id := range own {
		pool[id] = true
	}
	for id := range pool {
		if e := bk.effects[id]; e != nil && (e.Hero == 0 || int(e.Hero) == hero) {
			byName[e.Name] = append(byName[e.Name], id)
		}
	}
	for name, ids := range byName {
		sort.Slice(ids, func(a, b int) bool {
			if own[ids[a]] != own[ids[b]] {
				return own[ids[a]] > own[ids[b]]
			}
			return ids[a] < ids[b]
		})
		id := ids[0]
		e, key, total := bk.effects[id], g.now.key[id], 0
		x := guideEffect{Name: name, Info: e.Info, Facts: g.facts(g.now, key, 0), From: "same"}
		for _, i := range ids {
			total += own[i]
			f := g.facts(g.now, g.now.key[i], 0)
			seen := len(f) == 0 || same(f, x.Facts)
			for _, o := range x.Other {
				seen = seen || o == strings.Join(f, ". ")
			}
			if !seen {
				x.Other = append(x.Other, strings.Join(f, ". "))
			}
			if x.Info == "" || x.Info == name {
				x.Info = bk.effects[i].Info
			}
		}
		if x.Own = total; x.Info == name {
			x.Info = ""
		}
		if g.base != nil {
			if k, ok := g.base.key[id]; !ok {
				x.From = "new"
			} else if f := g.facts(g.base, k, 0); !same(f, x.Facts) {
				x.From, x.Base = "changed", f
			}
		} else {
			x.From = ""
		}
		x.Stack = "Les fichiers ne disent pas clairement si deux exemplaires se cumulent"
		if o, ok := g.now.at[key]; ok && e.Only == "" {
			switch le.Uint16(g.now.p.b[o+spFields.cat:]) {
			case 10:
				x.Stack = "Deux exemplaires se cumulent"
			case 20:
				x.Stack = "Deux exemplaires ne se cumulent pas"
			}
		}
		var b boost
		if o, ok := g.now.at[key]; ok {
			b = readBoost(g.now.p.b, o)
		}
		if len(b.tags) > 0 {
			x.Only = "Concerne seulement : " + tagList(b.tags) + "."
		}
		if b.spell {
			x.Only = "Concerne seulement les sorts."
		}
		x.Group = "autre"
		if strings.Contains(name, "Randomly") { // a draw between several values: one number would mislead
			x.Facts, b = nil, boost{}
		}
		if b.any() && !b.spell {
			x.Group = "degats"
			x.Cells = []cell{g.weaponCell(b, h), g.artCell(b), g.moveCell(b, h.skill, noStrike(hero, 0)), g.moveCell(b, h.ult, noStrike(hero, 1))}
			if u := &x.Cells[3]; hero == 8 && u.V != "non" && u.Note == "" {
				u.Note = "La bête est un personnage à part dans les fichiers. Ses attaques portent les bonnes étiquettes, mais rien n'y confirme que tous tes passifs la suivent."
			}
		}
		if e.Hero != 0 {
			x.Group = "perso"
		}
		if e.Bad {
			x.Group = "malus"
		}
		if m := reTier.FindStringSubmatch(e.Name); m != nil {
			x.sort = e.Name[:len(e.Name)-3] + " " + m[1]
		} else {
			x.sort = e.Name + " 0"
		}
		out = append(out, x)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].sort < out[b].sort })
	return
}

// Why a skill or an art has no attack to look at.
func noStrike(hero, k int) string {
	switch {
	case hero == 4 || hero == 9 && k == 1:
		return "Aucun dégât à elle dans les fichiers : l'attaque liée à cette action vaut zéro."
	case hero == 6 && k == 0:
		return "Les attaques des esprits invoqués ne sont pas couvertes par ce guide."
	}
	return "Aucune attaque identifiée dans les fichiers."
}

func (a *app) withGuide() (*guide, error) {
	if a.guide == nil {
		g, err := a.openGuide()
		if err != nil {
			return nil, err
		}
		a.guide = g
	}
	return a.guide, nil
}

func (a *app) guideRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/guide/{hero}", func(w http.ResponseWriter, r *http.Request) {
		hero := 0
		fmt.Sscan(r.PathValue("hero"), &hero)
		a.mu.Lock()
		defer a.mu.Unlock()
		if hero < 1 || hero > 10 || a.d == nil || a.fatal != "" {
			fail(w, errors.New("Daybreak n'est pas chargé"))
			return
		}
		if a.book == nil && a.bookErr == nil {
			a.book, a.bookErr = a.openBook()
		}
		if a.bookErr != nil {
			fail(w, a.bookErr)
			return
		}
		g, err := a.withGuide()
		if err != nil {
			fail(w, err)
			return
		}
		var ch *character
		if a.ready() == nil {
			ch = a.character(a.buildFile().Slot)
		}
		if n := r.URL.Query().Get("passif"); n != "" {
			s := g.sheet(a.book, hero, n, ch)
			if s.Effect == nil {
				fail(w, errors.New("ce passif n'est pas dans le guide"))
				return
			}
			reply(w, s)
			return
		}
		h := a.guide.heroes[hero]
		kind := ""
		for _, x := range a.book.weapons {
			if x.ID == h.kind {
				kind = x.Name
			}
		}
		reply(w, map[string]any{"hero": hero, "heroes": heroNames, "text": h.Text, "stats": h.Stats, "weapon": kind, "effects": a.guide.list(a.book, hero, ch), "save": ch != nil, "base": a.guide.base != nil})
	})
}
