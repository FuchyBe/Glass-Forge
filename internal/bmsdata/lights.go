package bmsdata

import (
	"math"
	"time"
)

// LightInfo describes one lamp BMS exports, for the builders who wire it to
// an LED output.
type LightInfo struct {
	Name  string // key of Flight.Lights, stable
	Label string // legend as printed on the cockpit
	Panel string // CAUTION, EYEBROW, GLARESHIELD, AOA INDEXER, AR/NWS INDEXER, GEAR, RWR, CMDS, ECM, MISC
	Color string // lit colour: amber, red, green or white
}

// lightBit is one lamp: the bit it is in (word 1 = LightBits, 2 =
// LightBits2, 3 = LightBits3), its name in Flight.Lights and its description.
// Bit values from FlightData.h (BMS 4.37/4.38), adapted from BMS Glass
// (FuchyBe/BMS-CPD, GPL-3.0) internal/bms/layout.go and decode.go.
type lightBit struct {
	name string
	word int
	bit  uint32
	info LightInfo
}

func lamp(name string, word int, bit uint32, label, panel, color string) lightBit {
	return lightBit{name, word, bit, LightInfo{name, label, panel, color}}
}

// lightTable lists the lamps in display order (panel by panel). The order
// and the names are stable: they are saved in the builders' profiles.
// Not lamps, so left out: PowerOff, MCAnnounced (states), the second
// OnGround bit of LightBits3 (OnGround is the LightBits one).
var lightTable = []lightBit{
	// CAUTION panel
	lamp("FltControlSys", 1, 0x40000, "FLCS FAULT", "CAUTION", "amber"),
	lamp("EngineFault", 1, 0x100000, "ENGINE FAULT", "CAUTION", "amber"),
	lamp("Avionics", 1, 0x800000, "AVIONICS FAULT", "CAUTION", "amber"),
	lamp("SeatArm", 2, 0x2000000, "SEAT NOT ARMED", "CAUTION", "amber"),
	lamp("ElecFault", 3, 0x400, "ELEC SYS", "CAUTION", "amber"),
	lamp("SEC", 2, 0x400000, "SEC", "CAUTION", "amber"),
	lamp("EquipHot", 1, 0x8, "EQUIP HOT", "CAUTION", "amber"),
	lamp("NWSFail", 1, 0x10000000, "NWS FAIL", "CAUTION", "amber"),
	lamp("ProbeHeat", 2, 0x1000000, "PROBE HEAT", "CAUTION", "amber"),
	lamp("FuelOilHot", 2, 0x8000000, "FUEL/OIL HOT", "CAUTION", "amber"),
	lamp("RadarAlt", 1, 0x1000000, "RADAR ALT", "CAUTION", "amber"),
	lamp("AntiSkid", 2, 0x10000000, "ANTI SKID", "CAUTION", "amber"),
	lamp("CADC", 3, 0x400000, "CADC", "CAUTION", "amber"),
	lamp("InletIcing", 3, 0x20000000, "INLET ICING", "CAUTION", "amber"),
	lamp("IFF", 1, 0x2000000, "IFF", "CAUTION", "amber"),
	lamp("Hook", 1, 0x8000000, "HOOK", "CAUTION", "amber"),
	lamp("StoresConfig", 1, 0x40, "STORES CONFIG", "CAUTION", "amber"),
	lamp("Overheat", 1, 0x200000, "OVERHEAT", "CAUTION", "amber"),
	lamp("OxyLow", 2, 0x800000, "OXY LOW", "CAUTION", "amber"),
	lamp("ATFNotEngaged", 3, 0x10000000, "ATF NOT ENGAGED", "CAUTION", "amber"),
	lamp("ECM", 1, 0x4000000, "ECM", "CAUTION", "amber"),
	lamp("CabinPress", 1, 0x20000000, "CABIN PRESS", "CAUTION", "amber"),
	lamp("FwdFuelLow", 2, 0x40000, "FWD FUEL LOW", "CAUTION", "amber"),
	lamp("BUC", 2, 0x4000000, "BUC", "CAUTION", "amber"),
	lamp("AftFuelLow", 2, 0x80000, "AFT FUEL LOW", "CAUTION", "amber"),
	// Glareshield
	lamp("MasterCaution", 1, 0x1, "MASTER CAUTION", "GLARESHIELD", "amber"),
	lamp("TF", 1, 0x2, "TF FAIL", "GLARESHIELD", "amber"),
	// Eyebrow warnings
	lamp("EngFire", 1, 0x20, "ENG FIRE", "EYEBROW", "red"),
	lamp("Engine", 2, 0x80000000, "ENGINE", "EYEBROW", "red"),
	lamp("Hyd", 1, 0x80, "HYD/OIL PRESS", "EYEBROW", "red"),
	lamp("FLCS", 1, 0x200, "FLCS", "EYEBROW", "red"),
	lamp("DbuWarn", 3, 0x8000, "DBU ON", "EYEBROW", "amber"),
	lamp("TLConfig", 1, 0x800, "TO/LDG CONFIG", "EYEBROW", "red"),
	lamp("Canopy", 1, 0x400, "CANOPY", "EYEBROW", "red"),
	lamp("OxyBrow", 1, 0x4, "OXY LOW", "EYEBROW", "red"),
	// AOA indexer (above = slow / high AOA, below = fast / low AOA)
	lamp("AOAAbove", 1, 0x1000, "AOA INDEXER HIGH", "AOA INDEXER", "green"),
	lamp("AOAOn", 1, 0x2000, "AOA INDEXER ON SPEED", "AOA INDEXER", "amber"),
	lamp("AOABelow", 1, 0x4000, "AOA INDEXER LOW", "AOA INDEXER", "red"),
	// Air refuelling / NWS indexer
	lamp("RefuelRDY", 1, 0x8000, "RDY", "AR/NWS INDEXER", "green"),
	lamp("RefuelAR", 1, 0x10000, "AR/NWS", "AR/NWS INDEXER", "green"),
	lamp("RefuelDSC", 1, 0x20000, "DISC", "AR/NWS INDEXER", "amber"),
	// Landing gear
	lamp("NoseGearDown", 3, 0x10000, "NOSE", "GEAR", "green"),
	lamp("LeftGearDown", 3, 0x20000, "LEFT", "GEAR", "green"),
	lamp("RightGearDown", 3, 0x40000, "RIGHT", "GEAR", "green"),
	lamp("GearHandle", 2, 0x40000000, "WHEELS", "GEAR", "red"), // red light of the handle
	// RWR (the RWR scope itself reads RWR.Lights)
	lamp("Handoff", 2, 0x1, "HANDOFF", "RWR", "green"),
	lamp("Launch", 2, 0x2, "LAUNCH", "RWR", "red"),
	lamp("PriMode", 2, 0x4, "PRIORITY MODE", "RWR", "green"),
	lamp("Naval", 2, 0x8, "NAVAL", "RWR", "green"),
	lamp("Unknown", 2, 0x10, "UNKNOWN", "RWR", "green"),
	lamp("TgtSep", 2, 0x20, "TGT SEP", "RWR", "green"),
	lamp("SysTest", 3, 0x1000000, "SYS TEST", "RWR", "green"),
	lamp("AuxSrch", 2, 0x1000, "SEARCH", "RWR", "green"),
	lamp("AuxAct", 2, 0x2000, "ACTIVITY", "RWR", "green"),
	lamp("AuxLow", 2, 0x4000, "LOW ALT", "RWR", "green"),
	lamp("AuxPwr", 2, 0x8000, "POWER", "RWR", "green"),
	// CMDS
	lamp("Go", 2, 0x40, "GO", "CMDS", "green"),
	lamp("NoGo", 2, 0x80, "NO GO", "CMDS", "amber"),
	lamp("Degr", 2, 0x100, "DEGR", "CMDS", "amber"),
	lamp("Rdy", 2, 0x200, "DISPENSE RDY", "CMDS", "green"),
	lamp("ChaffLo", 2, 0x400, "CHAFF LO", "CMDS", "amber"),
	lamp("FlareLo", 2, 0x800, "FLARE LO", "CMDS", "amber"),
	// ECM pod
	lamp("EcmPwr", 2, 0x10000, "ECM PWR", "ECM", "green"),
	lamp("EcmFail", 2, 0x20000, "ECM FAIL", "ECM", "red"),
	// Miscellaneous
	lamp("FuelLow", 1, 0x400000, "FUEL LOW", "MISC", "amber"),
	lamp("EPUOn", 2, 0x100000, "EPU", "MISC", "amber"),
	lamp("JFSOn", 2, 0x200000, "JFS RUN", "MISC", "green"),
	lamp("FlcsABCD", 1, 0x100, "FLCS ABCD", "MISC", "red"),
	lamp("LEFlaps", 1, 0x80000, "LE FLAPS", "MISC", "amber"),
	lamp("AutoPilot", 1, 0x40000000, "AUTOPILOT", "MISC", "green"),
	lamp("TFRStby", 1, 0x80000000, "TFR STBY", "MISC", "amber"),
	lamp("TFREngaged", 2, 0x20000000, "TFR ENGAGED", "MISC", "green"),
	lamp("OnGround", 1, 0x10, "WEIGHT ON WHEELS", "MISC", "white"),
	lamp("ParkBrake", 3, 0x100000, "PARKING BRAKE", "MISC", "amber"),
	lamp("SpeedBrake", 3, 0x800000, "SPEED BRAKE", "MISC", "white"),
}

