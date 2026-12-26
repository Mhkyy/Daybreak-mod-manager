package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unsafe"
)

var (
	shell32 = syscall.NewLazyDLL("shell32.dll")
	user32  = syscall.NewLazyDLL("user32.dll")
)

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

func messageBox(s string) {
	t, c := u16(s), u16("Daybreak")
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0x10)
}

func shellExec(p, dir string) uintptr {
	v, f, d := u16("open"), u16(p), u16(dir)
	r, _, _ := shell32.NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(v)), uintptr(unsafe.Pointer(f)), 0, uintptr(unsafe.Pointer(d)), 1)
	return r
}

func openURL(u string) { shellExec(u, "") }

func shellOpen(p string) error {
	if shellExec(p, filepath.Dir(p)) <= 32 {
		return errors.New("Windows ne sait pas ouvrir les fichiers .me3 : installe me3 (le même que pour lancer Daybreak d'habitude)")
	}
	return nil
}

func openWindow(url, profile string) {
	for _, b := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LocalAppData")} {
		for _, e := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
			p := filepath.Join(b, e)
			if _, err := os.Stat(p); b != "" && err == nil {
				if exec.Command(p, "--app="+url, "--user-data-dir="+profile, "--window-size=1320,900", "--no-first-run", "--no-default-browser-check", "--disable-sync").Start() == nil {
					return
				}
			}
		}
	}
	shellExec(url, "")
}

func setOodle(game string) {
	dll := syscall.NewLazyDLL(filepath.Join(game, "oo2core_9_win64.dll"))
	f := dll.NewProc("OodleLZ_Decompress")
	if f.Find() != nil {
		return
	}
	if g := dll.NewProc("OodleLZ_Compress"); g.Find() == nil {
		oodlePack = func(raw []byte) ([]byte, error) {
			out := make([]byte, len(raw)+len(raw)/8+1<<16)
			r, _, _ := g.Call(8, uintptr(unsafe.Pointer(&raw[0])), uintptr(len(raw)), uintptr(unsafe.Pointer(&out[0])), 7, 0, 0, 0, 0, 0)
			if int(r) <= 0 || int(r) > len(out) {
				return nil, errors.New("compression impossible")
			}
			return out[:r], nil
		}
	}
	oodle = func(src []byte, n int) ([]byte, error) {
		out := make([]byte, n+64)
		r, _, _ := f.Call(uintptr(unsafe.Pointer(&src[0])), uintptr(len(src)), uintptr(unsafe.Pointer(&out[0])), uintptr(n),
			1, 0, 0, 0, 0, 0, 0, 0, 0, 3)
		if int(r) != n {
			return nil, errors.New("décompression impossible")
		}
		return out[:n], nil
	}
}

func gameFolder(p string) string {
	for _, d := range []string{p, filepath.Join(p, "Game")} {
		if _, err := os.Stat(filepath.Join(d, "nightreign.exe")); err == nil {
			return d
		}
	}
	return ""
}

func regString(root syscall.Handle, key, name string) string {
	var h syscall.Handle
	if syscall.RegOpenKeyEx(root, u16(key), 0, syscall.KEY_READ, &h) != nil {
		return ""
	}
	defer syscall.RegCloseKey(h)
	var buf [1024]uint16
	n, typ := uint32(len(buf)*2), uint32(0)
	if syscall.RegQueryValueEx(h, u16(name), nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n) != nil {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}

func findGame() string {
	libs := []string{regString(syscall.HKEY_CURRENT_USER, `Software\Valve\Steam`, "SteamPath"),
		regString(syscall.HKEY_LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath")}
	for _, s := range libs[:2] {
		if s == "" {
			continue
		}
		b, _ := os.ReadFile(filepath.Join(s, "steamapps", "libraryfolders.vdf"))
		for _, m := range regexp.MustCompile(`"path"\s+"([^"]+)"`).FindAllStringSubmatch(string(b), -1) {
			libs = append(libs, strings.ReplaceAll(m[1], `\\`, `\`))
		}
	}
	for c := 'A'; c <= 'Z'; c++ {
		libs = append(libs, string(c)+`:\SteamLibrary`, string(c)+`:\Steam`)
	}
	for _, l := range libs {
		if l != "" {
			if g := gameFolder(filepath.Join(l, "steamapps", "common", "ELDEN RING NIGHTREIGN")); g != "" {
				return g
			}
		}
	}
	return ""
}

func gameRunning() bool {
	h, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(h, &e); err == nil; err = syscall.Process32Next(h, &e) {
		if strings.EqualFold(syscall.UTF16ToString(e.ExeFile[:]), "nightreign.exe") {
			return true
		}
	}
	return false
}

func saveRoot() string { return os.Getenv("APPDATA") }

func restart(exe string) { shellExec(exe, filepath.Dir(exe)) }
