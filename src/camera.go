package main

// The live camera: how the camera follows an enemy the player is locked on, changed while the game runs.
//
// The game keeps these settings in a table (LockCamParam), one row per kind of enemy. The helper that draws
// the posture bar writes the chosen values in the copy of that table the running game has in memory. No file
// is changed: closing the game is enough to get everything back.

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type cameraSet struct {
	On   bool    `json:"on"`
	View string  `json:"view"` // normal, high, wide, mine
	Dist float64 `json:"dist"` // times the game's distance
	Up   float64 `json:"up"`   // metres added to the height the camera turns around
	Low  float64 `json:"low"`  // the lowest it may go, in degrees: -40 brushes the ground, 0 stays level
	Tilt float64 `json:"tilt"` // times how much it follows the head of the enemy up and down
	Fov  float64 `json:"fov"`  // degrees added to the field of view
	All  bool    `json:"all"`  // ordinary enemies and exploration too
	Test int64   `json:"test"` // until then, the camera of a large boss is used everywhere
}

var cameraViews = []struct {
	id  string
	set cameraSet
}{
	{"normal", cameraSet{Dist: 1, Low: -90, Tilt: 1}},
	{"high", cameraSet{Dist: 1.1, Up: .6, Low: -10, Tilt: .7}},
	{"wide", cameraSet{Dist: 1.35, Up: .3, Low: -20, Tilt: .5, Fov: 4}},
	{"mine", cameraSet{}},
}

func (c cameraSet) clean() cameraSet {
	in := func(v *float64, lo, hi, def float64) {
		if math.IsNaN(*v) || *v < lo || *v > hi {
			*v = def
		}
	}
	in(&c.Dist, .6, 2, 1.1)
	in(&c.Up, -.5, 2, .4)
	in(&c.Low, -40, 10, -15)
	in(&c.Tilt, 0, 1.5, .8)
	in(&c.Fov, -10, 20, 0)
	for _, v := range cameraViews {
		if v.id == c.View {
			return c
		}
	}
	c.View = "high"
	return c
}

// use gives the values of the chosen view.
func (c cameraSet) use() cameraSet {
	for _, v := range cameraViews {
		if v.id == c.View && v.id != "mine" {
			c.Dist, c.Up, c.Low, c.Tilt, c.Fov = v.set.Dist, v.set.Up, v.set.Low, v.set.Tilt, v.set.Fov
		}
	}
	return c
}

func cameraFile(data string) string { return filepath.Join(data, "camera.json") }

func readCamera(data string) cameraSet {
	c := cameraSet{View: "high", Dist: 1.1, Up: .4, Low: -15, Tilt: .8}
	if b, err := os.ReadFile(cameraFile(data)); err == nil {
		json.Unmarshal(b, &c)
	}
	return c.clean()
}

func writeCamera(data string, c cameraSet) error {
	b, _ := json.Marshal(c)
	return writeFile(cameraFile(data), b)
}

// camRow is the start of a row: distance, lowest angle, how much it follows up and down, height, lock range,
// field of view.
type camRow [6]float32

func (r camRow) sane() bool {
	in := func(v, lo, hi float32) bool { return v >= lo && v <= hi }
	return in(r[0], .1, 60) && in(r[1], -90, 90) && in(r[2], 0, 2) && in(r[3], -20, 60) && in(r[4], 0, 500) && in(r[5], 10, 120)
}

// a typical large boss, for trying the camera on the training dummy
var bigCam = camRow{5.5, -40, .3, 1.84, 15, 48}

func (c cameraSet) testing() bool { return c.Test > time.Now().Unix() }
func (c cameraSet) wanted() bool  { return c.On || c.testing() }

