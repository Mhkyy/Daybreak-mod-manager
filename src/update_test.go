package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestUpdate(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	_, other, _ := ed25519.GenerateKey(nil)
	keepKey, keepHost := updateKey, updateHost
	defer func() { updateKey, updateHost = keepKey, keepHost }()
	updateKey = base64.StdEncoding.EncodeToString(pub)
	exe := []byte("MZ a new launcher")
	served, r := exe, signRelease(exe, version+1, "Des nouveautés", key)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch {
		case q.URL.Path == "/moi/depot/releases/latest/download/version.json":
			json.NewEncoder(w).Encode(r)
		case strings.HasSuffix(q.URL.Path, "/"+updateFile) && strings.HasPrefix(q.URL.Path, "/moi/depot/releases/download/v"):
			w.Write(served)
		default:
			http.NotFound(w, q)
		}
	}))
	defer s.Close()
	updateHost = s.URL
	d := &daybreak{root: t.TempDir()}
	p := d.root + "/Launcher Daybreak.exe"
	os.WriteFile(p, []byte("MZ old"), 0755)
	now := func() string { b, _ := os.ReadFile(p); return string(b) }
	refuse := func(why string) {
		t.Helper()
		x, err := latest("moi/depot")
		if err == nil {
			err = d.install("moi/depot", x, p)
		}
		if err == nil || now() != "MZ old" {
			t.Error("accepted:", why)
		} else {
			t.Log(why, "->", err)
		}
	}
	good := r
	r = signRelease(exe, version+1, "x", other)
	refuse("signed by somebody else")
	r = good
	r.Version++
	refuse("version changed after signing")
	r = signRelease(exe, version, "", key)
	refuse("same version again")
	r = good
	served = []byte("MZ a bad launcher")
	refuse("another file, same size")
	served = append([]byte{}, append(exe, 0)...)
	refuse("longer file")
	served = exe
	if _, err := latest("moi/rien"); err == nil {
		t.Error("missing repository")
	}
	if err := d.install("moi/depot", good, p); err != nil || now() != string(exe) {
		t.Fatal(err, now())
	}
	if b, _ := os.ReadFile(d.data("version_precedente.exe")); string(b) != "MZ old" {
		t.Error("the former version is lost")
	}
	if l, _ := os.ReadDir(d.root); len(l) != 2 {
		t.Error("leftovers", l)
	}
	for in, out := range map[string]string{"https://github.com/someone/launcher": "someone/launcher", "someone/launcher": "someone/launcher", " github.com/someone/launcher.git ": "someone/launcher", "https://github.com/someone/launcher/releases/latest": "someone/launcher", "https://evil.com/mk/x": "", "mk/..": "", "mk": "", "../../x/y": ""} {
		if g, _ := cleanRepo(in); g != out {
			t.Errorf("%q gives %q", in, g)
		}
	}
}

// The release file made by outil/signer.go must be accepted by the launcher as it is built.
func TestSigned(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("TEST_RELEASE"))
	if err != nil {
		t.Skip("no release here")
	}
	var r release
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	if err := r.valid(); err != nil {
		t.Fatal(err)
	}
	r.Notes += "."
	if r.valid() == nil {
		t.Error("changed notes accepted")
	}
}
