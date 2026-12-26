package main

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
)

// What the player has done and unlocked, read from the event flags of the save, and how the rest is obtained,
// read from Daybreak's own shops, quests and events. What the files do not say is reported as unknown.

type shopLine struct {
	goods, price, stock, release int32
	money                        uint8
}

type questStep struct {
	flag        int
	goal, title string
}

type atlas struct { // the tables behind the page, read once
	shop   []shopLine
	quests [11][]questStep
	lords  []lordFlag
	skins  []skin
}

type lordFlag struct {
	name               string
	open, beaten, dark int // flags; dark: its Everdark version, 0 if none
}

type skin struct {
	hero, goods int32
	name        string
}

const wearGoods = 40000 // EquipParamGoods ids of the heroes' outfits: 40000 + 100 per hero

func (a *app) openAtlas() (t *atlas, err error) {
	defer guard(&err)
	reg, err := openReg(a.raw)
	if err != nil {
		return nil, err
	}
	t = &atlas{}
	sh, err := reg.param("ShopLineupParam")
	if err != nil {
		return nil, err
	}
	for i := range sh.ids {
		if o := sh.offs[i]; sh.b[o+27] == 3 {
			t.shop = append(t.shop, shopLine{i32(sh.b, o+4), i32(sh.b, o+8), i32(sh.b, o+16), i32(sh.b, o+20), sh.b[o+28]})
		}
	}
	text := func(file string, names ...string) (map[string]map[int]string, error) {
		b, err := a.d.modFile(file)
		if err != nil {
			return nil, err
		}
		es, err := bnd4(b)
		if err != nil {
			return nil, err
		}
		out := map[string]map[int]string{}
		for _, n := range names {
			out[n] = map[int]string{}
		}
		for _, e := range es {
			n := strings.TrimSuffix(strings.TrimSuffix(e.name, ".fmg"), "_dlc01")
			if out[n] == nil {
				continue
			}
			m, err := readFMG(e.data)
			if err != nil {
				return nil, err
			}
			for k, v := range m {
				if v != "" {
					out[n][k] = oneLine(v)
				}
			}
		}
		return out, nil
	}
	menu, err := text("msg/engus/menu_dlc01.msgbnd.dcx", "PersonalScenarioObjective", "PersonalScenarioTitle")
	if err != nil {
		return nil, err
	}
	item, err := text("msg/engus/item_dlc01.msgbnd.dcx", "GoodsName")
	if err != nil {
		return nil, err
	}
	ps, err := reg.param("PersonalScenarioParam")
	if err != nil {
		return nil, err
	}
	for i, id := range ps.ids {
		o, hero := ps.offs[i], int(id/1000)
		order := []int{0, 1, 4, 5, 8, 7, 3, 2, 6, 9, 10} // the scenarios are not numbered like the heroes
		if hero < 1 || hero > 10 {
			continue
		}
		q := questStep{flag: int(i32(ps.b, o+8))}
		if v := int(i32(ps.b, o+4)); v > 0 {
			q.goal = menu["PersonalScenarioObjective"][v]
		}
		if v := int(i32(ps.b, o+12)); v > 0 {
			q.title = menu["PersonalScenarioTitle"][v]
			if q.title == "" {
				q.title = "Chapitre"
			}
		}
		if q.flag > 0 {
			t.quests[order[hero]] = append(t.quests[order[hero]], q)
		}
	}
	nb, err := reg.param("NightBossMenuParam")
	if err != nil {
		return nil, err
	}
	names := []string{"Gladius", "Adel", "Gnoster", "Maris", "Libra", "Fulghor", "Caligo", "Heolstor", "Harmonia", "Straghess"}
	for i, id := range nb.ids {
		o := nb.offs[i]
		open, done := int(i32(nb.b, o+12)), int(i32(nb.b, o+16))
		switch {
		case id >= 0 && id < 10:
			t.lords = append(t.lords, lordFlag{name: names[id], open: open, beaten: done})
		case id >= 10 && id < 20 && int(id-10) < len(t.lords):
			t.lords[id-10].dark = done
		}
	}
	for g, n := range item["GoodsName"] {
		if h := (g - wearGoods) / 100; g >= wearGoods && h >= 0 && h < 10 && (g-wearGoods)%100 != 0 && (g-wearGoods)%100 < 70 {
			t.skins = append(t.skins, skin{int32(h + 1), int32(g), n})
		}
	}
	sort.Slice(t.skins, func(a, b int) bool { return t.skins[a].goods < t.skins[b].goods })
	return t, nil
}