// change gives a row as it must be for these settings, from Daybreak's own values. Rows below 1000 are the
// camera without a large enemy; those from 1000 to 1999, and from 10000, belong to special moments.
func (c cameraSet) change(id int32, r camRow) camRow {
	near, foe := id >= 0 && id < 1000, id >= 2000 && id < 10000
	big, test := foe && r[0] >= 4.8, c.testing()
	if !c.wanted() || !near && !foe || !big && !c.All && !test {
		return r
	}
	if test && !big {
		r = camRow{bigCam[0], bigCam[1], bigCam[2], bigCam[3], r[4], bigCam[5]}
	}
	c = c.use()
	between := func(v, lo, hi, was float64) float32 { // never pushes further a value the game already has out there
		return float32(max(min(lo, was), min(max(hi, was), v)))
	}
	was := [6]float64{}
	for i, v := range r {
		was[i] = float64(v)
	}
	r[0] = between(was[0]*c.Dist, 1.5, 13, was[0])
	if !near || test { // without a lock, the player looks up as high as he wants
		r[1] = float32(max(was[1], c.Low))
		r[2] = between(was[2]*c.Tilt, 0, 1, was[2])
	}
	r[3] = between(was[3]+c.Up, .4, 6, was[3])
	r[5] = between(was[5]+c.Fov, 32, 72, was[5])
	return r
}

// ---- the table in the running game -------------------------------------------------

const codeParams = "48 8B 0D ?? ?? ?? ?? 45 33 C0 41 8D 50 01 E8" // "the tables, please"

const (
	camCap, camIn = 0x988, 0x80 // from the list of tables to the table itself
	camRowSize    = 0x80
)

type camTable struct {
	at  uint64
	ids []int32
	off []uint64
}

// cameraTable finds the table and checks that it is the right one before anything is written in it.
func (m memory) cameraTable(params uint64) (t camTable, ok bool) {
	at := m.ptr(params)
	for _, o := range []uint64{camCap, camIn, camIn} {
		if at == 0 {
			return
		}
		at = m.ptr(at + o)
	}
	var h [0x40]byte
	if at == 0 || !m(at, h[:]) {
		return
	}
	n, typ := int(le.Uint16(h[0xA:])), le.Uint64(h[0x10:])
	if typ > at { // an address instead of a distance
		typ -= at
	}
	var name [18]byte
	if n < 100 || n > 2000 || typ > 1<<20 || !m(at+typ, name[:]) || string(name[:]) != "LOCK_CAM_PARAM_ST\x00" {
		return
	}
	b := make([]byte, n*24)
	if !m(at+0x40, b) {
		return
	}
	t.at = at
	last := int32(-1)
	for ; len(b) > 0; b = b[24:] {
		id, off := i32(b, 0), le.Uint64(b[8:])
		if id <= last || off < 0x40 || off > 1<<20 {
			return camTable{}, false
		}
		last = id
		t.ids, t.off = append(t.ids, id), append(t.off, off)
	}
	for i := 1; i < n; i++ {
		if t.off[i]-t.off[i-1] != camRowSize {
			return camTable{}, false
		}
	}
	return t, t.ids[0] == 0
}

func (m memory) camRows(t camTable) (out []camRow, ok bool) {
	b := make([]byte, len(t.ids)*camRowSize)
	if len(b) == 0 || !m(t.at+t.off[0], b) {
		return
	}
	for i := range t.ids {
		var r camRow
		for k := range r {
			r[k] = f32(b, i*camRowSize+4*k)
		}
		if !r.sane() {
			return nil, false
		}
		out = append(out, r)
	}
	return out, true
}

// liveCamera keeps the running game on the chosen settings. The game's own values are noted before the first
// change, in a file too: they are still known if this program is started again during the same game.
type liveCamera struct {
	read   memory
	write  func(at uint64, b []byte) bool
	params uint64
	file   string // where the game's own values are noted
	game   string // which run of the game they belong to
	table  camTable
	own    []camRow         // what was there before the first change
	base   map[int32]camRow // Daybreak's own values, whatever the mods of the launcher did to them
	fault  bool
}

type camNote struct {
	Game string
	At   uint64
	Rows []camRow
}

