// Package contract parses and validates the two per-repository contract files,
// .github/drover/release.md (orchestration) and .github/drover/runbook.md
// (procedure and healing). Each is Markdown with YAML frontmatter: code reads
// the frontmatter, the agent reads the body. See release.go and runbook.go.
package contract

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

// Version is the only supported value of the `drover:` frontmatter key.
const Version = "v1"

// Split separates `---` delimited YAML frontmatter from the Markdown body.
func Split(r io.Reader) (front []byte, body string, err error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, "", err
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return nil, "", errors.New("missing frontmatter: file must start with a --- line")
	}
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			front = []byte(strings.Join(lines[1:i], "\n"))
			body = strings.Join(lines[i+1:], "\n")
			return front, body, nil
		}
	}
	return nil, "", errors.New("unterminated frontmatter: no closing --- line")
}

func decodeStrict(front []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(front))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("empty frontmatter")
		}
		return fmt.Errorf("invalid frontmatter: %w", err)
	}
	return nil
}

func checkVersion(v string) error {
	switch v {
	case "":
		return errors.New(`missing "drover" version key`)
	case Version:
		return nil
	}
	return fmt.Errorf("unsupported drover version %q (want %q)", v, Version)
}

func nonEmpty(what string, list []string) error {
	for _, s := range list {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s: empty entry", what)
		}
	}
	return nil
}

func validRepo(s string) bool {
	org, name, ok := strings.Cut(s, "/")
	return ok && org != "" && name != "" && !strings.Contains(name, "/") && !strings.ContainsAny(s, " \t")
}
