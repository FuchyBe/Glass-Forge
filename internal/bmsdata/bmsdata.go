// Package bmsdata reads Falcon BMS live data from its shared memory (read
// only) for the screens of Glass Forge: the RWR (threat contacts, RWR power
// and the RWR/CMDS lights) and the instruments (Flight: engine, fuel,
// attitude, HSI, air data).
//
// Adapted from BMS Glass (FuchyBe/BMS-CPD) internal/bms: shared memory open
// (source_windows.go), FlightData/FlightData2 offsets (layout.go), the RWR
// and power decode (decode.go, "--- RWR ---" block) and RWRLabel (names.go).
// Only the minimum needed here was ported.
package bmsdata

import (
	"time"
)

// Contact is one RWR emitter.
type Contact struct {
	Label     string  // display text, see RWRLabel ("^29", "6", "S", "SHIP"…)
	Symbol    int     // raw FlightData.RWRsymbol id
	Bearing   float64 // degrees relative to the nose, clockwise, 0..360
	Lethality float64 // BMS RWRlethality (higher = more dangerous, ~0..1)
	Missile   bool    // missile activity (guidance)
	Launch    bool    // missile launch
	Selected  bool    // priority / selected emitter (diamond)
	New       bool    // newly detected emitter
}

// RWR is the state of the threat warning receiver.
type RWR struct {
	Power    bool
	Contacts []Contact
	// Lights: Handoff, Launch, PriMode, Unknown, Naval, TgtSep, SysTest,
	// AuxSrch, AuxAct, AuxLow, AuxPwr. Read only (shared between callers).
	Lights map[string]bool
}

// Snapshot is one reading of BMS.
type Snapshot struct {
	Running bool   // BMS shared memory found and alive (changed in the last 3 s)
	RWR     RWR    // zero (power off, no contact) when Running is false
	Flight  Flight // instruments; zero when Running is false
	Time    time.Time
}

// Source gives the latest snapshot. Get is safe for concurrent use; the
// returned slices and maps must not be modified.
type Source interface {
	Get() Snapshot
	Close()
}
