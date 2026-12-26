package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

type heldRelic struct { // enough to find the same relic again later
	Handle uint32  `json:"h"`
	ID     int32   `json:"id"`
	Acq    uint32  `json:"acq"`
	Eff    []int32 `json:"eff"`
}

type savedBuild struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Wish   wish          `json:"wish"`
	Vessel int32         `json:"vessel"`
	Relics [6]*heldRelic `json:"relics"`
}

type buildFile struct {
	Last   wish              `json:"last"`
	Slot   int               `json:"slot"`
	Small  bool              `json:"small"` // the compact view
	Malus  map[string]string `json:"malus"` // drawbacks refused; nil: never chosen
	Builds []savedBuild      `json:"builds"`
}

func (a *app) buildFile() (f buildFile) {
	f.Last, f.Slot = wish{Hero: 8, Lord: -1, Deep: true}, -1
	b, _ := os.ReadFile(a.d.data("builds.json"))
	json.Unmarshal(b, &f)
	f.Last = f.Last.clean()
	if f.Malus == nil {
		f.Malus = firstMalus
	}
	return
}

func (a *app) keepBuilds(f buildFile) error {
	b, _ := json.Marshal(f)
	return writeFile(a.d.data("builds.json"), b)
}

// ready loads the tables once and reads the save again whenever the game has written it.
func (a *app) ready() error {
	if a.fatal != "" || a.d == nil {
		return errors.New("Daybreak n'est pas chargé")
	}
	if a.book == nil && a.bookErr == nil {
		a.book, a.bookErr = a.openBook()
	}
	if a.bookErr != nil {
		return a.bookErr
	}
	if a.weak == nil {
		if reg, err := openReg(a.raw); err == nil {
			a.weak, _ = weaknesses(reg)
		}
	}
	p, err := a.d.saveFile()
	if err != nil {
		return err
	}
	st, err := os.Stat(p)
	if err != nil {
		return err
	}
	if p == a.savePath && st.ModTime().Equal(a.saveAt) {
		return nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	l, err := parseSave(b)
	if err != nil {
		return errors.New("ta sauvegarde n'a pas pu être lue. Si le jeu est en train d'enregistrer, réessaie dans un instant")
	}
	if len(l) == 0 {
		return errors.New("aucun personnage dans la sauvegarde Daybreak : lance une première partie, puis reviens ici")
	}
	a.chars, a.savePath, a.saveAt = l, p, st.ModTime()
	return nil
}

func (a *app) character(slot int) *character {
	for _, c := range a.chars {
		if c.Slot == slot {
			return c
		}
	}
	return a.chars[0]
}

func (bk *relicBook) vessel(id int32) (vessel, bool) {
	for _, v := range bk.vessels {
		if v.ID == id {
			return v, true
		}
	}
	return vessel{}, false
}

// picks turns relic handles into places in the player's list; what no longer fits is left empty.
func (bk *relicBook) picks(ch *character, v vessel, hs [6]uint32) (p [6]int) {
	for s, h := range hs {
		for i, r := range ch.Relics {
			if h == 0 || r.Handle != h || !fits(v, s, bk.relics[r.ID]) {
				continue
			}
			used := false
			for _, x := range p {
				used = used || x == i+1
			}
			if !used {
				p[s] = i + 1
			}
		}
	}
	return
}

func (ch *character) find(h *heldRelic) uint32 {
	if h != nil {
		for _, r := range ch.Relics {
			if r.ID == h.ID && r.Acq == h.Acq && sameEff(r.Eff, h.Eff) {
				return r.Handle
			}
		}
	}
	return 0
}

func sameEff(a, b []int32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

type buildQuery struct {
	Slot   int               `json:"slot"`
	Wish   wish              `json:"wish"`
	Vessel int32             `json:"vessel"`
	Relics [6]uint32         `json:"relics"`
	At     int               `json:"at"`
	Name   string            `json:"name"`
	ID     string            `json:"id"`
	Was    string            `json:"was"` // name of the preset to replace
	Small  bool              `json:"small"`
	Quiet  bool              `json:"quiet"` // do not remember this wish
	Malus  map[string]string `json:"malus"`
}

type swapView struct {
	relicView
	Diff float64 `json:"diff"` // compared with the relic in place now
	Used bool    `json:"used"`
}

// swaps lists every relic that fits a slot, the most useful first.
func (c *chooser) swaps(v vessel, ch *character, pick [6]int, at int) (l []swapView) {
	score := func(p [6]int) float64 {
		var all []*scored
		for _, i := range p {
			if i > 0 {
				for _, e := range ch.Relics[i-1].Eff {
					all = append(all, c.effect(e))
				}
			}
		}
		return c.rate(all)
	}
	now := score(pick)
	type one struct {
		i    int
		diff float64
		used bool
	}
	var os []one
	for i, r := range ch.Relics {
		if i+1 == pick[at] || !fits(v, at, c.bk.relics[r.ID]) {
			continue
		}
		o := one{i: i}
		p := pick
		for s, x := range p {
			if x == i+1 {
				p[s], o.used = 0, true
			}
		}
		p[at] = i + 1
		o.diff = score(p) - now
		os = append(os, o)
	}
	sort.SliceStable(os, func(a, b int) bool { return os[a].diff > os[b].diff })
	for _, o := range os[:min(len(os), 1000)] {
		l = append(l, swapView{c.relicView(ch.Relics, o.i), round1(o.diff), o.used})
	}
	return
}

func (a *app) buildState() map[string]any {
	f := a.buildFile()
	ch := a.character(f.Slot)
	var ss []map[string]any
	for _, s := range styles {
		ss = append(ss, map[string]any{"id": s.ID, "name": s.Name, "text": s.Text})
	}
	var saved []map[string]any
	for _, b := range f.Builds {
		lost := 0
		var hs [6]uint32
		for i, r := range b.Relics {
			if hs[i] = ch.find(r); r != nil && hs[i] == 0 {
				lost++
			}
		}
		saved = append(saved, map[string]any{"id": b.ID, "name": b.Name, "wish": b.Wish, "vessel": b.Vessel, "relics": hs, "lost": lost})
	}
	var game []map[string]any
	for hero := int32(1); hero <= 10; hero++ {
		for _, u := range ch.Presets[hero] {
			game = append(game, map[string]any{"name": u.Name, "hero": hero, "vessel": u.Vessel, "relics": u.Relics, "index": u.Index})
		}
	}
	var lords []string
	for _, l := range a.weak {
		n := l[0].Name
		if i := strings.Index(n, " phase"); i > 0 {
			n = n[:i]
		} else if len(l) > 1 {
			n += " et " + l[1].Name
		}
		lords = append(lords, n)
	}
	guess := map[int32][]string{} // what the build worn now already does
	at := map[uint32][]int32{}
	for _, r := range ch.Relics {
		at[r.Handle] = r.Eff
	}
	for hero, u := range ch.Worn {
		var eff []int32
		for _, h := range u.Relics {
			eff = append(eff, at[h]...)
		}
		if l := a.book.guess(hero, eff); len(l) > 0 {
			guess[hero] = l
		}
	}
	deep := 0
	for _, r := range ch.Relics {
		if a.book.relics[r.ID].Deep {
			deep++
		}
	}
	return map[string]any{"chars": a.chars, "slot": ch.Slot, "name": ch.Name, "count": len(ch.Relics), "deep": deep, "read": a.saveAt.Unix(), "heroes": heroNames, "heroWeapon": heroWeapon, "heroStyle": heroStyle,
		"small": f.Small, "malus": f.Malus, "guess": guess, "styles": ss, "weapons": a.book.weapons, "lords": lords, "last": f.Last, "saved": saved, "game": game, "undo": a.undoable(), "nameMax": presetName}
}

func (a *app) saveState(note string) map[string]any {
	v := map[string]any{"list": a.d.backups(), "keep": keepAuto, "running": gameRunning(), "note": note}
	if p, err := a.d.saveFile(); err != nil {
		v["error"] = err.Error()
	} else if st, err := os.Stat(p); err == nil {
		v["now"], v["file"] = st.ModTime().Unix(), p
	}
	return v
}

func (a *app) buildRoutes(m *http.ServeMux) {
	do := func(path string, f func(q buildQuery, ch *character, c *chooser) (any, error)) {
		m.HandleFunc("POST /api/builds/"+path, func(w http.ResponseWriter, r *http.Request) {
			var q buildQuery
			q.Wish.Lord = -1
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q); err != nil {
				fail(w, err)
				return
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			if err := a.ready(); err != nil {
				fail(w, err)
				return
			}
			q.Wish = q.Wish.clean()
			c := newChooser(a.book, q.Wish, a.weak)
			c.g, _ = a.withGuide() // without it, the general advice still works
			c.refuse(a.buildFile().Malus)
			v, err := f(q, a.character(q.Slot), c)
			if err != nil {
				fail(w, err)
				return
			}
			reply(w, v)
		})
	}
	m.HandleFunc("GET /api/builds", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if err := a.ready(); err != nil {
			fail(w, err)
			return
		}
		reply(w, a.buildState())
	})
	do("propose", func(q buildQuery, ch *character, c *chooser) (any, error) {
		if !q.Quiet {
			f := a.buildFile()
			f.Last, f.Slot = q.Wish, ch.Slot
			f.Last.Lock, f.Last.With, f.Last.Vase = nil, nil, 0 // for this session only
			a.keepBuilds(f)
		}
		return c.propose(ch), nil
	})
	do("improve", func(q buildQuery, ch *character, c *chooser) (any, error) { return c.improve(ch), nil })
	do("strong", func(q buildQuery, ch *character, c *chooser) (any, error) { return c.strong(ch), nil })
	do("sort", func(q buildQuery, ch *character, c *chooser) (any, error) { return a.sortRelics(ch), nil })
	do("malus", func(q buildQuery, ch *character, c *chooser) (any, error) {
		f := a.buildFile()
		if q.Malus != nil {
			f.Malus = map[string]string{}
			for n, v := range q.Malus {
				if len(f.Malus) < 100 && len(n) < 200 && (v == never || v == offset) {
					f.Malus[n] = v
				}
			}
			if err := a.keepBuilds(f); err != nil {
				return nil, err
			}
		}
		return map[string]any{"list": a.maluses(ch, c.g, f.Malus), "worst": worstMalus}, nil
	})
	do("repair", func(q buildQuery, ch *character, c *chooser) (any, error) {
		v, ok := a.book.vessel(q.Vessel)
		if !ok {
			return nil, errors.New("vase inconnu dans cette version de Daybreak")
		}
		p, err := c.repair(ch, v, a.book.picks(ch, v, q.Relics), q.Name)
		if err != nil {
			return nil, err
		}
		return c.view(v, ch.Relics, p, ch.owns(v)), nil
	})
	do("play", func(q buildQuery, ch *character, c *chooser) (any, error) {
		v, ok := a.book.vessel(q.Vessel)
		if !ok {
			return nil, errors.New("vase inconnu dans cette version de Daybreak")
		}
		if a.arms == nil {
			a.arms, _ = a.openArms() // without them, the rest of the guide still stands
		}
		return c.play(c.of(ch.Relics, a.book.picks(ch, v, q.Relics)), a.arms, a.weak), nil
	})
	do("vases", func(q buildQuery, ch *character, c *chooser) (any, error) {
		if err := a.needAtlas(); err != nil {
			return nil, err
		}
		l := []itemGoal{}
		for _, v := range a.atlas.read(a.book, ch).Vases {
			if v.Hero == q.Wish.Hero || v.Hero == 11 {
				l = append(l, v)
			}
		}
		return l, nil
	})
	do("small", func(q buildQuery, ch *character, c *chooser) (any, error) {
		f := a.buildFile()
		f.Small = q.Small
		return map[string]bool{"small": q.Small}, a.keepBuilds(f)
	})
	do("view", func(q buildQuery, ch *character, c *chooser) (any, error) {
		v, ok := a.book.vessel(q.Vessel)
		if !ok {
			return nil, errors.New("vase inconnu dans cette version de Daybreak")
		}
		return c.view(v, ch.Relics, a.book.picks(ch, v, q.Relics), ch.owns(v)), nil
	})
	do("swap", func(q buildQuery, ch *character, c *chooser) (any, error) {
		v, ok := a.book.vessel(q.Vessel)
		if !ok || q.At < 0 || q.At > 5 {
			return nil, errors.New("emplacement inconnu")
		}
		return c.swaps(v, ch, a.book.picks(ch, v, q.Relics), q.At), nil
	})
	do("save", func(q buildQuery, ch *character, c *chooser) (any, error) {
		v, ok := a.book.vessel(q.Vessel)
		n := []rune(strings.TrimSpace(q.Name))
		if !ok || len(n) == 0 {
			return nil, errors.New("donne un nom au build")
		}
		b := savedBuild{Name: string(n[:min(40, len(n))]), Wish: q.Wish, Vessel: v.ID}
		for s, i := range a.book.picks(ch, v, q.Relics) {
			if i > 0 {
				r := ch.Relics[i-1]
				b.Relics[s] = &heldRelic{r.Handle, r.ID, r.Acq, r.Eff}
			}
		}
		f := a.buildFile()
		at := -1
		for i, x := range f.Builds {
			if x.Name == b.Name && x.Wish.Hero == b.Wish.Hero {
				at = i
			}
		}
		if at >= 0 {
			b.ID = f.Builds[at].ID
			f.Builds[at] = b
		} else {
			b.ID = strconv.FormatInt(time.Now().UnixNano(), 36)
			f.Builds = append(f.Builds, b)
		}
		if err := a.keepBuilds(f); err != nil {
			return nil, err
		}
		return a.buildState(), nil
	})
	do("remove", func(q buildQuery, ch *character, c *chooser) (any, error) {
		f := a.buildFile()
		l := f.Builds[:0]
		for _, b := range f.Builds {
			if b.ID != q.ID {
				l = append(l, b)
			}
		}
		f.Builds = l
		if err := a.keepBuilds(f); err != nil {
			return nil, err
		}
		return a.buildState(), nil
	})
	do("clear", func(q buildQuery, ch *character, c *chooser) (any, error) {
		f := a.buildFile()
		f.Builds = nil
		if err := a.keepBuilds(f); err != nil {
			return nil, err
		}
		return a.buildState(), nil
	})
	do("import", func(q buildQuery, ch *character, c *chooser) (any, error) {
		if err := a.inject(q, ch); err != nil {
			return nil, err
		}
		if err := a.ready(); err != nil {
			return nil, err
		}
		return a.buildState(), nil
	})
	do("undo", func(q buildQuery, ch *character, c *chooser) (any, error) {
		if err := a.undoImport(); err != nil {
			return nil, err
		}
		if err := a.ready(); err != nil {
			return nil, err
		}
		return a.buildState(), nil
	})
	m.HandleFunc("GET /api/saves", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.d == nil {
			fail(w, errors.New("Daybreak n'est pas chargé"))
			return
		}
		reply(w, a.saveState(""))
	})
	m.HandleFunc("POST /api/saves/{do}", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ ID, Name string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&q)
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.d == nil {
			fail(w, errors.New("Daybreak n'est pas chargé"))
			return
		}
		var err error
		note := ""
		switch r.PathValue("do") {
		case "add":
			_, err = a.d.addBackup("main", q.Name)
			note = "Copie créée et vérifiée."
		case "restore":
			err = a.d.restore(q.ID)
			note = "Sauvegarde restaurée. L'ancienne a été copiée juste avant, en haut de la liste."
		case "remove":
			err = a.d.removeBackup(q.ID)
			note = "Copie supprimée."
		case "open":
			os.MkdirAll(a.d.data("sauvegardes"), 0755)
			openURL(a.d.data("sauvegardes"))
		default:
			http.NotFound(w, r)
			return
		}
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, a.saveState(note))
	})
}
