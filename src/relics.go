package main

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Relics, vessels and effects, read from Daybreak's own tables, and how useful each effect is.
// The numbers come from the game; the weights given to each playstyle are the launcher's own advice.

type gain struct {
	kind string  // what it helps: a key of kindNames
	v    float64 // how much: % or points
	est  bool    // the launcher's estimate, not a number from the game
}

type effect struct {
	ID     int32
	Name   string // one line, in the game's language
	Info   string
	Bad    bool
	Key    int32  // the game's own effect id
	Stack  bool   // two copies add up
	Hero   int32  // 0: everybody
	Weapon int    // 0: any weapon
	Only   string // a family where only one effect can be active
	Gains  []gain
	Known  bool               // recognised by the rules below
	Marks  map[string]float64 // constant quantities, to see what cancels what
	Soft   string             // the resistance that softens this drawback
}

type vessel struct {
	ID, Hero, Goods int32
	Slot            [6]int8 // three normal, then three Deep of Night
	Name            string
	Icon            int
}

type relicInfo struct {
	Color int8
	Deep  bool
	Name  string
	Icon  int
}

type relicBook struct {
	effects map[int32]*effect
	relics  map[int32]relicInfo
	vessels []vessel
	weapons []weaponType
}

type weaponType struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// name of a gain, unit (% or none)
var kindNames = map[string][2]string{
	"all": {"Dégâts", "%"}, "melee": {"Dégâts au corps à corps", "%"}, "phys": {"Attaque physique", "%"},
	"magic": {"Attaque magique", "%"}, "fire": {"Attaque de feu", "%"}, "lightning": {"Attaque de foudre", "%"}, "holy": {"Attaque sacrée", "%"},
	"affinity": {"Attaque élémentaire", "%"}, "weapon": {"Dégâts avec ton arme", "%"}, "three": {"Bonus avec 3 armes du même type", "%"},
	"str": {"Force", ""}, "dex": {"Dextérité", ""}, "int": {"Intelligence", ""}, "fai": {"Foi", ""}, "arc": {"Arcane", ""},
	"vig": {"Vigueur", ""}, "mnd": {"Esprit", ""}, "end": {"Endurance", ""},
	"first": {"Première attaque d'un enchaînement", "%"}, "crit": {"Coups critiques", "%"}, "guardc": {"Contre-attaques en garde", "%"},
	"jump": {"Attaques sautées", "%"}, "charge": {"Attaques chargées", "%"}, "finish": {"Fin d'enchaînement", "%"}, "ranged": {"Armes à distance", "%"},
	"skill": {"Compétences d'arme", "%"}, "spell": {"Sorts", "%"}, "sorc": {"Sorcelleries", "%"}, "inc": {"Incantations", "%"}, "thrust": {"Contre-attaques perçantes", ""},
	"throw": {"Objets lancés", "%"}, "roar": {"Rugissements et souffles", "%"}, "twohand": {"Attaques à deux mains", "%"},
	"stance": {"Rupture de posture", "%"}, "succ": {"Attaques successives", ""}, "ramp": {"Attaque qui monte pendant la partie", ""}, "react": {"Attaque après un coup reçu", ""},
	"swap": {"Changement d'arme", ""}, "grease": {"Attaque avec les graisses", ""}, "addaff": {"Attaques élémentaires ajoutées", ""},
	"hithp": {"PV rendus en touchant", ""}, "hitfp": {"PC rendus en touchant", ""}, "hitst": {"Endurance rendue en touchant", ""}, "regain": {"PV repris en ripostant", ""},
	"hp": {"PV max", "%"}, "fp": {"PC max", "%"}, "st": {"Endurance max", "%"}, "strec": {"Récupération d'endurance", ""}, "regen": {"PV rendus en continu", ""}, "fpregen": {"PC rendus en continu", ""}, "cost": {"Coût en PC réduit", "%"},
	"def": {"Réduction des dégâts physiques", "%"}, "defaff": {"Réduction des dégâts élémentaires", "%"}, "defone": {"Réduction d'un élément", "%"}, "defall": {"Réduction de tous les dégâts", "%"}, "lowhp": {"Défense à PV bas", "%"}, "poise": {"Équilibre", "%"},
	"resist": {"Résistance aux altérations", ""}, "flask": {"Soin des fioles", "%"}, "guard": {"Garde", ""}, "aggro": {"Attire les ennemis", ""}, "stealth": {"Discrétion", ""},
	"cool": {"Compétence rechargée plus vite", "%"}, "ult": {"Art ultime chargé plus vite", "%"}, "ultx": {"Art ultime rempli en combat", ""}, "hskill": {"Compétence du personnage", ""}, "hult": {"Art ultime du personnage", ""}, "hpass": {"Capacité du personnage", ""}, "hatk": {"Attaque propre au personnage", ""}, "hheal": {"Soins du personnage", ""},
	"bleed": {"Saignement", ""}, "poison": {"Poison", ""}, "rot": {"Putréfaction", ""}, "frost": {"Gelure", ""}, "sleep": {"Sommeil", ""}, "madness": {"Folie", ""},
	"vspoison": {"Dégâts sur ennemi empoisonné", "%"}, "vsrot": {"Dégâts sur ennemi putréfié", "%"}, "vsfrost": {"Dégâts sur ennemi gelé", "%"},
	"immagic": {"Arme de départ magique", ""}, "imfire": {"Arme de départ en feu", ""}, "imlightning": {"Arme de départ en foudre", ""}, "imholy": {"Arme de départ sacrée", ""},
	"team": {"Soutien de ton allié", ""}, "runes": {"Runes", ""}, "item": {"Objet de départ", ""}, "find": {"Trouver l'arme voulue", ""}, "art": {"Compétence d'arme de départ", ""}, "startspell": {"Sort de départ", ""}, "near": {"Bonus près des stèles", ""}, "gesture": {"Geste", ""}, "map": {"Carte", ""},
	"malus": {"Malus", ""}, "other": {"Autre", ""},
}

