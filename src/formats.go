package main

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"encoding/asn1"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/klauspost/compress/zstd"
)

var le = binary.LittleEndian
var be = binary.BigEndian

func i32(b []byte, o int) int32   { return int32(le.Uint32(b[o:])) }
func i64(b []byte, o int) int     { return int(le.Uint64(b[o:])) }
func f32(b []byte, o int) float32 { return math.Float32frombits(le.Uint32(b[o:])) }

func wstr(b []byte, o int) string {
	var u []uint16
	for ; o+1 < len(b); o += 2 {
		c := le.Uint16(b[o:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

// guard turns an out-of-range read in a damaged file into an ordinary error.
func guard(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("fichier illisible : %v", r)
	}
}

// oodle is filled in at startup (the game's own oo2core DLL on Windows).
var oodle func(src []byte, rawLen int) ([]byte, error)

func undcx(d []byte) (out []byte, err error) {
	defer guard(&err)
	if !bytes.HasPrefix(d, []byte("DCX\x00")) {
		return d, nil
	}
	raw, comp := int(be.Uint32(d[0x1c:])), int(be.Uint32(d[0x20:]))
	buf := d[0x4c : 0x4c+comp]
	switch string(d[0x28:0x2c]) {
	case "ZSTD":
		z, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxWindow(1<<30))
		if err != nil {
			return nil, err
		}
		defer z.Close()
		return z.DecodeAll(buf, make([]byte, 0, raw))
	case "KRAK":
		if oodle == nil {
			return nil, errors.New("oo2core_9_win64.dll introuvable dans le dossier du jeu")
		}
		return oodle(buf, raw)
	case "DFLT":
		r, err := zlib.NewReader(bytes.NewReader(buf))
		if err != nil {
			return nil, err
		}
		return io.ReadAll(r)
	}
	return nil, fmt.Errorf("compression inconnue %q", d[0x28:0x2c])
}

type entry struct {
	name string
	data []byte
	hdr  int // offset of the entry header in the binder
	off  int
}

func bnd4(b []byte) (out []entry, err error) {
	defer guard(&err)
	if !bytes.HasPrefix(b, []byte("BND4")) {
		return nil, errors.New("BND4 attendu")
	}
	n, hs := int(i32(b, 0xc)), i64(b, 0x20)
	for i := 0; i < n; i++ {
		o := 0x40 + i*hs
		size := i64(b, o+8)
		off := int(le.Uint32(b[o+24:]))
		name := strings.ReplaceAll(wstr(b, int(le.Uint32(b[o+32:]))), "\\", "/")
		out = append(out, entry{name[strings.LastIndex(name, "/")+1:], b[off : off+size], o, off})
	}
	return
}

func readFMG(d []byte) (out map[int]string, err error) {
	defer guard(&err)
	out = map[int]string{}
	groups, so := int(i32(d, 0xc)), i64(d, 0x18)
	for i := 0; i < groups; i++ {
		o := 0x28 + i*16
		a, f, l := int(i32(d, o)), int(i32(d, o+4)), int(i32(d, o+8))
		for k := 0; k <= l-f; k++ {
			if p := i64(d, so+(a+k)*8); p != 0 {
				out[f+k] = wstr(d, p)
			}
		}
	}
	return
}

type texFile struct {
	name string
	dds  []byte
}

func readTPF(d []byte) (out []texFile, err error) {
	defer guard(&err)
	n := int(i32(d, 8))
	for i := 0; i < n; i++ {
		o := 0x10 + i*20
		do, sz := int(le.Uint32(d[o:])), int(le.Uint32(d[o+4:]))
		x := d[do : do+sz]
		if x, err = undcx(x); err != nil {
			return
		}
		out = append(out, texFile{strings.ToLower(wstr(d, int(le.Uint32(d[o+12:])))), x})
	}
	return
}

// ---- regulation.bin -------------------------------------------------------

var regKey = []byte{0x9a, 0x8e, 0xe9, 0x0c, 0x4c, 0x01, 0xa4, 0x31, 0x68, 0xa1, 0x7d, 0x9d, 0x75, 0xe4, 0xa7, 0xd0,
	0x21, 0x07, 0xeb, 0xcf, 0x43, 0xd5, 0xac, 0xb0, 0x55, 0x4f, 0x94, 0x16, 0x01, 0xb5, 0x79, 0x18}

func decryptReg(d []byte) ([]byte, error) {
	if len(d) < 64 || len(d)%16 != 0 {
		return nil, errors.New("regulation.bin invalide")
	}
	c, _ := aes.NewCipher(regKey)
	out := make([]byte, len(d)-16)
	cipher.NewCBCDecrypter(c, d[:16]).CryptBlocks(out, d[16:])
	return undcx(out)
}

func encryptReg(raw []byte) ([]byte, error) {
	b, err := dcx(raw)
	if err != nil {
		return nil, err
	}
	return sealReg(b), nil
}

func sealReg(b []byte) []byte {
	b = append(b, make([]byte, (16-len(b)%16)%16)...)
	c, _ := aes.NewCipher(regKey)
	out := make([]byte, 16+len(b))
	cipher.NewCBCEncrypter(c, out[:16]).CryptBlocks(out[16:], b)
	return out
}

type param struct {
	b    []byte // slice into the regulation, edits are in place
	ids  []int32
	offs []int
}

type regulation struct {
	raw    []byte
	params map[string]*param
}

func openReg(raw []byte) (r *regulation, err error) {
	defer guard(&err)
	es, err := bnd4(raw)
	if err != nil {
		return nil, err
	}
	r = &regulation{raw, map[string]*param{}}
	for _, e := range es {
		p := &param{b: raw[e.off : e.off+len(e.data)]}
		n := int(le.Uint16(p.b[0xa:]))
		for i := 0; i < n; i++ {
			o := 0x40 + i*24
			p.ids = append(p.ids, i32(p.b, o))
			p.offs = append(p.offs, i64(p.b, o+8))
		}
		r.params[strings.TrimSuffix(e.name, ".param")] = p
	}
	return
}

func (r *regulation) param(n string) (*param, error) {
	if p := r.params[n]; p != nil && len(p.offs) > 0 {
		return p, nil
	}
	return nil, fmt.Errorf("table %s absente", n)
}

// ---- game archives (dataN.bhd / dataN.bdt) --------------------------------

type rng struct{ a, b int64 }
type arcFile struct {
	bdt         string
	off         int64
	padded, siz int
	key         []byte
	ranges      []rng
}

type archives struct {
	mu    sync.Mutex
	dir   string
	index map[uint64]arcFile
}

func pathHash(p string) uint64 {
	p = strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	var h uint64
	for _, c := range []byte(p) {
		h = h*0x85 + uint64(c)
	}
	return h
}

func rsaDecrypt(d []byte, key string) ([]byte, error) {
	bl, _ := pem.Decode([]byte(key))
	if bl == nil {
		return nil, errors.New("clé illisible")
	}
	var pk struct{ N, E *big.Int }
	if _, err := asn1.Unmarshal(bl.Bytes, &pk); err != nil {
		return nil, err
	}
	in, outN := (pk.N.BitLen()+7)/8, (pk.N.BitLen()-1)/8
	out := make([]byte, 0, len(d))
	n := len(d) / in
	res := make([][]byte, n)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i := 0; i < n; i++ {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			m := new(big.Int).SetBytes(d[i*in : (i+1)*in])
			m.Exp(m, pk.E, pk.N)
			res[i] = make([]byte, outN)
			m.FillBytes(res[i])
		}()
	}
	wg.Wait()
	for _, r := range res {
		out = append(out, r...)
	}
	return out, nil
}

func openArchives(gameDir string) (*archives, error) {
	a := &archives{dir: gameDir, index: map[uint64]arcFile{}}
	for _, n := range []string{"data0", "data1", "data2", "data3", "dlc01"} {
		if err := a.add(n, nrKeys[n]); err != nil {
			if n == "dlc01" && os.IsNotExist(err) {
				continue
			}
			return nil, fmt.Errorf("%s : %w", n, err)
		}
	}
	return a, nil
}

func (a *archives) add(name, key string) (err error) {
	d, err := os.ReadFile(filepath.Join(a.dir, name+".bhd"))
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(d, []byte("BHD5")) {
		if d, err = rsaDecrypt(d, key); err != nil {
			return err
		}
	}
	defer guard(&err)
	if !bytes.HasPrefix(d, []byte("BHD5")) {
		return errors.New("index non déchiffré")
	}
	nb, bo := int(i32(d, 0x10)), int(i32(d, 0x14))
	for i := 0; i < nb; i++ {
		c, o := int(i32(d, bo+i*8)), int(i32(d, bo+i*8+4))
		for k := 0; k < c; k++ {
			p := o + k*40
			f := arcFile{bdt: name + ".bdt", padded: int(i32(d, p+8)), siz: int(i32(d, p+12)), off: int64(i64(d, p+16))}
			if ko := i64(d, p+32); ko != 0 {
				f.key = append([]byte{}, d[ko:ko+16]...)
				rc := int(i32(d, ko+16))
				for j := 0; j < rc; j++ {
					f.ranges = append(f.ranges, rng{int64(i64(d, ko+20+j*16)), int64(i64(d, ko+28+j*16))})
				}
			}
			a.index[le.Uint64(d[p:])] = f
		}
	}
	return nil
}

func (a *archives) read(path string) ([]byte, error) {
	f, ok := a.index[pathHash(path)]
	if !ok {
		return nil, os.ErrNotExist
	}
	return a.readFile(f)
}

func (a *archives) readFile(f arcFile) ([]byte, error) {
	h, err := os.Open(filepath.Join(a.dir, f.bdt))
	if err != nil {
		return nil, err
	}
	defer h.Close()
	b := make([]byte, f.padded)
	if _, err := h.ReadAt(b, f.off); err != nil {
		return nil, err
	}
	if f.key != nil {
		c, _ := aes.NewCipher(f.key)
		for _, r := range f.ranges {
			if r.a < 0 || r.b > int64(len(b)) || r.a >= r.b {
				continue
			}
			for o := r.a; o+16 <= r.b; o += 16 {
				c.Decrypt(b[o:], b[o:])
			}
		}
	}
	if f.siz > 0 && f.siz <= len(b) {
		b = b[:f.siz]
	}
	return b, nil
}
