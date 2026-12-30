//go:build !linux

package broker

import "net"

func peer(*net.UnixConn, uint32) bool { return false }
func trustedPath(string) bool         { return false }
