package main

import (
	"bytes"
	"os/exec"
	"testing"
)

func TestEmbeddedZones(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", ".")
	cmd.Env = append(cmd.Environ(), "GOPROXY=off")
	out, err := cmd.Output()
	if err != nil || !bytes.Contains(out, []byte("time/tzdata\n")) {
		t.Fatal("runner needs embedded time zones", err)
	}
}
