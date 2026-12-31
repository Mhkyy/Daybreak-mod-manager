package main

import (
	"bytes"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed logo.jpg fond.jpg
var pictures embed.FS

//go:embed index.html
var indexHTML string

//go:embed en.txt
var english string

type app struct {
	mu       sync.Mutex
	d        *daybreak
	raw      []byte // Daybreak's own regulation, decrypted
	base     uint16
	s        settings
	gal      *gallery
	gameDir  string
	arc      *archives
	weak     [][]form
	book     *relicBook
	guide    *guide
	upd      updateState
	bookErr  error
	saveAt   time.Time
	atlas    *atlas
	arms     []arm
	savePath string
	chars    []*character
	fatal    string
	clients  int
	lastSeen time.Time
}

func (a *app) load() {
	exe, _ := os.Executable()
	cwd, _ := os.Getwd()
	a.gal = &gallery{Names: map[int]string{}, Have: map[int]bool{}}
	a.s = defaults()
	var err error
	if a.d, err = findDaybreak(filepath.Dir(exe), cwd, filepath.Dir(filepath.Dir(exe))); err != nil {
		a.fatal = err.Error()
		return
	}
	os.MkdirAll(a.d.data(), 0755)
	if b, err := os.ReadFile(a.d.data("settings.json")); err == nil {
		s := defaults()
		if json.Unmarshal(b, &s) == nil {
			a.s = s.clean()
		}
	}
	if b, err := os.ReadFile(a.d.data("game.txt")); err == nil {
		a.gameDir = gameFolder(strings.TrimSpace(string(b)))
	}
	if a.gameDir == "" {
		a.gameDir = findGame()
	}
	a.open()
}

// open needs the game's own decompression library, so it runs again once the game folder is known.
func (a *app) open() {
	a.fatal = ""
	if a.gameDir != "" {
		setOodle(a.gameDir)
	}
	reg, hks, err := a.d.sources()
	if err == nil {
		a.base = fingerprint(reg, hks)
		a.raw, err = decryptReg(reg)
	}
	if err != nil {
		if a.gameDir == "" {
			a.fatal = "nogame"
		} else {
			a.fatal = err.Error()
		}
		return
	}
	go func() {
		if !gameRunning() {
			a.mu.Lock()
			a.d.addBackup("auto", "")
			a.mu.Unlock()
		}
		if bk, err := a.openBook(); err == nil {
			a.d.buildArt(bk)
			a.d.buildSkins()
			debug.FreeOSMemory()
		}
		a.gal.run(a.d, a.gameDir, a.raw)
		debug.FreeOSMemory()
	}()
}

// archiveFile reads a file Daybreak does not ship from the game's own archives.
func (a *app) archiveFile(p string) ([]byte, error) {
	if a.arc == nil {
		var err error
		if a.arc, err = openArchives(a.gameDir); err != nil {
			return nil, err
		}
	}
	b, err := a.arc.read(p)
	if err != nil {
		return nil, err
	}
	return undcx(b)
}

type preset struct {
	Name string `json:"name"`
	Code string `json:"code"`
}

func (a *app) presets() (l []preset) {
	b, _ := os.ReadFile(a.d.data("presets.json"))
	json.Unmarshal(b, &l)
	return
}

func (a *app) savePresets(l []preset) error {
	b, _ := json.MarshalIndent(l, "", " ")
	return writeFile(a.d.data("presets.json"), b)
}

func (a *app) presetView() []map[string]any {
	out := []map[string]any{}
	for _, p := range a.presets() {
		s, _, err := decodeCode(p.Code)
		out = append(out, map[string]any{"name": p.Name, "settings": s, "ok": err == nil})
	}
	return out
}

func (a *app) shots() map[string]int64 {
	m := map[string]int64{}
	l, _ := os.ReadDir(a.d.data("captures"))
	for _, f := range l {
		if i, err := f.Info(); err == nil && strings.HasSuffix(f.Name(), ".jpg") {
			m[strings.TrimSuffix(f.Name(), ".jpg")] = i.ModTime().Unix()
		}
	}
	return m
}

// pasted downloads the one picture whose address the player has pasted.
func pasted(u string) ([]byte, error) {
	c := http.Client{Timeout: 20 * time.Second}
	r, err := c.Get(u)
	if err != nil {
		return nil, errors.New("ce site ne répond pas : utilise « Copier l'image » à la place de son adresse")
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 40<<20))
	if err == nil && r.StatusCode == http.StatusOK {
		b, err = shrink(b)
	}
	if err != nil || r.StatusCode != http.StatusOK {
		return nil, errors.New("cette adresse ne donne pas une image lisible : utilise « Copier l'image »")
	}
	return b, nil
}

