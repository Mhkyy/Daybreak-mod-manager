package main

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/klauspost/compress/zstd"
)

// ---- event scripts (EMEVD) --------------------------------------------------

type instr struct {
	bank, id int32
	args     []byte
}

type event struct {
	id   int
	code []instr
}

func op(bank, id int32, args ...any) instr {
	var b []byte
	for _, a := range args {
		switch v := a.(type) {
		case int8:
			b = append(b, byte(v))
		case byte:
			b = append(b, v)
		case int:
			b = append(b, make([]byte, (4-len(b)%4)%4)...)
			b = le.AppendUint32(b, uint32(int32(v)))
		case float64:
			b = append(b, make([]byte, (4-len(b)%4)%4)...)
			b = le.AppendUint32(b, math.Float32bits(float32(v)))
		}
	}
	return instr{bank, id, append(b, make([]byte, (4-len(b)%4)%4)...)}
}

// addEvents appends events to a script and starts them from event 0, the script's entry point.
func addEvents(d []byte, evs []event) (out []byte, err error) {
	defer guard(&err)
	if !bytes.HasPrefix(d, []byte("EVD\x00")) || i64(d, 16+4*8) != 0 {
		return nil, errors.New("script d'événements inattendu")
	}
	h := func(i int) int { return i64(d, 16+i*8) }
	ec, eo, io := h(0), h(1), h(3)
	args := bytes.Clone(d[h(13) : h(13)+h(12)])
	put := func(b []byte, v ...int) []byte {
		for _, x := range v {
			b = le.AppendUint64(b, uint64(x))
		}
		return b
	}
	enc := func(in instr) []byte {
		b := le.AppendUint32(nil, uint32(in.bank))
		b = le.AppendUint32(b, uint32(in.id))
		if len(in.args) == 0 {
			return put(b, 0, -1, -1)
		}
		at := len(args)
		args = append(args, in.args...)
		return put(b, len(in.args), at, -1)
	}
	var rows, code []byte
	have, last, sorted, count := map[int]bool{}, -1, true, 0
	for i := 0; i < ec; i++ {
		o := eo + i*48
		id, n, at := i64(d, o), i64(d, o+8), i64(d, o+16)
		have[id] = true
		sorted, last = sorted && id > last, id
		row := bytes.Clone(d[o : o+48])
		le.PutUint64(row[16:], uint64(len(code)))
		if id == 0 {
			if i64(d, o+24) != 0 {
				return nil, errors.New("script d'événements inattendu")
			}
			for _, e := range evs {
				code = append(code, enc(op(2000, 0, 0, e.id, 0))...)
			}
			n += len(evs)
			le.PutUint64(row[8:], uint64(n))
			code = append(code, d[io+at:io+at+(n-len(evs))*32]...)
		} else {
			code = append(code, d[io+at:io+at+n*32]...)
		}
		count += n
		rows = append(rows, row...)
	}
	if !have[0] {
		return nil, errors.New("script d'événements inattendu")
	}
	sort.Slice(evs, func(a, b int) bool { return evs[a].id < evs[b].id })
	for _, e := range evs {
		if have[e.id] || sorted && e.id < last {
			return nil, fmt.Errorf("numéro d'événement %d déjà pris", e.id)
		}
		rows = put(rows, e.id, len(e.code), len(code), 0, -1, 0)
		for _, in := range e.code {
			code = append(code, enc(in)...)
		}
		count += len(e.code)
	}
	args = append(args, make([]byte, (16-len(args)%16)%16)...)
	layers := d[h(7) : h(7)+h(6)*32]
	params := d[h(9) : h(9)+h(8)*32]
	links := d[h(11) : h(11)+h(10)*8]
	strs := d[h(15) : h(15)+h(14)]
	out = bytes.Clone(d[:144])
	set := func(i, v int) { le.PutUint64(out[16+i*8:], uint64(v)) }
	set(0, ec+len(evs))
	set(1, len(out))
	out = append(out, rows...)
	set(2, count)
	set(3, len(out))
	out = append(out, code...)
	set(5, len(out))
	set(7, len(out))
	out = append(out, layers...)
	set(12, len(args))
	set(13, len(out))
	out = append(out, args...)
	set(9, len(out))
	out = append(out, params...)
	set(11, len(out))
	out = append(out, links...)
	set(15, len(out))
	out = append(out, strs...)
	le.PutUint32(out[12:], uint32(len(out)))
	return out, nil
}

