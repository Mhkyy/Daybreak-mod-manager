package main

import (
	_ "embed"
	"net/http"
	"os"
	"strconv"
	"strings"
)

//go:embed changelog.txt
var changelogText string

type patchNote struct {
	Version int      `json:"version"`
	Date    string   `json:"date"`
	En      []string `json:"en"`
	Fr      []string `json:"fr"`
}

// changelog reads changelog.txt: a title "## version date", the English lines, a line of dashes, the French lines.
func changelog() (l []patchNote) {
	french := false
	for _, s := range strings.Split(changelogText, "\n") {
		s = strings.TrimSpace(s)
		if t, ok := strings.CutPrefix(s, "## "); ok {
			v, date, _ := strings.Cut(t, " ")
			n, _ := strconv.Atoi(v)
			l, french = append(l, patchNote{Version: n, Date: date}), false
		} else if s == "---" {
			french = true
		} else if t, ok := strings.CutPrefix(s, "- "); ok && l != nil {
			r := &l[len(l)-1]
			if french {
				r.Fr = append(r.Fr, t)
			} else {
				r.En = append(r.En, t)
			}
		}
	}
	return
}

func (a *app) changelogRoutes(m *http.ServeMux) {
	// "fresh" is true until the player has seen what this version brought.
	m.HandleFunc("GET /api/changelog", func(w http.ResponseWriter, r *http.Request) {
		fresh := false
		if a.d != nil {
			b, _ := os.ReadFile(a.d.data("nouveautes.txt"))
			fresh = strings.TrimSpace(string(b)) != strconv.Itoa(version)
		}
		reply(w, map[string]any{"list": changelog(), "fresh": fresh})
	})
	m.HandleFunc("POST /api/changelog", func(w http.ResponseWriter, r *http.Request) {
		if a.d != nil {
			writeFile(a.d.data("nouveautes.txt"), []byte(strconv.Itoa(version)))
		}
		reply(w, true)
	})
}