// flags reads the event flags of one save.
type flags struct {
	d    []byte
	base int // flags 0-9999; 125 bytes per thousand
}

// Where the thousands of flags sit after the first ten, measured on real saves.
var flagBlock = map[int]int{60: 10, 1009: 1764, 1019: 1765, 1029: 1766}

func (f *flags) on(id int) bool {
	k, r := id/1000, id%1000
	if k >= 10 {
		k = flagBlock[k]
		if k == 0 {
			return false
		}
	}
	o := f.base + k*125 + r/8
	return o < len(f.d) && f.d[o]>>(7-r%8)&1 != 0
}

// findFlags locates them: the shop ticks one flag for each vessel sold, and the save lists the vessels owned.
// Only one place where every flag agrees is accepted.
func (t *atlas) findFlags(ch *character) *flags {
	want := map[int]bool{}
	for _, l := range t.shop {
		if l.stock >= 60000 && l.stock < 61000 && l.goods >= 9600 && l.goods < 10000 {
			r := int(l.stock - 60000)
			want[r] = want[r] || ch.Vessels[l.goods]
		}
	}
	type bit struct {
		at int
		m  byte
	}
	var yes, no []bit
	for r, v := range want {
		b := bit{r / 8, 1 << (7 - r%8)}
		if v {
			yes = append(yes, b)
		} else {
			no = append(no, b)
		}
	}
	if len(yes) < 2 || len(yes)+len(no) < 30 {
		return nil // too little to recognise anything
	}
	at := -1
next:
	for p := 1250; p+1767*125 < len(ch.raw); p++ {
		for _, b := range yes {
			if ch.raw[p+b.at]&b.m == 0 {
				continue next
			}
		}
		for _, b := range no {
			if ch.raw[p+b.at]&b.m != 0 {
				continue next
			}
		}
		if at >= 0 {
			return nil
		}
		at = p
	}
	if at < 0 {
		return nil
	}
	return &flags{ch.raw, at - 1250}
}

type heroGoal struct {
	Hero int32  `json:"hero"`
	On   bool   `json:"on"`
	How  string `json:"how,omitempty"`
}

type lordGoal struct {
	Name string `json:"name"`
	Icon int    `json:"icon"`
	On   bool   `json:"on"`
	Dark int    `json:"dark"` // -1: does not exist, 0: not beaten, 1: beaten
	How  string `json:"how,omitempty"`
}

type itemGoal struct {
	Hero  int32    `json:"hero"`
	ID    int32    `json:"id"`
	Name  string   `json:"name"`
	Icon  int      `json:"icon,omitempty"`
	Slots *[6]int8 `json:"slots,omitempty"`
	On    bool     `json:"on"`
	Ready bool     `json:"ready"` // can be bought right now
	How   string   `json:"how"`
	Price string   `json:"price,omitempty"`
}

type questGoal struct {
	Hero    int32    `json:"hero"`
	State   string   `json:"state"` // non, encours, fini
	Chapter int      `json:"chapter"`
	Of      int      `json:"of"`
	Now     string   `json:"now,omitempty"`
	Done    []string `json:"done"`
	steps   int
}

type progress struct {
	Known  bool        `json:"known"`
	Heroes []heroGoal  `json:"heroes"`
	Lords  []lordGoal  `json:"lords"`
	Vases  []itemGoal  `json:"vases"`
	Skins  []itemGoal  `json:"skins"`
	Quests []questGoal `json:"quests"`
}

const unknownHow = "Pas déterminé dans les fichiers"

// condition words a flag that opens something in a shop.
func condition(f int32) (string, bool) {
	switch f {
	case 0:
		return "", true
	case 110, 6045, 6046:
		return "après ton premier Seigneur battu", true
	case 115:
		return "à l'étape qui ouvre le combat contre Heolstor", true
	case 6048:
		return "après les sept premiers Seigneurs, de Gladius à Caligo", true
	case 160:
		return "après Heolstor", true
	case 162:
		return "après Straghess", true
	case 6031, 6037, 6038, 6039:
		return "dès que le personnage est débloqué", true
	case 6050, 6051, 6052:
		return "après ton deuxième Seigneur battu", true
	case 6055, 6056, 6057:
		return "après Heolstor", true
	case 6063, 6064, 6065:
		return "après un Seigneur battu et une étape de la Table ronde que les fichiers ne nomment pas", true
	}
	return "à une étape pas déterminée dans les fichiers", false
}

