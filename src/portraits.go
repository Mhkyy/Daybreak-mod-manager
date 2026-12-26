package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

type studio struct {
	d     *daybreak
	arc   *archives
	npc   *param
	names map[int]string
	mats  map[string][]byte
}

// file reads one of the game's files, Daybreak's version first.
func (s *studio) file(p string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(s.d.root, "mod", filepath.FromSlash(p)))
	if err != nil {
		if s.arc == nil {
			return nil, err
		}
		if b, err = s.arc.read(p); err != nil {
			return nil, err
		}
	}
	return undcx(b)
}

func newStudio(d *daybreak, gameDir string, raw []byte) (*studio, error) {
	s := &studio{d: d, names: map[int]string{}, mats: map[string][]byte{}}
	reg, err := openReg(raw)
	if err != nil {
		return nil, err
	}
	if s.npc, err = reg.param("NpcParam"); err != nil {
		return nil, err
	}
	if gameDir != "" {
		if s.arc, err = openArchives(gameDir); err != nil {
			s.arc = nil
		}
	}
	if b, err := s.file("msg/engus/item_dlc01.msgbnd.dcx"); err == nil {
		es, _ := bnd4(b)
		for _, e := range es {
			if strings.HasPrefix(e.name, "NpcName") {
				m, _ := readFMG(e.data)
				for k, v := range m {
					s.names[k] = strings.ReplaceAll(v, "\n", " ")
				}
			}
		}
	}
	for _, n := range []string{"allmaterial", "allmaterial_dlc01"} {
		if b, err := s.file("material/" + n + ".matbinbnd.dcx"); err == nil {
			es, _ := bnd4(b)
			for _, e := range es {
				s.mats[strings.ToLower(strings.TrimSuffix(e.name, ".matbin"))] = e.data
			}
		}
	}
	return s, nil
}

type actor struct {
	entity int
	model  string
	npc    int
}

// actors lists the enemies one variation of a site map places.
func actors(d []byte, variation int) (out []actor, err error) {
	defer guard(&err)
	var models []string
	type raw struct{ mi, ent, npc int }
	var rs []raw
	for o := 0x10; ; {
		n := int(i32(d, o+4))
		kind, next := wstr(d, i64(d, o+8)), i64(d, o+16+(n-1)*8)
		for k := 0; k < n-1; k++ {
			p := i64(d, o+16+k*8)
			switch {
			case strings.HasPrefix(kind, "MODEL"):
				models = append(models, wstr(d, p+i64(d, p)))
			case strings.HasPrefix(kind, "PARTS"):
				if i32(d, p+12) != 2 {
					continue
				}
				co, to := p+i64(d, p+0x60), p+i64(d, p+0x68)
				if v := int(i32(d, co+0x44)); v == -1 || v == variation {
					rs = append(rs, raw{int(i32(d, p+20)), int(le.Uint32(d[co:])), int(i32(d, to+12))})
				}
			}
		}
		if next == 0 {
			break
		}
		o = next
	}
	for _, r := range rs {
		if r.mi >= 0 && r.mi < len(models) && models[r.mi] != "c1000" && r.npc > 0 {
			out = append(out, actor{r.ent, models[r.mi], r.npc})
		}
	}
	return
}

// resolve finds the model (and, for sites Daybreak leaves untouched, the name) of a catalog entry.
func (s *studio) resolve(b boss) (as []actor, name string) {
	for _, p := range b.Port {
		as = append(as, actor{0, p[0].(string), int(p[1].(float64))})
	}
	if len(as) > 0 {
		return
	}
	m := b.Sites[0]
	id := fmt.Sprintf("m%02d_%02d_00_00", m[0]/100, m[0]%100)
	d, err := s.file("map/mapstudio/" + id + ".msb.dcx")
	if err != nil {
		return
	}
	all, _ := actors(d, m[1])
	bars := map[int]string{}
	if e, err := s.file("event/" + id + ".emevd.dcx"); err == nil {
		for o := 0; o+8 <= len(e); o += 4 {
			if v := int(i32(e, o+4)); v > 1000000 && s.names[v] != "" {
				bars[int(i32(e, o))] = s.names[v]
			}
		}
	}
	var titles []string
	for pass := 0; pass < 3; pass++ { // enemies with a boss bar first, then scripted ones, then the rest
		for _, a := range all {
			t := bars[a.entity]
			if pass == 0 && t != "" || pass == 1 && t == "" && a.entity != 0 || pass == 2 && a.entity == 0 {
				as = append(as, a)
				if t != "" && !strings.Contains(strings.Join(titles, "|"), t) {
					titles = append(titles, t)
				}
			}
		}
	}
	return as, strings.Join(titles, " & ")
}

