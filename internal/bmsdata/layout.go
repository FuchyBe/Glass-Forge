package bmsdata

// Byte layouts of the Falcon BMS shared memory areas (subset).
// Adapted from BMS Glass (FuchyBe/BMS-CPD) internal/bms/layout.go, whose
// sources are bms-sm flight_data.rs and lightningstools
// F4SharedMem/Headers/BMS4FlightData.cs / FlightData2.cs (BMS 4.37-4.38,
// FlightData2 version up to 23).

// FlightData ("FalconSharedMemoryArea") offsets, bytes.
const (
	fdYaw          = 44
	fdLightBits2   = 124
	fdLightBits3   = 128
	fdRwrCount     = 764
	fdRWRSymbol    = 768  // [40]int32
	fdRWRBearing   = 928  // [40]float32, radians, ABSOLUTE (true) bearing
	fdRWRMslAct    = 1088 // [40]uint32
	fdRWRMslLaunch = 1248 // [40]uint32
	fdRWRSelected  = 1408 // [40]uint32
	fdRWRLethality = 1568 // [40]float32
	fdRWRNew       = 1728 // [40]uint32
	fdMainPower    = 1916
	fdSize         = 1920

	maxRWRObjects = 40
)

// FlightData2 ("FalconSharedMemoryArea2") offsets, bytes.
const (
	fd2PowerBits   = 36
	fd2BlinkBits   = 40 // uint32, BlinkBits enum
	fd2VersionNum2 = 76 // int32
	fd2ReadSize    = 4096
)

// LightBits2 (RWR indicators).
const (
	lb2HandOff = 0x1
	lb2Launch  = 0x2
	lb2PriMode = 0x4
	lb2Naval   = 0x8
	lb2Unk     = 0x10
	lb2TgtSep  = 0x20
	lb2AuxSrch = 0x1000
	lb2AuxAct  = 0x2000
	lb2AuxLow  = 0x4000
	lb2AuxPwr  = 0x8000
)

// LightBits3.
const lb3SysTest = 0x1000000

// FlightData2.powerBits.
const pwrBusNonEssential = 0x08

// Shared memory area names.
const (
	areaFlightData  = "FalconSharedMemoryArea"
	areaFlightData2 = "FalconSharedMemoryArea2"
)
