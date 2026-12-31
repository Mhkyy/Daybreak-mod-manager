package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
)

// startPosture starts the second copy of this program; it waits for the game, and leaves with it.
func startPosture(data string) {
	if exe, err := os.Executable(); err == nil {
		c := exec.Command(exe, "--posture", data)
		c.Dir = filepath.Dir(exe)
		if c.Start() == nil {
			c.Process.Release()
		}
	}
}

type moduleEntry struct {
	size, id, pid, glbl, proc uint32
	base                      uint64
	baseSize                  uint32
	module                    uint64
	name                      [256]uint16
	path                      [260]uint16
}

// gameProcess looks for the game with me3 inside. The official game, with its anti-cheat, is left alone.
func gameProcess() (pid uint32, base uint64, exe string) {
	h, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(h, &e); err == nil; err = syscall.Process32Next(h, &e) {
		switch strings.ToLower(syscall.UTF16ToString(e.ExeFile[:])) {
		case "nightreign.exe":
			pid = e.ProcessID
		case "start_protected_game.exe":
			syscall.CloseHandle(h)
			return 0, 0, ""
		}
	}
	syscall.CloseHandle(h)
	if pid == 0 {
		return
	}
	s, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPMODULE, pid)
	if err != nil {
		return 0, 0, ""
	}
	defer syscall.CloseHandle(s)
	me3 := false
	var m moduleEntry
	m.size = uint32(unsafe.Sizeof(m))
	ok, _, _ := kernel32.NewProc("Module32FirstW").Call(uintptr(s), uintptr(unsafe.Pointer(&m)))
	for ok != 0 {
		switch strings.ToLower(syscall.UTF16ToString(m.name[:])) {
		case "nightreign.exe":
			base, exe = m.base, syscall.UTF16ToString(m.path[:])
		case "me3_mod_host.dll":
			me3 = true
		}
		ok, _, _ = kernel32.NewProc("Module32NextW").Call(uintptr(s), uintptr(unsafe.Pointer(&m)))
	}
	if !me3 || base == 0 {
		return 0, 0, ""
	}
	return
}

type point struct{ x, y int32 }

type winRect struct{ l, t, r, b int32 }

type wndClass struct {
	size, style                        uint32
	proc                               uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	iconSm                             uintptr
}

type bitmapInfo struct {
	size          uint32
	w, h          int32
	planes, bits  uint16
	compression   uint32
	image         uint32
	xppm, yppm    int32
	used, imports uint32
	colors        [4]byte
}

// overlay is one see-through window, exactly the size of its bar. Clicks go through it.
type overlay struct {
	wnd, dc, bmp uintptr
	pix          []byte
	at           rect
	visible      bool
	raise        bool // put it back above the game
	star         bool // the star, not the bar
	drawn        [2]float64
}

func newOverlay() *overlay {
	inst, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	c := wndClass{proc: user32.NewProc("DefWindowProcW").Addr(), instance: inst, name: u16("DaybreakPosture")}
	c.size = uint32(unsafe.Sizeof(c))
	user32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&c)))
	const layered, transparent, topmost, tool, noActivate = 0x80000, 0x20, 0x8, 0x80, 0x08000000
	w, _, _ := user32.NewProc("CreateWindowExW").Call(layered|transparent|topmost|tool|noActivate, uintptr(unsafe.Pointer(c.name)), 0,
		0x80000000 /* popup */, 0, 0, 1, 1, 0, 0, inst, 0)
	return &overlay{wnd: w}
}

func (o *overlay) hide() {
	if o.visible {
		user32.NewProc("ShowWindow").Call(o.wnd, 0)
		o.visible = false
	}
}