// ---- texts and binders --------------------------------------------------------

func writeFMG(old []byte, m map[int]string) []byte {
	ids := make([]int, 0, len(m))
	for k := range m {
		ids = append(ids, k)
	}
	sort.Ints(ids)
	var groups, offs, text []byte
	n, start := 0, 0
	for i := range ids {
		if i+1 == len(ids) || ids[i+1] != ids[i]+1 {
			for _, v := range []int{start, ids[start], ids[i], 0} {
				groups = le.AppendUint32(groups, uint32(v))
			}
			n, start = n+1, i+1
		}
	}
	so := 0x28 + len(groups)
	base := so + len(ids)*8
	for _, id := range ids {
		offs = le.AppendUint64(offs, uint64(base+len(text)))
		for _, c := range append(utf16.Encode([]rune(m[id])), 0) {
			text = le.AppendUint16(text, c)
		}
	}
	out := bytes.Clone(old[:0x28])
	le.PutUint32(out[0xc:], uint32(n))
	le.PutUint32(out[0x10:], uint32(len(ids)))
	le.PutUint64(out[0x18:], uint64(so))
	out = append(append(append(out, groups...), offs...), text...)
	out = append(out, make([]byte, (4-len(out)%4)%4)...)
	le.PutUint32(out[4:], uint32(len(out)))
	return out
}

// repack replaces files inside a binder; everything else keeps its place in the list.
func repack(b []byte, repl map[string][]byte) (out []byte, err error) {
	defer guard(&err)
	es, err := bnd4(b)
	if err != nil {
		return nil, err
	}
	first := len(b)
	for _, e := range es {
		if len(e.data) > 0 {
			first = min(first, e.off)
		}
	}
	out = append(make([]byte, 0, len(b)+1<<16), b[:first]...)
	for _, e := range es {
		data := e.data
		if r, ok := repl[e.name]; ok {
			data = r
			le.PutUint64(out[e.hdr+8:], uint64(len(r)))
			if i64(b, 0x20) >= 36 { // uncompressed size, present in this layout
				le.PutUint64(out[e.hdr+16:], uint64(len(r)))
			}
			delete(repl, e.name)
		}
		out = append(out, make([]byte, (16-len(out)%16)%16)...)
		le.PutUint32(out[e.hdr+24:], uint32(len(out)))
		out = append(out, data...)
	}
	if len(repl) > 0 {
		return nil, errors.New("fichier attendu absent du paquet")
	}
	return out, nil
}

func dcxHeader(raw, comp int) []byte {
	h := make([]byte, 0x4c)
	copy(h, "DCX\x00")
	for i, v := range []uint32{0x11000, 0x18, 0x24, 0x44, 0x4c} {
		be.PutUint32(h[4+i*4:], v)
	}
	copy(h[0x18:], "DCS\x00")
	be.PutUint32(h[0x1c:], uint32(raw))
	be.PutUint32(h[0x20:], uint32(comp))
	copy(h[0x24:], "DCP\x00ZSTD")
	be.PutUint32(h[0x2c:], 0x20)
	h[0x30] = 15
	be.PutUint32(h[0x40:], 0x10100)
	copy(h[0x44:], "DCA\x00")
	be.PutUint32(h[0x48:], 8)
	return h
}

func dcx(raw []byte) ([]byte, error) {
	z, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedBetterCompression), zstd.WithEncoderConcurrency(1),
		zstd.WithWindowSize(1<<16), zstd.WithSingleSegment(false), zstd.WithEncoderCRC(false))
	if err != nil {
		return nil, err
	}
	c := z.EncodeAll(raw, nil)
	o := append(dcxHeader(len(raw), len(c)), c...)
	return append(o, make([]byte, (16-len(o)%16)%16)...), nil
}

