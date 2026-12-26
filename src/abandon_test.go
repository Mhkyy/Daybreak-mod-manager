package main

import (
	"os"
	"os/exec"
	"testing"
)

// A small interpreter for the few instructions the mod uses, with two games sharing flags.

type cond struct {
	flag, state int
	secs, since float64
	effect      bool
	sub         int
	isSub       bool
}

type game struct {
	no     int // player number
	alone  bool
	flags  map[int]int
	net    map[int]int // shared between games
	held   bool        // the player's own effect is on
	logs   []int
	status []int
}

func (g *game) flag(f int) int {
	if f >= 7000 && f < 7600 {
		if v, ok := g.net[f]; ok {
			return v
		}
	}
	return g.flags[f]
}

type thread struct {
	g     *game
	code  []instr
	pc    int
	until float64
	conds map[int][]cond
	wait  []cond
	done  bool
}

func (t *thread) ok(cs []cond, any bool, now float64) bool {
	for _, c := range cs {
		v := false
		switch {
		case c.isSub:
			v = t.ok(t.conds[c.sub], c.sub < 0, now)
		case c.effect:
			v = t.g.held
		case c.secs > 0:
			v = now-c.since >= c.secs
		default:
			v = t.g.flag(c.flag) == c.state
		}
		if v == any {
			return any
		}
	}
	return !any
}

func (t *thread) step(tt *testing.T, now float64) {
	for n := 0; !t.done; n++ {
		if n > 200 {
			tt.Fatal("endless loop")
		}
		if now < t.until {
			return
		}
		if t.wait != nil {
			if !t.ok(t.wait, false, now) {
				return
			}
			t.wait = nil
		}
		in := t.code[t.pc]
		t.pc++
		a := in.args
		s := func(i int) int { return int(int8(a[i])) }
		put := func(grp int, c cond) {
			if grp == 0 {
				t.wait = []cond{c}
			} else {
				t.conds[grp] = append(t.conds[grp], c)
			}
		}
		switch [2]int32{in.bank, in.id} {
		case [2]int32{2000, 2}, [2]int32{2007, 19}, [2]int32{2007, 21}:
			if in.bank == 2007 {
				t.g.status = append(t.g.status, int(i32(a, 0)))
			}
		case [2]int32{1014, 0}, [2]int32{1014, 4}, [2]int32{1014, 5}, [2]int32{1014, 6}, [2]int32{1014, 7}:
		case [2]int32{3, 0}:
			put(s(0), cond{flag: int(i32(a, 4)), state: s(1)})
		case [2]int32{4, 5}:
			put(s(0), cond{effect: true})
		case [2]int32{1, 0}:
			put(s(0), cond{secs: float64(f32(a, 4)), since: now})
		case [2]int32{0, 0}:
			put(s(0), cond{isSub: true, sub: s(2)})
		case [2]int32{1003, 1}:
			if t.g.flag(int(i32(a, 4))) == s(1) {
				t.pc += s(0)
			}
		case [2]int32{1003, 2}:
			if t.g.flag(int(i32(a, 4))) == s(1) {
				t.done = true
			}
		case [2]int32{1003, 5}:
			if t.g.alone {
				t.pc += s(0)
			}
		case [2]int32{1004, 6}:
			if t.g.no != s(1) {
				t.pc += s(0)
			}
		case [2]int32{1000, 103}:
			for i := t.pc; ; i++ {
				if t.code[i].bank == 1014 && int(t.code[i].id) == s(0) {
					t.pc = i
					break
				}
			}
		case [2]int32{1000, 4}:
			if s(0) == 0 {
				t.done = true
			} else {
				t.pc, t.conds, t.until = 0, map[int][]cond{}, now+.05
			}
		case [2]int32{1001, 0}:
			t.until = now + float64(f32(a, 0))
		case [2]int32{2003, 66}:
			t.g.flags[int(i32(a, 4))] = int(i32(a, 8))
		case [2]int32{2003, 69}:
			t.g.net[int(i32(a, 4))] = int(i32(a, 8))
		case [2]int32{2003, 100}:
			t.g.logs = append(t.g.logs, int(i32(a, 0)))
		case [2]int32{2004, 8}:
			t.g.flags[int(i32(a, 4))] = 1
		default:
			tt.Fatal("unknown instruction", in.bank, in.id)
		}
	}
}

