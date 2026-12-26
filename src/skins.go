package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Looks of the interface. The backgrounds are cut out of the player's own Daybreak and stay on this computer:
// no picture of the game is shipped with the program.

type theme struct {
	ID   string  `json:"id"`
	Name string  `json:"name"`
	Hue  int     `json:"hue"` // what the blues of the interface become
	Sat  float64 `json:"sat"`
	art  string
}

var skins = []theme{
	{"aube", "Aube", 0, 1, ""},
	{"ronde", "Table ronde", 226, .8, "MENU_Cmn_bg_05.png"},
	{"lueur", "Dernière lueur", 43, .36, "MENU_Cmn_bg_03.png"},
	{"brasier", "Brasier", 17, .72, "MENU_MenuIcon_40460.png"},
	{"orage", "Orage", 279, .7, "MENU_MenuIcon_40461.png"},
	{"abysse", "Abysse", 193, .55, "MENU_MenuIcon_40466.png"},
	{"nuee", "Nuée", 31, .36, "MENU_MenuIcon_40468.png"},
}

const (
	ownSkin     = "perso"
	skinVersion = "1"
)

type look struct {
	ID  string  `json:"id"`
	Hue int     `json:"hue"`
	Sat float64 `json:"sat"`
	Own *theme  `json:"own,omitempty"` // colours of the player's own picture
}

func (d *daybreak) look() look {
	l := look{ID: "aube"}
	b, _ := os.ReadFile(d.data("apparence.json"))
	json.Unmarshal(b, &l)
	return d.fixLook(l)
}