// addRows inserts rows (all the same size as the table's own) into a param file.
func addRows(p []byte, add map[int32][]byte) (out []byte, err error) {
	defer guard(&err)
	n := int(le.Uint16(p[0xa:]))
	type row struct {
		id, pad   int32
		data      []byte
		name, old int
	}
	size := i64(p, 0x40+24+8) - i64(p, 0x40+8)
	var rs []row
	for i := 0; i < n; i++ {
		o := 0x40 + i*24
		at := i64(p, o+8)
		rs = append(rs, row{i32(p, o), i32(p, o+4), p[at : at+size], i64(p, o+16), at})
	}
	tail := i64(p, 0x40+(n-1)*24+8) + size // type name and row names
	if i64(p, 0x10) < tail || i64(p, 0x40+8) != 0x40+n*24 {
		return nil, errors.New("table inattendue")
	}
	for id, d := range add {
		if len(d) != size {
			return nil, errors.New("ligne de mauvaise taille")
		}
		for _, r := range rs[:n] {
			if r.id == id {
				return nil, fmt.Errorf("ligne %d déjà prise", id)
			}
		}
		rs = append(rs, row{id: id, data: d, name: rs[0].name})
	}
	sort.SliceStable(rs, func(a, b int) bool { return rs[a].id < rs[b].id })
	shift := len(add) * (24 + size)
	out = bytes.Clone(p[:0x40])
	le.PutUint16(out[0xa:], uint16(len(rs)))
	le.PutUint32(out, uint32(int(le.Uint32(p))+shift))
	le.PutUint64(out[0x10:], uint64(i64(p, 0x10)+shift))
	le.PutUint64(out[0x30:], uint64(0x40+len(rs)*24))
	for i, r := range rs {
		out = le.AppendUint32(out, uint32(r.id))
		out = le.AppendUint32(out, uint32(r.pad))
		out = le.AppendUint64(out, uint64(0x40+len(rs)*24+i*size))
		if r.name != 0 {
			r.name += shift
		}
		out = le.AppendUint64(out, uint64(r.name))
	}
	for _, r := range rs {
		out = append(out, r.data...)
	}
	return append(out, p[tail:]...), nil
}

// ---- the mods -------------------------------------------------------------------

const areaClock, logText, logSound = 24, 0, 24 // field positions in the tables below

const flagStarted = 7500 // set for the whole expedition

// The music each kind of daytime boss uses, with its priority byte.
var fieldTracks = []int{940000, 920910, 921410, 941010, 921210, 921010, 950010, 942010, 920210, 940210, 921510, 931010, 475010, 920610, 920810, 920110, 356010, 920310, 467010, 920710}

// The ones played while walking around, in order.
var walkTracks = []int{920310, 931010, 920210, 920610, 921010, 467010, 920110, 921510, 950010, 356010, 920810, 921210, 475010, 920710}

func levelMusic(b *build) error {
	p, err := b.reg.param(bgmTable)
	if err != nil {
		return err
	}
	// Boss music only starts over something of lower or equal priority: put all daytime tracks level,
	// so that a real fight always takes over from the walking music.
	found := 0
	for i, id := range p.ids {
		if id < 1000000 && p.b[p.offs[i]+bgmPriority] == 0 { // bosses Daybreak adds have none: without this they would stay silent
			p.b[p.offs[i]+bgmPriority] = 20
		}
		for _, t := range fieldTracks {
			if int(id) == t && p.b[p.offs[i]+bgmPriority] > 0 {
				p.b[p.offs[i]+bgmPriority] = 20
				found++
			}
		}
	}
	if found != len(fieldTracks) {
		return errors.New("cette version de Daybreak a changé les musiques : le mod doit être adapté")
	}
	b.regChanged = true
	return nil
}

const musicEvent = 77001

func patchMusic(b *build) error {
	if err := levelMusic(b); err != nil {
		return err
	}
	code := []instr{op(2000, 2, 0), op(3, 0, int8(0), int8(1), int8(0), int8(0), flagStarted)}
	for k := 0; k < 12; k++ { // each map layout has one of the flags 8000-8011: start the playlist at a different place
		code = append(code, op(1003, 101, int8(k), int8(1), int8(0), int8(0), 8000+k))
	}
	for k, t := range walkTracks {
		g := int8(-1 - k)
		code = append(code,
			op(1014, int32(k)),
			op(10, 3, int8(0), int8(3), int8(0), int8(0), t), // wait until nothing else is playing
			op(2010, 10, t, 0),
			op(1001, 0, 1.0),
			op(10, 2, g, int8(0), int8(0), int8(0), t, 0), // a boss took over
			op(1, 0, g, int8(0), int8(0), int8(0), 150.0),
			op(0, 0, int8(0), int8(1), g, int8(0)),
			op(1010, 4, int8(1), int8(0), int8(0), int8(0), t, 0),
			op(2010, 10, t, -1),
			op(1001, 0, 4.0))
	}
	b.events = append(b.events, event{musicEvent, append(code, op(1000, 4, int8(1)))})
	return nil
}

