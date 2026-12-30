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
	OK     bool   `json:"ok,omitempty"`
	Paused *bool  `json:"paused,omitempty"`
	ID     string `json:"id,omitempty"`
	Error  string `json:"error,omitempty"`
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
		r := response{OK: true}
		var err error
		switch {
		case q.Op == "save" && q.ID == "" && q.Paused == nil:
			var entry checkpoint.Entry
			entry, err = s.Save(ctx, q.Name)
			r.ID = entry.ID
		case q.Op == "load" && ValidCheckpoint(q.ID) && q.Name == "" && q.Paused == nil:
			err = s.Load(ctx, q.ID)
		case q.Op == "pause" && q.Paused != nil && q.Name == "" && q.ID == "":
			var paused bool
			paused, err = s.SetPaused(ctx, *q.Paused)
			r.Paused = &paused
		default:
			return
		}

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
func (c *Control) call(ctx context.Context, q command) (response, error) {
	select {
	case <-ctx.Done():
		return response{}, ctx.Err()
	case c.busy <- struct{}{}:
	}
	if err := ctx.Err(); err != nil {
		<-c.busy
		return response{}, err
	}
	type result struct {
		reply response
		err   error
	}
	done := make(chan result, 1)
	go func() {
		defer func() { <-c.busy }()
		reply, err := c.exchange(q)
		done <- result{reply, err}
	}()
	select {
	case <-ctx.Done():
		return response{}, ctx.Err()
	case r := <-done:
		return r.reply, r.err
	}
}

func (c *Control) exchange(q command) (response, error) {
	var r response
	if c.conn.SetDeadline(time.Now().Add(c.timeout)) != nil || json.NewEncoder(c.conn).Encode(q) != nil || !c.read(&r) || c.reader.Buffered() != 0 {
		c.conn.Close()
		return response{}, runner.ErrHost
	}
	if r.OK && (r.Paused == nil || q.Op == "pause") && r.Error == "" {
		if q.Op == "save" && ValidCheckpoint(r.ID) || q.Op != "save" && r.ID == "" {
			return r, nil
		}
	} else if !r.OK && r.Paused == nil && r.ID == "" {
		for _, err := range controlErrors {
			if r.Error == err.Error() {
				return response{}, err
			}
		}
	}
	c.conn.Close()
	return response{}, runner.ErrHost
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
	r, err := c.call(ctx, command{Op: "save", Name: name})
	return r.ID, err
}
func (c *Control) Load(ctx context.Context, id string) error {
	if !ValidCheckpoint(id) {
		return ErrRequest
	}
	_, err := c.call(ctx, command{Op: "load", ID: id})
	return err
}
func (c *Control) Pause(ctx context.Context, paused bool) (bool, error) {
	r, err := c.call(ctx, command{Op: "pause", Paused: &paused})
	if r.Paused != nil {
		return *r.Paused, err
	}
	return paused, err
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
