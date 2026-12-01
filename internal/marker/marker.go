package marker

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

// Version is the only marker version this package understands.
const Version = 1

// Typed errors returned by Decode (wrapped; test with errors.Is).
var (
	ErrNone           = errors.New("no drover marker found")
	ErrMultiple       = errors.New("multiple drover markers found")
	ErrMalformed      = errors.New("malformed drover marker")
	ErrUnknownVersion = errors.New("unknown drover marker version")
)

// Marker is the machine-readable record at the end of every Drover PR body
// (DESIGN.md Section 3). Unknown JSON fields are tolerated and listed in
// Unknown, so newer markers do not break older Drover versions.
type Marker struct {
	V        int      `json:"v"`
	Chain    string   `json:"chain"`
	Origin   string   `json:"origin"`   // "org/repo@sha"
	Ref      string   `json:"ref"`      // human-readable tag or PR number, informational
	Hop      string   `json:"hop"`      // "org/repo@branch": the target of this PR
	Includes []string `json:"includes"` // upstream chain IDs folded in (provenance)
	Attempt  int      `json:"attempt"`
	// Component is the source component. It is additive to the Section 3
	// example and is needed by the queue rule (same source component).
	Component string `json:"component,omitempty"`

	// Unknown lists JSON keys this version does not know. Never encoded.
	Unknown []string `json:"-"`
}

// ChainID derives the deterministic chain ID for an origin: the first 12 hex
// characters of sha256("<repo>@<sha>#<component>"). Safe in branch names.
func ChainID(originRepo, component, originSHA string) string {
	sum := sha256.Sum256([]byte(originRepo + "@" + originSHA + "#" + component))
	return hex.EncodeToString(sum[:])[:12]
}

var chainRe = regexp.MustCompile(`^[0-9a-f]{12}$`)

// Validate checks the marker's fields.
func (m *Marker) Validate() error {
	switch {
	case m.V != Version:
		return fmt.Errorf("%w: %d", ErrUnknownVersion, m.V)
	case !chainRe.MatchString(m.Chain):
		return fmt.Errorf("%w: bad chain %q", ErrMalformed, m.Chain)
	case !strings.Contains(m.Origin, "@"):
		return fmt.Errorf("%w: origin %q is not repo@sha", ErrMalformed, m.Origin)
	case !strings.Contains(m.Hop, "@"):
		return fmt.Errorf("%w: hop %q is not repo@branch", ErrMalformed, m.Hop)
	case m.Attempt < 1:
		return fmt.Errorf("%w: attempt %d < 1", ErrMalformed, m.Attempt)
	}
	for _, c := range m.Includes {
		if !chainRe.MatchString(c) {
			return fmt.Errorf("%w: bad included chain %q", ErrMalformed, c)
		}
	}
	return nil
}

// OriginRepoSHA splits Origin into repository and commit sha.
func (m *Marker) OriginRepoSHA() (repo, sha string) {
	repo, sha, _ = strings.Cut(m.Origin, "@")
	return
}

// HopRepoBranch splits Hop into target repository and branch.
func (m *Marker) HopRepoBranch() (repo, branch string) {
	repo, branch, _ = strings.Cut(m.Hop, "@")
	return
}

// Encode returns the marker as an HTML comment. Encoding always writes the
// current Version. encoding/json escapes "<", ">" and "&", so the payload can
// never contain "-->".
func (m Marker) Encode() string {
	m.V = Version
	if m.Includes == nil {
		m.Includes = []string{}
	}
	b, err := json.Marshal(m)
	if err != nil { // cannot happen for this struct
		panic(err)
	}
	return "<!-- drover: " + string(b) + " -->"
}

var (
	openRe   = regexp.MustCompile(`<!--\s*drover:`)
	markerRe = regexp.MustCompile(`(?s)<!--\s*drover:\s*(\{.*?\})\s*-->`)
)

// Decode finds exactly one marker in a PR body.
func Decode(body string) (*Marker, error) {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	switch n := len(openRe.FindAllStringIndex(body, -1)); {
	case n == 0:
		return nil, ErrNone
	case n > 1:
		return nil, fmt.Errorf("%w: %d", ErrMultiple, n)
	}
	sm := markerRe.FindStringSubmatch(body)
	if sm == nil {
		return nil, fmt.Errorf("%w: unterminated or not a JSON object", ErrMalformed)
	}
	raw := []byte(sm[1])

	var m Marker
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	known := map[string]bool{"v": true, "chain": true, "origin": true, "ref": true,
		"hop": true, "includes": true, "attempt": true, "component": true}
	for k := range all {
		if !known[k] {
			m.Unknown = append(m.Unknown, k)
		}
	}
	// Stable order for callers that log the warning.
	sort.Strings(m.Unknown)

	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// BranchName returns the Drover-owned branch "drover/<chain>/<target-branch>".
// The target branch is escaped with url.PathEscape ("/" becomes "%2F", "%"
// becomes "%25") so it is a single path component and can be parsed back.
func BranchName(chain, targetBranch string) string {
	return "drover/" + chain + "/" + url.PathEscape(targetBranch)
}

// ParseBranchName reverses BranchName. ok is false for any other branch.
func ParseBranchName(name string) (chain, targetBranch string, ok bool) {
	rest, found := strings.CutPrefix(name, "drover/")
	if !found {
		return "", "", false
	}
	chain, esc, found := strings.Cut(rest, "/")
	if !found || !chainRe.MatchString(chain) || esc == "" || strings.Contains(esc, "/") {
		return "", "", false
	}
	targetBranch, err := url.PathUnescape(esc)
	if err != nil {
		return "", "", false
	}
	return chain, targetBranch, true
}
