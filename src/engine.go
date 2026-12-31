package main

import (
	"bytes"
	_ "embed"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

//go:embed catalog.json
var catalogJSON []byte

type boss struct {
	ID    int      `json:"id"`
	Cat   string   `json:"cat"`
	Name  string   `json:"name"`
	Sites [][2]int `json:"sites"`
	Port  [][2]any `json:"port"`
	Note  string   `json:"note"`
	Added bool     `json:"added,omitempty"` // a fight the base game does not have (checked in the tests)
}

var catalog []boss

type modInfo struct {
	ID    string `json:"id"`
	Group string `json:"group"`
	Name  string `json:"name"`
	Desc  string `json:"desc"`
	apply func(b *build) error
}

// Mods the players have seen working in the game themselves.
var confirmed = []string{"giveup", "nodecay", "music", "timer", "camera", "weak", "clock", "reveal", "allbosses"}

// The order is part of the share code: only ever append to this list.
var mods = []modInfo{
	{"giveup", "Combat", "Abandonner à terre", "À terre en journée, maintenir Interagir 1,5 s pour mourir tout de suite, sans attendre la barre grise. Inactif contre les boss de nuit.", patchGiveUp},
	{"nodecay", "Combat", "Segments violets figés", "La jauge de réanimation ne remonte plus entre les coups. Le nombre de coups pour relever un allié ne change pas.", patchNoDecay},
	{"music", "Ambiance", "Musique de boss partout", "Pendant l'expédition, 14 musiques de boss s'enchaînent quand rien d'autre ne joue. Dès qu'un vrai combat de boss commence, sa musique prend le dessus.", patchMusic},
	{"timer", "Infos en jeu", "Temps restant des zones", "Une ligne discrète, comme celles des objets ramassés : « Zone 1 starts closing in 2 min ». Elle passe à 4, 3, 2 et 1 min, puis à 30 s, et suit l'horloge du jeu.", patchTimer},
	{"camera", "Combat", "Caméra stable contre les gros boss", "En lock sur un dragon ou un boss géant : caméra plus loin, champ un peu plus large, et elle s'incline deux fois moins quand la tête bouge. Rien ne change contre les petits ennemis.", patchCamera},
	{"weak", "Infos en jeu", "Faiblesses du boss final", "Une ligne au début de chaque jour et à la tombée de la nuit : « Gladius: Holy +35%, Pierce +10%. Avoid Fire ». La fiche complète est dans la liste des effets actifs du personnage, signalée par un masque sombre sans cadre. Avec un cadre, ce masque veut dire que tu attires les ennemis.", patchWeak},
	{"own", "Ambiance", "Mes musiques entre les boss", "Tes propres morceaux pendant l'exploration, à la place des musiques de boss. Ils se choisissent dans « Musiques » et chaque joueur garde les siens.", patchOwnMusic},
	{"clock", "Infos en jeu", "Durée des combats de boss", "Après chaque victoire, une ligne donne le temps du combat : « Boss defeated in 2:35 ». Boss de la carte, boss de nuit et Seigneurs, jusqu'à 20 minutes.", patchClock},
	{"impacts", "Combat", "Impacts allégés", "Les éclats et étincelles de chaque coup utilisent leur plus petite version, pour mieux lire les gros boss. Les attaques des ennemis restent aussi visibles qu'avant.", patchImpacts},
	{"reveal", "Infos en jeu", "Grands ennemis sur la carte dès le jour 1", "Les icônes de boss qui apparaissent normalement au début du jour 2 sont là dès le début de l'expédition.", patchReveal},
	{"rescue", "Combat", "Relevés à la victoire", "Quand le jeu affiche le message de victoire d'un boss de la carte, les joueurs à terre se relèvent. Le jeu le fait déjà pour les boss de nuit et les Seigneurs.", patchRescue},
	{"allbosses", "Infos en jeu", "Tous les boss sur la carte", "Tous les boss de la carte ont leur icône dès le début, grands ennemis compris. Celle des boss ordinaires est réduite d'un tiers.", patchAllBosses},
	{"numbers", "Bonus", "Chiffres dans les passifs", "Le nom de chaque passif de relique ou d'arme donne sa vraie valeur : « Improved Skill Attack Power (+15%) ». Les chiffres viennent des fichiers de Daybreak. Quand un passif n'en a pas de clair, son nom ne change pas.", patchNumbers},
	{"menus", "Bonus", "Carte et bilan plus rapides", "Le zoom de la carte est deux fois plus vif, et le bilan de fin d'expédition démarre à la vitesse la plus rapide que le jeu propose déjà.", patchMenus},
	{"grass", "Bonus", "Herbe basse", "L'herbe est deux fois moins haute, tout aussi dense, pour mieux voir les objets au sol et les petits ennemis. Rien d'autre ne change dans le décor.", patchGrass},
	{"abandon", "Combat", "Abandonner l'expédition", "Mauvais départ ? À l'arrêt, maintenir ensemble Y et B (Triangle et Rond, ou les touches Interagir et Esquive) 4 s. Quand vous l'avez fait tous les deux en moins de 20 s, le jeu lance sa défaite normale et vous ramène à la Table ronde, sans menu principal. En Deep of Night, ça compte comme une défaite. Inactif pendant un boss de nuit ou un Seigneur.", patchAbandon},
}

var nightlords = []string{"Gladius", "Adel", "Gnoster", "Maris", "Libra", "Fulghor", "Caligo", "Heolstor", "Harmonia", "Straghess"}
var worlds = []string{"Standard", "Mountaintop", "TheCrater", "RottedWoods", "GreatHollow", "ShroudedCity"}

type settings struct {
	Mods   []bool `json:"mods"`   // same order as mods
	Off    []int  `json:"off"`    // catalog ids switched off
	Lords  []int  `json:"lords"`  // nightlords switched off
	Worlds []int  `json:"worlds"` // maps switched off
	Dark   int    `json:"dark"`   // Everdark chance, -1 = Daybreak's own, darkGame = the game's own
}

// darkGame asks for the chances of the game without Daybreak: NightBossMenuParam of the game's own
// regulation.bin, share of the Everdark row of each Nightlord at depths 1 to 5 (checked in the tests).
const darkGame = 101

var gameDark = [5]int{0, 20, 35, 50, 50}

func defaults() settings {
	return settings{Mods: []bool{true, true}, Off: []int{}, Lords: []int{}, Worlds: []int{}, Dark: -1}
}

func cleanList(v []int, n int) []int {
	seen, out := map[int]bool{}, []int{}
	for _, x := range v {
		if x >= 0 && x < n && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	sort.Ints(out)
	return out
}

func (s settings) clean() settings {
	m := make([]bool, len(mods))
	copy(m, s.Mods)
	s.Mods = m
	s.Off, s.Lords, s.Worlds = cleanList(s.Off, len(catalog)), cleanList(s.Lords, len(nightlords)), cleanList(s.Worlds, len(worlds))
	if len(s.Lords) == len(nightlords) {
		s.Lords = []int{}
	}
	if len(s.Worlds) == len(worlds) {
		s.Worlds = []int{}
	}
	if s.Dark < 0 || s.Dark > darkGame {
		s.Dark = -1
	}
	return s
}

// ---- share code -----------------------------------------------------------

const codeVersion = 1

var b32 = base32.NewEncoding("ABCDEFGHJKMNPQRSTVWXYZ0123456789").WithPadding(base32.NoPadding)

func bits(ids []int, n int) []byte {
	b := make([]byte, (n+7)/8)
	for _, i := range ids {
		b[i/8] |= 1 << (i % 8)
	}
	return b
}
func unbits(b []byte) (out []int) {
	for i := 0; i < len(b)*8; i++ {
		if b[i/8]>>(i%8)&1 == 1 {
			out = append(out, i)
		}
	}
	return
}

// encodeCode packs every option. base identifies the Daybreak version it was made on.
func encodeCode(s settings, base uint16) string {
	s = s.clean()
	var on []int
	for i, m := range s.Mods {
		if m {
			on = append(on, i)
		}
	}
	b := []byte{codeVersion, byte(base), byte(base >> 8)}
	b = append(b, bits(on, 16)...)
	b = append(b, bits(s.Lords, 16)...)
	b = append(b, bits(s.Worlds, 8)...)
	b = append(b, byte(s.Dark+1))
	b = append(b, bytes.TrimRight(bits(s.Off, len(catalog)), "\x00")...)
	c := crc32.ChecksumIEEE(b)
	b = append(b, byte(c), byte(c>>8))
	t := b32.EncodeToString(b)
	var p []string
	for ; len(t) > 5; t = t[5:] {
		p = append(p, t[:5])
	}
	return "DAY-" + strings.Join(append(p, t), "-")
}

func decodeCode(t string) (s settings, base uint16, err error) {
	t = strings.ToUpper(regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(t, ""))
	if !strings.HasPrefix(t, "DAY") {
		return s, 0, errors.New("Ce n'est pas un code du launcher : il doit commencer par DAY-")
	}
	b, err := b32.DecodeString(t[3:])
	if err != nil || len(b) < 11 {
		return s, 0, errors.New("Code incomplet ou mal copié")
	}
	body, c := b[:len(b)-2], crc32.ChecksumIEEE(b[:len(b)-2])
	if b[len(b)-2] != byte(c) || b[len(b)-1] != byte(c>>8) {
		return s, 0, errors.New("Code incomplet ou mal copié")
	}
	if body[0] != codeVersion {
		return s, 0, errors.New("Ce code vient d'une autre version du launcher : il faut la même des deux côtés")
	}
	s = defaults()
	s.Mods = make([]bool, len(mods))
	for _, i := range unbits(body[3:5]) {
		if i >= len(mods) {
			return s, 0, errors.New("Ce code utilise un mod que ton launcher n'a pas : mets le launcher à jour")
		}
		s.Mods[i] = true
	}
	s.Lords, s.Worlds, s.Dark = unbits(body[5:7]), unbits(body[7:8]), int(body[8])-1
	s.Off = unbits(body[9:])
	return s.clean(), uint16(body[1]) | uint16(body[2])<<8, nil
}

// ---- building the files the game loads ------------------------------------

type build struct {
	reg *regulation
	hks []byte
	regChanged,
	hksChanged bool
	rows       map[string]map[int32][]byte // table rows to add
	text       map[string]map[int]string   // menu texts to add
	suffix     map[int]string              // what to add to the name of each passive
	ownMusic   bool                        // play the songs of this computer
	smallIcons bool                        // ordinary bosses get a smaller icon on the map
	reveal     bool                        // the great enemies are shown from day 1
	inserts    []insert                    // lines to add to Daybreak's shared scripts
	events     []event                     // scripts to start with the map
}

func replaceOnce(s []byte, old, new string) ([]byte, error) {
	o, n := []byte(strings.ReplaceAll(old, "\n", "\r\n")), []byte(strings.ReplaceAll(new, "\n", "\r\n"))
	if !bytes.Contains(s, []byte("\r\n")) {
		o, n = []byte(old), []byte(new)
	}
	if bytes.Count(s, o) != 1 {
		return nil, errors.New("cette version de Daybreak a changé le script du joueur : le mod doit être adapté")
	}
	return bytes.Replace(s, o, n, 1), nil
}

func patchGiveUp(b *build) (err error) {
	s := b.hks
	for _, r := range [][2]string{{"function NearDeathCommonFunction()\n", `-- [GiveUp mod] Hold the interact button while downed to die right away.
-- Only while the grey timer is running (never in Night Boss/Nightlord arenas, speffect 102120).
GIVEUP_BUTTON = ACTION_ARM_ACTION
GIVEUP_HOLD_MS = 1500
GIVEUP_ARMED = FALSE

function ExecGiveUp()
    if env(IsCOMPlayer) == TRUE or env(GetSpEffectID, 102120) == TRUE then
        GIVEUP_ARMED = FALSE
        return FALSE
    end
    local hold_time = env(ActionDuration, GIVEUP_BUTTON)
    -- The button must be released once after going down, so a held key never kills by accident
    if hold_time <= 0 then
        GIVEUP_ARMED = TRUE
        return FALSE
    end
    if GIVEUP_ARMED == TRUE and hold_time >= GIVEUP_HOLD_MS then
        GIVEUP_ARMED = FALSE
        ExecEventAllBody("W_NearDeathEnd")
        return TRUE
    end
    return FALSE
end

function NearDeathCommonFunction()
`}, {`        if 0 < GetVariable("MoveSpeedLevel") and env(IsMoveCancelPossible) == TRUE then
            ExecEventAllBody("W_NearDeathMove")
`, `        if ExecGiveUp() == TRUE then
            return TRUE
        end
        if 0 < GetVariable("MoveSpeedLevel") and env(IsMoveCancelPossible) == TRUE then
            ExecEventAllBody("W_NearDeathMove")
`}, {`    act(AddSpEffect, 30101)
    ISENABLE_NEARDEATHREVIVAL = FALSE
`, `    act(AddSpEffect, 30101)
    ISENABLE_NEARDEATHREVIVAL = FALSE
    GIVEUP_ARMED = FALSE
`}} {
		if s, err = replaceOnce(s, r[0], r[1]); err != nil {
			return err
		}
	}
	b.hks, b.hksChanged = s, true
	return nil
}

func patchNoDecay(b *build) error {
	p, err := b.reg.param("GameSystemCommonParam")
	if err != nil {
		return err
	}
	o := p.offs[0] + 0x38c
	for i := 0; i < 3; i++ {
		if v := f32(p.b, o+i*4); !(v >= 0 && v <= 100) || i32(p.b, p.offs[0]+0x380) != 40 {
			return errors.New("cette version de Daybreak a changé la table de réanimation : le mod doit être adapté")
		}
	}
	for i := 0; i < 12; i++ {
		p.b[o+i] = 0
	}
	b.regChanged = true
	return nil
}

type plan struct {
	Changed int             `json:"changed"` // placements given to another boss
	Kept    int             `json:"kept"`    // placements where a switched-off boss has to stay
	KeptBy  map[int]int     `json:"keptBy"`
	Share   map[int]float64 `json:"share"` // chance, per expedition, of meeting each entry
}

type site struct{ m, v int }

// applyBosses replaces every switched-off boss by one that Daybreak itself already uses at the same spot.
// It depends only on the regulation and the settings, so two launchers with the same code write the same file.
func applyBosses(r *regulation, off []int) (pl plan, err error) {
	defer guard(&err)
	pl.KeptBy, pl.Share = map[int]int{}, map[int]float64{}
	owner, isOff := map[site]int{}, map[int]bool{}
	for _, i := range off {
		isOff[i] = true
	}
	for _, g := range catalog {
		for _, s := range g.Sites {
			owner[site{s[0], s[1]}] = g.ID
		}
	}
	seed := int64(crc32.ChecksumIEEE(bits(off, len(catalog))))
	rnd := rand.New(rand.NewSource(seed))
	seenIn := map[int]map[int32]bool{}
	patterns := map[int32]bool{}
	mark := func(id int, pat int32) {
		if seenIn[id] == nil {
			seenIn[id] = map[int32]bool{}
		}
		seenIn[id][pat] = true
	}

	// 1. sites on the map: field bosses, castle, basement, evergaols, hordes
	lot, err := r.param("LotResultSmallBaseAndSpot")
	if err != nil {
		return pl, err
	}
	seen := map[int32]map[site]bool{}
	used := map[int32]map[int]map[int]bool{} // pattern -> map -> copy numbers in use
	take := func(pat int32, m, idx int) {
		if used[pat] == nil {
			used[pat] = map[int]map[int]bool{}
		}
		if used[pat][m] == nil {
			used[pat][m] = map[int]bool{}
		}
		used[pat][m][idx] = true
	}
	for _, o := range lot.offs {
		s := site{int(i32(lot.b, o+12)), int(lot.b[o+17])}
		at, pat := i32(lot.b, o+8), i32(lot.b, o+4)
		if _, ok := owner[s]; ok {
			if seen[at] == nil {
				seen[at] = map[site]bool{}
			}
			seen[at][s] = true
		}
		take(pat, s.m, int(lot.b[o+16]))
	}
	options := map[int32][]site{}
	for at, set := range seen {
		for s := range set {
			if !isOff[owner[s]] {
				options[at] = append(options[at], s)
			}
		}
		l := options[at]
		sort.Slice(l, func(i, j int) bool { return l[i].m < l[j].m || l[i].m == l[j].m && l[i].v < l[j].v })
	}
	for _, o := range lot.offs {
		s := site{int(i32(lot.b, o+12)), int(lot.b[o+17])}
		at, pat := i32(lot.b, o+8), i32(lot.b, o+4)
		id, ok := owner[s]
		if !ok {
			continue
		}
		if isOff[id] {
			cat := catalog[id].Cat
			var fresh, any []site
			for _, c := range options[at] {
				if k := catalog[owner[c]].Cat; k != cat && !(strings.HasPrefix(k, "night") && strings.HasPrefix(cat, "night")) {
					continue
				}
				if len(used[pat][c.m]) == 0 {
					fresh = append(fresh, c)
				} else if len(used[pat][c.m]) < 8 {
					any = append(any, c)
				}
			}
			if len(fresh) == 0 {
				fresh = any
			}
			if len(fresh) == 0 {
				pl.Kept++
				pl.KeptBy[id]++
				mark(id, pat)
				patterns[pat] = true
				continue
			}
			n := fresh[rnd.Intn(len(fresh))]
			delete(used[pat][s.m], int(lot.b[o+16]))
			idx := 0
			for used[pat][n.m][idx] {
				idx++
			}
			take(pat, n.m, idx)
			le.PutUint32(lot.b[o+12:], uint32(n.m))
			lot.b[o+16], lot.b[o+17] = byte(idx), byte(n.v)
			id = owner[n]
			pl.Changed++
		}
		mark(id, pat)
		patterns[pat] = true
	}

	// 2. the two night bosses of every expedition
	pa, err := r.param("LotResultPlayAreaParam")
	if err != nil {
		return pl, err
	}
	for col := 0; col < 2; col++ {
		pool := map[int]bool{}
		for _, o := range pa.offs {
			for _, q := range []int{16 + col*2, 20 + col*2} {
				if m := int(int16(le.Uint16(pa.b[o+q:]))); m > 0 {
					if id, ok := owner[site{m, 2}]; ok && !isOff[id] {
						pool[m] = true
					}
				}
			}
		}
		var list []int
		for m := range pool {
			list = append(list, m)
		}
		sort.Ints(list)
		for _, o := range pa.offs {
			pat := i32(pa.b, o+4)
			for k, q := range []int{16 + col*2, 20 + col*2} {
				m := int(int16(le.Uint16(pa.b[o+q:])))
				id, ok := owner[site{m, 2}]
				if m <= 0 || !ok {
					continue
				}
				if isOff[id] {
					other := int(int16(le.Uint16(pa.b[o+[]int{20, 16}[k]+col*2:])))
					var c []int
					for _, x := range list {
						if x != other {
							c = append(c, x)
						}
					}
					if len(c) == 0 {
						c = list
					}
					if len(c) == 0 {
						pl.Kept++
						pl.KeptBy[id]++
					} else {
						m = c[rnd.Intn(len(c))]
						le.PutUint16(pa.b[o+q:], uint16(m))
						id = owner[site{m, 2}]
						pl.Changed++
					}
				}
				mark(id, pat)
				patterns[pat] = true
			}
		}
	}
	for id, s := range seenIn {
		pl.Share[id] = float64(len(s)) / float64(len(patterns))
	}
	return pl, nil
}

// ---- ChanceSetter (Nightlords and Shifting Earths) -------------------------

func iniSet(text, section string, vals map[string]string) (string, error) {
	lines := strings.Split(text, "\n")
	in, found := false, 0
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			in = strings.EqualFold(t, "["+section+"]")
			continue
		}
		if !in || strings.HasPrefix(t, ";") {
			continue
		}
		if k, _, ok := strings.Cut(t, "="); ok {
			if v, ok := vals[strings.TrimSpace(k)]; ok {
				cr := ""
				if strings.HasSuffix(l, "\r") {
					cr = "\r"
				}
				lines[i] = strings.TrimSpace(k) + " = " + v + cr
				found++
			}
		}
	}
	if found != len(vals) {
		return text, fmt.Errorf("ChanceSetter.ini : section %s inattendue", section)
	}
	return strings.Join(lines, "\n"), nil
}

