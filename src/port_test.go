package main

import (
	"fmt"
	"os"
	"testing"
)

func TestPortraits(t *testing.T) {
	enc, _ := os.ReadFile(U + "mod/regulation.bin")
	raw, _ := decryptReg(enc)
	d := &daybreak{root: U}
	s, e := newStudio(d, "", raw)
	if e != nil {
		t.Fatal(e)
	}
	for _, id := range []int{186, 158, 49, 40, 173} {
		as, n := s.resolve(catalog[id])
		for _, a := range as {
			j, e := s.portrait(a)
			fmt.Println(catalog[id].Name, a, n, len(j), e, fmt.Sprintf("%032b", s.mask(a.npc)))
			if e == nil {
				os.WriteFile(fmt.Sprintf("/tmp/p%d.jpg", id), j, 0644)
			}
		}
	}
	b := catalog[132]
	b.Port = nil
	b.Sites = [][2]int{{4658, 3}}
	as, n := s.resolve(b)
	fmt.Println("resolve", as, n)
}
