package history

import (
	"encoding/json"
	"slices"
)

const VersionLimit = 100
const choiceLimit = 256

func ValidGroup(ids []string) bool {
	if len(ids) == 0 || len(ids) > VersionLimit {
		return false
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !ValidID(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// Newest choice first.
func choices(dir, device string) (string, []string, error) {
	path, err := location(dir, device)
	if err != nil {
		return "", nil, err
	}
	path += ".choices"
	data, err := snapshot(path, choiceLimit*46+2, true)
	if err != nil {
		return "", nil, err
	}
	var chosen []string
	if json.Unmarshal(data, &chosen) != nil || len(chosen) > choiceLimit {
		return path, nil, nil
	}
	return path, slices.DeleteFunc(chosen, func(id string) bool { return !ValidID(id) }), nil
}

func Choice(dir, device string, ids []string) string {
	_, chosen, _ := choices(dir, device)
	for _, id := range chosen {
		if slices.Contains(ids, id) {
			return id
		}
	}
	return ""
}

func Choose(dir, device string, ids []string, forget bool) error {
	if !ValidGroup(ids) {
		return unavailable
	}
	writers.Lock()
	defer writers.Unlock()
	path, chosen, err := choices(dir, device)
	if err != nil {
		return err
	}
	n := len(chosen)
	chosen = slices.DeleteFunc(chosen, func(id string) bool { return slices.Contains(ids, id) })
	if !forget {
		chosen = slices.Insert(chosen, 0, ids[0])
		chosen = chosen[:min(choiceLimit, len(chosen))]
	} else if n == len(chosen) {
		return nil
	}
	return publish(path, chosen)
}
