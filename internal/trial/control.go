package trial

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"sync/atomic"
	"time"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
	"github.com/NickBevers/iglo-games/internal/runner"
)

var (
	checkpointID   = regexp.MustCompile("^[0-9]{23}-[A-Z2-7]{26}$")
	ErrLaunch      = errors.New("launch_missing")
	ErrUnavailable = errors.New("checkpoints_unavailable")
	ErrRequest     = errors.New("invalid_request")
)

func ValidCheckpoint(id string) bool { return checkpointID.MatchString(id) }

type Control struct {
	conn    net.Conn
	reader  *bufio.Reader
	busy    chan struct{}
	timeout time.Duration
	session atomic.Pointer[runner.Session]
}

func newControl(conn net.Conn) *Control {
	return &Control{busy: make(chan struct{}, 1), timeout: 16 * time.Second, conn: conn, reader: bufio.NewReaderSize(conn, 1024)}
}

func (c *Control) Close() error {
	err := c.conn.Close()
	// Join any exchange that outlived its caller.
	c.busy <- struct{}{}
	<-c.busy
	return err
}

func (c *Control) line() (string, error) {
	b, err := c.reader.ReadSlice('\n')
	return string(b), err
}

type command struct {
	Op     string `json:"op"`
	Name   string `json:"name,omitempty"`
	ID     string `json:"checkpoint_id,omitempty"`
	Paused *bool  `json:"paused,omitempty"`
}

type response struct {
	OK    bool   `json:"ok,omitempty"`
	ID    string `json:"id,omitempty"`
	Error string `json:"error,omitempty"`
}

// Both ends use the same encoder. Reject alternate keys, duplicates and null.
func (c *Control) read(v any) bool {
	line, err := c.line()
	if err != nil || json.Unmarshal([]byte(line), v) != nil {
		return false
	}
	encoded, err := json.Marshal(v)
	return err == nil && line == string(encoded)+"\n"
}

var controlErrors = []error{runner.ErrHost, runner.ErrBusy, ErrUnavailable, checkpoint.ErrName, checkpoint.ErrSpace, checkpoint.ErrLimit, checkpoint.ErrMissing, checkpoint.ErrCore}

func (c *Control) OnSession(s *runner.Session) { c.session.Store(s) }

func (c *Control) Serve(ctx context.Context) {
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	defer c.Close()
	for {
		var q command
		if !c.read(&q) {
			return
		}
		s := c.session.Load()
		var id string
		var err error
		switch {
		case q.Op == "save" && q.ID == "" && q.Paused == nil:
			var entry checkpoint.Entry
			entry, err = s.Save(ctx, q.Name)
			id = entry.ID
		case q.Op == "load" && ValidCheckpoint(q.ID) && q.Name == "" && q.Paused == nil:
			err = s.Load(ctx, q.ID)
		case q.Op == "pause" && q.Paused != nil && q.Name == "" && q.ID == "":
			_, err = s.SetPaused(ctx, *q.Paused)
		default:
			return
		}
		r := response{OK: true, ID: id}
		if err != nil {
			if errors.Is(err, runner.ErrNoSession) {
				err = ErrUnavailable
			}
			r = response{Error: runner.ErrHost.Error()}
			for _, known := range controlErrors {
				if errors.Is(err, known) {
					r.Error = known.Error()
					break
				}
			}
		}
		if json.NewEncoder(c.conn).Encode(r) != nil {
			return
		}
	}
}

// Never wait for the stream while holding the lease lock.
func (c *Control) call(ctx context.Context, q command) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case c.busy <- struct{}{}:
	}
	if err := ctx.Err(); err != nil {
		<-c.busy
		return "", err
	}
	type result struct {
		id  string
		err error
	}
	done := make(chan result, 1)
	go func() {
		defer func() { <-c.busy }()
		id, err := c.exchange(q)
		done <- result{id, err}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-done:
		return r.id, r.err
	}
}

func (c *Control) exchange(q command) (string, error) {
	var r response
	if c.conn.SetDeadline(time.Now().Add(c.timeout)) != nil || json.NewEncoder(c.conn).Encode(q) != nil || !c.read(&r) || c.reader.Buffered() != 0 {
		c.conn.Close()
		return "", runner.ErrHost
	}
	if r.OK && r.Error == "" {
		if q.Op == "save" && ValidCheckpoint(r.ID) || q.Op != "save" && r.ID == "" {
			return r.ID, nil
		}
	} else if !r.OK && r.ID == "" {
		for _, err := range controlErrors {
			if r.Error == err.Error() {
				return "", err
			}
		}
	}
	c.conn.Close()
	return "", runner.ErrHost
}

func (l *Lease) disconnect() {
	if l.control != nil {
		l.control.Close()
		l.control = nil
	}
}

func (l *Lease) Control(device, id string) (*Control, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if device != l.device || id == "" || id != l.id || l.releasing || l.retired || l.conflict {
		return nil, ErrLaunch
	}
	if !l.run.AutoSave {
		return nil, ErrUnavailable
	}
	if l.control == nil {
		return nil, ErrLaunch
	}
	return l.control, nil
}

func (c *Control) Save(ctx context.Context, name string) (string, error) {
	return c.call(ctx, command{Op: "save", Name: name})
}
func (c *Control) Load(ctx context.Context, id string) error {
	if !ValidCheckpoint(id) {
		return ErrRequest
	}
	_, err := c.call(ctx, command{Op: "load", ID: id})
	return err
}
func (c *Control) Pause(ctx context.Context, paused bool) error {
	_, err := c.call(ctx, command{Op: "pause", Paused: &paused})
	return err
}

// LaunchOptions accepts an optional checkpoint followed by the save variant.
func LaunchOptions(auto bool, args []string) (boot, save string, err error) {
	if len(args) > 0 && args[len(args)-1] == "event" {
		save = "event"
		args = args[:len(args)-1]
	}
	if len(args) == 0 {
		return "", save, nil
	}
	if len(args) != 1 || !auto || !ValidCheckpoint(args[0]) {
		return "", "", ErrRequest
	}
	return args[0], save, nil
}
