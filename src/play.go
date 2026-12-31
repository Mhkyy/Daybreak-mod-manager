package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// A short guide to play a build: what it is about, which weapons feed it, how to trigger its passives,
// against whom it works. Every line comes from a passive of the build or from the game's tables.

type arm struct {
	Name string
	Type int
	Does map[string]bool // ailments it builds up by itself
}

var armAilments = map[string]int{"poison": 204, "rot": 208, "bleed": 212, "frost": 424, "sleep": 824, "madness": 828}

// openArms lists the weapons an expedition can give (EquipParamCustomWeapon) that cause an ailment.
func (a *app) openArms() (l []arm, err error) {
	defer guard(&err)
	reg, err := openReg(a.raw)
	if err != nil {
		return nil, err
	}
	var tab [3]*param
	for i, n := range []string{"EquipParamWeapon", "EquipParamCustomWeapon", "SpEffectParam"} {
		if tab[i], err = reg.param(n); err != nil {
			return nil, err
		}
	}
	given, at := map[int32]bool{}, map[int32]int{}
	for i := range tab[1].ids {
		given[i32(tab[1].b, tab[1].offs[i]+4)] = true
	}
	for i, id := range tab[2].ids {
		at[id] = tab[2].offs[i]
	}
	b, err := a.d.modFile("msg/engus/item_dlc01.msgbnd.dcx")
	if err != nil {
		return nil, err
	}
	es, err := bnd4(b)
	if err != nil {
		return nil, err
	}
	name := map[int]string{}
	for _, e := range es {
		if strings.HasPrefix(e.name, "WeaponName") {
			m, err := readFMG(e.data)
			if err != nil {
				return nil, err
			}
			for k, v := range m {
				if v != "" {
					name[k] = oneLine(v)
				}
			}
		}
	}
	seen := map[string]bool{}
	for i, id := range tab[0].ids {
		n, o := name[int(id)], tab[0].offs[i]
		if n == "" || !given[id] || seen[n] {
			continue
		}
		x := arm{n, int(le.Uint16(tab[0].b[o+422:])), map[string]bool{}}
		for q := 68; q <= 76; q += 4 {
			if s, ok := at[i32(tab[0].b, o+q)]; ok {
				for k, f := range armAilments {
					if i32(tab[2].b, s+f) > 0 {
						x.Does[k] = true
					}
				}
			}
		}
		if len(x.Does) > 0 {
			seen[n] = true
			l = append(l, x)
		}
	}
	sort.Slice(l, func(a, b int) bool { return l[a].Name < l[b].Name })
	return l, nil
}

type playTip struct {
	Text string   `json:"text"`
	From []string `json:"from"`
	pts  float64
}

type playArms struct {
	Text string   `json:"text"`
	Mine []string `json:"mine"` // of the build's own weapon type
	More []string `json:"more"`
}

type playView struct {
	Short string     `json:"short"`
	Arms  []playArms `json:"arms"`
	Tips  []playTip  `json:"tips"`
	Route []playTip  `json:"route"`
	Watch []playTip  `json:"watch"`
	Good  []string   `json:"good"`
	Bad   []string   `json:"bad"`
	About string     `json:"about"` // what good and bad are based on
}

// A line for a passive recognised by its name, then by what it helps.
type tipRule struct {
	name string // regular expression, or empty
	kind string
	text string // %s: the figure of the game, when there is one
	to   int    // 0 how to play, 1 where to go
}

