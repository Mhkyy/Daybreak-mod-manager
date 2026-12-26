package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// ---- how long a boss fight took ---------------------------------------------------------
//
// Scripts cannot write a number in a message, so there is one ready-made line per second up to 20 minutes.
// A small clock made of event flags counts the seconds, and the matching line is picked at the end.

const (
	clockSec    = 9400 // 6 flags: seconds
	clockMin    = 9406 // 5 flags: minutes
	clockRun    = 9411
	clockDone   = 9412
	clockKill   = 9413 // set by Daybreak's own "enemy felled" script, see below
	clockMode   = 9414 // 4 flags: field boss, night 1, night 2, Nightlord
	clockEvent  = 77301
	clockLines  = 9980000
	clockRow    = 20001 // clear of the rows Daybreak has
	clockMax    = 20
	barA, barB  = 5000, 5001 // on while a field boss has its health bar on screen
	felledEvent = 90015002
)

func patchClock(b *build) error {
	set := func(f, v int) instr { return op(2003, 66, 0, f, v) }
	skip := func(n, state, f int) instr { return op(1003, 1, int8(n), int8(state), int8(0), int8(0), f) } // skip n lines if the flag is in this state
	when := func(g, state, f int) instr { return op(3, 0, int8(g), int8(state), int8(0), int8(0), f) }
	join := func(to, g int) instr { return op(0, 0, int8(to), int8(1), int8(g), int8(0)) }
	restart := op(1000, 4, int8(1))
	jump := func(l int) instr { return op(1000, 103, int8(l)) }
	label := func(l int32) instr { return op(1014, l) }

	// start and end flags of each kind of fight
	type kind struct{ on, end, end2 int }
	kinds := []kind{{0, clockKill, 0}, {7501, 7502, 0}, {7506, 7507, 0}, {7511, 7512, 7513}}

	code := []instr{op(2000, 2, 0), skip(1, 0, clockRun), jump(1)}
	// waiting for a fight
	for f := clockSec; f <= clockMode+3; f++ {
		code = append(code, set(f, 0))
	}
	code = append(code, when(0, 0, barA), when(0, 0, barB), when(-1, 1, barA), when(-1, 1, barB))
	for i, k := range kinds[1:] {
		code = append(code, when(i+1, 1, k.on), when(i+1, 0, k.end))
		if k.end2 != 0 {
			code = append(code, when(i+1, 0, k.end2))
		}
		code = append(code, join(-1, i+1))
	}
	code = append(code, join(0, -1), set(clockRun, 1))
	for i := len(kinds) - 1; i > 0; i-- {
		k := kinds[i]
		code = append(code, skip(3, 0, k.on), skip(2, 1, k.end), set(clockMode+i, 1), restart)
	}
	code = append(code, set(clockMode, 1), restart)

	// one second of a fight
	code = append(code, label(1), op(1, 0, int8(-1), int8(0), int8(0), int8(0), 0.97))
	g := 1
	either := func(m, state, f int) {
		code = append(code, when(g, 1, clockMode+m), when(g, state, f), join(-1, g))
		g++
	}
	for m, k := range kinds {
		either(m, 1, k.end)
		if k.end2 != 0 {
			either(m, 1, k.end2)
		}
	}
	code = append(code, join(0, -1))
	for m, k := range kinds {
		for _, e := range []int{k.end, k.end2} {
			if e != 0 {
				code = append(code, skip(2, 0, clockMode+m), skip(1, 0, e), jump(4))
			}
		}
	}
	// given up: the bar is gone without a kill, or the fight is not this one any more
	code = append(code, skip(4, 0, clockMode), skip(3, 1, barA), skip(2, 1, barB), set(clockRun, 0), restart)
	for m, k := range kinds[1:] {
		code = append(code, skip(3, 0, clockMode+m+1), skip(2, 1, k.on), set(clockRun, 0), restart)
	}
	count := func(first, bits int, done int) {
		for i := 0; i < bits; i++ {
			code = append(code, skip(2, 1, first+i), set(first+i, 1), jump(done), set(first+i, 0))
		}
	}
	count(clockSec, 6, 2)
	code = append(code, label(2))
	for i := 5; i > 1; i-- { // 60 = 111100
		code = append(code, skip(1, 1, clockSec+i), jump(3))
	}
	for i := 5; i > 1; i-- {
		code = append(code, set(clockSec+i, 0))
	}
	count(clockMin, 5, 3)
	code = append(code, label(3), restart)
	// victory: let the game's own banner go first
	code = append(code, label(4), op(1001, 0, 6.0), set(clockDone, 1), op(1001, 0, 3.0), set(clockRun, 0), restart)
	b.events = append(b.events, event{clockEvent, code})

	for m := 0; m < clockMax; m++ {
		c := []instr{op(2000, 2, 0), when(0, 0, clockDone), when(1, 1, clockDone)}
		for i := 0; i < 5; i++ {
			c = append(c, when(1, m>>i&1, clockMin+i))
		}
		c = append(c, join(0, 1))
		var tree func(bit, base int) []instr
		tree = func(bit, base int) []instr {
			if bit < 0 {
				if base >= 60 {
					return []instr{jump(0), jump(0)}
				}
				n := m*60 + base
				return []instr{op(2003, 100, clockRow+n, 0, 0, -1), jump(0)}
			}
			off, on := tree(bit-1, base), tree(bit-1, base+1<<bit)
			return append(append([]instr{skip(len(off), 1, clockSec+bit)}, off...), on...)
		}
		c = append(append(c, tree(5, 0)...), label(0), restart)
		b.events = append(b.events, event{clockEvent + 1 + m, c})
		for s := 0; s < 60; s++ {
			n := m*60 + s
			if err := b.addLog(clockRow+n, clockLines+n, fmt.Sprintf("Boss defeated in %d:%02d", m, s)); err != nil {
				return err
			}
		}
	}
	// Daybreak's script for a felled boss waits five seconds, then shows its banner: tell our clock right away
	b.inserts = append(b.inserts, insert{felledEvent, instr{1001, 0, op(1001, 0, 5.0).args}, 2, set(clockKill, 1)})
	b.regChanged = true
	return nil
}