// What is worth something to everybody. 1 point is about 1 % more damage.
var common = map[string]float64{
	"all": 1, "melee": .9, "phys": .7, "magic": .08, "fire": .08, "lightning": .08, "holy": .08, "affinity": .2, "weapon": .9, "three": .22,
	"str": .3, "dex": .3, "int": .1, "fai": .1, "arc": .15, "vig": 1.1, "mnd": .3, "end": .5,
	"first": .22, "crit": .14, "guardc": .06, "jump": .12, "charge": .15, "finish": .2, "ranged": .02, "skill": .22, "spell": .05, "sorc": .03, "inc": .03, "thrust": .4,
	"throw": .02, "roar": .02, "twohand": .2, "stance": .15, "succ": 4, "ramp": 5, "react": 2, "swap": 1.5, "grease": .8, "addaff": 1.5,
	"hithp": 4, "hitfp": 1.8, "hitst": 2, "regain": 1.5,
	"hp": .6, "fp": .15, "st": .25, "strec": .3, "regen": 2.5, "fpregen": 1.5, "cost": .25,
	"def": .45, "defaff": .35, "defone": .09, "defall": .6, "lowhp": .12, "poise": .12, "resist": .4, "flask": .3, "guard": .5, "aggro": -.5, "stealth": .4,
	"cool": .45, "ult": .4, "ultx": 1.5, "hskill": 3.5, "hult": 3, "hpass": 3, "hatk": 4.5, "hheal": 2.5,
	"bleed": 2.5, "poison": 1.8, "rot": 2, "frost": 2.5, "sleep": .5, "madness": .4, "vspoison": .08, "vsrot": .08, "vsfrost": .08,
	"immagic": 1, "imfire": 1, "imlightning": 1, "imholy": 1,
	"team": 1.2, "runes": .8, "item": .5, "find": .3, "art": .6, "startspell": .2, "near": .3, "gesture": .1, "map": .6, "malus": -3.5, "other": 0,
}

