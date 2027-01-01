package runner

import (
	"bytes"
	"context"
	"time"

	"github.com/NickBevers/iglo-games/internal/checkpoint"
)

// A caller can leave while the owner finishes a file operation.
func operate[T any](s *Session, parent context.Context, timeout time.Duration, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	if s == nil || s.life == nil || s.life.Err() != nil {
		return zero, ErrNoSession
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	detach := context.AfterFunc(s.life, cancel)
	defer detach()
	type result struct {
		value T
		err   error
	}
	done := make(chan result, 1)
	select {
	case <-ctx.Done():
	case s.jobs <- func() {
		if ctx.Err() != nil {
			return
		}
		v, err := fn(ctx)
		done <- result{v, err}
	}:
		select {
		case r := <-done:
			if s.life.Err() != nil && r.err != nil {
				return zero, ErrNoSession
			}
			return r.value, r.err
		case <-ctx.Done():
		}
	}
	if s.life.Err() != nil {
		return zero, ErrNoSession
	}
	return zero, ctx.Err()
}

func (s *Session) HasCheckpoints() bool {
	return s != nil && s.store != nil
}

func (s *Session) Save(ctx context.Context, name string) (checkpoint.Entry, error) {
	if !s.HasCheckpoints() {
		return checkpoint.Entry{}, ErrNoSession
	}
	return operate(s, ctx, 10*time.Second, func(ctx context.Context) (checkpoint.Entry, error) {
		return s.save(ctx, checkpoint.Manual, name)
	})
}

func (s *Session) Load(ctx context.Context, id string) error {
	if !s.HasCheckpoints() {
		return ErrNoSession
	}
	_, err := operate(s, ctx, 15*time.Second, func(ctx context.Context) (bool, error) {
		return false, s.load(ctx, id, false)
	})
	return err
}

const (
	playing = "GET_STATUS PLAYING "
	paused  = "GET_STATUS PAUSED "
	empty   = "GET_STATUS CONTENTLESS"
	loaded  = "LOAD_STATE_SLOT " + reserved
)

// RetroArch v1.22.2 command.c command_get_status and command_load_state_slot
// can omit the newline. Keep only enough noise to match a split reply.
type replies struct {
	tail    []byte
	ch      chan string
	pending bool
}

func (r *replies) Write(p []byte) (int, error) {
	data := append(r.tail, p...)
	for _, token := range []string{playing, paused, empty, loaded} {
		if i := bytes.Index(data, []byte(token)); i >= 0 {
			select {
			case r.ch <- token:
			default:
			}
			data = data[i+len(token):]
		}
	}
	r.tail = append(r.tail[:0], data[max(0, len(data)-len(empty)+1):]...)
	return len(p), nil
}

func (s *Session) send(ctx context.Context, command string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline, _ := ctx.Deadline()
	if err := s.stdin.SetWriteDeadline(deadline); err != nil {
		return err
	}
	if _, err := s.stdin.WriteString(command); err != nil {
		return ErrNoSession
	}
	return nil
}

func (s *Session) reply(ctx context.Context, command string) (string, error) {
	// Consume a late reply before asking another question.
	if s.output.pending {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-s.output.ch:
			s.output.pending = false
		}
	}
	if err := s.send(ctx, command+"\n"); err != nil {
		return "", err
	}
	s.output.pending = true
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case token := <-s.output.ch:
		s.output.pending = false
		if (command == loaded) != (token == loaded) {
			return "", ErrEmulator
		}
		return token, nil
	}
}

func (s *Session) status(ctx context.Context) (string, error) {
	status, err := s.reply(ctx, "GET_STATUS")
	if status != paused {
		s.pausedSinceLoad = false
	}
	return status, err
}

func delay(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// input/input_driver.c input_driver_poll and retroarch.c rarch_main
// keep polling commands and running tasks while paused.
func (s *Session) waitStatus(ctx context.Context, want string) error {
	for {
		got, err := s.status(ctx)
		if err != nil || got == want {
			return err
		}
		if err := delay(ctx, 50*time.Millisecond); err != nil {
			return err
		}
	}
}

func (s *Session) List(ctx context.Context) ([]checkpoint.Entry, error) {
	if !s.HasCheckpoints() {
		return nil, ErrNoSession
	}
	return operate(s, ctx, 10*time.Second, func(context.Context) ([]checkpoint.Entry, error) { return s.store.List(s.game) })
}

// Only the runner gives this context to the menu. Both callers can hold
// a pause. The last one to release it resumes the game.
type menuKey struct{}

func (s *Session) SetPaused(ctx context.Context, pause bool) (bool, error) {
	return s.setPaused(ctx, pause, false)
}

// Resume lets the player release both pauses from the menu.
func (s *Session) Resume(ctx context.Context) error {
	_, err := s.setPaused(ctx, false, true)
	return err
}

func (s *Session) setPaused(ctx context.Context, pause, resume bool) (bool, error) {
	menu, _ := ctx.Value(menuKey{}).(bool)
	timeout := 3 * time.Second
	if menu {
		timeout = 20 * time.Second
	}
	return operate(s, ctx, timeout, func(ctx context.Context) (bool, error) {
		owner, other := &s.tvPaused, s.menuPaused
		if menu {
			owner, other = &s.menuPaused, s.tvPaused && !resume
		}
		want := playing
		if pause || other {
			want = paused
		}
		got, err := s.status(ctx)
		if err != nil {
			return false, err
		}
		if got == empty {
			return false, ErrNoSession
		}
		if got != want {
			s.pausedSinceLoad = false
			if err := s.send(ctx, "PAUSE_TOGGLE\n"); err != nil {
				return false, err
			}
			if err := s.waitStatus(ctx, want); err != nil {
				return false, err
			}
		}
		if menu && resume {
			s.tvPaused = false
		}
		*owner = pause
		return want == paused, nil
	})
}

func (s *Session) boot(id string) error {
	if !s.HasCheckpoints() {
		return ErrNoSession
	}
	ready, cancel := context.WithTimeout(s.life, s.timing.ready)
	defer cancel()
	if err := s.waitStatus(ready, playing); err != nil {
		return err
	}
	if err := delay(s.life, s.timing.frames); err != nil {
		return err
	}
	ctx, stop := context.WithTimeout(s.life, 15*time.Second)
	defer stop()
	return s.load(ctx, id, true)
}