func (o *overlay) draw(at rect, fill, flash float64) {
	if at.w <= 0 || at.h <= 0 || at.w > 16384 || at.h > 512 {
		o.hide()
		return
	}
	if o.dc == 0 || at.w != o.at.w || at.h != o.at.h {
		if o.dc != 0 {
			gdi32.NewProc("DeleteDC").Call(o.dc)
			gdi32.NewProc("DeleteObject").Call(o.bmp)
		}
		o.dc, _, _ = gdi32.NewProc("CreateCompatibleDC").Call(0)
		bi := bitmapInfo{w: int32(at.w), h: -int32(at.h), planes: 1, bits: 32}
		bi.size = 40
		var bits unsafe.Pointer
		o.bmp, _, _ = gdi32.NewProc("CreateDIBSection").Call(o.dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
		if bits == nil {
			return
		}
		gdi32.NewProc("SelectObject").Call(o.dc, o.bmp)
		o.pix = unsafe.Slice((*byte)(bits), at.w*at.h*4)
		o.drawn = [2]float64{-1, -1}
	}
	if now := [2]float64{fill, flash}; now != o.drawn || at != o.at {
		o.at, o.drawn = at, now
		if o.star {
			paintStar(o.pix, at.w)
		} else {
			paintBar(o.pix, at.w, at.h, fill, flash)
		}
		pos, size, zero := point{int32(at.x), int32(at.y)}, point{int32(at.w), int32(at.h)}, point{}
		blend := [4]byte{0, 0, 255, 1}
		user32.NewProc("UpdateLayeredWindow").Call(o.wnd, 0, uintptr(unsafe.Pointer(&pos)), uintptr(unsafe.Pointer(&size)), o.dc,
			uintptr(unsafe.Pointer(&zero)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	}
	if !o.visible || o.raise {
		const noSize, noMove, noActivate, show = 1, 2, 0x10, 0x40
		user32.NewProc("SetWindowPos").Call(o.wnd, ^uintptr(0) /* topmost */, 0, 0, 0, 0, noSize|noMove|noActivate|show)
		o.visible, o.raise = true, false
	}
}

// gameWindow gives the picture of the game on the screen, and whether the player is in it.
func gameWindow(pid uint32) (r rect, front bool) {
	w, _, _ := user32.NewProc("GetForegroundWindow").Call()
	var p uint32
	user32.NewProc("GetWindowThreadProcessId").Call(w, uintptr(unsafe.Pointer(&p)))
	if w == 0 || p != pid {
		return
	}
	var c winRect
	var o point
	user32.NewProc("GetClientRect").Call(w, uintptr(unsafe.Pointer(&c)))
	user32.NewProc("ClientToScreen").Call(w, uintptr(unsafe.Pointer(&o)))
	return rect{int(o.x), int(o.y), int(c.r - c.l), int(c.b - c.t)}, c.r-c.l > 300 && c.b-c.t > 200
}

func runPosture(data string) {
	name := u16("Local\\DaybreakPosture")
	if _, _, e := kernel32.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(name))); e == syscall.ERROR_ALREADY_EXISTS {
		return
	}
	runtime.LockOSThread()
	say := func(s string) { os.WriteFile(filepath.Join(data, "posture.txt"), []byte(s), 0644) }
	if f := user32.NewProc("SetProcessDpiAwarenessContext"); f.Find() == nil {
		f.Call(^uintptr(3)) // real pixels, on every screen
	}
	wanted := func() bool { p := readPosture(data); return p.On || p.Star || readCamera(data).wanted() }
	os.Remove(filepath.Join(data, "camera.txt"))
	var pid uint32
	var base uint64
	var exe string
	for end := time.Now().Add(4 * time.Minute); ; time.Sleep(time.Second) {
		if pid, base, exe = gameProcess(); pid != 0 {
			break
		}
		if time.Now().After(end) || !wanted() {
			return
		}
	}
	loadStarFights()
	b, err := os.ReadFile(exe)
	if err != nil {
		say("jeu illisible")
		return
	}
	at, err := findPosture(b)
	b = nil
	if t := os.Getenv("POSTURE_TEST"); t != "" { // tests: a stand-in for the game
		_, err = fmt.Sscanf(t, "%x,%x,%x", &at.fe, &at.chr, &at.params)
		base = 0
	}
	bossBar := err == nil
	if !bossBar {
		say("version du jeu inconnue")
	}
	const read, limited, sync = 0x10, 0x1000, 0x100000 // reading only; the camera asks for more, if it is used
	h, _, _ := kernel32.NewProc("OpenProcess").Call(read|limited|sync, 0, uintptr(pid))
	if h == 0 {
		say("accès refusé par Windows")
		return
	}
	rpm := kernel32.NewProc("ReadProcessMemory")
	mem := memory(func(a uint64, to []byte) bool {
		var n uintptr
		ok, _, _ := rpm.Call(h, uintptr(a), uintptr(unsafe.Pointer(&to[0])), uintptr(len(to)), uintptr(unsafe.Pointer(&n)))
		return ok != 0 && int(n) == len(to)
	})
	if bossBar {
		say("prête")
	}
	cam := newCameraTask(data, pid, h, base+at.params, at.params != 0, mem)
	var bars, stars [feBarCount]*overlay
	for i := range bars {
		bars[i], stars[i] = newOverlay(), newOverlay()
		stars[i].star = true
	}
	var whose [feBarCount]struct {
		name  int32
		first uint64
		sure  bool
		added bool
	}
	var view [feBarCount]barView
	known, retry := map[uint64]uint64{}, map[uint64]time.Time{}
	set, setAt, seen := readPosture(data), time.Now(), false
	last := time.Now()
	for {
		if r, _, _ := kernel32.NewProc("WaitForSingleObject").Call(h, 25); r == 0 { // the game is closed
			return
		}
		var msg [64]byte
		for {
			if r, _, _ := user32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0, 1); r == 0 {
				break
			}
			user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg[0])))
		}
		now := time.Now()
		dt := min(.2, now.Sub(last).Seconds())
		last = now
		if now.Sub(setAt) > time.Second {
			if set, setAt = readPosture(data), now; !set.On && !set.Star && cam.idle() {
				return
			}
			for i := range bars { // stay above the game after a switch of window
				bars[i].raise, stars[i].raise = true, true
			}
		}
		game, front := gameWindow(pid)
		cam.step(now, front)
		if !bossBar {
			continue
		}
		slots := mem.bossBars(base + at.fe)
		for i, bar := range slots {
			fill, show := 0.0, false
			var chrs []uint64
			for _, id := range bar.who { // several bodies for one bar: the one closest to breaking
				if known[id] == 0 && now.After(retry[id]) {
					known[id], retry[id] = mem.character(base+at.chr, id), now.Add(500*time.Millisecond)
				}
				s, ok := mem.stance(known[id], id)
				if !ok {
					delete(known, id)
					continue
				}
				chrs = append(chrs, known[id])
				if v, yes := s.fill(); yes {
					fill, show = max(fill, v), true
				}
			}
			w := &whose[i]
			if len(chrs) == 0 {
				w.sure = false
				stars[i].hide()
			} else {
				if !w.sure || w.name != bar.name || w.first != bar.who[0] {
					w.name, w.first, w.sure, w.added = bar.name, bar.who[0], true, mem.added(bar.name, chrs)
				}
				if set.Star && w.added && front {
					stars[i].draw(starRect(game, i, set), 0, 0)
				} else {
					stars[i].hide()
				}
			}
			if !show || !set.On {
				view[i] = barView{}
				bars[i].hide()
				continue
			}
			if !seen {
				seen = true
				say("affichée")
			}
			view[i].step(fill, dt)
			if front {
				bars[i].draw(barRect(game, i, set), view[i].shown, view[i].flash)
			} else {
				bars[i].hide()
			}
		}
	}
}

