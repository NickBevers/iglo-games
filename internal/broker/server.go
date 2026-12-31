package broker

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/NickBevers/iglo-games/internal/runner"
)

type Server struct {
	listener *net.UnixListener
	uid      uint32
	host     Handler
}

// Listen requires a fresh socket under root owned directories. Never remove
// an existing socket to make room for a second supervisor.
func Listen(socket string, authorizedUID uint32, handler Handler) (*Server, error) {
	if os.Geteuid() != 0 || authorizedUID == 0 || authorizedUID == ^uint32(0) || handler == nil || !trustedPath(socket) {
		return nil, runner.ErrHost
	}
	listener, err := net.ListenUnix("unixpacket", &net.UnixAddr{Name: socket, Net: "unixpacket"})
	if err != nil {
		return nil, runner.ErrHost
	}
	if os.Chmod(socket, 0600) != nil || os.Chown(socket, int(authorizedUID), -1) != nil {
		listener.Close()
		return nil, runner.ErrHost
	}
	return &Server{listener, authorizedUID, handler}, nil
}

func (s *Server) Close() error { return s.listener.Close() }

// Serve bounds both idle connections and parallel preparations. Shutdown
// interrupts pending requests and waits for the handler to return.
func (s *Server) Serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(ctx, func() { s.Close() })
	var running sync.WaitGroup
	defer func() {
		stop()
		cancel()
		s.Close()
		running.Wait()
	}()
	versions := make(chan struct{}, 1)
	slots := make(chan struct{}, 8)
	for {
		conn, err := s.listener.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return runner.ErrHost
		}
		if !peer(conn, s.uid) {
			conn.Close()
			continue
		}
		select {
		case slots <- struct{}{}:
			running.Go(func() {
				s.handle(ctx, conn, slots, versions)
			})
		default:
			conn.Close()
		}
	}
}

func (s *Server) handle(parent context.Context, conn *net.UnixConn, slots, versions chan struct{}) {
	defer func() { <-slots }()
	defer conn.Close()
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if conn.SetReadDeadline(time.Now().Add(2*time.Second)) != nil {
		return
	}
	request := packet(conn, maxVersionPacket)
	verb, _, _ := strings.Cut(request, " ")
	if len(request) > maxPacket && verb != "versions" && verb != "choose" && verb != "forget" {
		return
	}
	if request == "" || conn.SetReadDeadline(time.Time{}) != nil {
		return
	}
	busy := false
	if verb == "versions" {
		// A disk scan can outlive its client. Give its launch slot back now.
		select {
		case versions <- struct{}{}:
			<-slots
			slots = versions
		default:
			busy = true
		}
	}
	// A closing catalog connection or another packet interrupts Prepare.
	go func() {
		var b [1]byte
		conn.Read(b[:])
		cancel()
	}()
	reply := dispatchRequest(ctx, s.host, request, busy)
	if ctx.Err() == nil {
		conn.Write([]byte(reply))
	}
}
