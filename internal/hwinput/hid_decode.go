package hwinput

// Pure decoding helpers shared by the Windows Raw Input source and the tests:
// no system call here, everything is testable on any OS.

// AxisMax is the top of the normalised axis range (Event.Value of an Axis).
const AxisMax = 65535

// AxisThreshold: an Axis event is emitted only when the scaled value moved by
// more than this since the last emitted value (or reached an end stop).
const AxisThreshold = 256

// ButtonChange is one button that changed in a report.
type ButtonChange struct {
	Index   int  // 0-based (usage - 1)
	Pressed bool // true pressed, false released
}

// applyButtonUsages updates state (index = usage - 1) from the list of button
// usages pressed in one report and returns the buttons that changed, in
// index order.
//
// inReport tells which buttons this report carries (nil = all of them):
// devices with several report IDs spread their buttons over several reports,
// and a report must not release the buttons of another report. Usage 0 and
// usages beyond len(state) are ignored.
func applyButtonUsages(state []bool, usages []uint16, inReport []bool) []ButtonChange {
	next := make([]bool, len(state))
	for _, u := range usages {
		if u == 0 || int(u) > len(state) {
			continue
		}
		next[u-1] = true
	}
	var changes []ButtonChange
	for i := range state {
		if inReport != nil && (i >= len(inReport) || !inReport[i]) {
			continue
		}
		if next[i] != state[i] {
			state[i] = next[i]
			changes = append(changes, ButtonChange{Index: i, Pressed: next[i]})
		}
	}
	return changes
}

// fieldMask returns the mask of a field of the given size in bits (1..32).
func fieldMask(bits uint16) uint32 {
	if bits == 0 || bits >= 32 {
		return 0xFFFFFFFF
	}
	return 1<<bits - 1
}

// logicalRange repairs a logical range read from the HID descriptor. Many
// boards declare an unsigned 16-bit range as "Logical Maximum 0xFFFF" in a
// 2-byte item, which the HID parser reads as -1: when the minimum is not
// negative and the maximum is below it, the maximum is read back as unsigned
// over the field size.
func logicalRange(min, max int32, bits uint16) (int64, int64) {
	lo, hi := int64(min), int64(max)
	if hi < lo && lo >= 0 {
		hi = int64(uint32(max) & fieldMask(bits))
	}
	return lo, hi
}

// rawToLogical turns the raw bits returned by HidP_GetUsageValue into the
// logical value: sign-extended over the field size when the logical range is
// signed (minimum below zero), unsigned otherwise.
func rawToLogical(raw uint32, logicalMin int64, bits uint16) int64 {
	raw &= fieldMask(bits)
	if logicalMin < 0 && bits > 0 && bits < 32 && raw&(1<<(bits-1)) != 0 {
		return int64(raw) - int64(1)<<bits
	}
	if logicalMin < 0 && bits >= 32 {
		return int64(int32(raw))
	}
	return int64(raw)
}

// HatAngle converts a hat switch value to an angle in 1/100 degree
// (0 = north, clockwise, 0..35999), or -1 when the value is outside the
// logical range (the "null state": hat centred).
// The positions are spread evenly over the circle: 8 positions (0..7) give
// steps of 45°, 4 positions (0..3) steps of 90°.
func HatAngle(value, logicalMin, logicalMax int64) int {
	if logicalMax < logicalMin || value < logicalMin || value > logicalMax {
		return -1
	}
	positions := logicalMax - logicalMin + 1
	return int((value - logicalMin) * 36000 / positions)
}

// ScaleAxis maps a logical value to 0..AxisMax (rounded to the nearest),
// clamping values outside the range. An empty range gives 0.
func ScaleAxis(value, logicalMin, logicalMax int64) int {
	if logicalMax <= logicalMin {
		return 0
	}
	if value <= logicalMin {
		return 0
	}
	if value >= logicalMax {
		return AxisMax
	}
	span := logicalMax - logicalMin
	return int(((value-logicalMin)*AxisMax + span/2) / span)
}

// axisMoved tells whether a new scaled axis value deserves an event: always
// for the first value (last < 0), then when it moved by more than
// AxisThreshold, or when it reached an end stop it was not at (so the ends
// are always reported exactly).
func axisMoved(last, value int) bool {
	if last < 0 {
		return true
	}
	if value == last {
		return false
	}
	d := value - last
	if d < 0 {
		d = -d
	}
	return d > AxisThreshold || value == 0 || value == AxisMax
}

// AxisSlotNames are the DirectInput axis names, by slot.
var AxisSlotNames = [...]string{"X", "Y", "Z", "Rx", "Ry", "Rz", "Slider 0", "Slider 1"}

// DIAxisSlots maps HID axis usages (sorted, page 0x01) to DirectInput slots:
// X..Rz (0x30..0x35) keep their place, Slider, Dial and Wheel (0x36..0x38)
// fill Slider 0 then Slider 1, the rest is -1.
func DIAxisSlots(usages []uint16) []int {
	out := make([]int, len(usages))
	sl := 0
	for i, u := range usages {
		switch {
		case u >= 0x30 && u <= 0x35:
			out[i] = int(u - 0x30)
		case u >= 0x36 && u <= 0x38 && sl < 2:
			out[i] = 6 + sl
			sl++
		default:
			out[i] = -1
		}
	}
	return out
}

// AxisSlot returns the DirectInput slot of axis i of d.
func (d Device) AxisSlot(i int) int {
	if d.AxisSlots == nil {
		if i < 8 {
			return i
		}
		return -1
	}
	if i < 0 || i >= len(d.AxisSlots) {
		return -1
	}
	return d.AxisSlots[i]
}