func iniGet(text, section, key string) float64 {
	in := false
	for _, l := range strings.Split(text, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			in = strings.EqualFold(t, "["+section+"]")
		} else if k, v, ok := strings.Cut(t, "="); in && ok && strings.TrimSpace(k) == key {
			f, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
			return f
		}
	}
	return 0
}

// spread shares 100 points between the names left on, in proportion to their weight.
func spread(names []string, off []int, weight func(string) float64) map[string]string {
	out, dead, sum, left := map[string]string{}, map[int]bool{}, 0.0, 100
	for _, i := range off {
		dead[i] = true
	}
	for i, n := range names {
		if !dead[i] {
			sum += weight(n)
		}
	}
	flat := sum <= 0
	if flat {
		sum = float64(len(names) - len(dead))
	}
	last := ""
	val := map[string]int{}
	for i, n := range names {
		if !dead[i] {
			w := 1.0
			if !flat {
				w = weight(n)
			}
			val[n] = int(w * 100 / sum)
			left -= val[n]
			if last == "" || val[n] > 0 {
				last = n
			}
		}
	}
	for i, n := range names { // hand out what rounding left over
		if !dead[i] && left > 0 && (flat || weight(n) > 0) {
			val[n]++
			left--
		}
	}
	val[last] += left
	for _, n := range names {
		out[n] = strconv.Itoa(val[n])
	}
	return out
}

