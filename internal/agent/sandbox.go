package agent

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// sandboxed wraps the agent command in bubblewrap so the agent can only see
// what the task needs (the "how can I stop it walking up the directory tree"
// question: it cannot, because the rest of the filesystem is not there):
//
//   - the system (/usr, /etc and the symlinks to /usr) read-only, so tools such
//     as git, make and helm work;
//   - an empty home and an empty /tmp, which hides everything else the user
//     owns (other repositories, shell history, ssh keys, the gh login);
//   - the target checkout read-write, the source checkout read-only;
//   - the agent executable and the model credentials read-only (~/.aws for a
//     Bedrock login, ~/.claude/.credentials.json for a Claude login).
//
// The network stays shared because the agent talks to its model over it.
// bubblewrap cannot filter by domain, so what an injected prompt could still
// do is send what the agent can see (the two checkouts and the model
// credentials) to the internet. Restricting that needs a filtering proxy or
// an egress firewall and is recorded in DESIGN.md Section 12.
func sandboxed(command string, arguments []string, task Task, extraReadOnly []string) (string, []string, error) {
	bubblewrap, err := exec.LookPath("bwrap")
	if err != nil {
		return "", nil, fmt.Errorf("the agent runs in a sandbox and bubblewrap (bwrap) was not found; install it or pass --no-sandbox: %w", err)
	}
	executable, err := exec.LookPath(command)
	if err != nil {
		return "", nil, fmt.Errorf("agent command: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", nil, err
	}

	wrapped := []string{
		"--die-with-parent", "--new-session", "--unshare-all", "--share-net",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--tmpfs", home,
	}
	for _, system := range []string{"/usr", "/etc", "/opt", "/bin", "/lib", "/lib64", "/sbin"} {
		wrapped = append(wrapped, systemMount(system)...)
	}

	// The agent executable usually lives under the home (~/.local/bin is a
	// symlink into ~/.local/share), so bind the real file and its directory.
	for _, path := range []string{executable, mustResolve(executable)} {
		if !strings.HasPrefix(path, "/usr/") {
			wrapped = append(wrapped, "--ro-bind-try", filepath.Dir(path), filepath.Dir(path))
		}
	}
	credentials := append([]string{filepath.Join(home, ".aws"), filepath.Join(home, ".claude", ".credentials.json")}, extraReadOnly...)
	for _, path := range credentials {
		wrapped = append(wrapped, "--ro-bind-try", path, path)
	}
	if task.UpstreamPath != "" {
		wrapped = append(wrapped, "--ro-bind", task.UpstreamPath, task.UpstreamPath)
	}
	wrapped = append(wrapped, "--bind", task.WorkDir, task.WorkDir, "--chdir", task.WorkDir, "--setenv", "HOME", home)
	wrapped = append(wrapped, "--", executable)
	return bubblewrap, append(wrapped, arguments...), nil
}

// systemMount returns the bwrap arguments for one system path: a symlink
// (/bin -> usr/bin) is recreated, a directory is bound read-only, a missing
// path is skipped.
func systemMount(path string) []string {
	info, err := os.Lstat(path)
	switch {
	case err != nil:
		return nil
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(path)
		if err != nil {
			return nil
		}
		return []string{"--symlink", target, path}
	}
	return []string{"--ro-bind", path, path}
}

func mustResolve(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	return resolved
}

// agentPath is the PATH inside the sandbox: system tools plus the directory of
// the agent executable. Version-manager shims (asdf and similar) are not part
// of the sandbox.
func agentPath() string {
	directories := []string{"/usr/local/bin", "/usr/bin", "/bin"}
	if home, err := os.UserHomeDir(); err == nil {
		if executable, err := exec.LookPath("claude"); err == nil && strings.HasPrefix(executable, home) {
			if !slices.Contains(directories, filepath.Dir(executable)) {
				directories = append(directories, filepath.Dir(executable))
			}
		}
	}
	return strings.Join(directories, ":")
}