type clock struct{ h, m, s int }

func clockAt(sec float64) clock {
	t := int(math.Round(sec))
	return clock{t / 3600, t / 60 % 60, t % 60}
}

// timerMarks turns the game's own schedule into messages, "real" seconds before each deadline.
func timerMarks(p *param) (at []float64, text []string, err error) {
	defer guard(&err)
	if p.ids[0] != 0 {
		return nil, nil, errors.New("horaires introuvables")
	}
	row := p.b[p.offs[0]:]
	o := areaClock
	t := func(k int) float64 { return float64(row[o+k*2])*3600 + float64(row[o+k*2+1])*60 }
	s1, e1, s2, e2 := t(0), t(1), t(2), t(3)
	if e2 == 0 {
		e2 = 86400
	}
	rate := (e1 - s1) / 180 // the first shrink lasts three real minutes
	if !(s1 > 0 && e1 > s1 && s2 > e1 && e2 > s2 && rate > 20 && rate < 300) {
		return nil, nil, errors.New("cette version de Daybreak a changé les horaires des zones : le mod doit être adapté")
	}
	add := func(end, from float64, label string) {
		for _, left := range []int{240, 180, 120, 60, 30} {
			if x := end - float64(left)*rate; x > from+5*rate {
				l := fmt.Sprintf("%d min", left/60)
				if left < 60 {
					l = "30 sec"
				}
				at, text = append(at, x), append(text, label+l)
			}
		}
	}
	add(s1, 0, "Zone 1 starts closing in ")
	add(e1, s1, "Zone 1 fully closed in ")
	add(s2, e1, "Zone 2 starts closing in ")
	add(e2, s2, "Night boss in ")
	return
}

func patchTimer(b *build) error {
	pa, err := b.reg.param("PlayAreaCreateCommonParam")
	if err != nil {
		return err
	}
	at, text, err := timerMarks(pa)
	if err != nil {
		return err
	}
	for i := range at {
		id := 19001 + i
		if err := b.addLog(id, 9977001+i, text[i]); err != nil {
			return err
		}
		c, e := clockAt(at[i]), clockAt(math.Min(at[i]+600, 86399))
		b.events = append(b.events, event{77101 + i, []instr{
			op(2000, 2, 0),
			op(3, 0, int8(0), int8(1), int8(0), int8(0), flagStarted),
			op(1, 7, int8(0), int8(c.h), int8(c.m), int8(c.s), int8(e.h), int8(e.m), int8(e.s), int8(0)),
			op(2003, 100, id, 0, 0, -1),
			op(1001, 0, 40.0),
			op(1000, 4, int8(1))}})
	}
	b.regChanged = true
	return nil
}

func patchCamera(b *build) error {
	p, err := b.reg.param("LockCamParam")
	if err != nil {
		return err
	}
	set := func(o int, v float32) { le.PutUint32(p.b[o:], math.Float32bits(v)) }
	n := 0
	for i, id := range p.ids {
		o := p.offs[i]
		dist, shift, fov := f32(p.b, o), f32(p.b, o+8), f32(p.b, o+20)
		if id < 2000 || id >= 10000 || dist < 4.8 || dist > 9 || !(shift >= 0 && shift <= 1) || !(fov >= 30 && fov <= 70) {
			continue // row 0 and the small enemies keep the normal camera
		}
		set(o, float32(math.Min(float64(dist)*1.35, 9.5))) // further back
		set(o+8, shift*.45)                                // tilts less when the head goes up and down
		set(o+20, float32(math.Max(float64(fov), 52)))     // slightly wider
		n++
	}
	if n < 20 {
		return errors.New("cette version de Daybreak a changé les caméras : le mod doit être adapté")
	}
	b.regChanged = true
	return nil
}

func (b *build) addText(file string, id int, s string) {
	if b.text[file] == nil {
		b.text[file] = map[int]string{}
	}
	b.text[file][id] = s
}

