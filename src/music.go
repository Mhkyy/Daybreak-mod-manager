package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// The player's own songs, played by the game's sound engine between bosses.
//
// The game has a few music slots its makers reserved and never used. This mod gives one of them a playlist:
// the slot is part of the shared build (same for everyone), the songs are not and stay on this computer.

const (
	bgmTable    = "WwiseValueToStrParam_BgmBossChrIdConv"
	bgmPriority = 36
	ownSlot     = 940500
	ownState    = "_CL_Reserved05"
	ownEvent    = 77011
	soundBank   = "sd/cs_smain.bnk"
	musicTree   = 1001573296 // the sound engine's own "which music now" object
	newIDs      = 1990000000
	songRate    = 48000
	songMax     = 25 * 60 // seconds
)

func patchOwnMusic(b *build) error {
	if err := levelMusic(b); err != nil {
		return err
	}
	p, err := b.reg.param(bgmTable)
	if err != nil {
		return err
	}
	ok := false
	for i, id := range p.ids {
		if id == ownSlot && bytes.HasPrefix(p.b[p.offs[i]+4:], []byte(ownState+"\x00")) {
			p.b[p.offs[i]+bgmPriority] = 5 // below every boss
			ok = true
		}
	}
	if !ok {
		return errors.New("cette version de Daybreak a changé les musiques : le mod doit être adapté")
	}
	b.events = slices.DeleteFunc(b.events, func(e event) bool { return e.id == musicEvent }) // replaces the boss playlist
	b.events = append(b.events, event{ownEvent, []instr{
		op(2000, 2, 0),
		op(3, 0, int8(0), int8(1), int8(0), int8(0), flagStarted),
		op(1001, 0, 3.0),
		op(10, 3, int8(0), int8(3), int8(0), int8(0), ownSlot), // wait until nothing else is playing
		op(2010, 10, ownSlot, 0),
		op(1001, 0, 1.0),
		op(10, 2, int8(-1), int8(0), int8(0), int8(0), ownSlot, 0), // a boss took over
		op(3, 0, int8(-1), int8(0), int8(0), int8(0), flagStarted), // or the expedition is over
		op(0, 0, int8(0), int8(1), int8(-1), int8(0)),
		op(1010, 4, int8(1), int8(0), int8(0), int8(0), ownSlot, 0),
		op(2010, 10, ownSlot, -1),
		op(1000, 4, int8(1))}})
	b.ownMusic = true
	return nil
}

// ---- the sound bank ---------------------------------------------------------------

type track struct {
	id   uint32 // sound file number
	size int    // bytes
	secs float64
	gain float64 // dB
}

func fnv32(s string) uint32 {
	h := uint32(2166136261)
	for _, c := range []byte(strings.ToLower(s)) {
		h = h*16777619 ^ uint32(c)
	}
	return h
}

type node struct {
	key, target  uint32
	weight, prob uint16
	kids         []*node
}

func readTree(b []byte, depth int) (*node, error) {
	var get func(i, d int) *node
	get = func(i, d int) *node {
		p := b[i*12:]
		n := &node{key: le.Uint32(p), weight: le.Uint16(p[8:]), prob: le.Uint16(p[10:])}
		if d == depth {
			n.target = le.Uint32(p[4:])
			return n
		}
		first, count := int(le.Uint16(p[4:])), int(le.Uint16(p[6:]))
		for k := 0; k < count; k++ {
			n.kids = append(n.kids, get(first+k, d+1))
		}
		return n
	}
	return get(0, 0), nil
}

func writeTree(root *node, depth int) []byte {
	var out []byte
	level, next := []*node{root}, 1
	for d := 0; len(level) > 0; d++ {
		var below []*node
		for _, n := range level {
			out = le.AppendUint32(out, n.key)
			if d == depth {
				out = le.AppendUint32(out, n.target)
			} else {
				out = le.AppendUint16(out, uint16(next))
				out = le.AppendUint16(out, uint16(len(n.kids)))
				next += len(n.kids)
				below = append(below, n.kids...)
			}
			out = le.AppendUint16(out, n.weight)
			out = le.AppendUint16(out, n.prob)
		}
		level = below
	}
	return out
}

// packer writes little-endian fields: uint8, uint16, uint32, int, float32 and float64 as they are.
func packer(v ...any) (b []byte) {
	for _, x := range v {
		switch x := x.(type) {
		case byte:
			b = append(b, x)
		case uint16:
			b = le.AppendUint16(b, x)
		case uint32:
			b = le.AppendUint32(b, x)
		case int:
			b = le.AppendUint32(b, uint32(int32(x)))
		case float32:
			b = le.AppendUint32(b, math.Float32bits(x))
		case float64:
			b = le.AppendUint64(b, math.Float64bits(x))
		case []byte:
			b = append(b, x...)
		}
	}
	return
}