// cameraTask keeps the camera of the running game on the chosen settings, and watches the F8 key.
type cameraTask struct {
	data    string
	pid     uint32
	game    uintptr // reading only
	live    liveCamera
	found   bool
	opened  bool
	set     cameraSet
	at      time.Time
	down    bool
	changed bool // the game has our values
	said    string
}

func newCameraTask(data string, pid uint32, game uintptr, params uint64, found bool, mem memory) *cameraTask {
	t := &cameraTask{data: data, pid: pid, game: game, found: found, set: readCamera(data)}
	var made, x, y, z syscall.Filetime
	kernel32.NewProc("GetProcessTimes").Call(game, uintptr(unsafe.Pointer(&made)), uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y)), uintptr(unsafe.Pointer(&z)))
	t.live = liveCamera{read: mem, params: params, file: filepath.Join(data, "camera_game.json"), game: fmt.Sprint(pid, "-", made.Nanoseconds())}
	// a camera left by a previous helper of the same game is put back, even if nothing is wanted now
	t.changed = t.live.noted()
	return t
}

func (t *cameraTask) say(s string) {
	if s != t.said {
		t.said = s
		os.WriteFile(filepath.Join(t.data, "camera.txt"), []byte(s), 0644)
	}
}

func (t *cameraTask) idle() bool { return !t.set.wanted() && (!t.changed || t.live.fault) }

func (t *cameraTask) step(now time.Time, front bool) {
	k, _, _ := user32.NewProc("GetAsyncKeyState").Call(0x77 /* F8 */)
	down := k&0x8000 != 0
	if down && !t.down && front && t.set.On {
		nextView(t.data)
		t.at = time.Time{}
	}
	t.down = down
	if now.Sub(t.at) < 300*time.Millisecond {
		return
	}
	t.at, t.set = now, readCamera(t.data)
	if !t.set.wanted() && !t.changed {
		return
	}
	if !t.found {
		t.live.fault = true
		t.say("version du jeu inconnue")
		return
	}
	if !t.opened {
		t.opened = true
		const operation, write = 0x8, 0x20
		h, _, _ := kernel32.NewProc("OpenProcess").Call(operation|write, 0, uintptr(t.pid))
		wpm := kernel32.NewProc("WriteProcessMemory")
		t.live.write = func(a uint64, b []byte) bool {
			var n uintptr
			ok, _, _ := wpm.Call(h, uintptr(a), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&n)))
			return ok != 0 && int(n) == len(b)
		}
		if h == 0 {
			t.live.fault = true
			t.say("accès refusé par Windows")
			return
		}
		t.live.base = cameraBase(filepath.Dir(t.data))
	}
	switch ok := t.live.apply(t.set); {
	case ok && t.set.wanted():
		t.changed = true
		t.say("appliquée")
	case ok:
		t.changed = false
		t.say("remise d'origine")
	case t.live.fault:
		t.say("table non reconnue, rien n'est changé")
	}
}
