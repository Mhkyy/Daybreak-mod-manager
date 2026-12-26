package main

import (
	"bytes"
	"errors"
)

// oodlePack compresses one block with the game's own oo2core DLL, like the files Daybreak ships.
var oodlePack func(raw []byte) ([]byte, error)

const krakBlock = 0x40000

var errKrak = errors.New("le fichier d'icônes de Daybreak a changé de forme : décoche « Icônes réduites » dans la page Mods")

// patchKrak returns the same DCX file with new contents. Only the blocks that differ are compressed again:
// everything else, the format included, stays exactly as Daybreak made it.
func patchKrak(file, old, new []byte) (out []byte, err error) {
	defer guard(&err)
	if len(old) != len(new) || !bytes.HasPrefix(file, []byte("DCX\x00")) || string(file[0x28:0x2c]) != "KRAK" || int(be.Uint32(file[0x1c:])) != len(old) {
		return nil, errKrak
	}
	if oodlePack == nil {
		return nil, errors.New("oo2core_9_win64.dll introuvable dans le dossier du jeu")
	}
	src := file[0x4c : 0x4c+int(be.Uint32(file[0x20:]))]
	out = append(make([]byte, 0, len(file)+1<<16), file[:0x4c]...)
	for at := 0; at < len(old); at += krakBlock {
		end := min(at+krakBlock, len(old))
		// block header: decoder 6 is Kraken, bit 7 says the block does not look at the ones before it
		if src[0]&0x8f != 0x8c || src[1] != 6 {
			return nil, errKrak
		}
		n := 2
		if src[0]&0x40 != 0 { // stored as is
			n += end - at
		} else if v := int(src[2])<<16 | int(src[3])<<8 | int(src[4]); v&0x3ffff != 0x3ffff {
			n += 3 + v&0x3ffff + 1
		} else if v>>18 == 1 { // one repeated byte
			n += 4
		} else {
			return nil, errKrak
		}
		if bytes.Equal(old[at:end], new[at:end]) {
			out = append(out, src[:n]...)
		} else {
			c, err := oodlePack(new[at:end])
			if err != nil {
				return nil, err
			}
			out = append(out, c...)
		}
		src = src[n:]
	}
	if len(src) != 0 {
		return nil, errKrak
	}
	be.PutUint32(out[0x20:], uint32(len(out)-0x4c))
	out = append(out, make([]byte, (16-len(out)%16)%16)...)
	if back, err := undcx(out); err != nil || !bytes.Equal(back, new) {
		return nil, errKrak
	}
	return out, nil
}