var tipRules = []tipRule{
	{"each evergaol|Evergaol", "", "Fais les prisons (Evergaol) : ton bonus monte à chacune.", 1},
	{"each Night Invader|Night Invader", "", "Bats les envahisseurs de la nuit : ton bonus monte à chacun.", 1},
	{"objectives felled|objectives", "", "Enchaîne les boss et les objectifs de la carte : ton attaque monte à chacun.", 1},
	{"Great Church or Blacksmith", "", "Passe par les grandes églises et les villages de forgerons : leurs grands ennemis te rendent plus solide.", 1},
	{"Fort or Ruin", "", "Passe par les forts et les ruines : leurs grands ennemis te donnent de l'endurance.", 1},
	{"Great Encampment or Marsh", "", "Passe par les grands camps et les marais : leurs grands ennemis montent ton Arcane.", 1},
	{"Sorcerer's Rise", "", "Ouvre les tours de sorcier et les temples : tu y gagnes PC, runes et découverte d'objets.", 1},
	{"Totem Stela", "", "Bats-toi près des stèles (Totem Stela) quand il y en a : ton bonus n'existe que là.", 1},
	{"at Low HP|when HP is low", "", "Ce bonus ne marche qu'à PV bas : ne te soigne pas tout de suite si la situation est sûre.", 0},
	{"at Full HP", "", "Reste à PV pleins : dès que tu perds de la vie, le bonus s'arrête.", 0},
	{"Dash Attack", "", "Ouvre tes combats par une attaque en course.", 0},
	{"Rolling Attack", "", "Attaque juste après une roulade.", 0},
	{"Defeating Enemies Restores|Defeating enemies restores", "", "Finis les petits ennemis pendant les boss : chaque mort te rend de la ressource.", 0},
	{"Two Armaments", "", "Tiens une arme dans chaque main (même type des deux côtés).", 0},
	{"Casting Spells", "", "Tu encaisses mieux pendant l'incantation : tu peux lancer un sort sous la pression.", 0},
	{"Post-Damage|Taking attacks|Damage is Taken|Taking Damage", "", "Riposte tout de suite après un coup reçu : c'est là que ton bonus joue.", 0},
	{"Follows Charge|Landing Charge", "", "Charge tes attaques lourdes : l'effet part quand elles touchent.", 0},
	{"", "three", "Garde trois armes du même type sur toi, même sans t'en servir%s.", 0},
	{"", "guardc", "Bloque un coup puis contre-attaque aussitôt%s.", 0},
	{"", "guard", "Bloque au lieu d'esquiver quand le coup est lisible : ta garde te rapporte.", 0},
	{"", "stance", "Casse la posture avec des coups chargés et sautés%s, puis place le coup critique.", 0},
	{"", "crit", "Cherche les coups critiques, dans le dos ou sur un ennemi à genoux%s.", 0},
	{"", "charge", "Charge tes attaques lourdes dès que l'ennemi te laisse le temps%s.", 0},
	{"", "jump", "Attaque en sautant%s.", 0},
	{"", "finish", "Va au bout de tes enchaînements : le dernier coup est renforcé%s.", 0},
	{"", "first", "Frappe une fois puis recule : c'est le premier coup d'un enchaînement qui est renforcé%s.", 0},
	{"", "succ", "Enchaîne les coups sans t'arrêter : les attaques successives déclenchent ton effet.", 0},
	{"", "twohand", "Tiens ton arme à deux mains%s.", 0},
	{"", "skill", "Utilise souvent la compétence de ton arme%s.", 0},
	{"", "sorc", "Lance des sorcelleries%s : il te faut un bâton.", 0},
	{"", "inc", "Lance des incantations%s : il te faut un sceau.", 0},
	{"", "spell", "Joue tes sorts%s.", 0},
	{"", "ranged", "Joue à distance : arcs et arbalètes sont renforcés%s.", 0},
	{"", "throw", "Ramasse et lance des objets : pots, couteaux, pierres%s.", 0},
	{"", "roar", "Utilise les rugissements et les souffles%s.", 0},
	{"", "grease", "Mets une graisse sur ton arme avant un boss : elle dure plus longtemps ou te renforce.", 0},
	{"", "swap", "Change d'arme pendant le combat : le changement déclenche ton bonus.", 0},
	{"", "regain", "Riposte juste après avoir été touché pour récupérer des PV.", 0},
	{"", "hithp", "Reste au contact : tes coups te rendent des PV.", 0},
	{"", "hitst", "Attaque pour récupérer de l'endurance au lieu de reculer.", 0},
	{"", "hitfp", "Alterne coups normaux et compétences : frapper te rend des PC.", 0},
	{"", "ultx", "Ton art ultime se charge en combattant : utilise-le dès qu'il est prêt.", 0},
	{"", "ult", "Ton art ultime revient plus vite%s : ne le garde pas pour la fin.", 0},
	{"", "cool", "Ta compétence de personnage revient plus vite%s : utilise-la dès qu'elle est prête.", 0},
	{"", "hskill", "Ta compétence de personnage est améliorée : elle doit servir à chaque combat.", 0},
	{"", "hult", "Ton art ultime est amélioré : place-le quand le boss est immobile.", 0},
	{"", "hpass", "La capacité de ton personnage est améliorée : cherche à la déclencher.", 0},
	{"", "team", "Reste près de ton allié : une partie de tes effets est pour lui.", 0},
	{"", "aggro", "Tu attires les ennemis : garde-les tournés vers toi pendant que ton allié frappe.", 0},
}

