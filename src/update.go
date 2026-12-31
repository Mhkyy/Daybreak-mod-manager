package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Updates come from the public releases of a GitHub repository. A release is only accepted when it is signed
// with the author's key: somebody else's file, or a damaged one, is refused whatever the address says.

const (
	version     = 24
	updateFile  = "Daybreak-Mod-Manager.exe"
	releaseFile = "version.json"
	maxExe      = 64 << 20
)

// Set at build time: the repository the releases come from.
var updateRepo string

// The author's public key. The private one never goes in the sources or online.
var updateKey = "C+C+2++3KfpilgOnzdfMf+zVdRMD0BMXSazCjIv33mw="

var updateHost = "https://github.com"

type release struct {
	Version int    `json:"version"`
	Sum     string `json:"sha256"`
	Size    int64  `json:"size"`
	Notes   string `json:"notes"`
	Sign    string `json:"signature"`
}

func (r release) message() []byte {
	return []byte(fmt.Sprintf("launcher-daybreak\n%d\n%s\n%d\n%s", r.Version, r.Sum, r.Size, r.Notes))
}

func (r release) valid() error {
	k, err := base64.StdEncoding.DecodeString(updateKey)
	s, err2 := base64.StdEncoding.DecodeString(r.Sign)
	if err != nil || err2 != nil || len(k) != ed25519.PublicKeySize || !ed25519.Verify(k, r.message(), s) {
		return errors.New("cette mise à jour n'est pas signée par l'auteur du launcher : elle est refusée")
	}
	if r.Size <= 0 || r.Size > maxExe || len(r.Sum) != 64 {
		return errors.New("cette mise à jour est mal décrite : elle est refusée")
	}
	return nil
}

func signRelease(exe []byte, v int, notes string, key ed25519.PrivateKey) release {
	s := sha256.Sum256(exe)
	r := release{Version: v, Sum: hex.EncodeToString(s[:]), Size: int64(len(exe)), Notes: notes}
	r.Sign = base64.StdEncoding.EncodeToString(ed25519.Sign(key, r.message()))
	return r
}

var reRepo = regexp.MustCompile(`^(?:https?://)?(?:www\.)?(?:github\.com/)?([A-Za-z0-9](?:[A-Za-z0-9-]{0,38}))/([A-Za-z0-9._-]{1,100}?)(?:\.git)?/?(?:releases.*)?$`)

func cleanRepo(s string) (string, error) {
	m := reRepo.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil || strings.Trim(m[2], ".") == "" {
		return "", errors.New("adresse attendue : github.com/nom/depot")
	}
	return m[1] + "/" + m[2], nil
}

func (d *daybreak) repo() string {
	b, _ := os.ReadFile(d.data("maj.txt"))
	if r, err := cleanRepo(string(b)); err == nil {
		return r
	}
	return updateRepo
}

func fetch(url string, limit int64, wait time.Duration) ([]byte, error) {
	c := http.Client{Timeout: wait}
	r, err := c.Get(url)
	if err != nil {
		return nil, errors.New("GitHub ne répond pas : vérifie ta connexion")
	}
	defer r.Body.Close()
	if r.StatusCode == http.StatusNotFound {
		return nil, errors.New("aucune version publiée à cette adresse")
	}
	if r.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub a répondu %d : réessaie plus tard", r.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil {
		return nil, errors.New("le téléchargement s'est interrompu : réessaie")
	}
	if int64(len(b)) > limit {
		return nil, errors.New("fichier plus gros que prévu : il est refusé")
	}
	return b, nil
}

func latest(repo string) (r release, err error) {
	b, err := fetch(updateHost+"/"+repo+"/releases/latest/download/"+releaseFile, 64<<10, 10*time.Second)
	if err != nil {
		return
	}
	if json.Unmarshal(b, &r) != nil {
		return r, errors.New("la description de la mise à jour est illisible")
	}
	return r, r.valid()
}

