package trialhost

import (
	"errors"
	"log"

	"github.com/NickBevers/iglo-games/internal/history"
	"github.com/NickBevers/iglo-games/internal/runner"
)

func (s *Supervisor) record(device, gameID string) {
	if s.historyDir == "" || !s.member(device) {
		return
	}
	if history.Record(s.historyDir, s.device, gameID) != nil {
		log.Print("Could not save recent games.")
	}
}

// Recent checks the paired device again before reading any state.
func (s *Supervisor) Recent(device string) ([]string, error) {
	if !s.member(device) {
		return nil, runner.ErrHost
	}
	if s.historyDir == "" {
		return nil, errors.ErrUnsupported
	}
	return history.Recent(s.historyDir, s.device)
}