var tipNames = func() (l []*regexp.Regexp) {
	for _, r := range tipRules {
		if r.name == "" {
			l = append(l, nil)
		} else {
			l = append(l, regexp.MustCompile(r.name))
		}
	}
	return
}()

var ailmentNames = map[string][3]string{ // the state, the verb, the enemy
	"poison": {"poison", "empoisonne", "empoisonné"}, "rot": {"putréfaction", "putréfie", "putréfié"}, "frost": {"gelure", "gèle", "gelé"},
	"bleed": {"saignement", "fais saigner", ""}, "sleep": {"sommeil", "endors", "endormi"}, "madness": {"folie", "rends fou", ""}}

var ailmentOrder = []string{"poison", "rot", "bleed", "frost", "sleep", "madness"} // as in ailmentKinds

var playThemes = []struct{ name, kinds string }{
	{"dégâts", "all melee phys weapon three first finish succ ramp react str dex"}, {"critiques et posture", "crit stance"}, {"garde", "guard guardc"},
	{"attaques chargées et sautées", "charge jump twohand"}, {"magie", "int magic sorc spell"}, {"foi", "fai holy inc"},
	{"compétences", "skill cool hskill hatk hpass ult ultx hult"}, {"survie", "vig hp def defaff defone defall lowhp poise regen flask hithp regain hheal resist"}, {"soutien", "team aggro"}}

