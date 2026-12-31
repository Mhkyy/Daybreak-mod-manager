//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func messageBox(s string)            { fmt.Println(s) }
func shellOpen(p string) error       { fmt.Println("open", p); return nil }
func openWindow(url, profile string) { fmt.Println(url) }
func setOodle(game string) { // development only: a small program that loads the DLL
	oodle = func(src []byte, n int) ([]byte, error) {
		t, _ := os.MkdirTemp("", "o")
		defer os.RemoveAll(t)
		os.WriteFile(t+"/a", src, 0600)
		if err := exec.Command(os.Getenv("OODLE"), game+"/oo2core_9_win64.dll", t+"/a", fmt.Sprint(n), t+"/b").Run(); err != nil {
			return nil, err
		}
		return os.ReadFile(t + "/b")
	}
}
func gameRunning() bool { return false }
func findGame() string  { return gameFolder(os.Getenv("GAME")) }
func gameFolder(p string) string {
	if _, err := os.Stat(filepath.Join(p, "data0.bhd")); err == nil {
		return p
	}
	return ""
}

func openURL(u string) { fmt.Println("browser", u) }

func saveRoot() string { return os.Getenv("APPDATA") }

func restart(exe string) { fmt.Println("restart", exe) }

func startPosture(data string) { fmt.Println("posture", data) }
func runPosture(data string)   {}
