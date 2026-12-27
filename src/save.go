package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Daybreak's save file: read only here. The one place that writes it is restore, at the player's request.

type relic struct {
	Handle uint32 `json:"-"`
	ID     int32
	Acq    uint32
	Fav    bool
	Eff    []int32
}

type character struct {
	Slot    int             `json:"slot"`
	Name    string          `json:"name"`
	Relics  []relic         `json:"-"`
	Vessels map[int32]bool  `json:"-"` // goods the player owns
	Presets map[int32][]use `json:"-"` // per hero
	Worn    map[int32]use   `json:"-"` // what each hero has on now; Index is the preset it came from, or -1
	raw     []byte          // the decrypted block, for the event flags
}

type use struct {
	Index  int
	Name   string
	Vessel int32
	Relics [6]uint32
}

var saveKey = []byte("\x18\xf6\x32\x66\x05\xbd\x17\x8a\x55\x24\x52\x3a\xc0\xa0\xc6\x09")

var vesselMark = []byte("\xC2\x00\x03\x00\x00\x2C\x00\x00\x03\x00\x0A\x00\x04\x00\x46\x00\x64\x00\x00\x00")

const noEffect = -1

// saveEntry decrypts one block of the save.
func saveEntry(b []byte, i int) (out []byte, err error) {
	defer guard(&err)
	o := 64 + 32*i
	size, off := int(i32(b, o+8)), int(i32(b, o+16))
	c, err := aes.NewCipher(saveKey)
	if err != nil {
		return nil, err
	}
	out = make([]byte, size-16)
	cipher.NewCBCDecrypter(c, b[off:off+16]).CryptBlocks(out, b[off+16:off+size])
	return
}

func parseCharacter(d []byte, slot int) (c *character, err error) {
	defer guard(&err)
	c = &character{Slot: slot, Vessels: map[int32]bool{}, Presets: map[int32][]use{}, Worn: map[int32]use{}, raw: d}
	o, state := 0x14, map[uint32]relic{}
	for i := 0; i < 5120; i++ {
		h, id := le.Uint32(d[o:]), i32(d, o+4)
		size := 8
		if h != 0 {
			switch h >> 28 {
			case 8:
				size = 88
			case 9:
				size = 16
			case 12:
				size = 80
				r := relic{Handle: h, ID: id & 0xffffff}
				for _, k := range []int{16, 20, 24, 56, 60, 64} {
					if e := i32(d, o+k); e != noEffect && e != 0 {
						r.Eff = append(r.Eff, e)
					}
				}
				state[h] = r
			}
		}
		o += size
	}
	o += 0x94
	if c.Name = wstr(d[:o+32], o); c.Name == "" {
		return nil, nil
	}
	o += 0x5b8 + 4
	for i := 0; i < 3065; i++ {
		e := d[o+14*i:]
		h := le.Uint32(e)
		if h>>28 == 12 {
			if r, ok := state[h]; ok {
				r.Acq, r.Fav = le.Uint32(e[8:]), e[12] != 0
				c.Relics = append(c.Relics, r)
			}
		}
		if h>>28 == 11 {
			c.Vessels[int32(h&0xffffff)] = true
		}
	}
	sort.Slice(c.Relics, func(a, b int) bool { return c.Relics[a].Acq > c.Relics[b].Acq })
	p := bytes.Index(d, vesselMark)
	if p < 0 {
		return c, nil // a brand new character
	}
	p += len(vesselMark)
	set := map[[2]int32][6]uint32{} // what each hero has put in each vessel
	read := func(hero int32) {
		var r [6]uint32
		for k := range r {
			r[k] = le.Uint32(d[p+4+4*k:])
		}
		set[[2]int32{hero, i32(d, p)}] = r
		p += 28
	}
	for i := 0; i < 10; i++ {
		hero := int32(d[p])
		c.Worn[hero] = use{Index: int(int8(d[p+1])), Vessel: i32(d, p+4)}
		p += 8
		for k := 0; k < 4; k++ {
			read(hero)
		}
	}
	for i32(d, p) != 0 {
		read(i32(d, p) / 1000)
	}
	for hero, u := range c.Worn {
		u.Relics = set[[2]int32{hero, u.Vessel}]
		c.Worn[hero] = u
	}
	p += 4
	for i := 0; i < 100; i++ {
		if hero := int32(d[p+1]); d[p] == 1 && hero >= 1 && hero <= 10 {
			u := use{Index: i, Name: wstr(d[:p+40], p+4), Vessel: i32(d, p+44)}
			for k := range u.Relics {
				u.Relics[k] = le.Uint32(d[p+48+4*k:])
			}
			c.Presets[hero] = append(c.Presets[hero], u)
		}
		p += 80
	}
	for hero, u := range c.Worn {
		for _, x := range c.Presets[hero] {
			if x.Index == u.Index {
				u.Name = x.Name
			}
		}
		c.Worn[hero] = u
	}
	return c, nil
}

