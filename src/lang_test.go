package main

import (
	"strings"
	"testing"
)

// Every line of en.txt must be usable, and must put back as many pieces as it takes.
func TestEnglish(t *testing.T) {
	for i, l := range strings.Split(strings.TrimSpace(english), "\n") {
		fr, en, ok := strings.Cut(l, " => ")
		if !ok || fr == "" || en == "" {
			t.Errorf("line %d: %q", i+1, l)
			continue
		}
		n := strings.Count(fr, "#") + strings.Count(fr, "*")
		for k := 1; k <= 9; k++ {
			if strings.Contains(en, "$"+string(rune('0'+k))) && k > n {
				t.Errorf("line %d asks for $%d: %s", i+1, k, l)
			}
		}
	}
}
