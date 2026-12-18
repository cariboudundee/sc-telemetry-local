package main

// Appareils de confiance : un appareil du réseau local (laptop…) autorisé depuis le PC peut aussi
// changer les réglages (comme sur le PC lui-même). L'autorisation ne se donne que depuis le PC.

import (
	"encoding/json"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	seenMu sync.Mutex
	seen   = map[string]time.Time{} // appareils du réseau qui ont ouvert la page
)

func remoteIP(r *http.Request) net.IP {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return net.ParseIP(host)
}

func trusted(ip net.IP) bool {
	if ip == nil {
		return false
	}
	for _, t := range loadCfg().Trusted {
		if t == ip.String() {
			return true
		}
	}
	return false
}

// noteSeen : retient les appareils du réseau qui suivent la page (pour la liste du PC).
func noteSeen(r *http.Request) {
	if ip := remoteIP(r); ip != nil && !ip.IsLoopback() {
		seenMu.Lock()
		seen[ip.String()] = time.Now()
		seenMu.Unlock()
	}
}

// pcOnly : uniquement le PC lui-même (donner ou retirer la confiance).
func pcOnly(w http.ResponseWriter, r *http.Request) bool {
	ip := remoteIP(r)
	if r.Method != http.MethodPost || ip == nil || !ip.IsLoopback() || r.Header.Get("X-SCTL") != "1" {
		http.Error(w, "refusé", http.StatusForbidden)
		return false
	}
	return true
}

func trustHandler(mux *http.ServeMux) {
	mux.HandleFunc("/whoami", func(w http.ResponseWriter, r *http.Request) {
		ip := remoteIP(r)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"local": ip != nil && ip.IsLoopback(), "trusted": trusted(ip)})
	})
	mux.HandleFunc("/trust", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if !pcOnly(w, r) {
				return
			}
			ip := net.ParseIP(strings.TrimSpace(r.URL.Query().Get("ip")))
			if ip == nil || ip.IsLoopback() {
				http.Error(w, "adresse invalide", 400)
				return
			}
			c := loadCfg()
			var keep []string
			for _, t := range c.Trusted {
				if t != ip.String() {
					keep = append(keep, t)
				}
			}
			if r.URL.Query().Get("on") == "1" {
				keep = append(keep, ip.String())
			}
			c.Trusted = keep
			saveCfg(c)
		} else if ip := remoteIP(r); ip == nil || !ip.IsLoopback() {
			http.Error(w, "refusé", http.StatusForbidden)
			return
		}
		type dev struct {
			IP      string `json:"ip"`
			Name    string `json:"name"`
			Seen    string `json:"seen"`
			Trusted bool   `json:"trusted"`
		}
		list := map[string]*dev{}
		seenMu.Lock()
		for ip, t := range seen {
			list[ip] = &dev{IP: ip, Seen: t.Format("15:04")}
		}
		seenMu.Unlock()
		for _, t := range loadCfg().Trusted {
			if list[t] == nil {
				list[t] = &dev{IP: t}
			}
			list[t].Trusted = true
		}
		var out []*dev
		for _, d := range list {
			if n, err := net.LookupAddr(d.IP); err == nil && len(n) > 0 {
				d.Name = strings.TrimSuffix(n[0], ".")
			}
			out = append(out, d)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].IP < out[j].IP })
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	})
}
