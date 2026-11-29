package main

// Noms affichés en jeu, lus dans Data.p4k (lecture seule) : fichier de traduction global.ini de la
// langue du jeu (g_language du user.cfg, sinon anglais), compressé en ZSTD (mode 100 de CIG).
// Sert à afficher « RSI Perseus » au lieu de RSI_Perseus, le nom des armes, et la liste des vaisseaux.

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/klauspost/compress/zstd"
)

type gameNames struct {
	once     sync.Once
	ready    chan struct{}
	m        map[string]string // clé en minuscules -> nom
	vehicles []string          // classes de vehicle_Name<classe>, casse d'origine
	lang     string
}

var names = &gameNames{ready: make(chan struct{})}

var langRe = regexp.MustCompile(`(?mi)^\s*g_language\s*=\s*([A-Za-z_()]+)`)

// p4kEntry : contenu décompressé d'un fichier de l'archive (sans la somme de contrôle standard,
// que CIG remplit à sa façon).
func p4kEntry(f *zip.File) ([]byte, error) {
	raw, err := f.OpenRaw()
	if err != nil {
		return nil, err
	}
	switch f.Method {
	case zip.Store:
		return io.ReadAll(raw)
	case zip.Deflate:
		return io.ReadAll(flate.NewReader(raw))
	default: // 100 : ZSTD
		d, err := zstd.NewReader(raw)
		if err != nil {
			return nil, err
		}
		defer d.Close()
		return io.ReadAll(d)
	}
}

func (g *gameNames) load(branchDir string) {
	g.once.Do(func() {
		defer close(g.ready)
		g.m = map[string]string{}
		g.lang = "english"
		if b, err := os.ReadFile(filepath.Join(branchDir, "user.cfg")); err == nil {
			if m := langRe.FindSubmatch(b); m != nil {
				g.lang = strings.ToLower(string(m[1]))
			}
		}
		r, err := zip.OpenReader(filepath.Join(branchDir, "Data.p4k"))
		if err != nil {
			return
		}
		defer r.Close()
		var ini *zip.File
		for _, lang := range []string{g.lang, "english"} {
			want := `data\localization\` + lang + `\global.ini`
			for _, f := range r.File {
				if strings.ToLower(f.Name) == want {
					ini = f
					break
				}
			}
			if ini != nil {
				g.lang = lang
				break
			}
		}
		if ini == nil {
			return
		}
		b, err := p4kEntry(ini)
		if err != nil {
			return
		}
		g.parse(b)
	})
}

func (g *gameNames) parse(b []byte) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	seen := map[string]bool{}
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		k, _, _ = strings.Cut(k, ",") // clés du type « nom,P »
		k = strings.TrimSpace(k)
		lk := strings.ToLower(k)
		if !strings.HasPrefix(lk, "vehicle_name") && !strings.HasPrefix(lk, "item_name") {
			continue
		}
		v = strings.TrimSpace(v)
		if v == "" || strings.Contains(v, "PLACEHOLDER") {
			continue
		}
		g.m[lk] = v
		if strings.HasPrefix(lk, "vehicle_name") {
			cls := k[len("vehicle_Name"):]
			lc := strings.ToLower(cls)
			if cls != "" && !strings.HasSuffix(lc, "_short") && !strings.Contains(lc, "desc") && !seen[lc] {
				seen[lc] = true
				g.vehicles = append(g.vehicles, cls)
			}
		}
	}
}

func (g *gameNames) get() (map[string]string, bool) {
	select {
	case <-g.ready:
		return g.m, true
	default:
		return nil, false
	}
}

var instanceSuffix = regexp.MustCompile(`_\d{6,}$`)

// vehicle : nom complet et nom court d'une classe de vaisseau ("" si inconnu).
func (g *gameNames) vehicle(class string) (string, string) {
	m, ok := g.get()
	if !ok || class == "" {
		return "", ""
	}
	k := "vehicle_name" + strings.ToLower(instanceSuffix.ReplaceAllString(class, ""))
	return m[k], m[k+"_short"]
}

// item : nom d'un objet (arme…) d'après son nom d'instance (TOAG_LaserRepeater_S3_877720524317).
func (g *gameNames) item(inst string) string {
	m, ok := g.get()
	if !ok {
		return ""
	}
	return m["item_name"+strings.ToLower(instanceSuffix.ReplaceAllString(inst, ""))]
}

type shipEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ships : vaisseaux et véhicules connus du jeu, triés par nom affiché.
func (g *gameNames) ships() []shipEntry {
	m, ok := g.get()
	if !ok {
		return nil
	}
	out := make([]shipEntry, 0, len(g.vehicles))
	for _, c := range g.vehicles {
		out = append(out, shipEntry{c, m["vehicle_name"+strings.ToLower(c)]})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// snapNames : noms pour la trame en cours (vaisseau et armes), ajoutés à /state et /events.
func snapNames(frame []byte) map[string]any {
	var f struct {
		Vehicle struct {
			State struct {
				ClassName string `json:"class_name"`
				Name      string `json:"name"`
			} `json:"state"`
		} `json:"vehicle"`
		Weapons struct {
			Weapons []struct {
				Name string `json:"name"`
			} `json:"weapons"`
		} `json:"weapons"`
	}
	if json.Unmarshal(frame, &f) != nil {
		return nil
	}
	cls := f.Vehicle.State.ClassName
	if cls == "" {
		cls = f.Vehicle.State.Name
	}
	out := map[string]any{}
	if n, s := names.vehicle(cls); n != "" {
		out["ship"], out["shipShort"] = n, s
	}
	var ws []string
	for _, w := range f.Weapons.Weapons {
		ws = append(ws, names.item(w.Name))
	}
	if len(ws) > 0 {
		out["weapons"] = ws
	}
	return out
}