// LightNames lists every lamp of Flight.Lights, in a stable order (panel by
// panel). Not exported by BMS and therefore never lit: NUCLEAR and EEC of the
// CAUTION panel; they are not in the list.
func LightNames() []LightInfo {
	out := make([]LightInfo, len(lightTable))
	for i, l := range lightTable {
		out[i] = l.info
	}
	return out
}

// BlinkBits (FlightData2.blinkBits): the lamps BMS flags as flashing.
var blinkTable = []struct {
	bit  uint32
	name string // key of Flight.Lights (or Flags for the markers)
	hz   float64
}{
	{0x1, "OM", 2},         // outer marker (Flags)
	{0x2, "MM", 4},         // middle marker (Flags)
	{0x4, "ProbeHeat", 2},  // PROBEHEAT
	{0x8, "AuxSrch", 2},    // AuxSrch
	{0x10, "Launch", 4},    // Launch
	{0x20, "PriMode", 2},   // PriMode
	{0x40, "Unknown", 2},   // Unk
	{0x80, "ElecFault", 2}, // Elec_Fault
	{0x100, "OxyBrow", 2},  // OXY_BROW
	{0x200, "EPUOn", 2},    // EPUOn
	{0x400, "JFSOn", 1},    // JFSOn_Slow
	{0x800, "JFSOn", 4},    // JFSOn_Fast (wins over slow)
}

// Rates: BMS exports which lamps flash, not how fast. These are the
// flasher rates as seen in the cockpit (approximate): launch 4 Hz, JFS 1 Hz
// slow / 4 Hz fast, the others 2 Hz.
func decodeBlink(bits uint32) map[string]float64 {
	m := map[string]float64{}
	for _, b := range blinkTable {
		if bits&b.bit != 0 {
			m[b.name] = b.hz
		}
	}
	return m
}

// LampOn reports whether lamp name is lit at time t: its BMS bit, and for a
// lamp BMS flags as flashing, the flash phase (50 % duty, on first).
func (f Flight) LampOn(name string, t time.Time) bool {
	if !f.Lights[name] {
		return false
	}
	hz := f.Blink[name]
	if hz <= 0 {
		return true
	}
	sec := float64(t.UnixNano()) / 1e9
	_, frac := math.Modf(sec * hz)
	return frac < 0.5
}