// cameraBase reads the rows of the installed Daybreak.
func cameraBase(root string) map[int32]camRow {
	b, err := os.ReadFile(filepath.Join(root, "mod", "regulation.bin"))
	if err != nil {
		return nil
	}
	if b, err = decryptReg(b); err != nil {
		return nil
	}
	reg, err := openReg(b)
	if err != nil {
		return nil
	}
	p, err := reg.param("LockCamParam")
	if err != nil {
		return nil
	}
	out := map[int32]camRow{}
	for i, id := range p.ids {
		var r camRow
		for k := range r {
			r[k] = f32(p.b, p.offs[i]+4*k)
		}
		if r.sane() {
			out[int32(id)] = r
		}
	}
	return out
}

// nextView is the F8 key: the four views, one after the other.
func nextView(data string) {
	c := readCamera(data)
	for i, v := range cameraViews {
		if v.id == c.View {
			c.View = cameraViews[(i+1)%len(cameraViews)].id
			break
		}
	}
	writeCamera(data, c)
}

// noted: an earlier copy of this program changed the camera of this very game.
func (l *liveCamera) noted() bool {
	var n camNote
	b, err := os.ReadFile(l.file)
	return err == nil && json.Unmarshal(b, &n) == nil && n.Game == l.game
}

// apply returns true once the game has what was asked.
func (l *liveCamera) apply(c cameraSet) bool {
	if l.fault {
		return false
	}
	t, ok := l.read.cameraTable(l.params)
	if !ok {
		return false // still loading
	}
	now, ok := l.read.camRows(t)
	if !ok {
		l.fault = true
		return false
	}
	if l.own == nil || l.table.at != t.at || len(l.own) != len(now) {
		l.table, l.own = t, now
		var n camNote
		if b, err := os.ReadFile(l.file); err == nil && json.Unmarshal(b, &n) == nil && n.Game == l.game && n.At == t.at && len(n.Rows) == len(now) {
			l.own = n.Rows
		} else if b, err := json.Marshal(camNote{l.game, t.at, now}); err != nil || writeFile(l.file, b) != nil {
			l.own = nil
			return false // nothing is changed if it cannot be put back
		}
	}
	for i, id := range t.ids {
		want := l.own[i]
		if c.wanted() {
			if b, ok := l.base[id]; ok {
				want = b
			}
			want = c.change(id, want)
		}
		if want == now[i] || !want.sane() {
			continue
		}
		var b [24]byte
		for k, v := range want {
			binary.LittleEndian.PutUint32(b[4*k:], math.Float32bits(v))
		}
		if !l.write(t.at+t.off[i], b[:]) {
			l.fault = true
			return false
		}
	}
	return true
}

// ---- the launcher's side -----------------------------------------------------------

func (a *app) cameraRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/live", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.d == nil {
			fail(w, errors.New("Daybreak n'est pas chargé"))
			return
		}
		reply(w, map[string]any{"camera": a.cameraView(), "posture": a.postureView()})
	})
	m.HandleFunc("POST /api/camera", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.d == nil {
			fail(w, errors.New("Daybreak n'est pas chargé"))
			return
		}
		c := readCamera(a.d.data())
		var q struct {
			Try *bool `json:"try"`
		}
		b, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<12))
		json.Unmarshal(b, &c)
		if json.Unmarshal(b, &q); q.Try != nil {
			if c.Test = 0; *q.Try {
				c.Test = time.Now().Add(10 * time.Minute).Unix()
			}
		}
		if err := writeCamera(a.d.data(), c.clean()); err != nil {
			fail(w, err)
			return
		}
		if c.wanted() && gameRunning() {
			startPosture(a.d.data())
		}
		reply(w, a.cameraView())
	})
}

func (a *app) cameraView() map[string]any {
	c := readCamera(a.d.data())
	said, _ := os.ReadFile(a.d.data("camera.txt"))
	views := map[string]any{}
	for _, v := range cameraViews[:3] {
		s := v.set
		views[v.id] = map[string]float64{"dist": s.Dist, "up": s.Up, "low": max(-40, s.Low), "tilt": s.Tilt, "fov": s.Fov}
	}
	return map[string]any{"on": c.On, "view": c.View, "dist": c.Dist, "up": c.Up, "low": c.Low, "tilt": c.Tilt, "fov": c.Fov,
		"all": c.All, "views": views, "trying": c.testing(), "running": gameRunning(), "said": string(said)}
}
