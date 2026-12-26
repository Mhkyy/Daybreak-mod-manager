package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf16"
)

// Writing a build into the game's own preset list. Nothing else in the save changes.

const presetSize, presetCount, presetName = 80, 100, 18

// presetBlock returns where a character's 100 presets start.
func presetBlock(d []byte) (heroes, at int, err error) {
	defer guard(&err)
	p := bytes.Index(d, vesselMark)
	if p < 0 || bytes.Count(d, vesselMark) != 1 {
		return 0, 0, errors.New("la liste des presets est introuvable dans cette sauvegarde")
	}
	heroes = p + len(vesselMark)
	at = heroes + 10*120
	for n := 0; i32(d, at) != 0; n++ {
		if n > 200 {
			return 0, 0, errors.New("la liste des vases n'a pas la forme attendue")
		}
		at += 28
	}
	at += 4
	for i := 0; i < 10; i++ {
		if int(d[heroes+120*i]) != i+1 {
			return 0, 0, errors.New("la liste des personnages n'a pas la forme attendue")
		}
	}
	for i := 0; i < presetCount; i++ {
		r := d[at+i*presetSize:][:presetSize]
		if r[0] > 1 || r[1] > 10 || r[2] != 0 || (r[0] == 1) != (r[1] > 0) {
			return 0, 0, errors.New("la liste des presets n'a pas la forme attendue")
		}
	}
	return
}

func cleanPresetName(s string) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "", errors.New("donne un nom au preset")
	}
	for _, r := range s {
		if r < 32 || r > 0x24f { // plain and accented Latin letters
			return "", errors.New("utilise seulement des lettres, des chiffres et la ponctuation simple dans le nom")
		}
	}
	if len(utf16.Encode([]rune(s))) > presetName {
		return "", fmt.Errorf("le nom est trop long : %d caractères au maximum dans le jeu", presetName)
	}
	return s, nil
}

// putPreset writes a preset the way the game does: the newest has rank 0, the others move down.
// slot -1 takes the first free place.
func putPreset(d []byte, slot int, hero, ves int32, relics [6]uint32, name string, now time.Time) (int, error) {
	heroes, at, err := presetBlock(d)
	if err != nil {
		return 0, err
	}
	row := func(i int) []byte { return d[at+i*presetSize:][:presetSize] }
	old := byte(255) // the rank that disappears
	if slot < 0 {
		for i := 0; i < presetCount && slot < 0; i++ {
			if row(i)[0] == 0 {
				slot = i
			}
		}
		if slot < 0 {
			return 0, errors.New("les 100 emplacements de presets du jeu sont pleins : remplace un preset existant")
		}
	} else {
		if slot >= presetCount || row(slot)[0] != 1 || int32(row(slot)[1]) != hero {
			return 0, errors.New("ce preset n'existe plus ou appartient à un autre personnage")
		}
		old = row(slot)[3]
		// The game marks which preset is worn; it no longer matches once replaced.
		if h := heroes + 120*int(hero-1); int(d[h+1]) == slot {
			d[h+1] = 255
		}
	}
	for i := 0; i < presetCount; i++ {
		if r := row(i); i != slot && r[0] == 1 && r[3] < old {
			r[3]++
		}
	}
	r := row(slot)
	clear(r)
	r[0], r[1] = 1, byte(hero)
	for i, c := range utf16.Encode([]rune(name)) {
		le.PutUint16(r[4+2*i:], c)
	}
	le.PutUint32(r[44:], uint32(ves))
	for i, h := range relics {
		le.PutUint32(r[48+4*i:], h)
	}
	le.PutUint64(r[72:], uint64(now.UnixMilli()+11644473600000)*10000)
	return slot, nil
}

// putEntry encrypts a block back in place, with its checksum.
func putEntry(b []byte, i int, d []byte) (err error) {
	defer guard(&err)
	o := 64 + 32*i
	size, off := int(i32(b, o+8)), int(i32(b, o+16))
	if len(d) != size-16 {
		return errors.New("taille de bloc inattendue")
	}
	n := len(d) - 28
	sum := md5.Sum(d[4:n])
	copy(d[n:], sum[:])
	c, err := aes.NewCipher(saveKey)
	if err != nil {
		return err
	}
	cipher.NewCBCEncrypter(c, b[off:off+16]).CryptBlocks(b[off+16:off+size], d)
	return nil
}

