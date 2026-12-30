package runner

import (
	"bytes"
	"context"
	"log"
	"os"
	"os/exec"
	"time"
)

const checkpointOverrides = `stdin_cmd_enable = "true"
network_cmd_enable = "false"
config_save_on_exit = "false"
savestate_auto_save = "false"
savestate_auto_load = "false"
`

// The direct host's RetroArch v1.22.2 only saves to the current manual slot
// with SAVE_STATE. The pinned Iglo patch adds this separate checkpoint
// command, which writes outside the manual slot namespace.
const checkpointCommand = "IGLO_CHECKPOINT_SAVE 1\n"

func (c Config) supportsCheckpoints(ctx context.Context, binary string) bool {
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, binary, "--features")
	cmd.Dir = c.Profile
	output, err := cmd.Output()
	return err == nil && bytes.Contains(output, []byte("\nIglo checkpoint stdin v1\n"))
}

func (c Config) retroArchOverrides(emu emulator) string {
	var settings string
	if emu == gambatte {
		// Different systems can use the same content basename.
		settings = gameBoyConfig
	}
	if c.AutoSave {
		settings += checkpointOverrides
	}
	return settings
}

func executeWithCheckpoints(ctx context.Context, cmd *exec.Cmd, interval time.Duration) error {
	reader, writer, err := os.Pipe()
	if err != nil {
		return ErrHost
	}
	defer reader.Close()
	defer writer.Close()
	cmd.Stdin = reader

	lifetime, stop := context.WithCancel(ctx)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-lifetime.Done():
				return
			case <-ticker.C:
				if lifetime.Err() != nil {
					return
				}
				if _, err := writer.WriteString(checkpointCommand); err != nil {
					if lifetime.Err() == nil {
						log.Print("RetroArch checkpoint command pipe closed.")
					}
					return
				}
			}
		}
	}()

	err = waitForEmulator(ctx, cmd)
	stop()
	_ = writer.Close()
	<-finished
	return err
}
