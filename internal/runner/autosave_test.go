package runner

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestCheckpointRunnerSendsOneCommandPerTick(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-ec", `
for tick in 1 2 3; do
    IFS= read -r line
    test "$line" = "IGLO_CHECKPOINT_SAVE 1"
done
`)
	if err := executeWithCheckpoints(ctx, cmd, 5*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Fatal(ctx.Err())
	}
}

func TestCheckpointRequiresOptInAndPatchedRetroArch(t *testing.T) {
	c := fixture(t)
	for _, test := range []struct {
		name, features string
		optIn, want    bool
	}{
		{name: "default off", features: "Iglo checkpoint stdin v1", want: false},
		{name: "stock build falls back", features: "Command support", optIn: true},
		{name: "supported build", features: "Iglo checkpoint stdin v1", optIn: true, want: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			c.AutoSave = test.optIn
			script := `#!/bin/sh
set -eu
if [ "$1" = "--features" ]; then
    printf 'Features:\n%s\n' '` + test.features + `'
    exit 0
fi
printf '%s\n' "$#" > "$HOME/arg-count"
if [ "$#" = 7 ]; then
    grep -q '^stdin_cmd_enable = "true"$' "$7"
    grep -q '^network_cmd_enable = "false"$' "$7"
    grep -q '^savestate_auto_load = "false"$' "$7"
    ! grep -q '^state_slot' "$7"
fi
`
			check(t, os.WriteFile(c.RetroArch, []byte(script), 0700))
			check(t, c.Run(t.Context(), game))
			count, err := os.ReadFile(c.Profile + "/arg-count")
			check(t, err)
			if got := strings.TrimSpace(string(count)) == "7"; got != test.want {
				t.Fatalf("periodic checkpoints enabled: %t, want %t", got, test.want)
			}
		})
	}
}

func TestPatchedBinaryOnlyUsedWhenEnabled(t *testing.T) {
	c := fixture(t)
	c.CheckpointRetroArch = c.Profile + "/retroarch"
	source := `#!/bin/sh
set -eu
if [ "$1" = "--features" ]; then
    printf 'Features:\nIglo checkpoint stdin v1\n'
    exit 0
fi
printf patched > "$HOME/binary-used"
`
	check(t, os.WriteFile(c.CheckpointRetroArch, []byte(source), 0700))
	stock := `#!/bin/sh
printf stock > "$HOME/binary-used"
`
	check(t, os.WriteFile(c.RetroArch, []byte(stock), 0700))
	for _, enabled := range []bool{false, true} {
		c.AutoSave = enabled
		check(t, c.Run(t.Context(), game))
		actual, err := os.ReadFile(c.Profile + "/binary-used")
		check(t, err)
		want := "stock"
		if enabled {
			want = "patched"
		}
		if string(actual) != want {
			t.Fatalf("enabled=%t, used %q, want %q", enabled, actual, want)
		}
	}
}