func (s *studio) mask(npc int) uint32 {
	for i, id := range s.npc.ids {
		if int(id) == npc {
			o := s.npc.offs[i] + 330

			return dispMask(s.npc.b[o:])
		}
	}
	return 0
}

func (s *studio) portrait(a actor) ([]byte, error) {
	b, err := s.file("chr/" + a.model + ".chrbnd.dcx")
	if err != nil {
		return nil, err
	}
	es, err := bnd4(b)
	if err != nil {
		return nil, err
	}
	var ms []mesh
	var tx []texFile
	for _, e := range es {
		switch n := strings.ToLower(e.name); {
		case strings.HasSuffix(n, ".flver") && ms == nil:
			if ms, err = readFLVER(e.data); err != nil {
				return nil, err
			}
		case strings.HasSuffix(n, ".tpf"):
			t, _ := readTPF(e.data)
			tx = append(tx, t...)
		}
	}
	// a variant such as c4511 often borrows the textures of its base model c4510
	from := []string{a.model, a.model[:4] + "0"}
	for _, m := range ms { // or names another model's textures outright
		if len(m.own) > 5 && m.own[0] == 'c' && m.own[5] == '_' && !slices.Contains(from, m.own[:5]) {
			from = append(from, m.own[:5])
		}
	}
	for _, m := range from {
		for _, suf := range []string{"_h", "_l"} {
			if t, err := s.file("chr/" + m + suf + ".texbnd.dcx"); err == nil {
				te, _ := bnd4(t)
				for _, e := range te {
					if strings.HasSuffix(strings.ToLower(e.name), ".tpf") {
						x, _ := readTPF(e.data)
						tx = append(tx, x...)
					}
				}
				break
			}
		}
	}
	dm := assignTextures(ms, tx, s.mats, s.mask(a.npc))
	if len(dm) == 0 {
		return nil, fmt.Errorf("modèle %s vide", a.model)
	}
	return jpg(render(dm, bestYaw(dm))), nil
}

// bestYaw turns long creatures (dragons, beasts) further to the side.
func bestYaw(ms []drawMesh) float64 {
	lo, hi := [3]float64{1e9, 1e9, 1e9}, [3]float64{-1e9, -1e9, -1e9}
	for _, m := range ms {
		for _, i := range m.index {
			if int(i) < len(m.pos) {
				for c := range lo {
					lo[c], hi[c] = math.Min(lo[c], float64(m.pos[i][c])), math.Max(hi[c], float64(m.pos[i][c]))
				}
			}
		}
	}
	if hi[2]-lo[2] > 1.5*(hi[1]-lo[1]) {
		return 0.85
	}
	return 0.45
}

type gallery struct {
	mu    sync.Mutex
	Done  int            `json:"done"`
	Total int            `json:"total"`
	Err   string         `json:"err"`
	Names map[int]string `json:"names"`
	Have  map[int]bool   `json:"have"`
}

const portraitVersion = "2"

