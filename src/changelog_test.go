package main

import "testing"

func TestChangelog(t *testing.T) {
	l := changelog()
	if len(l) == 0 || l[0].Version != version {
		t.Fatal("this version has no entry in changelog.txt")
	}
	for i, r := range l {
		if len(r.En) == 0 || len(r.En) != len(r.Fr) || i > 0 && r.Version >= l[i-1].Version {
			t.Error(r.Version, len(r.En), len(r.Fr))
		}
	}
}
