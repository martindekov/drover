// Package validate runs the commands a runbook declares (preconditions and
// gates) with a scrubbed environment, and checks a diff against the protected
// paths. These are the guardrails that must hold even when the model is wrong
// (DESIGN.md Section 10).
//
// Isolation is best effort for now: the environment is scrubbed, the process
// group is killed on timeout and output is capped, but the network is not
// restricted. Real isolation (bwrap or unshare) is a follow-up, see
// DESIGN.md Section 12.
package validate

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// Defaults for Options fields left at zero.
const (
	DefaultTimeout   = 5 * time.Minute
	DefaultMaxOutput = 1 << 20 // 1 MiB
)

// Options controls one RunCommand call.
type Options struct {
	// Env holds extra variables, normally the DROVER_* context. Nothing else
	// from the parent environment is passed on except PATH and LANG.
	Env []string
	// Timeout kills the whole process group when exceeded.
	Timeout time.Duration
	// MaxOutput caps the captured output in bytes; the rest is dropped.
	MaxOutput int
}

// Result is the outcome of one command.
type Result struct {
	Output   string // stdout and stderr combined, possibly truncated
	ExitCode int    // -1 when the command could not run or was killed
	TimedOut bool
	// Truncated is set when the output reached MaxOutput.
	Truncated bool
}

// Passed reports whether the command ran and exited 0.
func (result Result) Passed() bool { return result.ExitCode == 0 && !result.TimedOut }

// RunCommand runs command through `sh -c` in dir. A non-zero exit is not an
// error: it is reported in the Result. An error means the command could not
// be started at all.
func RunCommand(ctx context.Context, dir, command string, options Options) (Result, error) {
	if options.Timeout == 0 {
		options.Timeout = DefaultTimeout
	}
	if options.MaxOutput == 0 {
		options.MaxOutput = DefaultMaxOutput
	}
	home, err := os.MkdirTemp("", "drover-home-")
	if err != nil {
		return Result{ExitCode: -1}, err
	}
	defer os.RemoveAll(home)

	ctx, cancel := context.WithTimeout(ctx, options.Timeout)
	defer cancel()

	output := &cappedBuffer{limit: options.MaxOutput}
	process := exec.CommandContext(ctx, "sh", "-c", command)
	process.Dir = dir
	process.Env = append(scrubbedEnv(home), options.Env...)
	process.Stdout, process.Stderr = output, output
	// Run in its own process group so a timeout kills children too.
	process.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	process.Cancel = func() error { return syscall.Kill(-process.Process.Pid, syscall.SIGKILL) }
	process.WaitDelay = time.Second

	result := Result{ExitCode: -1}
	runErr := process.Run()
	result.Output, result.Truncated = output.String(), output.truncated
	result.TimedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)

	var exitErr *exec.ExitError
	switch {
	case runErr == nil:
		result.ExitCode = 0
	case errors.As(runErr, &exitErr):
		result.ExitCode = exitErr.ExitCode()
	case result.TimedOut:
		// killed by the timeout; ExitCode stays -1
	default:
		return result, runErr
	}
	return result, nil
}

// scrubbedEnv is the allowlist: no token, no gh configuration, no user home.
func scrubbedEnv(home string) []string {
	env := []string{"HOME=" + home, "PATH=" + os.Getenv("PATH")}
	if lang := os.Getenv("LANG"); lang != "" {
		env = append(env, "LANG="+lang)
	}
	return env
}

// cappedBuffer keeps the first limit bytes and drops the rest, so a noisy
// command cannot exhaust memory. Write never fails, so the command is not
// killed by a broken pipe.
type cappedBuffer struct {
	buffer    bytes.Buffer
	limit     int
	truncated bool
}

func (capped *cappedBuffer) Write(data []byte) (int, error) {
	room := capped.limit - capped.buffer.Len()
	if len(data) > room {
		capped.truncated = true
		capped.buffer.Write(data[:max(room, 0)])
	} else {
		capped.buffer.Write(data)
	}
	// Report everything as written, or the pipe closes and the command dies.
	return len(data), nil
}

func (capped *cappedBuffer) String() string { return capped.buffer.String() }
