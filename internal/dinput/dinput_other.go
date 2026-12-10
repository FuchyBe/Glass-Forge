//go:build !windows

package dinput

// Enumerate returns nothing outside Windows.
func Enumerate() ([]Instance, error) { return nil, nil }