func chanceINI(text string, s settings) (string, error) {
	var err error
	set := func(sec string, v map[string]string) {
		if err == nil {
			text, err = iniSet(text, sec, v)
		}
	}
	if len(s.Lords) > 0 {
		set("nightlordChances", map[string]string{"enabled": "true"})
		for d := 1; d <= 5; d++ {
			sec := fmt.Sprintf("nightlordChances.depth%d", d)
			set(sec, spread(nightlords, s.Lords, func(n string) float64 { return iniGet(text, sec, n) }))
		}
		if len(nightlords)-len(s.Lords) < 4 { // repeat protection would fight a very short list
			set("nightlordRepeatProtection", map[string]string{"enabled": "false"})
		}
	}
	if s.Dark >= 0 {
		set("everdarkChances", map[string]string{"enabled": "true"})
		for d := 1; d <= 5; d++ {
			v, chance := map[string]string{}, s.Dark
			if chance == darkGame {
				chance = gameDark[d-1]
			}
			for _, n := range nightlords {
				if n != "Heolstor" && n != "Straghess" {
					v[n] = strconv.Itoa(chance)
				}
			}
			set(fmt.Sprintf("everdarkChances.depth%d", d), v)
		}
	}
	if len(s.Worlds) > 0 {
		v := spread(worlds, s.Worlds, func(n string) float64 { return iniGet(text, "mapChances", n) })
		v["enabled"] = "true"
		set("mapChances", v)
		set("shiftingEarthDroughtProtection", map[string]string{"enabled": "false"})
		if len(worlds)-len(s.Worlds) < 4 {
			set("shiftingEarthRepeatProtection", map[string]string{"enabled": "false"})
		}
	}
	return text, err
}