type insert struct {
	event int
	mark  instr // goes in front of this line
	nth   int   // the nth time it appears
	code  instr
}

// insertCode adds one line to an event of a script, keeping the event's parameters on the right lines.
func insertCode(d []byte, x insert) (out []byte, err error) {
	defer guard(&err)
	h := func(i int) int { return i64(d, 16+i*8) }
	bad := fmt.Errorf("le script %d de Daybreak a changé : le mod doit être adapté", x.event)
	if !bytes.HasPrefix(d, []byte("EVD\x00")) || h(4) != 0 || h(5) != h(3)+h(2)*32 && h(5) != h(13) {
		return nil, bad
	}
	args := d[h(13) : h(13)+h(12)]
	for e := 0; e < h(0); e++ {
		o := h(1) + e*48
		if i64(d, o) != x.event {
			continue
		}
		n, at := i64(d, o+8), h(3)+i64(d, o+16)
		seen, pos := 0, -1
		for i := 0; i < n; i++ {
			q := d[at+i*32:]
			if i32(q, 0) == x.mark.bank && i32(q, 4) == x.mark.id && i64(q, 8) == len(x.mark.args) && (len(x.mark.args) == 0 || bytes.Equal(args[i64(q, 16):][:len(x.mark.args)], x.mark.args)) {
				if seen++; seen == x.nth {
					pos = i
				}
			}
		}
		if pos < 0 {
			return nil, bad
		}
		line := le.AppendUint32(nil, uint32(x.code.bank))
		line = le.AppendUint32(line, uint32(x.code.id))
		line = le.AppendUint64(line, uint64(len(x.code.args)))
		line = le.AppendUint64(line, uint64(len(args)))
		line = le.AppendUint64(line, ^uint64(0))
		cut := at + pos*32
		extra := append(bytes.Clone(x.code.args), make([]byte, (16-len(x.code.args)%16)%16)...)
		cut2 := h(13) + h(12)
		out = append(append(append(append(bytes.Clone(d[:cut]), line...), d[cut:cut2]...), extra...), d[cut2:]...)
		put := func(o, v int) { le.PutUint64(out[o:], uint64(v)) }
		// every table after the cut moves
		for i := 1; i < 16; i++ {
			if i == 1 || i == 3 || i == 5 || i == 7 || i == 9 || i == 11 || i == 13 || i == 15 {
				v := h(i)
				if v >= cut2 && i != 13 {
					v += 32 + len(extra)
				} else if v > cut {
					v += 32
				}
				put(16+i*8, v)
			}
		}
		put(16+2*8, h(2)+1)
		put(16+12*8, h(12)+len(extra))
		put(o+8, n+1)
		for k := 0; k < h(0); k++ {
			if q := h(1) + k*48; h(3)+i64(d, q+16) > cut || h(3)+i64(d, q+16) == cut && k != e {
				put(q+16, i64(d, q+16)+32)
			}
		}
		np, po := i64(d, o+24), i64(out, 16+9*8)+i64(d, o+32)
		for k := 0; k < np; k++ {
			if v := i64(out, po+k*32); v >= pos {
				put(po+k*32, v+1)
			}
		}
		le.PutUint32(out[12:], uint32(len(out)))
		return out, nil
	}
	return nil, bad
}

