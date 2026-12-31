package main

// The posture bar: a thin white bar right under the health bar of the bosses. It fills up as their
// stance is damaged and is full when they break. The game has the value but never shows it.
//
// Nothing is added to the game and nothing is written in it for this (camera.go does write): a second copy of this program, started
// with the game, reads a few numbers in its memory and draws a small see-through window above it.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type postureSet struct {
	On     bool    `json:"on"`
	Star   bool    `json:"star"`   // a star by the name of the bosses added by Daybreak
	Y      float64 `json:"y"`      // moved down, in thousandths of the height of the picture
	Height float64 `json:"height"` // thickness, same unit
}

func (p postureSet) clean() postureSet {
	in := func(v, lo, hi, def float64) float64 {
		if math.IsNaN(v) || v < lo || v > hi {
			return def
		}
		return v
	}
	p.Y, p.Height = in(p.Y, -40, 40, 0), in(p.Height, 2, 12, 4)
	return p
}

func postureFile(data string) string { return filepath.Join(data, "posture.json") }

func readPosture(data string) (p postureSet) {
	if b, err := os.ReadFile(postureFile(data)); err == nil {
		json.Unmarshal(b, &p)
	}
	return p.clean()
}

// ---- where things are ------------------------------------------------------------

// Two instructions of the game that use the addresses we need. They are searched in the program itself, so
// a small update of the game does not matter; if they are gone, the bar is simply not shown.
const (
	// the interface manager: "if it does not exist yet, make 0x10070 bytes for it"
	codeFeMan = "48 39 1D ?? ?? ?? ?? 75 ?? 4C 8B 05 ?? ?? ?? ?? 4C 89 44 24 ?? 8D 53 10 B9 70 00 01 00 E8"
	// the list of characters
	codeChrMan = "48 8B 0D ?? ?? ?? ?? 48 85 C9 75 2E 48 8D 0D ?? ?? ?? ?? E8 ?? ?? ?? ?? 4C 8B C8 4C 8D 05 ?? ?? ?? ?? BA ?? ?? ?? ?? 48 8D 0D ?? ?? ?? ?? E8 ?? ?? ?? ?? 48 8B 0D ?? ?? ?? ?? 48 8B 16 48 81 C1"
)

// findCode gives the places of b that match a pattern ("??" is any byte), two at most.
func findCode(b []byte, pattern string) (at []int) {
	var want []byte
	var any []bool
	for _, x := range strings.Fields(pattern) {
		v, err := strconv.ParseUint(x, 16, 8)
		want, any = append(want, byte(v)), append(any, err != nil)
	}
	for from := 0; len(at) < 2; {
		i := bytes.Index(b[from:], want[:3])
		if i < 0 || from+i+len(want) > len(b) {
			return
		}
		i += from
		from = i + 1
		ok := true
		for k := 3; k < len(want) && ok; k++ {
			ok = any[k] || b[i+k] == want[k]
		}
		if ok {
			at = append(at, i)
		}
	}
	return
}

type postureAddr struct{ fe, chr, params uint64 } // from the start of the program, 0 when not found

// findPosture reads nightreign.exe on disk.
func findPosture(exe []byte) (a postureAddr, err error) {
	defer guard(&err)
	pe := int(le.Uint32(exe[0x3c:]))
	if string(exe[pe:pe+4]) != "PE\x00\x00" {
		return a, errors.New("pas un programme")
	}
	n, sec := int(le.Uint16(exe[pe+6:])), pe+24+int(le.Uint16(exe[pe+20:]))
	one := func(pattern string) (at uint64) {
		for i := 0; i < n; i++ {
			h := exe[sec+40*i:]
			if le.Uint32(h[36:])&0x20000000 == 0 { // not code
				continue
			}
			va, size, raw := uint64(le.Uint32(h[12:])), int(le.Uint32(h[16:])), int(le.Uint32(h[20:]))
			for _, m := range findCode(exe[raw:raw+size], pattern) {
				if at != 0 {
					return 0 // two places: not sure enough
				}
				at = uint64(int64(va) + int64(m) + 7 + int64(int32(le.Uint32(exe[raw+m+3:]))))
			}
		}
		return
	}
	a.params = one(codeParams)
	if a.fe, a.chr = one(codeFeMan), one(codeChrMan); a.fe == 0 || a.chr == 0 {
		return a, errors.New("version du jeu inconnue")
	}
	return a, nil
}

