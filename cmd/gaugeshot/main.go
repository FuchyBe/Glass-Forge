// Command gaugeshot renders every instrument of internal/gauges for a
// sample flight into PNG files (a dev tool to look at the result).
package main

import (
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"time"

	"glassforge/internal/bmsdata"
	"glassforge/internal/gauges"
)

func sample() bmsdata.Flight {
	return bmsdata.Flight{
		RPM: 92, FTIT: 740, Nozzle: 38, OilPress: 62, FuelFlow: 11840,
		FuelFwd: 1850, FuelAft: 2240, FuelTotal: 5612,
		Pitch: 8, Roll: 22, Heading: 70, KIAS: 340, Mach: 0.62,
		BaroAlt: 12460, AltSetting: 29.92, VVI: 1800, AoA: 9.5, Beta: 1.5,
		ILSHor: 0.3, ILSVer: -0.2,
		DesiredCourse: 95, DesiredHeading: 120, CourseDev: 3, DevLimit: 10,
		BearingToBeacon: 105, DistToBeacon: 42, ToFrom: 1,
		EPUFuel: 72, HydA: 3010, HydB: 2290, SimTime: 14*3600 + 32*60 + 41,
		Flags: map[string]bool{},
		Lights: map[string]bool{"SeatArm": true, "ECM": true, "ElecFault": true, "Hook": true, "FwdFuelLow": true,
			"MasterCaution": true, "EngFire": true, "Hyd": true, "DbuWarn": true, "TF": true,
			"EPUOn": true, "NoseGearDown": true, "LeftGearDown": true, "RightGearDown": false, "GearHandle": true},
		Power: true,
	}
}

func main() {
	out := flag.String("out", "gauges-out", "output directory")
	size := flag.Int("size", 500, "image size in pixels (square)")
	power := flag.Bool("power", true, "main power on")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	f := sample()
	f.Power = *power
	for _, k := range gauges.Kinds() {
		img := image.NewRGBA(image.Rect(0, 0, *size, *size))
		gauges.Draw(img, k.ID, f, time.Unix(0, 0), gauges.Options{})
		p := filepath.Join(*out, k.ID+".png")
		fh, err := os.Create(p)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := png.Encode(fh, img); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fh.Close()
		fmt.Println(p)
	}
}