// ---- writing everything ----------------------------------------------------

type daybreak struct {
	root string // folder that holds mod/, dll/, tools/ and Daybreak's own .me3
	me3  string // Daybreak's own profile
}

const dataDir, outProfile = "launcher_data", "Daybreak (genere par le launcher).me3"

func findDaybreak(dirs ...string) (*daybreak, error) {
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, "mod", "regulation.bin")); err != nil {
			continue
		}
		l, _ := filepath.Glob(filepath.Join(d, "*.me3"))
		sort.Strings(l)
		best := ""
		for _, f := range l {
			n := strings.ToLower(filepath.Base(f))
			if n == strings.ToLower(outProfile) || strings.Contains(n, "giveup") {
				continue
			}
			if best == "" || strings.Contains(n, "daybreak launcher") {
				best = f
			}
		}
		if best != "" {
			return &daybreak{d, best}, nil
		}
	}
	return nil, errors.New("Dossier Daybreak introuvable : mets le launcher dans le dossier qui contient « mod » et « Daybreak Launcher »")
}

func (d *daybreak) data(p ...string) string {
	return filepath.Join(append([]string{d.root, dataDir}, p...)...)
}

func (d *daybreak) sources() (reg, hks []byte, err error) {
	if reg, err = os.ReadFile(filepath.Join(d.root, "mod", "regulation.bin")); err != nil {
		return
	}
	hks, err = os.ReadFile(filepath.Join(d.root, "mod", "action", "script", "c0000.hks"))
	return
}

