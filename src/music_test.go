package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func bankObj(b []byte, id uint32) []byte {
	k := packer(id)
	for o := 0; ; o++ {
		i := bytes.Index(b[o:], k)
		if i < 0 {
			return nil
		}
		o += i
		if n := int(le.Uint32(b[o-4:])); o > 5 && n > 40 && n < 200000 && b[o-5] < 25 && b[o-5] > 0 && o+n <= len(b) && b[o-5+5+n] < 25 {
			return b[o+4 : o+n]
		}
	}
}

func TestBank(t *testing.T) {
	raw, _ := os.ReadFile(U + "mod/sd/cs_smain.bnk")
	parent := uint32(39281097)
	// rebuild a segment/track/playlist Daybreak made, with our own writer
	real := bankObj(raw, 233615600)
	mine := append(packer(byte(0)), nodeBase(parent, byte(7), float32(80), byte(0), float32(-12))...)
	if !bytes.HasPrefix(real, mine) {
		t.Errorf("segment base\n%x\n%x", mine, real[:len(mine)+4])
	}
	if !bytes.HasPrefix(real[len(mine):], append(packer(1, 187030831), meter...)) {
		t.Errorf("segment meter %x", real[len(mine):])
	}
	tr := bankObj(raw, 187030831)
	want := packer(byte(0), 1, 0x00040001, byte(2), 525000, 1514933, byte(0), 1, 0, 525000, 0)
	if !bytes.HasPrefix(tr, want) || !bytes.HasSuffix(tr, append(append(packer(1, 0), nodeBase(233615600, byte(7), float32(80))...), packer(byte(0), 0)...)) {
		t.Errorf("track %x", tr)
	}
	rs := bankObj(raw, 39281097)
	want = append(append(packer(byte(0)), nodeBase(1414181905)...), packer(1, 233615600)...)
	want = append(append(want, meter...), packer(1, 1, -1, 1, -1, 500, 1, 500, 7, 0, byte(0), 500, 8, 0, 0, 0, uint16(0), uint16(0), byte(1), byte(0), byte(0), 2, 0, 140877466, 1, 0, uint16(0), uint16(0), uint16(0), 50000, uint16(0), byte(1), byte(0))...)
	if !bytes.HasPrefix(rs, want) {
		t.Errorf("list\n%x\n%x", want, rs)
	}
	out, err := addPlaylist(raw, ownState, []track{{1950000000, 1000000, 5.2, -12}, {1950000001, 900000, 4.6, -18}}, true)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile("/tmp/own.bnk", out, 0644)
	if _, err = addPlaylist(out, ownState, []track{{1, 1, 1, 1}}, true); err == nil {
		t.Error("slot used twice")
	}
	// sound file
	var pcm []byte
	for i := 0; i < songRate*3; i++ {
		v := uint16(int16(8000 * math.Sin(float64(i)/20)))
		pcm = le.AppendUint16(le.AppendUint16(pcm, v), v)
	}
	p := filepath.Join(t.TempDir(), "a", "x.wem")
	rms, secs, err := importPCM(p, bytes.NewReader(pcm))
	t.Log(rms, secs, err, gainOf(song{Volume: 100, Rms: rms}))
	b, _ := os.ReadFile(p)
	os.WriteFile("/tmp/x.wem", b, 0644)
}
