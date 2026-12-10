package bmsdata

import (
	"encoding/binary"
	"math"
	"strconv"
)

// Adapted from BMS Glass (FuchyBe/BMS-CPD) internal/bms/decode.go and
// names.go.

const radToDeg = 180 / math.Pi

// --- little-endian helpers with bounds checks (0 when out of range) ---

func u32(b []byte, off int) uint32 {
	if off < 0 || off+4 > len(b) {
		return 0
	}
	return binary.LittleEndian.Uint32(b[off:])
}

func i32(b []byte, off int) int32 { return int32(u32(b, off)) }

func f32(b []byte, off int) float64 {
	v := float64(math.Float32frombits(u32(b, off)))
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func norm360(d float64) float64 {
	d = math.Mod(d, 360)
	if d < 0 {
		d += 360
	}
	return d
}

// decodeRWR reads the RWR from raw FlightData / FlightData2 bytes. fd2 may
// be nil or short (older BMS, area missing). ok is false when fd is too
// short to be a FlightData area.
func decodeRWR(fd, fd2 []byte) (r RWR, ok bool) {
	if len(fd) < fdSize-4 { // MainPower may be absent in very old versions
		return RWR{}, false
	}
	lb2 := u32(fd, fdLightBits2)
	lb3 := u32(fd, fdLightBits3)
	hdg := norm360(f32(fd, fdYaw) * radToDeg)

	hasFD2 := len(fd2) >= fd2VersionNum2+4 && i32(fd2, fd2VersionNum2) > 0
	var pwrBits uint32
	if hasFD2 {
		pwrBits = u32(fd2, fd2PowerBits)
	}
	// RWR power: AUX power light (RWR panel) and the non-essential bus.
	r.Power = lb2&lb2AuxPwr != 0 && (!hasFD2 || pwrBits&pwrBusNonEssential != 0)
	r.Lights = map[string]bool{
		"Handoff": lb2&lb2HandOff != 0,
		"Launch":  lb2&lb2Launch != 0,
		"PriMode": lb2&lb2PriMode != 0,
		"Unknown": lb2&lb2Unk != 0,
		"Naval":   lb2&lb2Naval != 0,
		"TgtSep":  lb2&lb2TgtSep != 0,
		"SysTest": lb3&lb3SysTest != 0,
		"AuxSrch": lb2&lb2AuxSrch != 0,
		"AuxAct":  lb2&lb2AuxAct != 0,
		"AuxLow":  lb2&lb2AuxLow != 0,
		"AuxPwr":  lb2&lb2AuxPwr != 0,
	}
	n := int(i32(fd, fdRwrCount))
	if n < 0 {
		n = 0
	}
	if n > maxRWRObjects {
		n = maxRWRObjects
	}
	r.Contacts = make([]Contact, 0, n)
	for i := 0; i < n; i++ {
		sym := int(i32(fd, fdRWRSymbol+4*i))
		absBrg := f32(fd, fdRWRBearing+4*i) * radToDeg
		r.Contacts = append(r.Contacts, Contact{
			Symbol:    sym,
			Label:     RWRLabel(sym),
			Bearing:   norm360(absBrg - hdg),
			Lethality: f32(fd, fdRWRLethality+4*i),
			Missile:   u32(fd, fdRWRMslAct+4*i) != 0,
			Launch:    u32(fd, fdRWRMslLaunch+4*i) != 0,
			Selected:  u32(fd, fdRWRSelected+4*i) != 0,
			New:       u32(fd, fdRWRNew+4*i) != 0,
		})
	}
	return r, true
}

// RWRLabel maps a raw FlightData.RWRsymbol id to display text.
//
// Source: lightningstools LightningGauges .../AzimuthIndicator/
// EmitterSymbolRenderer.cs. Conventions used in the label:
//   - a leading "^" means the symbol is drawn with the airborne "hat" above
//     it; "^" alone = basic interceptor, "^^" = advanced interceptor;
//   - "SHIP" = naval symbol (boat outline);
//   - trailing dots / bars are part of the AAA / unknown variants.
//
// Ids >= 100 are rendered as the number id-100, ids 65..99 as the ASCII
// character, negative and unknown ids as "U". Confidence: medium (table
// from an external renderer, not from BMS itself).
func RWRLabel(id int) string {
	if l, ok := rwrLabels[id]; ok {
		return l
	}
	switch {
	case id >= 100:
		return strconv.Itoa(id - 100)
	case id >= 65 && id < 100:
		return string(rune(id))
	}
	return "U"
}

var rwrLabels = map[int]string{
	0:  "",
	1:  "U",
	2:  "^^", // advanced interceptor
	3:  "^",  // basic interceptor
	4:  "M",
	5:  "H",
	6:  "P",
	7:  "2",
	8:  "3",
	9:  "4",
	10: "5",
	11: "6",
	12: "8",
	13: "9",
	14: "10",
	15: "13",
	16: "A", // primary "A", secondary "S"
	17: "S",
	18: "SHIP",
	19: "C",
	20: "15", // primary "15", secondary "M"
	21: "N",
	22: "A.",
	23: "A..",
	24: "A...",
	25: "P.",
	26: "P|",
	27: "U.",
	28: "U..",
	29: "U...",
	30: "C",
	31: "^1",
	32: "^4",
	33: "^5",
	34: "^6",
	35: "^14",
	36: "^15",
	37: "^16",
	38: "^18",
	39: "^19",
	40: "^20",
	41: "^21",
	42: "^22",
	43: "^23",
	44: "^25",
	45: "^27",
	46: "^29",
	47: "^30",
	48: "^31",
	49: "^P",
	50: "^PD",
	51: "^A",
	52: "^B",
	53: "^S",
	54: "A|",
	55: "|A|",
	56: "|||A",
	57: "F",
	58: "F",
	59: "F",
	60: "F",
	61: "F",
	62: "S",
	63: "A",
	64: "M",
}