// modFile reads and unpacks one of Daybreak's own files.
func (d *daybreak) modFile(p string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(d.root, "mod", filepath.FromSlash(p)))
	if err != nil {
		return nil, err
	}
	return undcx(b)
}

func fingerprint(reg, hks []byte) uint16 {
	c := crc32.Update(crc32.ChecksumIEEE(reg), crc32.IEEETable, hks)
	return uint16(c ^ c>>16)
}

func writeFile(p string, b []byte) error {
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, b) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(p+".tmp", b, 0644); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

var rePkg = regexp.MustCompile(`(?m)^\[\[packages\]\][ \t]*\r?\n(path[ \t]*=[ \t]*['"]mod['"])`)

// write builds the override folder and the me3 profile, and returns the profile's path.
func (d *daybreak) write(s settings, raw []byte, arc func(string) ([]byte, error)) (string, error) {
	s = s.clean()
	_, hks, err := d.sources()
	if err != nil {
		return "", err
	}
	reg, err := openReg(bytes.Clone(raw))
	if err != nil {
		return "", err
	}
	b := &build{reg: reg, hks: hks, rows: map[string]map[int32][]byte{}, text: map[string]map[int]string{}}
	for i, on := range s.Mods {
		if on {
			if err := mods[i].apply(b); err != nil {
				return "", fmt.Errorf("%s : %w", mods[i].Name, err)
			}
		}
	}
	if len(s.Off) > 0 {
		pl, err := applyBosses(reg, s.Off)
		if err != nil {
			return "", err
		}
		b.regChanged = b.regChanged || pl.Changed > 0
	}
	out := d.data("build")
	if err := os.RemoveAll(out); err != nil {
		return "", errors.New("Le jeu est encore ouvert : ferme-le avant de relancer")
	}
	if err := b.finish(d, arc, out); err != nil {
		return "", err
	}
	if b.regChanged {
		e, err := encryptReg(b.reg.raw)
		if err != nil {
			return "", err
		}
		if err := writeFile(filepath.Join(out, "regulation.bin"), e); err != nil {
			return "", err
		}
	}
	if b.hksChanged {
		if err := writeFile(filepath.Join(out, "action", "script", "c0000.hks"), b.hks); err != nil {
			return "", err
		}
	}
	t, err := os.ReadFile(d.me3)
	if err != nil {
		return "", err
	}
	prof := string(t)
	if b.regChanged || b.hksChanged || b.smallIcons || len(b.events)+len(b.inserts)+len(b.text)+len(b.suffix) > 0 {
		if len(rePkg.FindAllString(prof, -1)) != 1 {
			return "", errors.New("le profil .me3 de Daybreak a changé de forme")
		}
		prof = rePkg.ReplaceAllString(prof, "[[packages]]\nid = 'daybreak'\n$1")
		prof = strings.TrimRight(prof, "\r\n ") + "\n\n[[packages]]\nid = 'launcher'\npath = '" + dataDir + "/build'\nload_after = [{ id = 'daybreak', optional = false }]\n"
	}
	if b.ownMusic {
		if ok, err := d.writeMusic(); err != nil {
			return "", err
		} else if ok {
			prof = strings.TrimRight(prof, "\r\n ") + "\n\n[[packages]]\nid = 'musiques'\npath = '" + dataDir + "/musique/jeu'\nload_after = [{ id = 'daybreak', optional = false }]\n"
		}
	}
	if len(s.Lords) > 0 || len(s.Worlds) > 0 || s.Dark >= 0 {
		dll, err1 := os.ReadFile(filepath.Join(d.root, "tools", "ChanceSetter.dll"))
		ini, err2 := os.ReadFile(filepath.Join(d.root, "tools", "ChanceSetter.ini"))
		if err1 != nil || err2 != nil || !strings.Contains(prof, "tools/ChanceSetter.dll") {
			return "", errors.New("ChanceSetter est absent de ton Daybreak : les Seigneurs de la nuit et les cartes ne peuvent pas être réglés")
		}
		txt, err := chanceINI(string(ini), s)
		if err != nil {
			return "", err
		}
		if err := writeFile(d.data("chancesetter", "ChanceSetter.dll"), dll); err != nil {
			return "", err
		}
		if err := writeFile(d.data("chancesetter", "ChanceSetter.ini"), []byte(txt)); err != nil {
			return "", err
		}
		prof = strings.ReplaceAll(prof, "tools/ChanceSetter.dll", dataDir+"/chancesetter/ChanceSetter.dll")
	}
	p := filepath.Join(d.root, outProfile)
	return p, writeFile(p, []byte(prof))
}

func init() {
	if err := json.Unmarshal(catalogJSON, &catalog); err != nil {
		panic(err)
	}
}