type style struct {
	ID   string             `json:"id"`
	Name string             `json:"name"`
	Text string             `json:"text"`
	w    map[string]float64 // added to common
}

var styles = []style{
	{"dex", "Dextérité", "Dextérité, enchaînements rapides et coups critiques", map[string]float64{"dex": 2.8, "phys": .5, "melee": .4, "all": .3, "weapon": .4, "first": .25, "crit": .15, "succ": 3, "finish": .15, "hitst": 1}},
	{"str", "Force", "Force, coups chargés et rupture de posture", map[string]float64{"str": 2.8, "phys": .6, "melee": .4, "all": .3, "weapon": .4, "charge": .3, "stance": .5, "twohand": .3, "guardc": .1, "poise": .25, "first": .15}},
	{"int", "Magie", "Intelligence, sorcelleries et PC", map[string]float64{"int": 3, "magic": 1, "affinity": .5, "spell": .9, "sorc": 1.4, "mnd": 1.2, "fp": .4, "fpregen": 3, "cost": .7, "hitfp": 1.5, "startspell": 1, "immagic": 2, "all": .3, "melee": -.6, "phys": -.55}},
	{"fai", "Foi", "Foi, incantations et dégâts élémentaires", map[string]float64{"fai": 3, "holy": .5, "fire": .4, "lightning": .4, "affinity": .6, "spell": .9, "inc": 1.4, "mnd": 1.2, "fp": .4, "fpregen": 3, "cost": .7, "hitfp": 1.5, "startspell": 1, "imholy": 2, "all": .3, "melee": -.4, "phys": -.4}},
	{"end", "Endurance", "Barre d'endurance et récupération pour frapper plus longtemps", map[string]float64{"end": 2.8, "st": 1, "strec": 4, "hitst": 8, "poise": .2, "guard": 1}},
	{"hit", "Effets à l'impact", "Tout ce qui se déclenche en touchant : PV, PC, endurance, attaques successives", map[string]float64{"hithp": 6, "hitfp": 4.5, "hitst": 6, "succ": 7, "regain": 5, "addaff": 5, "bleed": 2, "poison": 1.5, "rot": 1.5, "frost": 2, "ultx": 2}},
	{"bleed", "Saignement", "Arcane, hémorragie et attaques successives", map[string]float64{"bleed": 14, "arc": 2.4, "succ": 3, "hitst": 1.5, "phys": .25, "first": .1}},
	{"poison", "Poison et putréfaction", "Poser l'altération, puis frapper plus fort l'ennemi touché", map[string]float64{"poison": 11, "rot": 10, "vspoison": .75, "vsrot": .6, "arc": 1.6, "sleep": .5}},
	{"frost", "Gelure", "Poser la gelure, puis frapper plus fort l'ennemi gelé", map[string]float64{"frost": 13, "vsfrost": .8, "int": .6, "arc": .6, "magic": .15}},
	{"crit", "Critiques et posture", "Casser la posture, puis placer le coup critique", map[string]float64{"crit": .5, "stance": .9, "strec": 1, "charge": .2, "guardc": .15, "thrust": 2, "finish": .1}},
	{"guard", "Garde et contre", "Bloquer, contre-attaquer et tenir", map[string]float64{"guardc": .5, "guard": 5, "def": .5, "end": 1.2, "poise": .3, "thrust": .8, "aggro": 1.5, "strec": 1, "vig": .5}},
	{"hero", "Compétence et art ultime", "Utiliser plus souvent, et plus fort, ce qui est propre au personnage", map[string]float64{"cool": 1.1, "ult": .9, "ultx": 5, "hskill": 9, "hult": 8, "hpass": 7, "hatk": 7, "hheal": 3}},
	{"tank", "Survie", "Vie, réduction des dégâts et soins", map[string]float64{"vig": 2.6, "hp": 1.1, "def": 1, "defaff": .9, "defone": .22, "defall": 1, "lowhp": .25, "poise": .35, "regen": 6, "hheal": 6, "flask": .7, "hithp": 4, "regain": 2, "resist": .9}},
	{"dps", "Dégâts purs", "Le plus gros multiplicateur de dégâts possible", map[string]float64{"all": 1.2, "melee": 1.1, "phys": 1, "weapon": 1.1, "affinity": .2, "ramp": 8, "react": 5, "succ": 6, "first": .35, "hatk": 5, "skill": .2, "crit": .1, "finish": .2, "charge": .15, "swap": 2, "three": .15}},
	{"team", "Soutien", "Aider ton allié : soins, attaque et objets partagés", map[string]float64{"team": 9, "runes": 1, "vig": .5, "aggro": 1.5, "item": .5}},
}