// ---- lighter impacts ------------------------------------------------------------------------

// patchImpacts shows the game's own smallest version of every weapon impact.
func patchImpacts(b *build) error {
	p, err := b.reg.param("HitEffectSfxParam")
	if err != nil {
		return err
	}
	n := 0
	for _, o := range p.offs { // per damage type: normal, small, large, two special ones
		for k := 0; k < 4; k++ {
			r := p.b[o+k*20 : o+k*20+20]
			normal, small, large := i32(r, 0), i32(r, 4), i32(r, 8)
			if small <= 0 || normal != small+1 || large != small+2 {
				continue
			}
			for _, at := range []int{0, 8, 12, 16} {
				if i32(r, at) > small && i32(r, at) <= small+4 {
					copy(r[at:at+4], r[4:8])
				}
			}
			n++
		}
	}
	if n < 300 {
		return errors.New("cette version de Daybreak a changé les impacts : le mod doit être adapté")
	}
	b.regChanged = true
	return nil
}

// ---- great enemies on the map from the first day ----------------------------------------------

const (
	flagLocated = 7517 // Daybreak and the game raise it on day 2: every marked boss then shows its icon
	flagNoMarks = 7811 // expeditions that have no such marks
	logLocated  = 11281
	revealEvent = 77351
)

func patchReveal(b *build) error {
	stop := func(f int) instr { return op(1003, 2, int8(0), int8(1), int8(0), int8(0), f) }
	b.reveal = true
	b.events = append(b.events, event{revealEvent, []instr{ // the same steps as on day 2, only earlier
		op(3, 0, int8(0), int8(1), int8(0), int8(0), flagStarted),
		op(1001, 0, 5.0),
		stop(flagNoMarks),
		stop(flagLocated),
		op(2003, 100, logLocated, localPlayer, 0, -1),
		op(2003, 69, 0, flagLocated, 1),
		op(1000, 4, int8(0))}})
	return nil
}

// ---- a felled boss gets everyone back on their feet ---------------------------------------------

const (
	rescueFlag   = 9418
	rescueEvent  = 77361
	rescueEffect = 102121 // "revive after boss victory", already used for night bosses and Nightlords
)

func patchRescue(b *build) error {
	set := func(v int) instr { return op(2003, 66, 0, rescueFlag, v) }
	code := []instr{op(2000, 2, 0), set(0), op(3, 0, int8(0), int8(1), int8(0), int8(0), rescueFlag)}
	for i := 0; i < 10; i++ { // the effect lasts an instant: repeat it, in case the player is still falling
		code = append(code, op(2004, 8, localPlayer, rescueEffect), op(1001, 0, 0.3))
	}
	code = append(code, op(1000, 4, int8(1)))
	b.events = append(b.events, event{rescueEvent, code})
	// Only once the game itself shows its victory banner. The scripts also end without a banner when a boss
	// dies away from this player: that path, which jumps to the label below, must not bring anyone back.
	for _, e := range []int{90015002, 90015025, 90015407} {
		b.inserts = append(b.inserts, insert{e, instr{bank: 1014}, 1, set(1)})
	}
	for _, e := range []int{90035013, 90045002} { // no such path here: just before the kill is counted
		b.inserts = append(b.inserts, insert{e, op(2003, 101, 1), 1, set(1)})
	}
	return nil
}

