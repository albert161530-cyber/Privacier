package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"testing"
	"time"
)

func TestReleaseStartupOptions(t *testing.T) {
	for _, tc := range []struct {
		archive, desktop bool
		limit            time.Duration
		args             []string
	}{
		{false, false, 2 * time.Minute, []string{"--self-test"}},
		{false, true, 2 * time.Minute, []string{"--self-test", "--startup-only"}},
		{true, false, 2 * time.Minute, []string{"--self-test"}},
		{true, true, 10 * time.Minute, []string{"--self-test", "--startup-only", "--test-progress"}},
	} {
		limit, args := startupOptions(tc.archive, tc.desktop)
		if limit != tc.limit || !reflect.DeepEqual(args, tc.args) {
			t.Fatalf("archive=%t desktop=%t got %s %q", tc.archive, tc.desktop, limit, args)
		}
	}
}

// Exercise the same wait path with a real subprocess. All three children
// report success on stderr, including the one that fails and the one that hangs.
func TestStartupProcessExit(t *testing.T) {
	if mode := os.Getenv("PRIVACIER_TEST_STARTUP_CHILD"); mode != "" {
		fmt.Fprintln(os.Stderr, "Self-test passed")
		switch mode {
		case "error":
			os.Exit(17)
		case "stall":
			time.Sleep(time.Minute)
			os.Exit(2)
		case "ok":
			return
		}
		t.Fatalf("unexpected child mode %q", mode)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"ok", "error", "stall"} {
		t.Run(mode, func(t *testing.T) {
			limit := 30 * time.Second
			if mode == "stall" {
				limit = 2 * time.Second
			}
			ctx, cancel := context.WithTimeout(context.Background(), limit)
			defer cancel()
			cmd := hidden(exec.CommandContext(ctx, exe, "-test.run=^TestStartupProcessExit$"))
			cmd.Env = append(os.Environ(), "PRIVACIER_TEST_STARTUP_CHILD="+mode)
			// Keep synthetic messages out of real build diagnostics.
			var report bytes.Buffer
			cmd.Stderr = &report
			err := runStartupProcess(ctx, cmd, false)
			if cmd.ProcessState == nil {
				t.Fatalf("missing process status: %v", err)
			}
			if mode != "stall" && !bytes.Contains(report.Bytes(), []byte("Self-test passed")) {
				t.Fatalf("missing synthetic child report: %q", report.String())
			}
			switch mode {
			case "ok":
				if err != nil || !cmd.ProcessState.Success() {
					t.Fatalf("successful process rejected: %v", err)
				}
			case "error":
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 17 {
					t.Fatalf("missing error status: %v", err)
				}
			case "stall":
				if !errors.Is(err, context.DeadlineExceeded) || cmd.ProcessState.Success() {
					t.Fatalf("stalled process must fail: %v", err)
				}
			}
		})
	}
}
