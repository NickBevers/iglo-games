package broker

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Go 1.27.1 syscall/syscall_linux.go and zerrors_linux_{arm64,amd64}.go,
// checked 2026-12-21. SO_PEERCRED identifies the process at connect or listen.
func peer(conn *net.UnixConn, uid uint32) bool {
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	var ok bool
	err = raw.Control(func(fd uintptr) {
		cred, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		ok = err == nil && cred != nil && cred.Pid > 0 && cred.Uid == uid
	})
	return err == nil && ok
}

// Walk from the root so no untrusted account can substitute a parent
// between binding the socket and changing its permissions.
func trustedPath(path string) bool {
	if !filepath.IsAbs(path) || path == "/" || path != filepath.Clean(path) || strings.ContainsRune(path, 0) {
		return false
	}
	dir := "/"
	for _, part := range strings.Split(filepath.Dir(path), "/") {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 {
			return false
		}
	}
	return true
}