// ---- every boss of the map, with a smaller icon for the ordinary ones --------------------------

const (
	iconSheet  = "menu/01_common_h.tpf.dcx"
	iconAtlas  = "sb_menuicon_1"
	iconScale  = .62
	fieldEvent = 90015000 // runs for every boss standing on the map
)

// The ordinary boss icon and its "mutated" twin: left, top, size. The great ones have their own.
var smallIcons = [][3]int{{640, 720, 112}, {984, 2328, 120}}

func patchAllBosses(b *build) error {
	// Daybreak shows the icon when the fight starts; the same line at the start of the script shows it at once
	mark := op(4, 9, int8(1), 0, int8(3), int8(4), int8(0), int8(0), 1.0)
	b.inserts = append(b.inserts, insert{fieldEvent, mark, 1, op(2003, 114, int8(0), int8(1))})
	b.smallIcons = !b.reveal // both boxes together: every boss, with the game's own icons
	b.events = slices.DeleteFunc(b.events, func(e event) bool { return e.id == revealEvent })
	return nil
}

// shrinkIcons redraws the ordinary boss icons smaller, in the middle of their own square.
func shrinkIcons(tpf []byte) (err error) {
	defer guard(&err)
	tx, err := readTPF(tpf)
	if err != nil {
		return err
	}
	for _, t := range tx {
		if t.name != iconAtlas {
			continue
		}
		d := t.dds
		if string(d[84:88]) != "DX10" || i32(d, 128) != 98 || i32(d, 12) != 4096 || i32(d, 16) != 4096 {
			break
		}
		px := d[148:]
		for _, q := range smallIcons {
			x0, y0, n := q[0], q[1], q[2]
			src := make([][4]float64, n*n) // colour already multiplied by its opacity
			for by := 0; by < n; by += 4 {
				for bx := 0; bx < n; bx += 4 {
					var c [16][4]byte
					bc7(px[((y0+by)/4*1024+(x0+bx)/4)*16:], &c)
					for i, p := range c {
						a := float64(p[3]) / 255
						src[(by+i/4)*n+bx+i%4] = [4]float64{float64(p[0]) * a, float64(p[1]) * a, float64(p[2]) * a, a}
					}
				}
			}
			at := func(x, y int) [4]byte {
				var s [4]float64
				const k = 4 // samples per side
				for i := 0; i < k*k; i++ {
					u := (float64(x)+(float64(i%k)+.5)/k-float64(n)/2)/iconScale + float64(n)/2
					v := (float64(y)+(float64(i/k)+.5)/k-float64(n)/2)/iconScale + float64(n)/2
					if u < 0 || v < 0 || int(u) >= n || int(v) >= n {
						continue
					}
					for c, w := range src[int(v)*n+int(u)] {
						s[c] += w / (k * k)
					}
				}
				if s[3] < 1./255 {
					return [4]byte{}
				}
				return [4]byte{byte(min(255, s[0]/s[3]+.5)), byte(min(255, s[1]/s[3]+.5)), byte(min(255, s[2]/s[3]+.5)), byte(min(255, s[3]*255+.5))}
			}
			for by := 0; by < n; by += 4 {
				for bx := 0; bx < n; bx += 4 {
					var c [16][4]byte
					for i := range c {
						c[i] = at(bx+i%4, by+i/4)
					}
					e := encodeBC7(c)
					copy(px[((y0+by)/4*1024+(x0+bx)/4)*16:], e[:])
				}
			}
		}
		return nil
	}
	return errors.New("cette version de Daybreak a changé les icônes de la carte : le mod doit être adapté")
}