// install downloads a release, checks it, and puts it in place of exe. The former one is kept in launcher_data.
func (d *daybreak) install(repo string, r release, exe string) error {
	if err := r.valid(); err != nil {
		return err
	}
	if r.Version <= version {
		return errors.New("tu as déjà cette version ou une plus récente")
	}
	b, err := fetch(fmt.Sprintf("%s/%s/releases/download/v%d/%s", updateHost, repo, r.Version, updateFile), r.Size, 5*time.Minute)
	if err != nil {
		return err
	}
	if s := sha256.Sum256(b); int64(len(b)) != r.Size || hex.EncodeToString(s[:]) != r.Sum || !bytes.HasPrefix(b, []byte("MZ")) {
		return errors.New("le fichier reçu ne correspond pas à la version signée : il est refusé")
	}
	fresh := exe + ".nouveau"
	if err := os.WriteFile(fresh, b, 0755); err != nil {
		return errors.New("impossible d'écrire dans le dossier de Daybreak : " + err.Error())
	}
	old := d.data("version_precedente.exe")
	os.MkdirAll(filepath.Dir(old), 0755)
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil { // Windows lets a running program be renamed, not overwritten
		os.Remove(fresh)
		return errors.New("le launcher n'a pas pu être remplacé : " + err.Error())
	}
	if err := os.Rename(fresh, exe); err != nil {
		os.Rename(old, exe)
		os.Remove(fresh)
		return errors.New("le launcher n'a pas pu être remplacé, rien n'a changé : " + err.Error())
	}
	return nil
}

// picture serves the player's own logo and background when there are some: an update must not take them away.
func (a *app) picture(name string) ([]byte, error) {
	if a.d != nil {
		if b, err := os.ReadFile(a.d.data("images", name)); err == nil && len(b) > 0 {
			return b, nil
		}
	}
	return pictures.ReadFile(name)
}

type updateState struct {
	Version int      `json:"version"`
	Repo    string   `json:"repo"`
	New     *release `json:"new"`
	Error   string   `json:"error,omitempty"`
	Checked int64    `json:"checked"`
}

// look asks GitHub once. It never runs without an address.
func (a *app) look() {
	a.mu.Lock()
	if a.d == nil {
		a.mu.Unlock()
		return
	}
	repo := a.d.repo()
	a.mu.Unlock()
	u := updateState{Version: version, Repo: repo}
	if repo != "" {
		r, err := latest(repo)
		if err != nil {
			u.Error = err.Error()
		} else if r.Version > version {
			u.New = &r
		}
		u.Checked = time.Now().Unix()
	}
	a.mu.Lock()
	a.upd = u
	a.mu.Unlock()
}

func (a *app) updateRoutes(m *http.ServeMux) {
	state := func(w http.ResponseWriter) {
		a.mu.Lock()
		u := a.upd
		a.mu.Unlock()
		u.Version = version
		reply(w, u)
	}
	m.HandleFunc("GET /api/update", func(w http.ResponseWriter, r *http.Request) { state(w) })
	m.HandleFunc("POST /api/update/{do}", func(w http.ResponseWriter, r *http.Request) {
		if a.d == nil {
			fail(w, errors.New("Daybreak n'est pas chargé"))
			return
		}
		switch r.PathValue("do") {
		case "check":
			a.look()
			state(w)
		case "repo":
			var q struct{ Repo string }
			json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&q)
			repo := ""
			var err error
			if strings.TrimSpace(q.Repo) != "" {
				if repo, err = cleanRepo(q.Repo); err != nil {
					fail(w, err)
					return
				}
			}
			if err = writeFile(a.d.data("maj.txt"), []byte(repo)); err != nil {
				fail(w, err)
				return
			}
			a.look()
			state(w)
		case "install":
			a.mu.Lock()
			u := a.upd
			a.mu.Unlock()
			if u.New == nil {
				fail(w, errors.New("aucune mise à jour à installer"))
				return
			}
			if gameRunning() {
				fail(w, errors.New("Le jeu est ouvert : ferme-le avant de mettre le launcher à jour"))
				return
			}
			exe, err := os.Executable()
			if err == nil {
				err = a.d.install(u.Repo, *u.New, exe)
			}
			if err != nil {
				fail(w, err)
				return
			}
			reply(w, map[string]bool{"ok": true})
			go func() { // let the page say goodbye, then hand over
				time.Sleep(900 * time.Millisecond)
				restart(exe)
				os.Exit(0)
			}()
		default:
			http.NotFound(w, r)
		}
	})
}