func TestAbandon(t *testing.T) {
	a, _, _ := testBook(t)
	reg, _ := openReg(a.raw)
	_, hks, _ := a.d.sources()
	b := &build{reg: reg, hks: hks}
	b.rows, b.text = map[string]map[int32][]byte{}, map[string]map[int]string{}
	if err := patchAbandon(b); err != nil {
		t.Fatal(err)
	}
	if _, err := exec.LookPath("luac"); err == nil {
		f := t.TempDir() + "/c.lua"
		os.WriteFile(f, b.hks, 0600)
		if o, err := exec.Command("luac", "-p", f).CombinedOutput(); err != nil {
			t.Error(string(o))
		}
	} else {
		t.Log("no luac")
	}
	// hold: when each player holds the button; arena: a night boss is on
	run := func(players int, hold map[int][]float64, arena bool) (gs []*game, at []float64) {
		net := map[int]int{7500: 0, abandonGo: 1} // a leftover from the last expedition must not matter
		var ts []*thread
		for i := 1; i <= players; i++ {
			g := &game{no: i, alone: players == 1, flags: map[int]int{}, net: net}
			gs, at = append(gs, g), append(at, 0)
			for _, e := range b.events {
				ts = append(ts, &thread{g: g, code: e.code, conds: map[int][]cond{}})
			}
			if players > 1 {
				net[aliveFlag+i-1] = 1
			}
		}
		for now := 0.0; now < 120; now += .05 {
			if now > 5 {
				net[7500] = 1
			}
			if arena {
				net[7515] = 1
			}
			for i, g := range gs {
				g.held = false
				for _, h := range hold[i+1] {
					g.held = g.held || now >= h && now < h+1
				}
			}
			for _, x := range ts {
				x.step(t, now)
			}
			for i, g := range gs {
				if g.flags[7001] == 1 && at[i] == 0 {
					at[i] = now
				}
			}
		}
		return
	}
	ended := func(name string, at []float64, want bool) {
		for i, v := range at {
			if (v > 0) != want {
				t.Errorf("%s: player %d ended at %.1f", name, i+1, v)
			}
		}
		t.Log(name, at)
	}
	_, at := run(1, map[int][]float64{1: {30}}, false)
	ended("alone", at, true)
	_, at = run(1, nil, false)
	ended("nobody asks", at, false)
	gs, at := run(2, map[int][]float64{1: {30}, 2: {42}}, false)
	ended("two agree", at, true)
	if len(gs[0].logs) != 1 || gs[0].logs[0] != abandonLog || len(gs[1].logs) != 2 || gs[1].logs[0] != abandonLog+1 {
		t.Error("messages", gs[0].logs, gs[1].logs)
	}
	_, at = run(2, map[int][]float64{1: {30}, 2: {60}}, false)
	ended("too late", at, false)
	_, at = run(2, map[int][]float64{1: {30, 58}, 2: {60}}, false)
	ended("second try", at, true)
	_, at = run(2, map[int][]float64{2: {30, 40, 50}}, false)
	ended("only one insists", at, false)
	_, at = run(3, map[int][]float64{1: {30}, 2: {31}}, false)
	ended("one of three missing", at, false)
	_, at = run(3, map[int][]float64{1: {30}, 2: {31}, 3: {45}}, false)
	ended("three agree", at, true)
	_, at = run(2, map[int][]float64{1: {30}, 2: {31}}, true)
	ended("during a night boss", at, false)
}