func (t *atlas) sold(goods int32, f *flags, where func(shopLine) string) (how, price string, ready bool) {
	for _, l := range t.shop {
		if l.goods != goods || l.price <= 0 || l.money != 4 && l.money != 5 {
			continue
		}
		p := fmt.Sprintf("%d murk", l.price)
		if l.money == 5 {
			p = fmt.Sprintf("%d Sovereign Sigils", l.price)
		}
		if price != "" { // the same thing for another money
			if !strings.Contains(price, strings.SplitN(p, " ", 2)[1]) {
				price += " ou " + p
			}
			continue
		}
		price, how = p, "En vente au "+where(l)
		if c, _ := condition(l.release); c != "" {
			how += ", " + c
		}
		ready = f != nil && (l.release == 0 || f.on(int(l.release)))
	}
	return
}

func (t *atlas) read(bk *relicBook, ch *character) (p progress) {
	f := t.findFlags(ch)
	p.Known = f != nil
	where := func(l shopLine) string {
		if l.money == 5 {
			return "Collector Signboard"
		}
		return "Small Jar Bazaar"
	}
	unlock := map[int32]int{4: 6031, 6: 6037, 9: 6038, 10: 6039}
	for h := int32(1); h <= 10; h++ {
		g := heroGoal{Hero: h, On: unlock[h] == 0 || f != nil && f.on(unlock[h])}
		if !g.On {
			g.How = unknownHow
		}
		p.Heroes = append(p.Heroes, g)
	}
	for i, l := range t.lords {
		g := lordGoal{Name: l.name, Icon: i, Dark: -1}
		if f != nil {
			g.On = f.on(l.beaten)
		}
		if l.dark > 0 && l.dark != l.beaten {
			g.Dark = 0
			if f != nil && f.on(l.dark) {
				g.Dark = 1
			}
		}
		if f != nil && !g.On && l.open > 0 && !f.on(l.open) {
			g.How = "Pas encore ouvert"
			switch {
			case i > 0 && i < 7:
				g.How = "S'ouvre après ton premier Seigneur battu"
			case i == 7:
				g.How = "S'ouvre après plusieurs Seigneurs battus"
			}
		}
		p.Lords = append(p.Lords, g)
	}
	for _, v := range bk.vessels {
		s := v.Slot
		g := itemGoal{Hero: v.Hero, ID: v.ID, Name: v.Name, Icon: v.Icon, Slots: &s, On: ch.owns(v)}
		if g.On {
			g.How = "Débloqué"
		} else if g.How, g.Price, g.Ready = t.sold(v.Goods, f, where); g.How == "" {
			switch {
			case strings.HasSuffix(v.Name, "Chalice"):
				g.How = "Récompense de la quête personnelle de " + heroNames[v.Hero]
			case v.ID == 19000 && ch.Vessels[9650]:
				g.How = "Tu as la version du jeu d'origine. Daybreak utilise la sienne, et le moment où il l'échange n'est pas déterminé"
			case v.ID == 19000:
				g.How, g.Price, g.Ready = t.sold(9650, f, where)
			default:
				g.How = unknownHow
			}
		}
		p.Vases = append(p.Vases, g)
	}
	for _, s := range t.skins {
		g := itemGoal{Hero: s.hero, ID: s.goods, Name: s.name, On: ch.Vessels[s.goods]}
		if g.On {
			g.How = "Débloquée"
		} else if g.How, g.Price, g.Ready = t.sold(s.goods, f, where); g.How != "" {
			g.How = strings.Replace(g.How, " au Small Jar Bazaar", " dans la boutique des tenues", 1)
		} else if s.goods%100 == 30 {
			g.How = "Récompense de la quête personnelle de " + heroNames[s.hero]
		} else {
			g.How = unknownHow
		}
		p.Skins = append(p.Skins, g)
	}
	for h := int32(1); h <= 10; h++ {
		q := questGoal{Hero: h, State: "non", Done: []string{}}
		l := t.quests[h]
		last := -1
		for i, s := range l {
			if s.title != "" {
				q.Of++
			}
			if f != nil && f.on(s.flag) {
				last, q.steps = i, q.steps+1
				if s.title != "" {
					q.Chapter = q.Of
				}
			}
		}
		for i, s := range l {
			if i <= last && s.goal != "" && f.on(s.flag) {
				if i == last {
					q.Now = s.goal
				} else {
					q.Done = append(q.Done, s.goal)
				}
			}
		}
		switch {
		case last < 0:
		case q.Chapter == q.Of:
			q.State = "fini"
			if q.Now != "" {
				q.Done, q.Now = append(q.Done, q.Now), ""
			}
		default:
			q.State = "encours"
		}
		p.Quests = append(p.Quests, q)
	}
	return
}