// addLog adds a silent message line, the kind shown when an item is picked up.
func (b *build) addLog(row, text int, s string) error {
	lg, err := b.reg.param("UserDispLogParam")
	if err != nil {
		return err
	}
	for i, id := range lg.ids {
		if id == logTemplate { // a plain message line
			d := bytes.Clone(lg.b[lg.offs[i] : lg.offs[i]+32])
			le.PutUint32(d[logText:], uint32(text))
			le.PutUint32(d[logSound:], 0xffffffff)
			b.addRow("UserDispLogParam", int32(row), d)
			b.addText("CL_MenuText.fmg", text, s)
			return nil
		}
	}
	return errors.New("table des messages inattendue")
}

func (b *build) addRow(table string, id int32, d []byte) {
	if b.rows[table] == nil {
		b.rows[table] = map[int32][]byte{}
	}
	b.rows[table][id] = d
}

// finish writes what the mods collected: new rows, new texts, new events.
func (b *build) finish(d *daybreak, arc func(string) ([]byte, error), out string) error {
	if len(b.rows) > 0 {
		repl := map[string][]byte{}
		es, err := bnd4(b.reg.raw)
		if err != nil {
			return err
		}
		for _, e := range es {
			if add := b.rows[strings.TrimSuffix(e.name, ".param")]; add != nil {
				if repl[e.name], err = addRows(e.data, add); err != nil {
					return err
				}
			}
		}
		raw, err := repack(b.reg.raw, repl)
		if err != nil {
			return err
		}
		if b.reg, err = openReg(raw); err != nil {
			return err
		}
	}
	save := func(p string, raw []byte) error {
		z, err := dcx(raw)
		if err != nil {
			return err
		}
		return writeFile(filepath.Join(out, filepath.FromSlash(p)), z)
	}
	if len(b.events) > 0 {
		s, err := d.modFile("event/common.emevd.dcx")
		if err != nil {
			return err
		}
		if s, err = addEvents(s, b.events); err != nil {
			return err
		}
		if err := save("event/common.emevd.dcx", s); err != nil {
			return err
		}
	}
	if b.smallIcons {
		if err := d.writeIcons(out); err != nil {
			return err
		}
	}
	if len(b.inserts) > 0 {
		s, err := d.modFile("event/common_func.emevd.dcx")
		if err != nil {
			return err
		}
		for _, x := range b.inserts {
			if s, err = insertCode(s, x); err != nil {
				return err
			}
		}
		if err := save("event/common_func.emevd.dcx", s); err != nil {
			return err
		}
	}
	if len(b.text) > 0 {
		if err := b.rewrite(d, arc, save, "menu_dlc01", func(file string, m map[int]string) bool {
			for k, v := range b.text[file] {
				m[k] = v
			}
			return b.text[file] != nil
		}, len(b.text)); err != nil {
			return err
		}
	}
	if len(b.suffix) > 0 {
		if err := b.rewrite(d, arc, save, "item_dlc01", func(file string, m map[int]string) bool {
			if !strings.HasPrefix(file, "AttachEffectName") {
				return false
			}
			for k, v := range m {
				if s := b.suffix[k]; s != "" && strings.TrimSpace(v) != "" {
					m[k] = withNumber(v, s)
				}
			}
			return true
		}, 2); err != nil {
			return err
		}
	}
	return nil
}

// rewrite changes one text archive, in English and in French: Daybreak is in English, the rest comes from the game.
func (b *build) rewrite(d *daybreak, arc func(string) ([]byte, error), save func(string, []byte) error, file string, change func(string, map[int]string) bool, want int) error {
	done := 0
	for _, lang := range []string{"engus", "frafr"} {
		p := "msg/" + lang + "/" + file + ".msgbnd.dcx"
		s, err := d.modFile(p)
		if err != nil && arc != nil {
			s, err = arc(p)
		}
		if err != nil {
			continue
		}
		es, err := bnd4(s)
		if err != nil {
			return err
		}
		repl := map[string][]byte{}
		for _, e := range es {
			if !strings.HasSuffix(e.name, ".fmg") {
				continue
			}
			if b.text[e.name] == nil && !strings.HasPrefix(e.name, "AttachEffectName") {
				continue
			}
			m, err := readFMG(e.data)
			if err != nil {
				return err
			}
			if change(e.name, m) {
				repl[e.name] = writeFMG(e.data, m)
			}
		}
		if len(repl) != want {
			return errors.New("textes du jeu introuvables")
		}
		if s, err = repack(s, repl); err != nil {
			return err
		}
		if err := save(p, s); err != nil {
			return err
		}
		done++
	}
	if done == 0 {
		return errors.New("textes du jeu introuvables")
	}
	return nil
}