func parseSave(b []byte) (l []*character, err error) {
	if !bytes.HasPrefix(b, []byte("BND4")) || len(b) < 1<<20 {
		return nil, errors.New("ce fichier n'est pas une sauvegarde de Nightreign")
	}
	for i := 0; i < 10; i++ {
		d, err := saveEntry(b, i)
		if err != nil {
			return nil, err
		}
		if n := len(d) - 28; md5.Sum(d[4:n]) != [16]byte(d[n:n+16]) {
			return nil, errors.New("le contrôle d'intégrité de la sauvegarde ne correspond pas")
		}
		if len(bytes.Trim(d[4:0x400], "\x00\xff")) == 0 {
			continue
		}
		c, err := parseCharacter(d, i)
		if err != nil {
			return nil, err
		}
		if c != nil {
			l = append(l, c)
		}
	}
	return l, nil
}

var reSaveName = regexp.MustCompile(`(?m)^\s*savefile\s*=\s*["']([^"'/\\]+)["']`)

// saveFile finds the save Daybreak uses: its name comes from Daybreak's own profile.
func (d *daybreak) saveFile() (string, error) {
	t, err := os.ReadFile(d.me3)
	if err != nil {
		return "", err
	}
	m := reSaveName.FindSubmatch(t)
	if m == nil {
		return "", errors.New("le profil de Daybreak n'indique pas de sauvegarde à part : rien à faire ici pour l'instant")
	}
	l, _ := filepath.Glob(filepath.Join(saveRoot(), "Nightreign", "*", string(m[1])))
	best, when := "", time.Time{}
	for _, p := range l {
		if st, err := os.Stat(p); err == nil && st.ModTime().After(when) {
			best, when = p, st.ModTime()
		}
	}
	if best == "" {
		return "", errors.New("aucune sauvegarde Daybreak trouvée : lance une première partie, puis reviens ici")
	}
	return best, nil
}

// ---- backups ---------------------------------------------------------------

const keepAuto = 10

type backup struct {
	ID   string `json:"id"`
	When int64  `json:"when"` // when the copy was made
	Kind string `json:"kind"` // auto, main, avant (a restore), ajout (a build import)
	Name string `json:"name"`
	Size int64  `json:"size"`
}

var reBackup = regexp.MustCompile(`^(\d{4}-\d\d-\d\d_\d{6})(?:-\d+)?_(auto|main|avant|ajout)\.(?:db2|sl2|co2|\w+)$`)

func (d *daybreak) backupNames() map[string]string {
	m := map[string]string{}
	b, _ := os.ReadFile(d.data("sauvegardes", "noms.json"))
	json.Unmarshal(b, &m)
	return m
}

func (d *daybreak) backups() (l []backup) {
	l = []backup{}
	names := d.backupNames()
	es, _ := os.ReadDir(d.data("sauvegardes"))
	for _, e := range es {
		m := reBackup.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		st, err := e.Info()
		if err != nil {
			continue
		}
		t, _ := time.ParseInLocation("2006-01-02_150405", m[1], time.Local)
		l = append(l, backup{e.Name(), t.Unix(), m[2], names[e.Name()], st.Size()})
	}
	sort.Slice(l, func(a, b int) bool {
		if l[a].When != l[b].When {
			return l[a].When > l[b].When
		}
		return copyRank(l[a].ID) > copyRank(l[b].ID)
	})
	return
}