type news struct {
	When   int64       `json:"when"`
	Relics []relicView `json:"relics"`
	Count  int         `json:"count"`
	Gone   int         `json:"gone"`
	Lines  []string    `json:"lines"`
}

// since tells what changed between an older save and now.
func (t *atlas) since(bk *relicBook, old, now *character, a, b progress) (n news) {
	n.Relics, n.Lines = []relicView{}, []string{}
	key := func(r relic) string { return fmt.Sprint(r.ID, r.Acq, r.Eff) }
	had, has := map[string]bool{}, map[string]bool{}
	for _, r := range old.Relics {
		had[key(r)] = true
	}
	c := newChooser(bk, wish{Hero: 8, Lord: -1}.clean(), nil)
	for i, r := range now.Relics {
		has[key(r)] = true
		if !had[key(r)] {
			if n.Count++; len(n.Relics) < 40 {
				n.Relics = append(n.Relics, c.relicView(now.Relics, i))
			}
		}
	}
	for k := range had {
		if !has[k] {
			n.Gone++
		}
	}
	add := func(f string, v ...any) { n.Lines = append(n.Lines, fmt.Sprintf(f, v...)) }
	if a.Known && b.Known {
		for i, h := range b.Heroes {
			if h.On && !a.Heroes[i].On {
				add("%s débloqué", heroNames[h.Hero])
			}
		}
		for i, l := range b.Lords {
			if l.On && !a.Lords[i].On {
				add("%s battu pour la première fois", l.Name)
			}
			if l.Dark == 1 && a.Lords[i].Dark != 1 {
				add("%s battu en version Everdark", l.Name)
			}
		}
		for i, q := range b.Quests {
			o := a.Quests[i]
			switch {
			case q.State == "fini" && o.State != "fini":
				add("Quête de %s terminée", heroNames[q.Hero])
			case q.Chapter > o.Chapter:
				add("Quête de %s : chapitre %d atteint", heroNames[q.Hero], q.Chapter)
			case q.steps > o.steps:
				add("Quête de %s : une étape de plus", heroNames[q.Hero])
			}
		}
	}
	for i, v := range b.Vases {
		if v.On && !a.Vases[i].On {
			add("Vase débloqué : %s", v.Name)
		}
	}
	for i, v := range b.Skins {
		if v.On && !a.Skins[i].On {
			add("Tenue débloquée : %s (%s)", v.Name, heroNames[v.Hero])
		}
	}
	return
}

func (a *app) needAtlas() error {
	if a.atlas == nil {
		t, err := a.openAtlas()
		if err != nil {
			return errors.New("les tables de quêtes et de boutiques de cette version de Daybreak n'ont pas pu être lues")
		}
		a.atlas = t
	}
	return nil
}

func (a *app) progressRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/progress", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if err := a.ready(); err != nil {
			fail(w, err)
			return
		}
		if err := a.needAtlas(); err != nil {
			fail(w, err)
			return
		}
		ch := a.character(a.buildFile().Slot)
		now := a.atlas.read(a.book, ch)
		out := map[string]any{"name": ch.Name, "read": a.saveAt.Unix(), "heroes": heroNames, "now": now}
		// The copies made before each launch are the past.
		type point struct {
			ID   string `json:"id"`
			When int64  `json:"when"`
			Name string `json:"name"`
		}
		ps := []point{}
		for _, b := range a.d.backups() {
			if len(ps) < 15 {
				ps = append(ps, point{b.ID, b.When, b.Name})
			}
		}
		out["points"] = ps
		id, found := r.URL.Query().Get("from"), false
		for _, p := range ps {
			if id != "" && id != p.ID {
				continue
			}
			f, err := a.d.backupPath(p.ID)
			if err != nil {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			l, err := parseSave(b)
			if err != nil {
				continue
			}
			for _, o := range l {
				if o.Slot == ch.Slot && o.Name == ch.Name {
					n := a.atlas.since(a.book, o, ch, a.atlas.read(a.book, o), now)
					n.When = p.When
					out["news"], out["from"] = n, p.ID
					found = n.Count+n.Gone+len(n.Lines) > 0
				}
			}
			if id != "" || found { // copies equal to the save say nothing: go further back
				break
			}
		}
		reply(w, out)
	})
}
