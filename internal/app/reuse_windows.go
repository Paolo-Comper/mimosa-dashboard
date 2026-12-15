//go:build windows

package app

func reuseAddrControl(fd uintptr) {
	// SO_REUSEADDR è già il default su Windows
}
