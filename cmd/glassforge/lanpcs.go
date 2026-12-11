package main

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"net/http"
	"os"
	"sort"

	"glassforge/internal/bmsdir"
	"glassforge/internal/lan"
	"glassforge/internal/rtt"
)

// lanState: the copies of Glass Forge of this cockpit on the home network
// (Screens › Several PCs). Off by default (settings "lan").
type lanState struct {
	l lan.Lan
}

type lanView struct {
	On    bool       `json:"on"`
	Err   string     `json:"err,omitempty"`
	Me    lan.Beacon `json:"me"`
	Addrs []string   `json:"addrs"`
	Peers []lan.Peer `json:"peers"`
}

// lanID: a random identifier of this install, kept in settings.
func (s *server) lanIDLocked() string {
	if s.set.LanID == "" {
		b := make([]byte, 8)
		rand.Read(b)
		s.set.LanID = hex.EncodeToString(b)
		s.saveSettings()
	}
	return s.set.LanID
}

// beacon: what this PC says about itself.
func (s *server) beacon() lan.Beacon {
	s.mu.Lock()
	id, base, dir := s.lanIDLocked(), s.set.BMSDir, s.set.RTTDir
	s.mu.Unlock()
	name, _ := os.Hostname()
	b := lan.Beacon{ID: id, Name: name, Version: version, Role: "display"}
	if dir == "" && bmsdir.IsBMS(base) {
		if p, ok := rtt.FindServer(base); ok {
			b.Role = "main"
			if f, err := rtt.ReadFile(p); err == nil {
				b.RTTPort = f.Server().Port
			}
		}
	}
	if p, _, _, err := s.rttClientPath(); err == nil {
		if f, err := rtt.ReadFile(p); err == nil {
			for _, d := range f.Layout() {
				if d.Use {
					b.RTT = append(b.RTT, d.Name)
				}
			}
		}
	}
	s.inst.mu.Lock()
	b.BMSData = s.inst.snap.Running
	for id := range s.inst.wins {
		b.Inst = append(b.Inst, id)
	}
	s.inst.mu.Unlock()
	sort.Strings(b.Inst)
	return b
}

func (s *server) lanView() lanView {
	return lanView{On: s.lan.l.On(), Err: s.lan.l.Err(), Me: s.beacon(), Addrs: lan.LocalAddrs(), Peers: s.lan.l.Peers()}
}

// applyLan starts or stops the beacon after the setting.
func (s *server) applyLan() {
	s.mu.Lock()
	on := s.set.Lan
	s.mu.Unlock()
	if !on {
		if s.lan.l.On() {
			s.lan.l.Stop()
			log.Printf("lan: off")
		}
		return
	}
	if s.lan.l.On() {
		return
	}
	if err := s.lan.l.Start(s.beacon); err != nil {
		log.Printf("lan: %v", err)
		return
	}
	log.Printf("lan: on (UDP %d)", lan.Port)
}

// apiLan: GET the PCs of the cockpit; POST {"on": true|false}.
func (s *server) apiLan(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var b struct {
			On bool `json:"on"`
		}
		if err := readJSON(w, r, &b); err != nil {
			httpErr(w, err)
			return
		}
		s.mu.Lock()
		s.set.Lan = b.On
		s.saveSettings()
		s.mu.Unlock()
		s.applyLan()
	}
	writeJSON(w, s.lanView())
}