// shrink turns any pasted picture into a reasonable JPEG.
func shrink(b []byte) ([]byte, error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width*c.Height > 60e6 {
		return nil, errors.New("Image illisible : utilise un PNG ou un JPEG")
	}
	m, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, errors.New("Image illisible : utilise un PNG ou un JPEG")
	}
	w, h := m.Bounds().Dx(), m.Bounds().Dy()
	k := max(1, float64(max(w, h))/1280)
	nw, nh := int(float64(w)/k), int(float64(h)/k)
	o := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		for x := 0; x < nw; x++ {
			var r, g, bl, n uint32
			for sy := int(float64(y) * k); sy < max(int(float64(y)*k)+1, int(float64(y+1)*k)) && sy < h; sy++ {
				for sx := int(float64(x) * k); sx < max(int(float64(x)*k)+1, int(float64(x+1)*k)) && sx < w; sx++ {
					cr, cg, cb, _ := m.At(m.Bounds().Min.X+sx, m.Bounds().Min.Y+sy).RGBA()
					r, g, bl, n = r+cr>>8, g+cg>>8, bl+cb>>8, n+1
				}
			}
			n = max(n, 1)
			o.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
		}
	}
	return jpg(o), nil
}

func (a *app) plan() plan {
	r, err := openReg(bytes.Clone(a.raw))
	if err != nil {
		return plan{}
	}
	p, _ := applyBosses(r, a.s.Off)
	return p
}

