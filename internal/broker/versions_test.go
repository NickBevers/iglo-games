package broker

import (
	"encoding/base64"
	"encoding/json"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

type versionsHost struct{ historyHost }

func (versionsHost) Versions(device string, ids []string) (Versions, error) {
	v := Versions{Chosen: ids[0], Times: make([]SaveTimes, len(ids))}
	now := time.Unix(123, 456).UTC()
	for i := range v.Times {
		v.Times[i] = SaveTimes{now, now, now, now, now}
	}
	return v, nil
}
func (versionsHost) Choice(device string, ids []string) (Versions, error) {
	return Versions{Chosen: ids[0]}, nil
}
func (versionsHost) Choose(string, []string, bool) error { return nil }

func TestVersionsPacket(t *testing.T) {
	h := versionsHost{}
	send := func(q string) string { return dispatch(t.Context(), h, q) }
	ids := make([]string, 100)
	for i := range ids {
		var b [32]byte
		b[0] = byte(i)
		ids[i] = base64.RawURLEncoding.EncodeToString(b[:])
	}
	q := "versions " + strings.Repeat("x", 128) + " " + strings.Join(ids, " ")
	reply := send(q)
	var v Versions
	if len(q) != maxVersionPacket || len(reply) > maxListReply || json.Unmarshal([]byte(strings.TrimPrefix(reply, "ok ")), &v) != nil || len(v.Times) != 100 || v.Chosen != game {
		t.Fatal("full packet")
	}
	for _, bad := range []string{q + " " + game, "versions tv", "versions tv " + game + " " + game, "choose tv ../file", "forget tv " + game + ":event"} {
		if send(bad) != "invalid_request" {
			t.Fatal(bad)
		}
	}
	if send("choose tv "+game) != "ok" || send("forget tv "+game) != "ok" || send("recent empty") != "ok" || dispatch(t.Context(), fakeHost{}, q) != "unsupported" {
		t.Fatal("compatibility")
	}
}

type slowVersions struct {
	versionsHost
	started, release chan struct{}
}

func (h slowVersions) Versions(string, []string) (Versions, error) {
	select {
	case h.started <- struct{}{}:
	default:
	}
	<-h.release
	return Versions{}, nil
}

func TestSlowVersionsReleasesLaunchSlot(t *testing.T) {
	h := slowVersions{started: make(chan struct{}, 1), release: make(chan struct{})}
	defer close(h.release)
	s := Server{host: h}
	slots, versions := make(chan struct{}, 8), make(chan struct{}, 1)
	for range 7 {
		slots <- struct{}{}
	}
	request := func() net.Conn {
		pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
		if err != nil {
			t.Fatal(err)
		}
		conn := func(fd int) net.Conn {
			f := os.NewFile(uintptr(fd), "socket")
			defer f.Close()
			c, err := net.FileConn(f)
			if err != nil {
				t.Fatal(err)
			}
			return c
		}
		client, server := conn(pair[0]), conn(pair[1])
		select {
		case slots <- struct{}{}:
		default:
			t.Fatal("no launch slot")
		}
		go s.handle(t.Context(), server.(*net.UnixConn), slots, versions)
		if _, err := client.Write([]byte("versions tv " + game)); err != nil {
			t.Fatal(err)
		}
		return client
	}
	first := request()
	select {
	case <-h.started:
	case <-time.After(time.Second):
		t.Fatal("scan never started")
	}
	first.Close()
	second := request()
	defer second.Close()
	second.SetReadDeadline(time.Now().Add(time.Second))
	if got := packet(second.(*net.UnixConn), maxReply); got != `ok {"chosen":"`+game+`","times":null}` {
		t.Fatal(got)
	}
}