// ---- reading ---------------------------------------------------------------------

type memory func(at uint64, to []byte) bool

func (m memory) ptr(at uint64) uint64 {
	var b [8]byte
	if at < 0x10000 || !m(at, b[:]) {
		return 0
	}
	return binary.LittleEndian.Uint64(b[:])
}

const (
	feBars, feBarSize, feBarCount = 0xCDE0, 0x68, 3 // boss health bars on screen
	chrSets, chrSetCount          = 0x170B8, 0x85   // groups of characters
)

// bossBars gives, for each of the three health bars, the characters it stands for.
func (m memory) bossBars(feMan uint64) (out [feBarCount]bossBar) {
	fe := m.ptr(feMan)
	if fe == 0 {
		return
	}
	var b [feBarSize * feBarCount]byte
	if !m(fe+feBars, b[:]) {
		return
	}
	for i := range out {
		x := b[i*feBarSize:]
		from, to := le.Uint64(x[0x10:]), le.Uint64(x[0x18:])
		if int32(le.Uint32(x)) == -1 || from == 0 || to <= from || to-from > 16*8 || (to-from)%8 != 0 {
			continue
		}
		h := make([]byte, to-from)
		if !m(from, h) {
			continue
		}
		for ; len(h) >= 8; h = h[8:] {
			if v := le.Uint64(h); uint32(v) != 0xFFFFFFFF && v != 0 {
				out[i].name, out[i].who = int32(le.Uint32(x)), append(out[i].who, v)
			}
		}
	}
	return
}

// character finds the address of a character from its handle, going through every group.
func (m memory) character(chrMan, handle uint64) uint64 {
	man := m.ptr(chrMan)
	if man == 0 {
		return 0
	}
	sets := make([]byte, chrSetCount*8)
	if !m(man+chrSets, sets) {
		return 0
	}
	is := func(c uint64) bool { return c != 0 && m.ptr(c+8) == handle }
	group := func(i int) uint64 {
		s := le.Uint64(sets[i*8:])
		var h [0x20]byte
		if s < 0x10000 || !m(s, h[:]) {
			return 0
		}
		n, list := int(int32(le.Uint32(h[0x10:]))), le.Uint64(h[0x18:])
		if n <= 0 || n > 4096 || list == 0 {
			return 0
		}
		b := make([]byte, n*16)
		if !m(list, b) {
			return 0
		}
		if k := int(handle & 0xFFFFF); k < n && is(le.Uint64(b[k*16:])) {
			return le.Uint64(b[k*16:])
		}
		for k := 0; k < n; k++ {
			if c := le.Uint64(b[k*16:]); is(c) {
				return c
			}
		}
		return 0
	}
	first := int(handle >> 20 & 0xFF)
	if first < chrSetCount {
		if c := group(first); c != 0 {
			return c
		}
	}
	for i := 0; i < chrSetCount; i++ {
		if i != first {
			if c := group(i); c != 0 {
				return c
			}
		}
	}
	return 0
}

// bossBar is one health bar of the game: the name on it and who it stands for.
type bossBar struct {
	name int32
	who  []uint64
}

type stance struct {
	Left, Max float32
	Alive     bool
}

// stance reads what is left of a character's stance. ok is false when the character is gone.
func (m memory) stance(chr, handle uint64) (s stance, ok bool) {
	if chr == 0 || m.ptr(chr+8) != handle {
		return
	}
	bag := m.ptr(chr + 0x190)
	var hp, sa [8]byte
	if bag == 0 || !m(m.ptr(bag)+0x140, hp[:]) || !m(m.ptr(bag+0x40)+0x10, sa[:]) {
		return
	}
	s.Left, s.Max = f32(sa[:], 0), f32(sa[:], 4)
	s.Alive = i32(hp[:], 0) > 0
	if !(s.Max > 0 && s.Max < 1e6) || !(s.Left <= s.Max*1.01) || math.IsNaN(float64(s.Left)) {
		return stance{Alive: s.Alive}, true // this one cannot be broken
	}
	return s, true
}