func (a *app) save(s settings) error {
	a.s = s.clean()
	b, _ := json.Marshal(a.s)
	return writeFile(a.d.data("settings.json"), b)
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(400)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func (a *app) result() map[string]any {
	return map[string]any{"settings": a.s, "code": encodeCode(a.s, a.base), "check": checkCode(a.s, a.base), "plan": a.plan()}
}

func (a *app) routes(token, host string) http.Handler {
	m := http.NewServeMux()
	for _, n := range []string{"logo.jpg", "fond.jpg"} {
		m.HandleFunc("GET /"+n, func(w http.ResponseWriter, r *http.Request) {
			b, err := a.picture(n)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(b)
		})
	}
	m.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		lang := ""
		if a.d != nil {
			if b, _ := os.ReadFile(a.d.data("langue.txt")); string(b) == "en" || string(b) == "fr" {
				lang = string(b)
			}
		}
		l := look{ID: "aube", Sat: 1}
		if a.d != nil {
			l = a.d.look()
		}
		words, _ := json.Marshal(english)
		skin, _ := json.Marshal(l)
		page := strings.Replace(indexHTML, `<html lang=""`, `<html lang="`+lang+`"`, 1)
		page = strings.Replace(page, "/*SKIN*/null", string(skin), 1)
		fmt.Fprint(w, strings.Replace(page, "/*EN*/''", string(words), 1))
	})
	m.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.fatal != "" {
			reply(w, map[string]any{"fatal": a.fatal})
			return
		}
		v := a.result()
		v["tested"] = confirmed
		_, noPhoto := os.Stat(a.d.data("photos.txt"))
		v["photo"] = noPhoto == nil
		v["mods"], v["catalog"], v["lords"], v["worlds"] = mods, catalog, nightlords, worlds
		own := []int{} // Daybreak's own Everdark chances, by depth
		if b, err := os.ReadFile(filepath.Join(a.d.root, "tools", "ChanceSetter.ini")); err == nil {
			for d := 1; d <= 5; d++ {
				own = append(own, int(iniGet(string(b), fmt.Sprintf("everdarkChances.depth%d", d), "Gladius")))
			}
		}
		v["darkOwn"], v["darkGame"] = own, gameDark
		v["posture"], v["camera"] = a.postureView(), a.cameraView()
		v["presets"], v["shots"] = a.presetView(), a.shots()
		v["damage"], v["ailments"] = damageKinds, ailmentKinds
		if a.weak == nil {
			if reg, err := openReg(a.raw); err == nil {
				a.weak, _ = weaknesses(reg)
			}
		}
		v["weak"] = a.weak
		v["daybreak"], v["defaults"] = strings.TrimSuffix(filepath.Base(a.d.me3), ".me3"), defaults()
		reply(w, v)
	})
	m.HandleFunc("GET /api/gallery", func(w http.ResponseWriter, r *http.Request) {
		a.gal.mu.Lock()
		defer a.gal.mu.Unlock()
		reply(w, a.gal)
	})
	m.HandleFunc("POST /api/settings", func(w http.ResponseWriter, r *http.Request) {
		s := defaults()
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&s); err != nil {
			fail(w, err)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.fatal != "" {
			fail(w, errors.New("Daybreak n'est pas chargé"))
			return
		}
		if err := a.save(s); err != nil {
			fail(w, err)
			return
		}
		reply(w, a.result())
	})
	m.HandleFunc("POST /api/import", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Code string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q)
		s, base, err := decodeCode(q.Code)
		if err != nil {
			fail(w, err)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.fatal != "" {
			fail(w, errors.New("Daybreak n'est pas chargé"))
			return
		}
		if err := a.save(s); err != nil {
			fail(w, err)
			return
		}
		v := a.result()
		v["sameBase"] = base == a.base
		reply(w, v)
	})
	m.HandleFunc("POST /api/presets", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Do, Name string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q)
		q.Name = strings.TrimSpace(q.Name)
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.fatal != "" || q.Name == "" || len([]rune(q.Name)) > 40 {
			fail(w, errors.New("Donne un nom au preset, 40 caractères au maximum"))
			return
		}
		l, at := a.presets(), -1
		for i, p := range l {
			if strings.EqualFold(p.Name, q.Name) {
				at = i
			}
		}
		switch {
		case q.Do == "save" && at < 0:
			l = append(l, preset{q.Name, encodeCode(a.s, a.base)})
		case q.Do == "save":
			l[at].Code = encodeCode(a.s, a.base)
		case q.Do == "delete" && at >= 0:
			l = append(l[:at], l[at+1:]...)
		}
		if err := a.savePresets(l); err != nil {
			fail(w, err)
			return
		}
		reply(w, a.presetView())
	})
	shot := func(r *http.Request) string {
		i, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || i < 0 || i >= len(catalog) || a.d == nil {
			return ""
		}
		return a.d.data("captures", fmt.Sprint(i, ".jpg"))
	}
	m.HandleFunc("PUT /api/shot/{id}", func(w http.ResponseWriter, r *http.Request) {
		p := shot(r)
		if p == "" {
			http.NotFound(w, r)
			return
		}
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 40<<20))
		if err == nil {
			b, err = shrink(b)
		}
		if err == nil {
			err = writeFile(p, b)
		}
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, a.shots())
	})
	m.HandleFunc("DELETE /api/shot/{id}", func(w http.ResponseWriter, r *http.Request) {
		if p := shot(r); p != "" {
			os.Remove(p)
		}
		reply(w, a.shots())
	})
	m.HandleFunc("GET /shot/{id}", func(w http.ResponseWriter, r *http.Request) {
		p := shot(r)
		if p == "" {
			http.NotFound(w, r)
			return
		}
		http.ServeFile(w, r, p)
	})
	m.HandleFunc("POST /api/lang", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Lang string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&q)
		if a.d != nil && (q.Lang == "en" || q.Lang == "fr") {
			writeFile(a.d.data("langue.txt"), []byte(q.Lang))
		}
		reply(w, true)
	})
	m.HandleFunc("POST /api/photo", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Photo bool }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&q)
		if a.d != nil && q.Photo {
			writeFile(a.d.data("photos.txt"), []byte("1"))
		} else if a.d != nil {
			os.Remove(a.d.data("photos.txt"))
		}
		reply(w, true)
	})
	m.HandleFunc("POST /api/shoturl/{id}", func(w http.ResponseWriter, r *http.Request) {
		p := shot(r)
		var q struct{ URL string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&q)
		if p == "" || !strings.HasPrefix(q.URL, "https://") && !strings.HasPrefix(q.URL, "http://") {
			http.NotFound(w, r)
			return
		}
		b, err := pasted(q.URL)
		if err == nil {
			err = writeFile(p, b)
		}
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, a.shots())
	})
	m.HandleFunc("POST /api/search/{id}", func(w http.ResponseWriter, r *http.Request) {
		i, err := strconv.Atoi(r.PathValue("id"))
		if err != nil || i < 0 || i >= len(catalog) {
			http.NotFound(w, r)
			return
		}
		n := catalog[i].Name
		a.gal.mu.Lock()
		if x := a.gal.Names[i]; x != "" {
			n = x
		}
		a.gal.mu.Unlock()
		openURL("https://www.google.com/search?udm=2&q=" + url.QueryEscape(searchText(catalog[i], n)))
		reply(w, true)
	})
	m.HandleFunc("POST /api/game", func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Path string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&q)
		a.mu.Lock()
		defer a.mu.Unlock()
		g := gameFolder(strings.Trim(strings.TrimSpace(q.Path), `"`))
		if g == "" || a.d == nil {
			fail(w, errors.New("nightreign.exe n'est pas dans ce dossier"))
			return
		}
		a.gameDir = g
		writeFile(a.d.data("game.txt"), []byte(g))
		a.open()
		reply(w, map[string]string{"fatal": a.fatal})
	})
	m.HandleFunc("POST /api/launch", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.fatal != "" {
			fail(w, errors.New("Daybreak n'est pas chargé"))
			return
		}
		if gameRunning() {
			fail(w, errors.New("Le jeu est déjà ouvert : ferme-le avant de relancer"))
			return
		}
		warn := ""
		if _, err := a.d.saveFile(); err == nil { // no save yet: nothing to protect
			if _, err := a.d.addBackup("auto", ""); err != nil {
				warn = err.Error()
			}
		}
		p, err := a.d.write(a.s, a.raw, a.archiveFile)
		if err == nil && r.URL.Query().Get("dry") == "" {
			if err = shellOpen(p); err == nil && (readPosture(a.d.data()).On || readPosture(a.d.data()).Star || readCamera(a.d.data()).On) {
				startPosture(a.d.data())
			}
		}
		if err != nil {
			fail(w, err)
			return
		}
		reply(w, map[string]any{"ok": true, "warn": warn})
	})
	m.HandleFunc("GET /portrait/{name}", func(w http.ResponseWriter, r *http.Request) {
		n := r.PathValue("name")
		if a.d == nil || filepath.Base(n) != n || !strings.HasSuffix(n, ".jpg") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, a.d.data("portraits", n))
	})
	m.HandleFunc("GET /vignette/{name}", func(w http.ResponseWriter, r *http.Request) {
		n := r.PathValue("name")
		if a.d == nil || filepath.Base(n) != n || !strings.HasSuffix(n, ".jpg") && !strings.HasSuffix(n, ".png") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, a.d.data("vignettes", n))
	})
	// The page keeps this stream open; when the window is closed the launcher stops too.
	a.musicRoutes(m)
	a.postureRoutes(m)
	a.cameraRoutes(m)
	a.buildRoutes(m)
	a.guideRoutes(m)
	a.progressRoutes(m)
	a.deepRoutes(m)
	a.skinRoutes(m)
	a.changelogRoutes(m)
	a.updateRoutes(m)
	m.HandleFunc("GET /api/alive", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		a.clients++
		a.mu.Unlock()
		defer func() { a.mu.Lock(); a.clients--; a.lastSeen = time.Now(); a.mu.Unlock() }()
		w.Header().Set("Content-Type", "text/event-stream")
		f, _ := w.(http.Flusher)
		for {
			if _, err := fmt.Fprint(w, ": ok\n\n"); err != nil {
				return
			}
			if f != nil {
				f.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(10 * time.Second):
			}
		}
	})
	// Only this launcher's own window may talk to it.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("launcher")
		if r.Host == host && r.URL.Query().Get("t") == token {
			http.SetCookie(w, &http.Cookie{Name: "launcher", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		} else if r.Host != host || err != nil || c.Value != token {
			http.Error(w, "accès refusé", http.StatusForbidden)
			return
		}
		m.ServeHTTP(w, r)
	})
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "--posture" { // the bar drawn above the game, not the launcher
		runPosture(os.Args[2])
		return
	}
	a := &app{lastSeen: time.Now().Add(60 * time.Second)}
	a.load()
	go a.look()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		messageBox("Le launcher n'a pas pu démarrer : " + err.Error())
		return
	}
	k := make([]byte, 16)
	rand.Read(k)
	token, host := hex.EncodeToString(k), l.Addr().String()
	addr := "http://" + host + "/?t=" + token
	if os.Getenv("LAUNCHER_TEST") != "" {
		os.WriteFile("launcher_url.txt", []byte(addr), 0600)
	} else {
		win := os.TempDir()
		if a.d != nil {
			win = a.d.data("window")
		}
		openWindow(addr, win)
	}
	go func() {
		for {
			time.Sleep(time.Second)
			a.mu.Lock()
			quit := a.clients == 0 && time.Since(a.lastSeen) > 5*time.Second
			a.mu.Unlock()
			if quit {
				os.Exit(0)
			}
		}
	}()
	http.Serve(l, a.routes(token, host))
}