// run draws every missing portrait in the background; they are kept for the next start.
func (g *gallery) run(d *daybreak, gameDir string, raw []byte) {
	set := func(f func()) { g.mu.Lock(); f(); g.mu.Unlock() }
	dir := d.data("portraits")
	if v, _ := os.ReadFile(filepath.Join(dir, "version")); string(v) != portraitVersion {
		os.RemoveAll(dir)
	}
	os.MkdirAll(dir, 0755)
	todo := []boss{}
	names := map[int]string{}
	if b, err := os.ReadFile(filepath.Join(dir, "names.json")); err == nil {
		json.Unmarshal(b, &names)
	}
	skipped := map[int]bool{}
	if b, err := os.ReadFile(filepath.Join(dir, "none.json")); err == nil {
		json.Unmarshal(b, &skipped)
	}
	set(func() {
		g.Names, g.Have, g.Total, g.Done = names, map[int]bool{}, len(catalog), 0
	})
	for _, b := range catalog {
		if _, err := os.Stat(filepath.Join(dir, fmt.Sprint(b.ID, ".jpg"))); err == nil {
			set(func() { g.Have[b.ID] = true; g.Done++ })
		} else if skipped[b.ID] {
			set(func() { g.Done++ })
		} else {
			todo = append(todo, b)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "kind0.jpg")); err != nil {
		lordArt(d, dir)
	}
	if len(todo) == 0 {
		return
	}
	if gameDir == "" {
		set(func() {
			g.Err = "Jeu introuvable : les portraits manquants ne peuvent pas être créés"
			g.Done = g.Total
		})
		return
	}
	s, err := newStudio(d, gameDir, raw)
	if err != nil {
		set(func() { g.Err = err.Error(); g.Done = g.Total })
		return
	}
	if s.arc == nil {
		set(func() { g.Err = "Archives du jeu illisibles : seuls les boss ajoutés par Daybreak ont un portrait" })
	}
	var wg sync.WaitGroup
	jobs := make(chan boss)
	for w := 0; w < 3; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for b := range jobs {
				s.one(g, dir, b, skipped, set)
			}
		}()
	}
	for _, b := range todo {
		jobs <- b
	}
	close(jobs)
	wg.Wait()
	g.mu.Lock()
	n, _ := json.Marshal(g.Names)
	k, _ := json.Marshal(skipped)
	g.mu.Unlock()
	os.WriteFile(filepath.Join(dir, "names.json"), n, 0644)
	if s.arc != nil {
		os.WriteFile(filepath.Join(dir, "none.json"), k, 0644)
	}
	os.WriteFile(filepath.Join(dir, "version"), []byte(portraitVersion), 0644)
}

func (s *studio) one(g *gallery, dir string, b boss, skipped map[int]bool, set func(func())) {
	ok, drawable := false, true
	name := ""
	func() {
		defer func() { recover() }() // one broken model must not stop the others
		as, n := s.resolve(b)
		name = n
		drawable = len(as) == 0
		for _, a := range as {
			drawable = drawable || a.model != "c0000"
		}
		for _, a := range as {
			if a.model == "c0000" { // player characters have no body of their own
				continue
			}
			if j, err := s.portrait(a); err == nil && writeFile(filepath.Join(dir, fmt.Sprint(b.ID, ".jpg")), j) == nil {
				ok = true
				return
			}
		}
	}()
	set(func() {
		if name != "" && b.Note == "auto" {
			g.Names[b.ID] = name
		}
		if ok {
			g.Have[b.ID] = true
		} else if !drawable {
			skipped[b.ID] = true // nothing to draw, no need to try again next time
		}
		g.Done++
	})
}

var reSprite = regexp.MustCompile(`<SubTexture ([^>]*?)/?>`)
var reAttr = regexp.MustCompile(`(\w+)="([^"]*)"`)

// sprites finds images by name in Daybreak's menu textures and hands each one over.
func sprites(d *daybreak, want func(string) bool, got func(name string, img *image.NRGBA)) {
	for _, f := range []string{"01_common_h", "21_common_dlc01_h"} {
		read := func(ext string) []byte {
			b, err := os.ReadFile(filepath.Join(d.root, "mod", "menu", f+ext))
			if err != nil {
				return nil
			}
			b, _ = undcx(b)
			return b
		}
		lay := read(".sblytbnd.dcx")
		if lay == nil {
			continue
		}
		es, _ := bnd4(lay)
		var tx []texFile
		for _, e := range es {
			var sheet *tex
			for _, m := range reSprite.FindAllSubmatch(e.data, -1) {
				a := map[string]string{}
				for _, q := range reAttr.FindAllSubmatch(m[1], -1) {
					a[string(q[1])] = string(q[2])
				}
				if !want(a["name"]) {
					continue
				}
				if tx == nil {
					if tx, _ = readTPF(read(".tpf.dcx")); tx == nil {
						return
					}
				}
				if sheet == nil {
					for _, t := range tx {
						if t.name == strings.ToLower(strings.TrimSuffix(e.name, ".layout")) {
							sheet, _ = decodeDDSMax(t.dds, 1<<14)
						}
					}
				}
				if sheet == nil {
					break
				}
				n := func(k string) int { v, _ := strconv.Atoi(a[k]); return v }
				x0, y0, w, h := n("x"), n("y"), n("width"), n("height")
				if x0 < 0 || y0 < 0 || w <= 0 || h <= 0 || x0+w > sheet.w || (y0+h)*sheet.w*4 > len(sheet.pix) {
					continue
				}
				img := image.NewNRGBA(image.Rect(0, 0, w, h))
				for y := 0; y < h; y++ {
					copy(img.Pix[y*img.Stride:][:w*4], sheet.pix[((y0+y)*sheet.w+x0)*4:])
				}
				got(a["name"], img)
			}
		}
	}
}

