package main

// SCMDB Log Watcher (outil tiers de scmdb.net, Python) : option pour l'installer et le lancer avec le jeu.
// Le watcher lit le Game.log et sert les missions et blueprints sur 127.0.0.1:23456 ; c'est la page
// scmdb.net ouverte dans le navigateur qui vient les lire. SC Telemetry Local ne fait que le démarrer
// (sans fenêtre, sur la branche en cours) et l'arrêter ; il n'envoie lui-même rien à scmdb.net.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

const scmdbPing = "http://127.0.0.1:23456/ping"

var verRe = regexp.MustCompile(`\d+`)

func scmdbPidPath() string { return filepath.Join(filepath.Dir(cfgPath()), "scmdb.pid") }

// scmdbDir : dossier du watcher (réglage, sinon le plus récent SCMDB_LOG_WATCHER_* dans Téléchargements / Bureau).
func scmdbDir() string {
	if d := loadCfg().SCMDBDir; d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	var found []string
	for _, base := range []string{"Downloads", "Desktop", "Documents"} {
		m, _ := filepath.Glob(filepath.Join(home, base, "SCMDB_LOG_WATCHER*"))
		for _, d := range m {
			if st, err := os.Stat(filepath.Join(d, "watcher.py")); err == nil && !st.IsDir() {
				found = append(found, d)
			}
		}
	}
	// la version la plus récente (v0.1.10 après v0.1.9)
	key := func(d string) string {
		out := ""
		for _, n := range verRe.FindAllString(filepath.Base(d), -1) {
			out += fmt.Sprintf("%08s.", n)
		}
		return out
	}
	sort.Slice(found, func(i, j int) bool { return key(found[i]) < key(found[j]) })
	if len(found) == 0 {
		return ""
	}
	return found[len(found)-1]
}

func scmdbPython(dir string) string { return filepath.Join(dir, ".venv", "Scripts", "python.exe") }

func scmdbRunning() bool {
	c := http.Client{Timeout: 800 * time.Millisecond}
	r, err := c.Get(scmdbPing)
	if err != nil {
		return false
	}
	r.Body.Close()
	return r.StatusCode == 200
}

// scmdbStart : lance le watcher sans fenêtre sur le Game.log de la branche en cours.
func (a *app) scmdbStart() error {
	dir := scmdbDir()
	if dir == "" {
		return errString("dossier SCMDB_LOG_WATCHER introuvable")
	}
	py := scmdbPython(dir)
	if _, err := os.Stat(py); err != nil {
		return errString("pas encore installé (install.bat)")
	}
	scmdbStop()
	if scmdbRunning() { // un watcher lancé à la main tourne déjà : on le laisse
		return nil
	}
	cmd := exec.Command(py, "watcher.py", "--log-path", a.in.GameLog)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP}
	if err := cmd.Start(); err != nil {
		return err
	}
	os.WriteFile(scmdbPidPath(), []byte(strconv.Itoa(cmd.Process.Pid)), 0o644)
	go cmd.Wait()
	alog("SCMDB watcher lancé (pid %d) sur %s", cmd.Process.Pid, a.in.GameLog)
	return nil
}

// scmdbStop : arrête le watcher lancé par l'outil (pas un watcher lancé à la main).
func scmdbStop() {
	b, err := os.ReadFile(scmdbPidPath())
	if err != nil {
		return
	}
	os.Remove(scmdbPidPath())
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_PATH)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil && strings.Contains(strings.ToLower(windows.UTF16ToString(buf[:n])), "python") {
		// le python du .venv relance le vrai interpréteur : on arrête tout l'arbre
		k := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
		k.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
		k.Run()
		alog("SCMDB watcher arrêté (pid %d)", pid)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func (a *app) scmdbHandler(mux *http.ServeMux) {
	mux.HandleFunc("/scmdb", func(w http.ResponseWriter, r *http.Request) {
		errMsg := ""
		if r.Method == http.MethodPost {
			if !localOnly(w, r) {
				return
			}
			c := loadCfg()
			switch r.URL.Query().Get("do") {
			case "on":
				c.SCMDB = true
				saveCfg(c)
				if err := a.scmdbStart(); err != nil {
					errMsg = err.Error()
				}
			case "off":
				c.SCMDB = false
				saveCfg(c)
				scmdbStop()
			case "start":
				if err := a.scmdbStart(); err != nil {
					errMsg = err.Error()
				}
			case "stop":
				scmdbStop()
			case "install":
				dir := scmdbDir()
				if dir == "" {
					errMsg = "dossier SCMDB_LOG_WATCHER introuvable"
					break
				}
				// fenêtre visible : l'installation (pip) affiche sa progression et attend une touche à la fin
				cmd := exec.Command("cmd.exe", "/c", "start", "SCMDB install", "/d", dir, "install.bat")
				if err := cmd.Start(); err != nil {
					errMsg = err.Error()
				}
			case "browse":
				// sélecteur de dossier Windows, affiché sur le PC (au premier plan)
				ps := `Add-Type -AssemblyName System.Windows.Forms;` +
					`$f=New-Object System.Windows.Forms.Form -Property @{TopMost=$true;ShowInTaskbar=$false;WindowState='Minimized'};` +
					`$d=New-Object System.Windows.Forms.FolderBrowserDialog;$d.Description='Dossier SCMDB_LOG_WATCHER';` +
					`$d.ShowNewFolderButton=$false;$d.SelectedPath=[Environment]::GetFolderPath('UserProfile')+'\Downloads';` +
					`if($d.ShowDialog($f) -eq 'OK'){[Console]::Out.Write($d.SelectedPath)}`
				cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-Command", ps)
				cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
				out, err := cmd.Output()
				d := strings.TrimSpace(string(out))
				if err != nil || d == "" {
					break
				}
				if _, err := os.Stat(filepath.Join(d, "watcher.py")); err != nil {
					errMsg = "watcher.py absent de ce dossier : choisis le dossier SCMDB_LOG_WATCHER"
					break
				}
				c.SCMDBDir = d
				saveCfg(c)
			case "dir":
				d := strings.TrimSpace(r.URL.Query().Get("path"))
				if d != "" {
					if _, err := os.Stat(filepath.Join(d, "watcher.py")); err != nil {
						errMsg = "watcher.py absent de ce dossier"
						break
					}
				}
				c.SCMDBDir = d
				saveCfg(c)
			}
			time.Sleep(1200 * time.Millisecond) // laisse le watcher démarrer avant de répondre
		}
		dir := scmdbDir()
		installed := false
		if dir != "" {
			_, err := os.Stat(scmdbPython(dir))
			installed = err == nil
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"on": loadCfg().SCMDB, "dir": dir, "installed": installed,
			"running": scmdbRunning(), "err": errMsg, "log": a.in.GameLog})
	})
}