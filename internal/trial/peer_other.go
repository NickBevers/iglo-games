//go:build !linux || (!amd64 && !arm64)

package trial

import (
	"context"
	"net"
)

func (Run) attest(context.Context, *net.UnixConn, string) bool { return false }