// How much each extra copy of these is worth compared with the one before it.
var statOf = map[string]string{"Vigor": "vig", "Mind": "mnd", "Endurance": "end", "Strength": "str", "Dexterity": "dex", "Intelligence": "int", "Faith": "fai", "Arcane": "arc"}

type rule struct {
	re    *regexp.Regexp
	kinds string // "kind" or "kind:value", several separated by spaces; without value: the game's own number
}

func ru(re, kinds string) rule { return rule{regexp.MustCompile(re), kinds} }

// First match wins. Names are the English ones Daybreak ships.
var rules = []rule{
	ru(`^Starting armament deals magic`, "immagic:1"), ru(`^Starting armament deals fire`, "imfire:1"), ru(`^Starting armament deals lightning`, "imlightning:1"), ru(`^Starting armament deals holy`, "imholy:1"),
	ru(`^Starting armament inflicts frost`, "frost:1"), ru(`^Starting armament inflicts poison`, "poison:1"), ru(`^Starting armament inflicts blood`, "bleed:1"), ru(`^Starting armament inflicts (scarlet )?rot`, "rot:1"),
	ru(`skill to Blood Blade|skill to Seppuku`, "art:1 bleed:.6"), ru(`skill to Poison`, "art:1 poison:.6"), ru(`skill to (Chilling Mist|Hoarfrost)`, "art:1 frost:.6"), ru(`armament's skill to`, "art:1"),
	ru(`(sorcery|incantation) to`, "startspell:1"),
	ru(`^Dormant Power`, "find:1"), ru(`^More Likely To Discover`, "find:1"),
	ru(`Small Pouch in possession`, "item:4"), ru(`Stonesword Key in possession`, "item:4"), ru(`in possession at start`, "item:1"),
	ru(`^Treasure marked`, "map:1"),
	ru(`3\+ .* Equipped`, "three"),
	ru(`Improved .*(Glintstone and Gravity|Throwing|Thrown|Perfuming)|weapon-throwing`, "throw"),
	ru(`Improved (Stonedigger|Carian|Glintblade|Invisibility|Crystalian|Gravity|Thorn) `, "sorc:1.5"), ru(`Improved .* Incantations$`, "inc:1.5"),
	ru(`Improved Sorceries and Incantations|Improved Charged Spells`, "spell"), ru(`Improved Sorceries`, "sorc"),
	ru(`Improved Roar`, "roar"), ru(`Improved Initial Standard`, "first"), ru(`Improved Critical Hits`, "crit"), ru(`Improved Guard Counters`, "guardc"), ru(`^Guard counter is given`, "guardc:15"),
	ru(`Improved Jump`, "jump"), ru(`Improved Charge`, "charge"), ru(`Chain Attack Finishers`, "finish"), ru(`Improved Ranged Weapon`, "ranged"), ru(`Improved Skill Attack`, "skill"), ru(`Two-Handed Attacks|Attack Power when Two-Handing`, "twohand"),
	ru(`Improved Melee Attack`, "melee"), ru(`Improved Affinity Attack`, "affinity"),
	ru(`^(Improved )?(Physical Attack)`, "phys"), ru(`^(Improved )?Magic Attack`, "magic"), ru(`^(Improved )?Fire Attack`, "fire"), ru(`^(Improved )?Lightning Attack`, "lightning"), ru(`^(Improved )?Holy Attack`, "holy"),
	ru(`Improved Stance-Breaking`, "stance"), ru(`^Improved Guard Breaking`, "guardc:5"),
	ru(`HP Restoration upon Successive|Successive Attack HP`, "hithp:1.2"), ru(`FP Restoration upon Successive`, "hitfp:1.2"), ru(`^Successive Attacks Boost`, "succ:1.5"),
	ru(`HP Restoration upon Thrusting Counter`, "thrust:2"), ru(`Partial HP Restoration upon Post-Damage`, "regain:1"),
	ru(`^HP Restoration upon`, "hithp:1"), ru(`^FP Restoration upon`, "hitfp:1"), ru(`Stamina Recovery upon Landing`, "hitst:1"), ru(`Critical Hit HP`, "hithp:.5 crit:5"), ru(`Critical Hit FP`, "hitfp:.5 crit:5"),
	ru(`Critical Hit Boosts Stamina`, "strec:1 crit:8"), ru(`Critical Hits Earn Runes`, "runes:1"), ru(`Critical hits fill`, "ultx:1 crit:8"),
	ru(`Boosts Attack Power of Added Affinity`, "addaff:1"), ru(`Switching Weapons Adds an Affinity`, "swap:1 addaff:1"), ru(`Switching Weapons`, "swap:1"),
	ru(`poison-afflicted|Poisoned Targets`, "vspoison"), ru(`rot-afflicted`, "vsrot"), ru(`frostbite-afflicted|Frostbitten`, "vsfrost"),
	ru(`Blood Loss in Vicinity`, "bleed:.7 all:2"), ru(`Poison & Rot in Vicinity`, "poison:.5 rot:.5 all:1"), ru(`Frostbite in Vicinity`, "frost:.4 stealth:1"), ru(`Rot in Vicinity`, "rot:.5 regen:.4"), ru(`Sleep in Vicinity`, "sleep:1"), ru(`Madness in Vicinity`, "madness:1"),
	ru(`Status Ailment Gauges`, "ramp:.6"), ru(`Attacks Inflict Rot when Damage`, "rot:.7"), ru(`Madness Continually|Crossed Legs`, "madness:1"),
	ru(`^Taking attacks improves`, "react:1"), ru(`permanently increased for objectives|Attack power permanently`, "ramp:1"), ru(`^Raises attack power after defeating`, "ramp:.6"),
	ru(`grease items`, "grease:1"),
	ru(`Continuous HP Recovery`, "regen:1"), ru(`Continuous FP Recovery`, "fpregen:1"), ru(`Improved Flask HP`, "flask"),
	ru(`Maximum HP`, "hp"), ru(`Maximum FP`, "fp"), ru(`Maximum Stamina`, "st"), ru(`Improved Stamina Recovery`, "strec:1.5"), ru(`FP Consumption|Skill FP Cost`, "cost"),
	ru(`Damage Negation at (Low|Full) HP`, "lowhp"), ru(`Knocked Back`, "poise:15 def:3"), ru(`Physical Damage Negation`, "def"), ru(`Affinity Damage Negation`, "defaff"), ru(`(Magic|Fire|Lightning|Holy) Damage Negation`, "defone"), ru(`Occasionally Nullify`, "defall:4"),
	ru(`Poise Near Totem|near Totem Stela`, "near:1"), ru(`^Poise|Improved Poise`, "poise"),
	ru(`Resistance`, "resist:1"),
	ru(`HP Recovery From Successful Guarding`, "guard:1.2 hithp:.2"), ru(`Successful guarding fills`, "guard:.6 ultx:.6"), ru(`Improved Guarding`, "guard:1"), ru(`Draw enemy attention`, "guard:.2 aggro:1"),
	ru(`Character Skill Cooldown`, "cool"), ru(`Ultimate Art Charge`, "ult"), ru(`Defeating enemies fills`, "ultx:1"),
	ru(`Max HP and damage negation increased`, "vig:2 def:4"), ru(`Max FP, runes`, "mnd:2 runes:1.5"), ru(`Max stamina and poise`, "end:2 poise:8"), ru(`Arcane and all resistances`, "arc:3 resist:1"),
	ru(`(?i)when HP is low`, "team:.7 regen:.6"), ru(`(?i)allies`, "team:1"),
	ru(`medicinal boluses`, "regen:.3"), ru(`[Rr]une`, "runes:1"), ru(`Slowly restore HP`, "regen:.7"),
	ru(`Extended Spell`, "spell:6"), ru(`Item Discovery`, "find:2"),
}