// nodeBase is what every music object starts with, with nothing unusual in it.
func nodeBase(parent uint32, props ...any) []byte {
	b := packer(byte(0), byte(0), byte(0), 0, parent, byte(0))
	n := len(props) / 2
	b = append(b, byte(n))
	for i := 0; i < n; i++ {
		b = append(b, props[i*2].(byte))
	}
	for i := 0; i < n; i++ {
		b = append(b, packer(props[i*2+1])...)
	}
	// ranged props, positioning, aux, reflections bus, voice settings, states, live controls
	return append(b, packer(byte(0), byte(0), byte(0), 0, byte(0), byte(1), uint16(0), byte(0), byte(0), byte(0), byte(0), uint16(0))...)
}

var meter = packer(1000.0, 0.0, float32(120), byte(4), byte(4), byte(0), 0) // no beat grid, no stingers

// addPlaylist gives an unused music slot a playlist of its own.
func addPlaylist(bank []byte, state string, ts []track, shuffle bool) (out []byte, err error) {
	defer guard(&err)
	bad := errors.New("la banque de sons de Daybreak a changé de forme : le mod des musiques doit être adapté")
	type obj struct {
		kind byte
		id   uint32
		b    []byte
	}
	var before, after []byte
	var objs []obj
	have := map[uint32]bool{}
	seen := false
	for o := 0; o < len(bank); {
		n := int(le.Uint32(bank[o+4:]))
		switch {
		case string(bank[o:o+4]) == "BKHD" && le.Uint32(bank[o+8:]) != 135:
			return nil, bad
		case string(bank[o:o+4]) == "HIRC":
			seen = true
			c := int(le.Uint32(bank[o+8:]))
			for p := o + 12; c > 0; c-- {
				s := int(le.Uint32(bank[p+1:]))
				x := obj{bank[p], le.Uint32(bank[p+5:]), bank[p+9 : p+5+s]}
				objs, have[x.id] = append(objs, x), true
				p += 5 + s
			}
		case seen:
			after = append(after, bank[o:o+8+n]...)
		default:
			before = append(before, bank[o:o+8+n]...)
		}
		o += 8 + n
	}
	id := uint32(newIDs)
	fresh := func() uint32 {
		for have[id] {
			id++
		}
		have[id] = true
		return id
	}
	at := slices.IndexFunc(objs, func(x obj) bool { return x.id == musicTree && x.kind == 12 })
	if at < 0 || len(ts) == 0 {
		return nil, bad
	}
	list := fresh()
	var add []obj
	var segs []uint32
	for _, t := range ts {
		seg, trk := fresh(), fresh()
		segs = append(segs, seg)
		ms := t.secs * 1000
		add = append(add, obj{11, trk, slices.Concat(
			packer(byte(0), 1, 0x00010001, byte(2), t.id, t.size, byte(0)), // one PCM file, streamed
			packer(1, 0, t.id, 0, 0.0, 0.0, 0.0, ms, 1, 0),
			nodeBase(seg, byte(7), float32(80)),
			packer(byte(0), 0))})
		add = append(add, obj{10, seg, slices.Concat(
			packer(byte(0)), nodeBase(list, byte(0), float32(t.gain), byte(7), float32(80)),
			packer(1, trk), meter,
			packer(ms, 2, 43573010, 0.0, 0, 1539036744, ms, 0))})
	}
	sorted := slices.Clone(segs)
	slices.Sort(sorted)
	kids := packer(len(sorted))
	for _, s := range sorted {
		kids = le.AppendUint32(kids, s)
	}
	mode, mix := 0, byte(0)
	if shuffle && len(segs) > 1 {
		mode, mix = 2, 1
	}
	play := packer(len(segs)+1, 0, fresh(), len(segs), mode, uint16(0), uint16(0), uint16(0), 50000, uint16(mix), byte(0), mix)
	for _, s := range segs {
		play = append(play, packer(s, fresh(), 0, -1, uint16(0), uint16(0), uint16(0), 50000, uint16(0), byte(0), byte(0))...)
	}
	add = append(add, obj{13, list, slices.Concat(
		packer(byte(0)), nodeBase(musicTree), kids, meter,
		// from any song to any song: half a second of fade
		packer(1, 1, -1, 1, -1, 500, 1, 500, 7, 0, byte(0), 500, 8, 0, 0, 0, uint16(0), uint16(0), byte(1), byte(0), byte(0)),
		play)})

	// hang the playlist on the tree
	t := objs[at].b
	size := 0
	for s := 12; s < len(t)-60; s += 12 {
		if int(le.Uint32(t[len(t)-5-s:])) == s && t[len(t)-1-s] <= 1 {
			size = s
		}
	}
	if size == 0 {
		return nil, bad
	}
	const depth = 9
	head := len(t) - size - 5 - depth*5 - 4 // where "9 arguments" is written
	root, _ := readTree(t[len(t)-size:], depth)
	if le.Uint32(t[head:]) != depth || !bytes.Equal(writeTree(root, depth), t[len(t)-size:]) || len(root.kids) == 0 || root.kids[0].key != 0 {
		return nil, bad
	}
	k := fnv32(state)
	all := root.kids[0]
	pos := sort.Search(len(all.kids), func(i int) bool { return all.kids[i].key >= k })
	if pos < len(all.kids) && all.kids[pos].key == k {
		return nil, bad // not free any more
	}
	leaf := &node{target: list, weight: 50, prob: 100}
	for d := 0; d < depth-2; d++ {
		leaf = &node{weight: 50, prob: 100, kids: []*node{leaf}}
	}
	leaf.key = k
	all.kids = slices.Insert(all.kids, pos, leaf)
	tree := writeTree(root, depth)
	// and on its list of children
	c := 0
	for o := 20; o < 2000 && c == 0; o++ {
		n := int(le.Uint32(t[o:]))
		if n < 100 || n > 2000 || o+4+n*4 > head {
			continue
		}
		c = o
		for i := 0; i < n; i++ {
			if !have[le.Uint32(t[o+4+i*4:])] {
				c = 0
				break
			}
		}
	}
	if c == 0 {
		return nil, bad
	}
	n := int(le.Uint32(t[c:]))
	ids := []uint32{list}
	for i := 0; i < n; i++ {
		ids = append(ids, le.Uint32(t[c+4+i*4:]))
	}
	slices.Sort(ids)
	nt := append(bytes.Clone(t[:c]), packer(len(ids))...)
	for _, i := range ids {
		nt = le.AppendUint32(nt, i)
	}
	nt = append(nt, t[c+4+n*4:len(t)-size-5]...)
	nt = append(nt, packer(len(tree), t[len(t)-size-1], tree)...)
	objs[at].b = nt

	objs = slices.Insert(objs, at, add...)
	body := packer(len(objs))
	for _, x := range objs {
		body = append(body, packer(x.kind, len(x.b)+4, x.id, x.b)...)
	}
	return slices.Concat(before, []byte("HIRC"), packer(len(body)), body, after), nil
}

