package validate

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"slices"
)

// ChangedFiles lists every path the working tree in dir changes against base
// (a commit or ref), including untracked files. A rename reports both the old
// and the new path and a deletion reports the removed path, so moving a file
// out of a protected directory is still seen. It stages everything in dir, so
// call it only on a Drover work directory.
func ChangedFiles(ctx context.Context, dir, base string) ([]string, error) {
	if output, err := git(ctx, dir, "add", "--all"); err != nil {
		return nil, fmt.Errorf("git add: %w: %s", err, output)
	}
	output, err := git(ctx, dir, "diff", "--cached", "--name-status", "-z", "--find-renames", base)
	if err != nil {
		return nil, fmt.Errorf("git diff: %w: %s", err, output)
	}
	// With -z the fields are NUL separated: status, path (and a second path
	// for renames and copies, whose status starts with R or C).
	fields := bytes.Split(bytes.TrimSuffix(output, []byte{0}), []byte{0})
	var paths []string
	for position := 0; position < len(fields) && len(fields[position]) > 0; position++ {
		pathCount := 1
		if status := fields[position][0]; status == 'R' || status == 'C' {
			pathCount = 2
		}
		for _, path := range fields[position+1 : min(position+1+pathCount, len(fields))] {
			paths = append(paths, string(path))
		}
		position += pathCount
	}
	slices.Sort(paths)
	return slices.Compact(paths), nil
}

func git(ctx context.Context, dir string, arguments ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, "git", arguments...)
	command.Dir = dir
	return command.CombinedOutput()
}