// fill is how full the bar must be: 0 untouched, 1 broken. show is false when there is nothing to say.
func (s stance) fill() (v float64, show bool) {
	if !s.Alive || s.Max <= 0 {
		return 0, false
	}
	return min(1, max(0, 1-float64(s.Left)/float64(s.Max))), true
}

// ---- where to draw ---------------------------------------------------------------

type rect struct{ x, y, w, h int }

// barRect places the bar under the i-th health bar. Measured on the game's own picture (16:9): the health bar
// goes from 24.07 % to 76.1 % of the width and ends at 80.24 % of the height; the next ones are above it.
func barRect(game rect, i int, p postureSet) rect {
	w, h := game.w, game.h
	if w*9 > h*16 { // the interface stays in 16:9 in the middle of wider screens
		w = h * 16 / 9
	} else if w*9 < h*16 {
		h = w * 9 / 16
	}
	x0, y0 := float64(game.x+(game.w-w)/2), float64(game.y+(game.h-h)/2)
	left, right := x0+.2407*float64(w), x0+.761*float64(w)
	top := y0 + float64(h)*(.8024-float64(i)*60/1080+p.Y/1000)
	return rect{int(math.Round(left)), int(math.Round(top)), int(math.Round(right - left)), max(3, int(math.Round(float64(h)*p.Height/1000)))}
}

// starRect is the star, just left of the name of the boss.
func starRect(game rect, i int, p postureSet) rect {
	b := barRect(game, i, postureSet{Y: 0, Height: 4})
	h := float64(b.w) / .5203 * 9 / 16 // height of the 16:9 picture
	s := int(math.Round(h * .0165))
	return rect{b.x - s - int(math.Round(h*.0045)), int(math.Round(float64(b.y) - h*.0252 - float64(s)/2)), s, s}
}

// paintStar draws a five-pointed gold star with a thin dark edge, so that it shows on any background.
func paintStar(pix []byte, s int) {
	inside := func(x, y, r float64) bool { // r: outer radius
		a := math.Mod(math.Atan2(x, -y)+2*math.Pi, 2*math.Pi/5) - math.Pi/5
		// the edge goes from the tip (radius r) to the inner corner (radius .4 r)
		px, py := math.Hypot(x, y)*math.Cos(math.Abs(a)), math.Hypot(x, y)*math.Sin(math.Abs(a))
		ix, tx, ty := .4*r, r*math.Cos(math.Pi/5), r*math.Sin(math.Pi/5)
		return (tx-ix)*(py-0)-(ty-0)*(px-ix) >= 0
	}
	c := float64(s) / 2
	const n = 4
	for y := 0; y < s; y++ {
		for x := 0; x < s; x++ {
			var in, edge float64
			for k := 0; k < n*n; k++ {
				u, v := float64(x)+(float64(k%n)+.5)/n-c, float64(y)+(float64(k/n)+.5)/n-c*1.05
				if inside(u, v, c*.86) {
					in++
				} else if inside(u, v, c*1.08) {
					edge++
				}
			}
			in, edge = in/(n*n), edge/(n*n)*.7
			o := (y*s + x) * 4
			pix[o], pix[o+1], pix[o+2] = byte(in*122+.5), byte(in*200+.5), byte(in*238+.5)
			pix[o+3] = byte(min(1, in+edge)*255 + .5)
		}
	}
}

// ---- whose fight it is -------------------------------------------------------------

// starNames are the names Daybreak only shows for fights it added. A few names are used for both an old and a
// new fight (Godskin Apostle, Elder Lion...): they are not here, and the enemy itself decides.
var starNames = map[int32]bool{}

// starFights tells apart the enemies of the fights Daybreak added (true) and of the game's own (false).
var starFights = map[uint32]bool{}