func (c *chooser) play(all []*scored, arms []arm, lords [][]form) (v playView) {
	v.Arms, v.Tips, v.Route, v.Watch, v.Good, v.Bad = []playArms{}, []playTip{}, []playTip{}, []playTip{}, []string{}, []string{}
	places, uses := map[string]float64{}, map[string]float64{} // ailments caused, ailments that must be there
	from := map[string][]string{}
	rate := map[string]float64{} // figures multiply
	theme := map[string]float64{}
	types := map[int]bool{}
	tips := map[int]*playTip{}
	add := func(l []string, s string) []string {
		for _, x := range l {
			if x == s {
				return l
			}
		}
		return append(l, s)
	}
	live := func(i int) bool { return all[i].why == "" && !c.dead(all, i) }
	for i, e := range all {
		if !live(i) || e.Bad {
			continue
		}
		near := strings.Contains(e.Name, "in Vicinity")
		if e.Weapon > 0 && !strings.Contains(e.Name, "Discover") {
			types[e.Weapon] = true
		}
		named := -1
		for k, re := range tipNames {
			if re != nil && re.MatchString(e.Name) {
				named = k
				break
			}
		}
		if named >= 0 {
			if tips[named] == nil {
				tips[named] = &playTip{Text: tipRules[named].text}
			}
			tips[named].From, tips[named].pts = add(tips[named].From, e.Name), tips[named].pts+e.pts
		}
		for _, g := range e.Gains {
			if g.v <= 0 {
				continue
			}
			w := g.v * c.w[g.kind]
			for _, t := range playThemes {
				if strings.Contains(" "+t.kinds+" ", " "+g.kind+" ") {
					theme[t.name] += w
				}
			}
			if _, ok := ailmentNames[g.kind]; ok {
				if near {
					uses[g.kind]++
				} else {
					places[g.kind]++
				}
				from[g.kind] = add(from[g.kind], e.Name)
			}
			if k := strings.TrimPrefix(g.kind, "vs"); k != g.kind {
				uses[k]++
				from[g.kind] = add(from[g.kind], e.Name)
			}
			if !g.est && kindNames[g.kind][1] == "%" {
				rate[g.kind] = ((1+rate[g.kind]/100)*(1+g.v/100) - 1) * 100
			}
			for k, r := range tipRules {
				if r.kind == g.kind && (named < 0 || r.kind == "three") {
					if tips[k] == nil {
						tips[k] = &playTip{}
					}
					tips[k].From, tips[k].pts = add(tips[k].From, e.Name), tips[k].pts+max(w, .1)
				}
			}
		}
	}
	pct := func(k string) string {
		if rate[k] > 0 {
			return " (+" + num(round1(rate[k])) + " %)"
		}
		return ""
	}
	typeName := func(id int) string {
		for _, w := range c.bk.weapons {
			if w.ID == id {
				return w.Name
			}
		}
		return ""
	}
	// ---- ailments: who causes it, and what it brings
	var main []string
	for _, k := range ailmentOrder {
		n := ailmentNames[k]
		if places[k] == 0 && uses[k] == 0 {
			continue
		}
		main = append(main, n[0])
		w := playArms{Mine: []string{}, More: []string{}}
		if len(types) == 0 {
			types[c.q.Weapon] = true
		}
		for _, x := range arms {
			if !x.Does[k] {
				continue
			}
			if types[x.Type] {
				w.Mine = append(w.Mine, x.Name)
			} else if !regexp.MustCompile(`^(Poison|Cold|Blood|Bloody|Fire|Lightning|Magic|Sacred|Holy|Frost|Chilling) `).MatchString(x.Name) {
				w.More = append(w.More, x.Name)
			}
		}
		w.Mine, w.More = w.Mine[:min(len(w.Mine), 8)], w.More[:min(len(w.More), 8)]
		t := playTip{From: append(append([]string{}, from[k]...), from["vs"+k]...), pts: 1000}
		switch {
		case places[k] == 0:
			w.Text = "Cherche une arme qui pose l'effet « " + n[0] + " » : aucune relique de ce build ne le pose, et tes bonus en dépendent."
			t.Text = "Pose d'abord l'effet « " + n[0] + " » avec ton arme ou un objet, puis frappe"
		case uses[k] > 0:
			w.Text = "Une arme qui pose l'effet « " + n[0] + " » remplira la jauge bien plus vite que tes reliques seules."
			t.Text = "Pose l'effet « " + n[0] + " », puis frappe"
		default:
			w.Text = "Une arme qui pose l'effet « " + n[0] + " » s'ajoute à tes reliques."
			t.Text = "Reste au contact pour remplir la jauge : l'effet « " + n[0] + " » fait une bonne partie de tes dégâts"
		}
		if r := rate["vs"+k]; r > 0 && n[2] != "" {
			t.Text += " : tu fais +" + num(round1(r)) + " % de dégâts sur un ennemi " + n[2]
		}
		t.Text += "."
		v.Tips = append(v.Tips, t)
		v.Arms = append(v.Arms, w)
	}
	// ---- weapon types
	var ts []string
	for id := range types {
		if n := typeName(id); n != "" && (rate["weapon"] > 0 || rate["three"] > 0) {
			ts = append(ts, n)
		}
	}
	sort.Strings(ts)
	if len(ts) > 0 && rate["weapon"] > 0 {
		v.Arms = append(v.Arms, playArms{Text: "Reste sur ce type d'arme : " + strings.Join(ts, ", ") + pct("weapon") + ".", Mine: []string{}, More: []string{}})
	}
	for i, k := range []string{"magic", "fire", "lightning", "holy"} {
		if rate[k] >= 4 {
			v.Arms = append(v.Arms, playArms{Text: "Préfère les armes " + []string{"magiques", "de feu", "de foudre", "sacrées"}[i] + " : leurs dégâts sont renforcés" + pct(k) + ".", Mine: []string{}, More: []string{}})
		}
	}
	// ---- the other passives
	for k, t := range tips {
		r := tipRules[k]
		t.Text = r.text
		if strings.Contains(t.Text, "%s") {
			t.Text = strings.Replace(t.Text, "%s", pct(r.kind), 1)
		}
		if r.to == 1 {
			v.Route = append(v.Route, *t)
		} else {
			v.Tips = append(v.Tips, *t)
		}
	}
	order := func(l []playTip) {
		sort.Slice(l, func(a, b int) bool {
			if l[a].pts != l[b].pts {
				return l[a].pts > l[b].pts
			}
			return l[a].Text < l[b].Text
		})
	}
	order(v.Tips)
	order(v.Route)
	v.Tips = v.Tips[:min(len(v.Tips), 8)]
	for i, e := range all {
		if e.Bad && live(i) {
			if k, note := c.offsetNote(all, e); k < 2 {
				t := c.g.cost(e.effect)
				if note != "" {
					t += ". " + note
				}
				v.Watch = append(v.Watch, playTip{Text: t, From: []string{e.Name}})
			}
		}
	}
	// ---- in one sentence
	type part struct {
		n string
		v float64
	}
	var ps []part
	for n, x := range theme {
		if x >= 2 {
			ps = append(ps, part{n, x})
		}
	}
	sort.Slice(ps, func(a, b int) bool {
		if ps[a].v != ps[b].v {
			return ps[a].v > ps[b].v
		}
		return ps[a].n < ps[b].n
	})
	for i := 0; i < len(ps) && len(main) < 3; i++ {
		main = append(main, ps[i].n)
	}
	if len(main) == 0 {
		v.Short = "Ces reliques n'ont pas de direction commune."
	} else {
		v.Short = "Build " + strings.Join(main, ", ") + "."
	}
	// ---- against whom
	verdict := func(score func(f form) int) {
		for _, fs := range lords {
			best, worst := -9, 9
			for _, f := range fs {
				s := score(f)
				best, worst = max(best, s), min(worst, s)
			}
			n := strings.SplitN(fs[0].Name, " phase", 2)[0]
			if best > 0 {
				v.Good = append(v.Good, n)
			} else if best < 0 && worst < 0 {
				v.Bad = append(v.Bad, n)
			}
		}
	}
	for i, k := range ailmentOrder {
		if (places[k] > 0 || uses[k] > 0) && v.About == "" {
			v.About = "leur sensibilité à l'effet « " + ailmentNames[k][0] + " »"
			verdict(func(f form) int {
				switch {
				case f.Fill[i] >= 999:
					return -1
				case f.Best == i || f.Fill[i] < 200:
					return 1
				}
				return 0
			})
		}
	}
	for i, k := range []string{"magic", "fire", "lightning", "holy"} {
		if v.About == "" && (rate[k] >= 8 || hasKind(all, "im"+k)) {
			v.About = "leur résistance aux dégâts " + []string{"magiques", "de feu", "de foudre", "sacrés"}[i]
			verdict(func(f form) int {
				switch h := f.Hurt[4+i]; {
				case h >= 10:
					return 1
				case h <= -10:
					return -1
				}
				return 0
			})
		}
	}
	return
}

