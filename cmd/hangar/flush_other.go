//go:build !darwin && (!linux || mips || mipsle || mips64 || mips64le || ppc64 || ppc64le)

package main

// flushInput does nothing here. Windows consoles don't send the replies it discards elsewhere.
func flushInput() {}