func (d *daybreak) fixLook(l look) look {
	if l.Own != nil {
		l.Own = &theme{ID: ownSkin, Hue: min(max(l.Own.Hue, 0), 360), Sat: min(max(l.Own.Sat, .2), 1)}
	}
	for _, s := range skins {
		if s.ID == l.ID && (s.art == "" || exists(d.data("fonds", s.ID+".jpg"))) {
			l.Hue, l.Sat = s.Hue, s.Sat
			return l
		}
	}
	if l.ID == ownSkin && l.Own != nil && exists(d.data("fonds", ownSkin+".jpg")) {
		l.Hue, l.Sat = l.Own.Hue, l.Own.Sat
		return l
	}
	return look{ID: "aube", Sat: 1, Own: l.Own}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func (d *daybreak) buildSkins() {
	defer func() { recover() }()
	dir := d.data("fonds")
	if v, _ := os.ReadFile(filepath.Join(dir, "version")); string(v) == skinVersion {
		return
	}
	want := map[string]string{}
	for _, s := range skins {
		if s.art != "" {
			want[s.art] = s.ID
		}
	}
	n := 0
	sprites(d, func(s string) bool { return want[s] != "" }, func(s string, img *image.NRGBA) {
		flat := image.NewRGBA(img.Rect) // on black: the page adds it to its own colour
		for i := 0; i+3 < len(img.Pix); i += 4 {
			a := int(img.Pix[i+3])
			for k := 0; k < 3; k++ {
				flat.Pix[i+k] = uint8(int(img.Pix[i+k]) * a / 255)
			}
			flat.Pix[i+3] = 255
		}
		var b bytes.Buffer
		if jpeg.Encode(&b, flat, &jpeg.Options{Quality: 93}) == nil && writeFile(filepath.Join(dir, want[s]+".jpg"), b.Bytes()) == nil {
			n++
		}
	})
	if n == len(want) {
		writeFile(filepath.Join(dir, "version"), []byte(skinVersion))
	}
}

// ---- playing together ------------------------------------------------------------

// checkCode is short enough to be read aloud: same letters, same launcher, same Daybreak, same settings.
func checkCode(s settings, base uint16) string {
	c := crc32.ChecksumIEEE([]byte(fmt.Sprintf("%d %s", version, encodeCode(s, base))))
	t := make([]byte, 4)
	for i := range t { // letters only, without I and O: easy to say
		t[i] = "ABCDEFGHJKLMNPQRSTUVWXYZ"[c%24]
		c /= 24
	}
	return string(t)
}

type codeDiff struct {
	Same  bool     `json:"same"`
	Lines []string `json:"lines"`
}

func names(l []string) string {
	if len(l) > 6 {
		return strings.Join(l[:6], ", ") + fmt.Sprintf(" et %d autres", len(l)-6)
	}
	return strings.Join(l, ", ")
}

// compareCodes says what differs between these settings and a friend's, without changing anything.
func compareCodes(mine, his settings, base, hisBase uint16) (r codeDiff) {
	mine, his, r.Lines = mine.clean(), his.clean(), []string{}
	if base != hisBase {
		r.Lines = append(r.Lines, "Vos fichiers Daybreak sont différents : installez la même version")
	}
	side := func(what, one, two string, a, b map[int]bool, name func(int) string, n int) {
		var x, y []string
		for i := 0; i < n; i++ {
			if a[i] && !b[i] {
				x = append(x, name(i))
			} else if b[i] && !a[i] {
				y = append(y, name(i))
			}
		}
		if x != nil {
			r.Lines = append(r.Lines, what+" "+one+" : "+names(x))
		}
		if y != nil {
			r.Lines = append(r.Lines, what+" "+two+" : "+names(y))
		}
	}
	set := func(l []int) map[int]bool {
		m := map[int]bool{}
		for _, i := range l {
			m[i] = true
		}
		return m
	}
	on := func(l []bool) map[int]bool {
		m := map[int]bool{}
		for i, v := range l {
			m[i] = v
		}
		return m
	}
	side("Mods actifs", "seulement chez toi", "seulement chez ton ami", on(mine.Mods), on(his.Mods), func(i int) string { return mods[i].Name }, len(mods))
	side("Boss coupés", "seulement chez toi", "seulement chez ton ami", set(mine.Off), set(his.Off), func(i int) string { return catalog[i].Name }, len(catalog))
	side("Seigneurs coupés", "seulement chez toi", "seulement chez ton ami", set(mine.Lords), set(his.Lords), func(i int) string { return nightlords[i] }, len(nightlords))
	side("Cartes coupées", "seulement chez toi", "seulement chez ton ami", set(mine.Worlds), set(his.Worlds), func(i int) string { return worlds[i] }, len(worlds))
	if mine.Dark != his.Dark {
		r.Lines = append(r.Lines, "La chance de version Everdark est différente")
	}
	r.Same = len(r.Lines) == 0
	return r
}

// ---- reporting a problem ---------------------------------------------------------

var anyPath = regexp.MustCompile(`(?i)([a-z]:[\\/]|\\\\|/home/|/Users/|/tmp/)[^\r\n"»<>|]*`)

// report is what a player can paste in a bug report. It holds no name, no folder and nothing from the save.
func (a *app) report(seen []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Daybreak Mod Manager %d\n", version)
	fmt.Fprintf(&b, "Daybreak: %s (%04x)\n", strings.TrimSuffix(filepath.Base(a.d.me3), ".me3"), a.base)
	fmt.Fprintf(&b, "Code: %s\n", encodeCode(a.s, a.base))
	var on []string
	for i, m := range a.s.clean().Mods {
		if m {
			on = append(on, mods[i].ID)
		}
	}
	fmt.Fprintf(&b, "Mods: %s\n", strings.Join(on, ", "))
	fmt.Fprintf(&b, "Bosses off: %d, Nightlords off: %d, maps off: %d\n", len(a.s.Off), len(a.s.Lords), len(a.s.Worlds))
	if len(seen) > 0 {
		b.WriteString("Messages:\n")
		for _, s := range seen[max(0, len(seen)-5):] {
			if r := []rune(s); len(r) > 300 {
				s = string(r[:300])
			}
			b.WriteString("- " + oneLine(anyPath.ReplaceAllString(s, "[...]")) + "\n")
		}
	}
	return b.String()
}

func (a *app) skinRoutes(m *http.ServeMux) {
	ready := func(w http.ResponseWriter) bool {
		if a.d == nil || a.raw == nil {
			fail(w, errors.New("Daybreak n'est pas chargé"))
			return false
		}
		return true
	}
	list := func() map[string]any {
		type item struct {
			theme
			Ready bool `json:"ready"`
		}
		var l []item
		for _, s := range skins {
			l = append(l, item{s, s.art == "" || exists(a.d.data("fonds", s.ID+".jpg"))})
		}
		return map[string]any{"list": l, "look": a.d.look(), "own": exists(a.d.data("fonds", ownSkin+".jpg"))}
	}
	m.HandleFunc("GET /api/skins", func(w http.ResponseWriter, r *http.Request) {
		if ready(w) {
			reply(w, list())
		}
	})
	m.HandleFunc("POST /api/skins", func(w http.ResponseWriter, r *http.Request) {
		if !ready(w) {
			return
		}
		var q look
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&q)
		if q.Own == nil {
			q.Own = a.d.look().Own
		}
		b, _ := json.Marshal(a.d.fixLook(q))
		if err := writeFile(a.d.data("apparence.json"), b); err != nil {
			fail(w, err)
			return
		}
		reply(w, list())
	})
	m.HandleFunc("PUT /api/skins/image", func(w http.ResponseWriter, r *http.Request) {
		if !ready(w) {
			return
		}
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<20))
		if err == nil {
			_, err = jpeg.DecodeConfig(bytes.NewReader(b))
		}
		if err != nil {
			fail(w, errors.New("Image illisible : utilise un PNG ou un JPEG"))
			return
		}
		if err := writeFile(a.d.data("fonds", ownSkin+".jpg"), b); err != nil {
			fail(w, err)
			return
		}
		reply(w, true)
	})
	m.HandleFunc("GET /fond/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if a.d == nil || !regexp.MustCompile(`^[a-z]+\.jpg$`).MatchString(id) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, a.d.data("fonds", id))
	})
	m.HandleFunc("POST /api/compare", func(w http.ResponseWriter, r *http.Request) {
		if !ready(w) {
			return
		}
		var q struct{ Code string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q)
		a.mu.Lock()
		defer a.mu.Unlock()
		if t := strings.ToUpper(strings.TrimSpace(q.Code)); len(t) == 4 {
			d := codeDiff{Same: t == checkCode(a.s, a.base), Lines: []string{}}
			reply(w, d)
			return
		}
		s, base, err := decodeCode(q.Code)
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, compareCodes(a.s, s, a.base, base))
	})
	m.HandleFunc("POST /api/report", func(w http.ResponseWriter, r *http.Request) {
		if !ready(w) {
			return
		}
		var q struct{ Seen []string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q)
		a.mu.Lock()
		defer a.mu.Unlock()
		reply(w, a.report(q.Seen))
	})
	m.HandleFunc("POST /api/report/open", func(w http.ResponseWriter, r *http.Request) {
		if updateRepo != "" {
			openURL("https://github.com/" + updateRepo + "/issues/new")
		}
		reply(w, true)
	})
}