func init() {
	for _, id := range []int32{
		902500300, 903050500, 903050501, 903050502, 903050503, 903050504, 903050505, 903050900, 903181400, 903251601,
		903400301, 903400302, 903460600, 903800600, 903800710, 903800800, 904130720, 904130730, 904130740, 904260307,
		904290310, 904470003, 904501600, 904502600, 904503600, 904503700, 904510601, 904510603, 904580600, 904580620,
		904601000, 904630310, 904630320, 904640100, 904680320, 904770000, 904811000, 904956000, 904957000, 904959000,
		904960000, 904964000, 904967000, 904968000, 904972000, 904973000, 904974000, 904975000, 904975001, 904976000,
		904978000, 904979000, 904979200, 904979300, 905040000, 905250600, 905250601, 905250610, 905312000, 905320000,
		905860000, 907100301, 912000060, 902500312, 902500313, 902500314, 903550542, 903700302, 903800700, 903800701,
		903800702, 903800711, 903800712, 904770002, 904770003, 904969000, 904969010, 904970000, 904971000, 905081001,
		905320001,
	} {
		starNames[id] = true
	}
}

func loadStarFights() {
	for _, b := range catalog {
		for _, p := range b.Port {
			if id, ok := p[1].(float64); ok {
				starFights[uint32(id)] = b.Added
			}
		}
	}
}

// added tells whether a health bar belongs to a fight added by Daybreak. The sheet number of an enemy is
// unique, so it is looked for at the start of its data rather than at one exact place.
func (m memory) added(name int32, chrs []uint64) bool {
	var b [0x200]byte
	for _, c := range chrs {
		if c == 0 || !m(c, b[:]) {
			continue
		}
		for o := 0x10; o < len(b); o += 4 {
			if yes, ok := starFights[le.Uint32(b[o:])]; ok {
				return yes
			}
		}
	}
	return starNames[name]
}

// paintBar fills a picture (blue, green, red, alpha, already multiplied) with the bar.
func paintBar(pix []byte, w, h int, fill, flash float64) {
	n := fill * float64(w-2)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			a, c := .62, .05 // the empty part: dark, like the game's
			if x > 0 && x < w-1 && y < h-1 {
				if k := min(1, max(0, n-float64(x-1))); k > 0 {
					a, c = a+(.96-a)*k, c+(.93-c)*k
				}
				if flash > 0 {
					a, c = a+(1-a)*flash, c+(1-c)*flash
				}
			}
			o := (y*w + x) * 4
			v := byte(a*c*255 + .5)
			pix[o], pix[o+1], pix[o+2], pix[o+3] = v, v, v, byte(a*255+.5)
		}
	}
}

// barView smooths what is drawn: the bar glides, and lights up for a moment when the stance breaks.
type barView struct{ shown, last, flash float64 }

func (b *barView) step(target, seconds float64) {
	if b.last > .6 && target < b.last-.5 || target >= 1 && b.last < 1 { // broken: the game refills it at once
		b.flash = 1
	}
	b.last = target
	k := 1 - math.Exp(-seconds*14)
	b.shown += (target - b.shown) * k
	if math.Abs(target-b.shown) < .002 {
		b.shown = target
	}
	b.flash = max(0, b.flash-seconds*1.4)
}

// ---- the launcher's side ---------------------------------------------------------

func (a *app) postureRoutes(m *http.ServeMux) {
	m.HandleFunc("POST /api/posture", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.d == nil {
			fail(w, errors.New("Daybreak n'est pas chargé"))
			return
		}
		p := readPosture(a.d.data())
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&p)
		p = p.clean()
		b, _ := json.Marshal(p)
		if err := writeFile(postureFile(a.d.data()), b); err != nil {
			fail(w, err)
			return
		}
		if (p.On || p.Star) && gameRunning() {
			startPosture(a.d.data())
		}
		reply(w, a.postureView())
	})
}

func (a *app) postureView() map[string]any {
	p := readPosture(a.d.data())
	b, _ := os.ReadFile(a.d.data("posture.txt")) // what the bar said last time
	return map[string]any{"on": p.On, "star": p.Star, "y": p.Y, "height": p.Height, "said": string(b)}
}