// injected builds the new save in memory and checks it before anything reaches the disk.
func injected(b []byte, char, slot int, hero, ves int32, relics [6]uint32, name string, now time.Time) ([]byte, error) {
	before, err := saveEntry(b, char)
	if err != nil {
		return nil, err
	}
	d := bytes.Clone(before)
	slot, err = putPreset(d, slot, hero, ves, relics, name, now)
	if err != nil {
		return nil, err
	}
	out := bytes.Clone(b)
	if err := putEntry(out, char, d); err != nil {
		return nil, err
	}
	bad := errors.New("la vérification a échoué, rien n'a été écrit dans ta sauvegarde")
	if _, err := parseSave(out); err != nil {
		return nil, bad
	}
	back, err := saveEntry(out, char)
	if err != nil {
		return nil, err
	}
	heroes, at, err := presetBlock(back)
	if err != nil {
		return nil, bad
	}
	r := back[at+slot*presetSize:][:presetSize]
	if r[0] != 1 || int32(r[1]) != hero || i32(r, 44) != ves || wstr(r[:44], 4) != name {
		return nil, bad
	}
	for i := range back { // only the presets, the worn mark and the checksum may differ
		if back[i] != before[i] && !(i >= at && i < at+presetSize*presetCount) && i != heroes+120*int(hero-1)+1 && i < len(back)-28 {
			return nil, bad
		}
	}
	o := 64 + 32*char
	size, off := int(i32(b, o+8)), int(i32(b, o+16))
	if !bytes.Equal(b[:off+16], out[:off+16]) || !bytes.Equal(b[off+size:], out[off+size:]) {
		return nil, bad
	}
	return out, nil
}

type lastImport struct {
	Backup string `json:"backup"`
	Name   string `json:"name"`
	Hero   int32  `json:"hero"`
	Sum    string `json:"sum"` // the save as the launcher left it
}

func (a *app) importFile() string { return a.d.data("dernier_ajout.json") }

// undoable returns the last import if the game has not written the save since.
func (a *app) undoable() *lastImport {
	var l lastImport
	j, err := os.ReadFile(a.importFile())
	if err != nil || json.Unmarshal(j, &l) != nil || l.Backup == "" {
		return nil
	}
	if _, err := a.d.backupPath(l.Backup); err != nil {
		return nil
	}
	b, err := os.ReadFile(a.savePath)
	if err != nil || sumOf(b) != l.Sum {
		return nil
	}
	return &l
}

func sumOf(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func (a *app) inject(q buildQuery, ch *character) error {
	if gameRunning() {
		return errors.New("Le jeu est ouvert : ferme-le avant d'ajouter un build")
	}
	name, err := cleanPresetName(q.Name)
	if err != nil {
		return err
	}
	v, ok := a.book.vessel(q.Vessel)
	if !ok || v.Hero != q.Wish.Hero && v.Hero != 11 {
		return errors.New("ce vase ne va pas à ce personnage")
	}
	if !ch.owns(v) {
		return errors.New("tu n'as pas encore ce vase : le build ne peut pas être ajouté au jeu")
	}
	n := 0
	for s, i := range a.book.picks(ch, v, q.Relics) {
		if (i > 0) != (q.Relics[s] != 0) {
			return errors.New("une relique de ce build n'est plus dans ton inventaire")
		}
		if i > 0 {
			n++
		}
	}
	if n == 0 {
		return errors.New("ce build est vide")
	}
	for _, u := range ch.Presets[q.Wish.Hero] {
		if u.Index == q.At && u.Name != q.Was {
			return errors.New("ce preset a changé depuis : rouvre la fenêtre et choisis à nouveau")
		}
		if u.Index != q.At && u.Vessel == v.ID && u.Relics == q.Relics {
			return fmt.Errorf("ce build est déjà dans le jeu, sous le nom « %s »", u.Name)
		}
	}
	b, err := os.ReadFile(a.savePath)
	if err != nil {
		return err
	}
	if _, err := parseSave(b); err != nil {
		return err
	}
	out, err := injected(b, ch.Slot, q.At, q.Wish.Hero, v.ID, q.Relics, name, time.Now())
	if err != nil {
		return err
	}
	id, err := a.d.addBackup("ajout", "")
	if err != nil {
		return fmt.Errorf("rien n'a été ajouté : %w", err)
	}
	if copied, err := os.ReadFile(a.d.data("sauvegardes", id)); err != nil || !bytes.Equal(copied, b) || gameRunning() {
		return errors.New("la sauvegarde vient de changer : rien n'a été ajouté, réessaie")
	}
	a.saveAt = time.Time{} // read it again next time
	if err := writeFile(a.savePath, out); err != nil {
		return fmt.Errorf("rien n'a été ajouté, la sauvegarde n'a pas pu être écrite : %w", err)
	}
	if back, err := os.ReadFile(a.savePath); err != nil || !bytes.Equal(back, out) {
		if err := writeFile(a.savePath, b); err != nil {
			return errors.New("l'écriture a échoué : restaure la dernière copie dans l'onglet Sauvegardes")
		}
		return errors.New("l'écriture a échoué, ta sauvegarde d'avant a été remise")
	}
	j, _ := json.Marshal(lastImport{id, name, q.Wish.Hero, sumOf(out)})
	return writeFile(a.importFile(), j)
}

func (a *app) undoImport() error {
	if gameRunning() {
		return errors.New("Le jeu est ouvert : ferme-le avant d'annuler")
	}
	l := a.undoable()
	if l == nil {
		return errors.New("tu as rejoué depuis cet ajout : supprime plutôt le preset dans le jeu, pour ne pas perdre ta progression")
	}
	p, err := a.d.backupPath(l.Backup)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	if _, err := parseSave(b); err != nil {
		return errors.New("la copie d'avant l'ajout est abîmée : rien n'a été changé")
	}
	a.saveAt = time.Time{}
	if err := writeFile(a.savePath, b); err != nil {
		return err
	}
	return os.Remove(a.importFile())
}