// copyRank is the number given to copies made within the same second: "date-3_auto" is the third.
func copyRank(id string) int {
	n := 1
	if len(id) > 17 {
		fmt.Sscanf(id[17:], "-%d_", &n)
	}
	return n
}

// addBackup copies the save. An automatic copy is skipped when the newest one is identical.
func (d *daybreak) addBackup(kind, name string) (id string, err error) {
	p, err := d.saveFile()
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	if _, err := parseSave(b); err != nil {
		return "", fmt.Errorf("la sauvegarde actuelle est illisible, elle n'a pas été copiée : %w", err)
	}
	l := d.backups()
	if kind == "auto" && len(l) > 0 {
		if old, err := os.ReadFile(d.data("sauvegardes", l[0].ID)); err == nil && bytes.Equal(old, b) {
			return l[0].ID, nil
		}
	}
	now := time.Now().Format("2006-01-02_150405")
	id = now + "_" + kind + filepath.Ext(p)
	// Several copies within one second are numbered. A number freed by the clean-up below is never
	// taken again: the newest copy would pass for an old one.
	last := 0
	for _, x := range l {
		if strings.HasPrefix(x.ID, now) {
			last = max(last, copyRank(x.ID))
		}
	}
	if last > 0 {
		id = fmt.Sprintf("%s-%d_%s%s", now, last+1, kind, filepath.Ext(p))
	}
	if err := writeFile(d.data("sauvegardes", id), b); err != nil {
		return "", err
	}
	if back, err := os.ReadFile(d.data("sauvegardes", id)); err != nil || !bytes.Equal(back, b) {
		os.Remove(d.data("sauvegardes", id))
		return "", errors.New("la copie n'a pas pu être vérifiée : vérifie l'espace libre sur ton disque")
	}
	if name = strings.TrimSpace(name); name != "" {
		m := d.backupNames()
		m[id] = string([]rune(name)[:min(60, len([]rune(name)))])
		j, _ := json.Marshal(m)
		if err := writeFile(d.data("sauvegardes", "noms.json"), j); err != nil {
			return id, err
		}
	}
	n := 0
	for _, x := range d.backups() { // newest first
		if x.Kind != "main" {
			if n++; n > keepAuto {
				os.Remove(d.data("sauvegardes", x.ID))
			}
		}
	}
	return id, nil
}

func (d *daybreak) backupPath(id string) (string, error) {
	if !reBackup.MatchString(id) {
		return "", errors.New("copie inconnue")
	}
	p := d.data("sauvegardes", id)
	_, err := os.Stat(p)
	return p, err
}

// restore puts a copy back in place of the save, after copying the current one.
func (d *daybreak) restore(id string) error {
	if gameRunning() {
		return errors.New("Le jeu est ouvert : ferme-le avant de restaurer une sauvegarde")
	}
	q, err := d.backupPath(id)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(q)
	if err != nil {
		return err
	}
	if _, err := parseSave(b); err != nil {
		return errors.New("cette copie est abîmée : la sauvegarde actuelle n'a pas été touchée")
	}
	p, err := d.saveFile()
	if err != nil {
		return err
	}
	if now, err := os.ReadFile(p); err != nil {
		return err
	} else if bytes.Equal(now, b) {
		return errors.New("ta sauvegarde actuelle est déjà identique à cette copie")
	}
	if _, err := d.addBackup("avant", ""); err != nil {
		return fmt.Errorf("restauration annulée : %w", err)
	}
	return writeFile(p, b)
}

func (d *daybreak) removeBackup(id string) error {
	p, err := d.backupPath(id)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil {
		return err
	}
	m := d.backupNames()
	delete(m, id)
	j, _ := json.Marshal(m)
	return writeFile(d.data("sauvegardes", "noms.json"), j)
}