// lordArt cuts the ten Nightlord emblems and the damage icons out of the menu textures.
func lordArt(d *daybreak, dir string) {
	defer func() { recover() }()
	want := map[string]string{}
	for i := range nightlords {
		want[fmt.Sprintf("MENU_MenuIcon_%d.png", 41820+i)] = fmt.Sprintf("lord%d.jpg", i)
	}
	for i := 0; i < 11; i++ { // magic fire lightning holy, poison rot bleed death frost sleep madness
		want[fmt.Sprintf("MENU_MenuIcon_%d.png", 42600+i)] = fmt.Sprintf("kind%d.jpg", i)
	}
	sprites(d, func(n string) bool { return want[n] != "" }, func(n string, s *image.NRGBA) {
		img := image.NewRGBA(s.Rect)
		draw.Draw(img, img.Rect, image.NewUniform(color.RGBA{14, 20, 30, 255}), image.Point{}, draw.Src)
		draw.Draw(img, img.Rect, s, image.Point{}, draw.Over)
		writeFile(filepath.Join(dir, want[n]), jpg(img))
	})
}

const artVersion = "1"

// Where each character's head is on the picture, from the left, in thousandths.
var heroFace = [11]int{0, 375, 520, 590, 390, 520, 500, 500, 510, 430, 430}

// buildArt cuts the pictures of the characters, relics and vessels out of the player's own Daybreak.
func (d *daybreak) buildArt(bk *relicBook) {
	defer func() { recover() }()
	dir := d.data("vignettes")
	if v, _ := os.ReadFile(filepath.Join(dir, "version")); string(v) == artVersion {
		return
	}
	want := map[string]string{}
	for i := 1; i <= 10; i++ {
		want[fmt.Sprintf("MENU_Ch_%02d.png", i)] = fmt.Sprintf("hero%d.jpg", i)
	}
	add := func(id int) { want[fmt.Sprintf("MENU_ItemIcon_%05d.png", id)] = fmt.Sprintf("objet%d.png", id) }
	for _, r := range bk.relics {
		add(r.Icon)
	}
	for _, v := range bk.vessels {
		add(v.Icon)
	}
	n := 0
	sprites(d, func(s string) bool { return want[s] != "" }, func(s string, img *image.NRGBA) {
		to := filepath.Join(dir, want[s])
		if k := strings.TrimSuffix(strings.TrimPrefix(want[s], "hero"), ".jpg"); k != want[s] && strings.HasSuffix(want[s], ".jpg") {
			i, _ := strconv.Atoi(k)
			w, h := 640, 800
			x := min(max(0, img.Rect.Dx()*heroFace[i]/1000-w/2), img.Rect.Dx()-w)
			small := image.NewRGBA(image.Rect(0, 0, w/2, h/2))
			for y := 0; y < h/2; y++ {
				for z := 0; z < w/2; z++ {
					var c [3]int
					for j := 0; j < 4; j++ {
						p := img.NRGBAAt(x+z*2+j%2, y*2+j/2)
						c[0], c[1], c[2] = c[0]+int(p.R), c[1]+int(p.G), c[2]+int(p.B)
					}
					small.SetRGBA(z, y, color.RGBA{uint8(c[0] / 4), uint8(c[1] / 4), uint8(c[2] / 4), 255})
				}
			}
			writeFile(to, jpg(small))
		} else {
			var b bytes.Buffer
			png.Encode(&b, img)
			writeFile(to, b.Bytes())
		}
		n++
	})
	if n > 20 {
		writeFile(filepath.Join(dir, "version"), []byte(artVersion))
	}
}
