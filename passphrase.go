package main

// Phrase de passe de la télémétrie (Star Citizen 5.0, déc. 2026). Le jeu la crée quand « Game Telemetry »
// est activé (Options → FOIP) et l'enregistre dans le profil de la branche : attributes.xml, attribut
// GameTelemetryPassphrase. L'outil la relit avant chaque connexion, donc une phrase régénérée dans le jeu
// est reprise à la reconnexion suivante. Une phrase saisie dans les réglages (⚙) remplace celle du profil
// (utile si le profil n'est pas lisible). Le client l'envoie en en-tête gRPC « authorization: Bearer … ».

import (
	"encoding/json"
	"html"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	reAttrPass = regexp.MustCompile(`<Attr\b[^>]*\bname="GameTelemetryPassphrase"[^>]*>`)
	reAttrVal  = regexp.MustCompile(`\bvalue="([^"]*)"`)
)

func profileFile(branchDir string) string {
	return filepath.Join(branchDir, "user", "client", "0", "Profiles", "default", "attributes.xml")
}

// profilePassphrase : phrase de passe enregistrée par le jeu dans le profil de la branche, ou "".
func profilePassphrase(branchDir string) string {
	b, err := os.ReadFile(profileFile(branchDir))
	if err != nil {
		return ""
	}
	return parsePassphrase(b)
}

func parsePassphrase(b []byte) string {
	tag := reAttrPass.Find(b)
	if tag == nil {
		return ""
	}
	m := reAttrVal.FindSubmatch(tag)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(html.UnescapeString(string(m[1])))
}

// passphrase : celle des réglages si elle est remplie, sinon celle du profil ; et d'où elle vient.
func passphrase(branchDir string) (string, string) {
	if p := strings.TrimSpace(loadCfg().Passphrase); p != "" {
		return p, "manual"
	}
	if p := profilePassphrase(branchDir); p != "" {
		return p, "profile"
	}
	return "", "none"
}

func (a *app) passHandler(mux *http.ServeMux) {
	mux.HandleFunc("/passphrase", func(w http.ResponseWriter, r *http.Request) {
		errMsg := ""
		if r.Method == http.MethodPost {
			if !localOnly(w, r) {
				return
			}
			var in struct {
				Set string `json:"set"`
			}
			body, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
			if err := json.Unmarshal(body, &in); err != nil {
				http.Error(w, "requête invalide", http.StatusBadRequest)
				return
			}
			p := strings.TrimSpace(in.Set)
			if len([]rune(p)) > 128 {
				errMsg = "128 caractères au maximum"
			} else {
				c := loadCfg()
				c.Passphrase = p
				saveCfg(c)
			}
		}
		_, src := passphrase(a.in.Dir)
		a.tel.mu.RLock()
		refused := a.tel.Refused
		a.tel.mu.RUnlock()
		w.Header().Set("Content-Type", "application/json")
		// la phrase elle-même n'est jamais renvoyée à la page
		json.NewEncoder(w).Encode(map[string]any{"source": src, "inProfile": profilePassphrase(a.in.Dir) != "",
			"file": profileFile(a.in.Dir), "branch": a.in.Branch, "refused": refused, "err": errMsg})
	})
}