// ---- the songs ----------------------------------------------------------------------

type song struct {
	On     bool    `json:"on"`
	Volume int     `json:"volume"` // %, 100 = as loud as the game's own music
	Rms    float64 `json:"rms"`    // dB, measured at import
	Secs   float64 `json:"secs"`
	Key    string  `json:"key"` // the version of the file that was imported
}

type library struct {
	Folder  string           `json:"folder"`
	Shuffle bool             `json:"shuffle"`
	Songs   map[string]*song `json:"songs"`
}

var songTypes = []string{".mp3", ".flac", ".wav", ".ogg", ".opus", ".m4a", ".aac", ".webm"}

func (d *daybreak) library() *library {
	l := &library{Shuffle: true}
	b, _ := os.ReadFile(d.data("musique", "musiques.json"))
	json.Unmarshal(b, l)
	if l.Folder == "" {
		l.Folder = filepath.Join(d.root, "Mes musiques")
		os.MkdirAll(l.Folder, 0755)
	}
	if l.Songs == nil {
		l.Songs = map[string]*song{}
	}
	return l
}

func (d *daybreak) saveLibrary(l *library) error {
	b, _ := json.MarshalIndent(l, "", " ")
	return writeFile(d.data("musique", "musiques.json"), b)
}

type found struct {
	Name  string `json:"name"`
	Ready bool   `json:"ready"`
	song
	path, wem string
}

