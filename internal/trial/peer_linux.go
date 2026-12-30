//go:build linux && (amd64 || arm64)

package trial

import (
	"context"
	"net"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// Linux 6.12.122 net/core/sock.c and asm-generic/socket.h, checked
// 2026-12-21. The peer pidfd stays bound to the connecting process even if
// its numeric PID is reused before the Docker inspection returns.
func (r Run) attest(ctx context.Context, conn *net.UnixConn, socket string) bool {
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	var cred *syscall.Ucred
	pidfd := -1
	const soPeerPIDFD = 77
	err = raw.Control(func(fd uintptr) {
		var e error
		cred, e = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		if e != nil || cred == nil || cred.Pid <= 0 || cred.Uid != r.UID {
			return
		}
		if p, e := syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, soPeerPIDFD); e == nil {
			pidfd = p
		}
	})
	if pidfd < 0 {
		return false
	}
	defer syscall.Close(pidfd)
	if err != nil {
		return false
	}
	pid := strconv.Itoa(int(cred.Pid))
	live := func() bool {
		data, err := os.ReadFile("/proc/self/fdinfo/" + strconv.Itoa(pidfd))
		return err == nil && strings.Contains(string(data), "\nPid:\t"+pid+"\n")
	}
	matches := func() bool {
		// Docker 26.1.5 on the lab's systemd cgroup v2 host, 2026-12-21.
		data, err := os.ReadFile("/proc/" + pid + "/cgroup")
		if err != nil || string(data) != "0::/system.slice/docker-"+r.ContainerID+".scope\n" {
			return false
		}
		actual, err := os.Stat("/proc/" + pid + "/exe")
		if err != nil {
			return false
		}
		expected, err := os.Lstat(r.RunDir + "/iglo-games-gba")
		return err == nil && expected.Mode().IsRegular() && os.SameFile(actual, expected)
	}
	return live() && matches() && r.running(ctx, socket) && matches() && live()
}
