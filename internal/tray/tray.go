// Package tray shows Glass Forge in the Windows notification area: a
// double-click opens the app, a right-click shows "Open Glass Forge" and
// "Quit". Outside Windows, Start does nothing.
package tray

// maxTip is the longest tooltip Windows shows (szTip holds 128 WCHAR with the
// final zero).
const maxTip = 127

// clip shortens the tooltip to what Windows accepts, in UTF-16 units, without
// cutting a surrogate pair.
func clip(u []uint16) []uint16 {
	if len(u) <= maxTip {
		return u
	}
	u = u[:maxTip]
	if last := u[len(u)-1]; last >= 0xD800 && last < 0xDC00 {
		u = u[:len(u)-1]
	}
	return u
}