// scan lists the audio files of the folder, with what is known of each.
func (d *daybreak) scan(l *library) (out []found, err error) {
	if _, err := os.Stat(l.Folder); err != nil {
		return nil, errors.New("Dossier introuvable : " + l.Folder)
	}
	filepath.WalkDir(l.Folder, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() || !slices.Contains(songTypes, strings.ToLower(filepath.Ext(p))) || len(out) >= 300 {
			return nil
		}
		i, err := e.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(l.Folder, p)
		h := sha1.Sum([]byte(fmt.Sprint(rel, i.Size(), i.ModTime().Unix())))
		f := found{Name: filepath.ToSlash(rel), path: p, song: song{On: true, Volume: 100}}
		if s := l.Songs[f.Name]; s != nil {
			f.song = *s
		}
		key := hex.EncodeToString(h[:8])
		f.wem = d.data("musique", "import", key+".wem")
		_, err = os.Stat(f.wem)
		f.Ready = err == nil && f.Key == key
		f.Key = key
		out = append(out, f)
		return nil
	})
	sort.Slice(out, func(a, b int) bool { return strings.ToLower(out[a].Name) < strings.ToLower(out[b].Name) })
	return
}

// importPCM stores decoded sound (16-bit stereo, 48 kHz) the way the game reads it, and measures how loud it is.
func importPCM(p string, r io.Reader) (rms, secs float64, err error) {
	if err = os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		return
	}
	f, err := os.Create(p + ".part")
	if err != nil {
		return
	}
	defer os.Remove(p + ".part")
	defer f.Close()
	head := func(n int) []byte {
		return packer([]byte("RIFF"), n+44, []byte("WAVEfmt "), 24, uint16(0xfffe), uint16(2), songRate, songRate*4, uint16(4), uint16(16),
			uint16(6), uint16(0), 0x3102, []byte("data"), n)
	}
	f.Write(head(0))
	n, sum := 0, 0.0
	buf := make([]byte, 1<<20)
	for {
		k, e := io.ReadFull(r, buf)
		k -= k % 4
		for i := 0; i < k; i += 2 {
			v := float64(int16(le.Uint16(buf[i:]))) / 32768
			sum += v * v
		}
		if _, err = f.Write(buf[:k]); err != nil {
			return
		}
		n += k
		if e == io.EOF || e == io.ErrUnexpectedEOF {
			break
		}
		if e != nil {
			return 0, 0, e
		}
	}
	secs = float64(n) / 4 / songRate
	if secs < 1 || sum == 0 {
		return 0, 0, errors.New("morceau vide ou illisible")
	}
	rms = 10 * math.Log10(sum/float64(n/2))
	f.WriteAt(head(n), 0)
	if err = f.Close(); err != nil {
		return
	}
	return rms, secs, os.Rename(p+".part", p)
}

// gainOf brings every song to the level of Daybreak's own music, then applies the slider.
func gainOf(s song) float64 {
	if s.Volume <= 0 {
		return -96
	}
	return math.Max(-60, math.Min(6, -30-s.Rms+20*math.Log10(float64(s.Volume)/100)))
}

// writeMusic prepares the songs as a package of their own, apart from the shared build.
func (d *daybreak) writeMusic() (bool, error) {
	pack := d.data("musique", "jeu")
	if err := os.RemoveAll(pack); err != nil {
		return false, errors.New("Le jeu est encore ouvert : ferme-le avant de relancer")
	}
	l := d.library()
	fs, err := d.scan(l)
	if err == nil { // forget the imports of songs that are gone
		old, _ := filepath.Glob(d.data("musique", "import", "*.wem"))
		for _, o := range old {
			if !slices.ContainsFunc(fs, func(f found) bool { return filepath.Base(f.wem) == filepath.Base(o) }) {
				os.Remove(o)
			}
		}
	}
	var ts []track
	for _, f := range fs {
		if !f.On || !f.Ready || f.Volume <= 0 {
			continue
		}
		i, err := os.Stat(f.wem)
		if err != nil {
			continue
		}
		t := track{uint32(1950000000 + len(ts)), int(i.Size()), f.Secs, gainOf(f.song)}
		n := strconv.Itoa(int(t.id))
		to := filepath.Join(pack, "sd", "wem", n[:2], n+".wem")
		os.MkdirAll(filepath.Dir(to), 0755)
		if os.Link(f.wem, to) != nil { // no second copy when the disk allows it
			if err := copyFile(f.wem, to); err != nil {
				return false, err
			}
		}
		ts = append(ts, t)
	}
	if len(ts) == 0 {
		return false, nil
	}
	bank, err := os.ReadFile(filepath.Join(d.root, "mod", filepath.FromSlash(soundBank)))
	if err != nil {
		return false, errors.New("banque de sons de Daybreak introuvable")
	}
	if bank, err = addPlaylist(bank, ownState, ts, l.Shuffle); err != nil {
		return false, err
	}
	return true, writeFile(filepath.Join(pack, filepath.FromSlash(soundBank)), bank)
}