var heroNames = []string{"", "Wylder", "Guardian", "Ironeye", "Duchess", "Raider", "Revenant", "Recluse", "Executor", "Scholar", "Undertaker"}

// Weapon type of each hero's own weapon, checked against EquipParamWeapon in the tests.
var heroWeapon = []int{0, 5, 29, 51, 1, 41, 35, 57, 13, 15, 21}
var heroStyle = [][]string{nil, {"str", "hero"}, {"guard", "tank"}, {"dex", "hero"}, {"dex", "crit"}, {"str", "end"}, {"fai", "hero"}, {"int", "hero"}, {"dex", "bleed"}, {"poison", "hero"}, {"str", "fai"}}

var spFields = struct {
	cat                                            int
	hp, fp, st, cut, cutMagic, cutFire, cutThunder int
	phys, magic, fire, thunder, dark               int
	trigger, poise, cutDark, stance, ult, cool     int
	stats, onWeapon, flask, arts, spells           int
}{318, 16, 20, 24, 28, 44, 48, 52, 56, 60, 64, 68, 476, 610, 436, 464, 820, 908, 912, 798, 932, 772, 740, 744}

var statKeys = [9]string{"vig", "mnd", "end", "", "str", "dex", "int", "fai", "arc"}
var reHero = regexp.MustCompile(`^\[(\w+)\] `)
var reStat = regexp.MustCompile(`Vigor|Mind|Endurance|Strength|Dexterity|Intelligence|Faith|Arcane`)
var reTag = regexp.MustCompile(`<[^>]*>`)