func hasKind(all []*scored, k string) bool {
	for _, e := range all {
		for _, g := range e.Gains {
			if g.kind == k && e.why == "" {
				return true
			}
		}
	}
	return false
}

// ---- Deep of Night ---------------------------------------------------------------

type depthView struct {
	Rating  string    `json:"rating"`
	Lose    string    `json:"lose"`
	HP      []float64 `json:"hp"`  // night boss, great enemy, common enemy: times the normal expedition
	Dmg     []float64 `json:"dmg"` // same
	Poise   float64   `json:"poise"`
	Red     [4]int    `json:"red"` // reinforced: map and basement bosses, evergaols, castle, camps
	Cursed  [2]int    `json:"cursed"`
	Hidden  [2]int    `json:"hidden"` // no map, unknown Nightlord
	Two     int       `json:"two"`    // chance of two cataclysms
	Murk    float64   `json:"murk"`
	Everday int       `json:"dark"`
}

var depthRating = []string{"0 à 999", "1000 à 1999", "2000 à 3999", "4000 à 5999", "6000 et plus"} // the game's own tutorial

func (a *app) deepNight() (out []depthView, err error) {
	defer guard(&err)
	reg, err := openReg(a.raw)
	if err != nil {
		return nil, err
	}
	t := map[string]*param{}
	for _, n := range []string{"ChaosMatchingRankControlParam", "ChaosMatchingCorrectParam", "ChaosMatchingMutationCategoryParam", "SessionRewardByModeRankParam", "SpEffectParam"} {
		if t[n], err = reg.param(n); err != nil {
			return nil, err
		}
	}
	row := func(n string, id int32) int {
		for i, x := range t[n].ids {
			if x == id {
				return t[n].offs[i]
			}
		}
		panic(fmt.Errorf("%s %d absent", n, id))
	}
	ini := ""
	if b, err := os.ReadFile(filepath.Join(a.d.root, "tools", "ChanceSetter.ini")); err == nil {
		ini = string(b)
	}
	rc, sp, mc := t["ChaosMatchingRankControlParam"], t["SpEffectParam"], t["ChaosMatchingMutationCategoryParam"]
	for d := 0; d < 5; d++ {
		v := depthView{Rating: depthRating[d], Lose: []string{"", "200 au jour 1, 100 au jour 2, 0 contre le Seigneur", "400 au jour 1, 300 au jour 2, 200 contre le Seigneur", "600 au jour 1, 500 au jour 2, 400 contre le Seigneur", "800 au jour 1, 700 au jour 2, 600 contre le Seigneur"}[d]}
		for _, k := range []int32{7760, 7740, 7720} {
			c := t["ChaosMatchingCorrectParam"]
			o := row("SpEffectParam", i32(c.b, row("ChaosMatchingCorrectParam", k)+4*d))
			v.HP = append(v.HP, float64(f32(sp.b, o+16)))
			v.Dmg = append(v.Dmg, float64(f32(sp.b, o+72)))
			v.Poise = float64(f32(sp.b, o+604))
		}
		o := row("ChaosMatchingRankControlParam", int32(d+1))
		v.Cursed = [2]int{int(rc.b[o]), int(rc.b[o+1])}
		v.Hidden = [2]int{int(rc.b[o+2]), int(rc.b[o+3])}
		if s := int(rc.b[o+5]) + int(rc.b[o+6]) + int(rc.b[o+7]); s > 0 {
			v.Two = int(rc.b[o+7]) * 100 / s
		}
		for i := range mc.ids { // the standard map
			q := mc.offs[i]
			n := int(le.Uint16(mc.b[q+2*d:]))
			if m := i32(mc.b, q+12); m != 0 && m != 10 {
				continue
			}
			switch mc.b[q+11] {
			case 120:
				v.Red[0] += n
			case 160:
				v.Red[1] += n
			case 130, 131:
				v.Red[2] += n
			case 110:
				v.Red[3] += n
			}
		}
		sr := t["SessionRewardByModeRankParam"]
		v.Murk = float64(f32(sr.b, row("SessionRewardByModeRankParam", int32(5100+100*d))))
		v.Everday = int(iniGet(ini, fmt.Sprintf("everdarkChances.depth%d", d+1), "Gladius"))
		if a.s.Dark >= 0 {
			v.Everday = a.s.Dark
			if a.s.Dark == darkGame {
				v.Everday = gameDark[d]
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (a *app) deepRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/deep", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.d == nil || a.raw == nil {
			fail(w, fmt.Errorf("Daybreak n'est pas chargé"))
			return
		}
		l, err := a.deepNight()
		if err != nil {
			fail(w, fmt.Errorf("les tables de Deep of Night de cette version de Daybreak n'ont pas pu être lues"))
			return
		}
		reply(w, map[string]any{"depths": l})
	})
}