func copyFile(from, to string) error {
	r, err := os.Open(from)
	if err != nil {
		return err
	}
	defer r.Close()
	w, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err = io.Copy(w, r); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}

// ---- routes ---------------------------------------------------------------------------

func (a *app) musicRoutes(m *http.ServeMux) {
	view := func(w http.ResponseWriter) {
		l := a.d.library()
		fs, err := a.d.scan(l)
		v := map[string]any{"folder": l.Folder, "shuffle": l.Shuffle, "songs": fs, "types": songTypes, "error": ""}
		if fs == nil {
			v["songs"] = []found{}
		}
		if err != nil {
			v["error"] = err.Error()
		}
		w.Header().Set("Cache-Control", "no-store")
		reply(w, v)
	}
	with := func(f func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.fatal != "" || a.d == nil {
				fail(w, errors.New("Daybreak n'est pas chargé"))
				return
			}
			f(w, r)
		}
	}
	// find gives the song with this key, never an arbitrary path
	find := func(key string) *found {
		fs, _ := a.d.scan(a.d.library())
		for i := range fs {
			if fs[i].Key == key {
				return &fs[i]
			}
		}
		return nil
	}
	m.HandleFunc("GET /api/music", with(func(w http.ResponseWriter, r *http.Request) { view(w) }))
	m.HandleFunc("POST /api/music", with(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Folder  *string
			Shuffle *bool
			Songs   map[string]struct {
				On     bool
				Volume int
			}
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&q); err != nil {
			fail(w, err)
			return
		}
		l := a.d.library()
		if q.Folder != nil {
			p := strings.Trim(strings.TrimSpace(*q.Folder), `"`)
			if i, err := os.Stat(p); p != "" && (err != nil || !i.IsDir() || !filepath.IsAbs(p)) {
				fail(w, errors.New("Ce dossier n'existe pas"))
				return
			}
			l.Folder = p
		}
		if q.Shuffle != nil {
			l.Shuffle = *q.Shuffle
		}
		for n, s := range q.Songs {
			o := l.Songs[n]
			if o == nil {
				o = &song{}
				l.Songs[n] = o
			}
			o.On, o.Volume = s.On, max(0, min(200, s.Volume))
		}
		if err := a.d.saveLibrary(l); err != nil {
			fail(w, err)
			return
		}
		view(w)
	}))
	m.HandleFunc("POST /api/music/open", with(func(w http.ResponseWriter, r *http.Request) {
		openURL(a.d.library().Folder)
		reply(w, true)
	}))
	m.HandleFunc("GET /song/{key}", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		var f *found
		if a.d != nil {
			f = find(r.PathValue("key"))
		}
		a.mu.Unlock()
		if f == nil {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, f.path)
	})
	m.HandleFunc("PUT /api/song/{key}", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		var f *found
		if a.d != nil {
			f = find(r.PathValue("key"))
		}
		a.mu.Unlock()
		if f == nil {
			http.NotFound(w, r)
			return
		}
		rms, secs, err := importPCM(f.wem, http.MaxBytesReader(w, r.Body, (songMax+5)*songRate*4))
		if err != nil {
			fail(w, err)
			return
		}
		with(func(w http.ResponseWriter, r *http.Request) {
			l := a.d.library()
			o := l.Songs[f.Name]
			if o == nil {
				o = &song{On: true, Volume: 100}
				l.Songs[f.Name] = o
			}
			if o.Key != "" && o.Key != f.Key {
				os.Remove(a.d.data("musique", "import", o.Key+".wem"))
			}
			o.Rms, o.Secs, o.Key = rms, secs, f.Key
			if err := a.d.saveLibrary(l); err != nil {
				fail(w, err)
				return
			}
			view(w)
		})(w, r)
	})
	m.HandleFunc("PUT /api/music/add/{name}", with(func(w http.ResponseWriter, r *http.Request) {
		n := r.PathValue("name")
		if filepath.Base(n) != n || strings.ContainsAny(n, `\/:*?"<>|`) || !slices.Contains(songTypes, strings.ToLower(filepath.Ext(n))) {
			fail(w, errors.New("Format non pris en charge : "+n))
			return
		}
		p := filepath.Join(a.d.library().Folder, n)
		if _, err := os.Stat(p); err == nil {
			fail(w, errors.New("Il y a déjà un morceau nommé "+n))
			return
		}
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 500<<20))
		if err == nil {
			err = writeFile(p, b)
		}
		if err != nil {
			fail(w, err)
			return
		}
		view(w)
	}))
}
