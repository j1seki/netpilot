//go:build !linux

package main

func prepareLinuxTrayEnvironment() bool { return true }

func isLinuxTrayHostAvailable() bool {
	return true
}