func oneLine(s string) string {
	return strings.Join(strings.Fields(reTag.ReplaceAllString(s, " ")), " ")
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

// readEffect works out what an effect does from the game's own numbers, then from its name.
func readEffect(e *effect, b []byte, o int) {
	add := func(k string, v float64) { e.Gains = append(e.Gains, gain{kind: k, v: v}) }
	guess := func(k string, v float64) { e.Gains = append(e.Gains, gain{k, v, true}) }
	rate := func(at int) float64 {
		if o < 0 {
			return 0
		}
		v := float64(f32(b, o+at)-1) * 100
		if v != v || math.Abs(v) > 300 {
			return 0
		}
		return round1(v)
	}
	f := spFields
	if o >= 0 {
		e.Stack = le.Uint16(b[o+f.cat:]) == 10
		e.Weapon = int(b[o+f.onWeapon])
		if t := int(le.Uint16(b[o+f.trigger:])); t > 0 && t < 200 && strings.Contains(e.Name, "3+") {
			e.Weapon = t
		}
	}
	n := e.Name
	if m := reHero.FindStringSubmatch(n); m != nil {
		for i, h := range heroNames {
			if h == m[1] {
				e.Hero = int32(i)
			}
		}
		e.Known = true
		n = n[len(m[0]):]
		if i := strings.Index(n, "Reduced"); strings.HasPrefix(n, "Improved") && i > 0 && reStat.MatchString(n[i:]) {
			for _, s := range reStat.FindAllString(n[:i], -1) {
				add(statOf[s], 4)
			}
			for _, s := range reStat.FindAllString(n[i:], -1) {
				add(statOf[s], -4)
			}
			return
		}
		l := strings.ToLower(n)
		has := func(s ...string) bool {
			for _, x := range s {
				if strings.Contains(l, x) {
					return true
				}
			}
			return false
		}
		if has("allies", "ally", "family") && !has("self", "imbues", "fully summons") {
			add("team", 1)
		}
		if has("attack power", "attacks boosted", "damage up", "boosted attack", "boosts attack") {
			add("hatk", 1)
		}
		switch {
		case has("character skill", "residue", "weak point"):
			add("hskill", 1)
		case has(" art", "art ") || strings.HasPrefix(l, "art"):
			add("hult", 1)
		default:
			add("hpass", 1)
		}
		if has("blood loss") {
			add("bleed", .6)
		}
		if has("poison") {
			add("poison", .7)
		}
		if has("restores hp", "restore hp", "raises max hp") {
			add("hheal", 1)
		}
		if has("runes", "item discovery") {
			e.Gains = []gain{{"runes", 1.5, true}}
		}
		return
	}
	if e.Bad {
		e.Known = true
		add("malus", 1)
	}
	// Stats, straight from the table.
	if o >= 0 && !strings.Contains(n, "3+") {
		stats := false
		for i, k := range statKeys {
			if v := int8(b[o+f.stats+i]); k != "" && v != 0 {
				add(k, float64(v))
				stats = true
			}
		}
		if stats {
			e.Known = true
			if e.Bad { // the loss itself says it all
				e.Gains = e.Gains[1:]
			}
			return
		}
	}
	if e.Bad {
		if v := rate(f.phys); v < 0 {
			guess("all", v/2)
		} else if v := rate(f.cut); v > 0 {
			guess("defall", -v/4)
		}
		return
	}
	if strings.HasPrefix(n, "Starting armament") {
		e.Only = "départ"
	} else if strings.Contains(n, "armament's skill to") {
		e.Only = "compétence"
	} else if strings.Contains(n, "armament's sorcery to") || strings.Contains(n, "armament's incantation to") {
		e.Only = "sort"
	}
	number := func(k string) float64 {
		most := 0.0
		for _, at := range []int{f.phys, f.magic, f.fire, f.thunder, f.dark} {
			most = max(most, rate(at))
		}
		switch k {
		case "hp":
			return rate(f.hp)
		case "fp":
			return rate(f.fp)
		case "st":
			return rate(f.st)
		case "def":
			return -rate(f.cut)
		case "defaff", "defone", "lowhp":
			return -min(rate(f.cutMagic), rate(f.cutFire), rate(f.cutThunder), rate(f.cutDark))
		case "poise":
			return -rate(f.poise)
		case "stance":
			return rate(f.stance)
		case "cool":
			return -rate(f.cool)
		case "ult":
			return rate(f.ult)
		case "flask":
			return rate(f.flask)
		case "cost":
			return max(-rate(f.arts), -rate(f.spells))
		}
		return most
	}
	tier := 0
	if i := strings.LastIndex(n, " +"); i > 0 {
		tier, _ = strconv.Atoi(n[i+2:])
	}
	if e.Weapon > 0 && rate(f.phys) > 0 && !strings.Contains(n, "3+") {
		e.Known = true
		add("weapon", rate(f.phys))
		return
	}
	for _, r := range rules {
		if !r.re.MatchString(n) {
			continue
		}
		e.Known = true
		for _, k := range strings.Fields(r.kinds) {
			name, val, fixed := strings.Cut(k, ":")
			v, _ := strconv.ParseFloat(val, 64)
			if fixed {
				v *= 1 + .25*float64(tier)
			} else if v = number(name); v <= 0 {
				v, fixed = 8+3*float64(tier), true
			}
			if fixed {
				guess(name, v)
			} else {
				add(name, v)
			}
		}
		return
	}
	add("other", 1)
}

func (a *app) openBook() (bk *relicBook, err error) {
	defer guard(&err)
	reg, err := openReg(a.raw)
	if err != nil {
		return nil, err
	}
	msg, err := a.d.modFile("msg/engus/item_dlc01.msgbnd.dcx")
	if err != nil {
		return nil, err
	}
	es, err := bnd4(msg)
	if err != nil {
		return nil, err
	}
	text := map[string]map[int]string{}
	for _, e := range es {
		n := strings.TrimSuffix(strings.TrimSuffix(e.name, ".fmg"), "_dlc01")
		if n != "AttachEffectName" && n != "AttachEffectInfo" && n != "AntiqueName" && n != "GoodsName" {
			continue
		}
		m, err := readFMG(e.data)
		if err != nil {
			return nil, err
		}
		if text[n] == nil {
			text[n] = map[int]string{}
		}
		for k, v := range m {
			if v != "" {
				text[n][k] = v
			}
		}
	}
	bk = &relicBook{effects: map[int32]*effect{}, relics: map[int32]relicInfo{}}
	var tab [4]*param
	for i, n := range []string{"SpEffectParam", "AttachEffectParam", "EquipParamAntique", "AntiqueStandParam"} {
		if tab[i], err = reg.param(n); err != nil {
			return nil, err
		}
	}
	sp := map[int32]int{}
	for i, id := range tab[0].ids {
		sp[id] = tab[0].offs[i]
	}
	wn := map[int]string{}
	for i, id := range tab[1].ids {
		b, o := tab[1].b, tab[1].offs[i]
		t := int(i32(b, o+28))
		n := oneLine(text["AttachEffectName"][t])
		if n == "" {
			continue
		}
		e := &effect{ID: id, Name: n, Info: oneLine(text["AttachEffectInfo"][t]), Bad: b[o+33]&1 != 0, Key: i32(b, o+12)}
		at := -1
		if x, ok := sp[e.Key]; ok {
			at = x
		} else {
			e.Key = -id
		}
		readEffect(e, tab[0].b, at)
		readMarks(e, tab[0].b, at)
		bk.effects[id] = e
		if m := reWeapon.FindStringSubmatch(n); m != nil && e.Weapon > 0 {
			wn[e.Weapon] = m[1]
		}
	}
	wn[57], wn[61] = "Staff", "Sacred Seal"
	for id, n := range wn {
		bk.weapons = append(bk.weapons, weaponType{id, n})
	}
	sort.Slice(bk.weapons, func(a, b int) bool { return bk.weapons[a].Name < bk.weapons[b].Name })
	for i, id := range tab[2].ids {
		n := text["AntiqueName"][int(id)]
		o := tab[2].offs[i]
		bk.relics[id] = relicInfo{int8(tab[2].b[o+4]), id >= 2000000 || strings.Contains(n, "DeepOfNight"), oneLine(n), int(i32(tab[2].b, o+28))}
	}
	icons := map[int32]int{}
	if p, err := reg.param("EquipParamGoods"); err == nil {
		for i, id := range p.ids {
			icons[id] = int(le.Uint16(p.b[p.offs[i]+48:]))
		}
	}
	for i, id := range tab[3].ids {
		b, o := tab[3].b, tab[3].offs[i]
		v := vessel{ID: id, Hero: int32(int8(b[o+8])), Goods: i32(b, o+16)}
		for k, at := range []int{9, 10, 11, 20, 21, 22} {
			v.Slot[k] = int8(b[o+at])
		}
		v.Name, v.Icon = oneLine(text["GoodsName"][int(v.Goods)]), icons[v.Goods]
		bk.vessels = append(bk.vessels, v)
	}
	if len(bk.vessels) < 10 || len(bk.effects) < 100 || len(bk.weapons) < 20 {
		return nil, fmt.Errorf("les tables de reliques de cette version de Daybreak ont changé de forme (%d, %d, %d)", len(bk.vessels), len(bk.effects), len(bk.weapons))
	}
	return bk, nil
}

var reWeapon = regexp.MustCompile(`^Improved (.+) Attack Power$`)
