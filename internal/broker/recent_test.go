package broker

import (
	"errors"
	"strings"
	"testing"

	"github.com/NickBevers/iglo-games/internal/history"
)

type historyHost struct{ fakeHost }

func (h historyHost) Recent(device string) ([]string, error) {
	switch device {
	case "tv":
		ids := make([]string, history.Limit)
		for i := range ids {
			ids[i] = string(rune('A'+i)) + game[1:]
		}
		return ids, nil
	case "empty":
		return nil, nil
	case "bad":
		return []string{"roms/gb/private.gb"}, nil
	case "overflow":
		return make([]string, history.Limit+1), nil
	case "disabled":
		return nil, errors.ErrUnsupported
	default:
		return nil, errors.New("private details")
	}
}

func TestRecentPackets(t *testing.T) {
	host := historyHost{}
	for query, want := range map[string]string{
		"recent": "invalid_request", "recent tv other": "invalid_request", "recent ../../": "invalid_request",
		"recent empty": "ok", "recent bad": "host_offline", "recent overflow": "host_offline",
		"recent disabled": "unsupported", "recent other": "host_offline",
	} {
		if got := dispatch(t.Context(), host, query); got != want {
			t.Errorf("%q got %q", query, got)
		}
	}
	full := dispatch(t.Context(), host, "recent tv")
	if len(full) != maxReply || strings.Count(full, " ") != history.Limit {
		t.Fatal("full recent list truncated")
	}
	if got := dispatch(t.Context(), fakeHost{}, "recent tv"); got != "unsupported" {
		t.Fatal("unexpected legacy response")
	}
}