// encodeBC7 packs 16 pixels in "mode 6": two colours with opacity and sixteen steps between them.
func encodeBC7(c [16][4]byte) (out [16]byte) {
	// the two colours: the ends of the block along its main direction
	var mean, dir [4]float64
	for _, p := range c {
		for k := range p {
			mean[k] += float64(p[k]) / 16
		}
	}
	dir = [4]float64{1, 1, 1, 1}
	for i := 0; i < 8; i++ {
		var next [4]float64
		top := 0.0
		for _, p := range c {
			dot := 0.0
			for k := range p {
				dot += (float64(p[k]) - mean[k]) * dir[k]
			}
			for k := range p {
				next[k] += dot * (float64(p[k]) - mean[k])
			}
		}
		for _, v := range next {
			top = max(top, v, -v)
		}
		if top == 0 {
			break
		}
		for k := range next {
			dir[k] = next[k] / top
		}
	}
	lo, hi, len2 := 0.0, 0.0, 0.0
	for _, v := range dir {
		len2 += v * v
	}
	for _, p := range c {
		dot := 0.0
		for k := range p {
			dot += (float64(p[k]) - mean[k]) * dir[k]
		}
		lo, hi = min(lo, dot/len2), max(hi, dot/len2)
	}
	var end [2][4]int // 7 bits, plus one low bit shared by the four channels
	var low [2]int
	for e, t := range []float64{lo, hi} {
		best := -1.0
		for bit := 0; bit < 2; bit++ {
			var q [4]int
			miss := 0.0
			for k := range q {
				v := max(0, min(255, mean[k]+dir[k]*t))
				q[k] = max(0, min(127, int((v-float64(bit))/2+.5)))
				miss += (float64(q[k]*2+bit) - v) * (float64(q[k]*2+bit) - v)
			}
			if best < 0 || miss < best {
				best, end[e], low[e] = miss, q, bit
			}
		}
	}
	steps := [16]int{0, 4, 9, 13, 17, 21, 26, 30, 34, 38, 43, 47, 51, 55, 60, 64}
	var idx [16]int
	for i, p := range c {
		best := -1
		for s, w := range steps {
			miss := 0
			for k := range p {
				v := ((64-w)*(end[0][k]*2+low[0]) + w*(end[1][k]*2+low[1]) + 32) >> 6
				miss += (v - int(p[k])) * (v - int(p[k]))
			}
			if best < 0 || miss < best {
				best, idx[i] = miss, s
			}
		}
	}
	if idx[0] > 7 { // the first step is stored without its top bit
		end[0], end[1] = end[1], end[0]
		low[0], low[1] = low[1], low[0]
		for i := range idx {
			idx[i] = 15 - idx[i]
		}
	}
	at := 0
	put := func(v, n int) {
		for i := 0; i < n; i++ {
			out[at/8] |= byte(v>>i&1) << (at % 8)
			at++
		}
	}
	put(1<<6, 7)
	for k := 0; k < 4; k++ {
		put(end[0][k], 7)
		put(end[1][k], 7)
	}
	put(low[0], 1)
	put(low[1], 1)
	for i, v := range idx {
		if i == 0 {
			put(v, 3)
		} else {
			put(v, 4)
		}
	}
	return
}

// writeIcons puts the redrawn sheet in the build. It is large, so it is only made once per Daybreak version.
func (d *daybreak) writeIcons(out string) error {
	from := filepath.Join(d.root, "mod", filepath.FromSlash(iconSheet))
	i, err := os.Stat(from)
	if err != nil {
		return errors.New("icônes de Daybreak introuvables")
	}
	kept := d.data("icones", fmt.Sprintf("carte-2-%d-%d.dcx", i.Size(), i.ModTime().Unix()))
	if _, err := os.Stat(kept); err != nil {
		os.RemoveAll(d.data("icones"))
		file, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		old, err := undcx(file)
		if err != nil {
			return err
		}
		raw := bytes.Clone(old)
		if err = shrinkIcons(raw); err != nil {
			return err
		}
		// The game stops at the menu when this sheet comes back in another format, so its own is kept.
		b, err := patchKrak(file, old, raw)
		if err != nil {
			return err
		}
		if err = writeFile(kept, b); err != nil {
			return err
		}
	}
	to := filepath.Join(out, filepath.FromSlash(iconSheet))
	os.MkdirAll(filepath.Dir(to), 0755)
	if os.Link(kept, to) == nil {
		return nil
	}
	return copyFile(kept, to)
}
