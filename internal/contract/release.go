package contract

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// Trigger kinds (DESIGN.md Section 4).
const (
	TriggerMerge   = "merge"
	TriggerTag     = "tag"
	TriggerRelease = "release"
)

// Adoption modes (DESIGN.md Section 4.1). The target decides how the PRs
// it receives from one upstream component are ordered.
const (
	// ModeBlock queues PRs: a new one waits while an earlier one from the same
	// source component is open against the same target branch. The default.
	ModeBlock = "block"
	// ModeParallel opens every PR at once; later ones that conflict after an
	// earlier one merges are repaired by the healing path.
	ModeParallel = "parallel"
)

// Release is the parsed .github/drover/release.md.
type Release struct {
	Drover     string      `yaml:"drover"`
	Components []Component `yaml:"components"`
	// Body is the free-form Markdown after the frontmatter, for the agent.
	Body string `yaml:"-"`
}

// Component is one released or adopted component of a repository.
type Component struct {
	Name     string   `yaml:"name"`
	Paths    []string `yaml:"paths"`
	Trigger  string   `yaml:"trigger"`
	Branches []string `yaml:"branches"`
	Targets  []Target `yaml:"targets"`
	Adopts   []Adopt  `yaml:"adopts"`
}

// Target is a downstream repository that consumes the component.
type Target struct {
	Repo     string   `yaml:"repo"`
	Branches []string `yaml:"branches"`
}

// Adopt names an upstream component this component takes changes from.
type Adopt struct {
	Upstream  string `yaml:"upstream"`
	Component string `yaml:"component"`
	// Mode is ModeBlock (default when empty) or ModeParallel.
	Mode string `yaml:"mode"`
	// Sequence orders the branches of this repository that receive the change:
	// a branch waits until the PRs of the branches listed before it, from the
	// same chain, are merged (like a hop between repositories). Branches not
	// listed are not ordered. Empty means all branches get their PRs at once.
	Sequence []string `yaml:"sequence"`
}

// ParseRelease parses and validates a release.md.
func ParseRelease(r io.Reader) (*Release, error) {
	front, body, err := Split(r)
	if err != nil {
		return nil, err
	}
	var rel Release
	if err := decodeStrict(front, &rel); err != nil {
		return nil, err
	}
	rel.Body = body
	if err := rel.Validate(); err != nil {
		return nil, err
	}
	return &rel, nil
}

// Validate checks a Release. Paths, trigger and branches are required for a
// component with targets; a terminal (adopt-only) component may omit them.
func (r *Release) Validate() error {
	if err := checkVersion(r.Drover); err != nil {
		return err
	}
	if len(r.Components) == 0 {
		return errors.New("release has no components")
	}
	seen := map[string]bool{}
	for i, c := range r.Components {
		where := fmt.Sprintf("components[%d]", i)
		if c.Name == "" {
			return fmt.Errorf("%s: name is required", where)
		}
		if seen[c.Name] {
			return fmt.Errorf("%s: duplicate component %q", where, c.Name)
		}
		seen[c.Name] = true
		where = fmt.Sprintf("component %q", c.Name)

		if c.Trigger != "" && c.Trigger != TriggerMerge && c.Trigger != TriggerTag && c.Trigger != TriggerRelease {
			return fmt.Errorf("%s: invalid trigger %q (want merge, tag or release)", where, c.Trigger)
		}
		if len(c.Targets) > 0 {
			if c.Trigger == "" {
				return fmt.Errorf("%s: trigger is required when targets are set", where)
			}
			if len(c.Paths) == 0 {
				return fmt.Errorf("%s: paths must not be empty", where)
			}
			if len(c.Branches) == 0 {
				return fmt.Errorf("%s: branches must not be empty", where)
			}
		}
		if err := nonEmpty(where+": paths", c.Paths); err != nil {
			return err
		}
		for _, pat := range c.Paths {
			if !doublestar.ValidatePattern(pat) {
				return fmt.Errorf("%s: invalid path pattern %q", where, pat)
			}
		}
		if err := nonEmpty(where+": branches", c.Branches); err != nil {
			return err
		}
		tseen := map[string]bool{}
		for _, t := range c.Targets {
			if !validRepo(t.Repo) {
				return fmt.Errorf("%s: target repo %q must look like org/name", where, t.Repo)
			}
			if tseen[t.Repo] {
				return fmt.Errorf("%s: duplicate target %q", where, t.Repo)
			}
			tseen[t.Repo] = true
			if len(t.Branches) == 0 {
				return fmt.Errorf("%s: target %q has no branches", where, t.Repo)
			}
			if err := nonEmpty(where+": target branches", t.Branches); err != nil {
				return err
			}
		}
		for _, a := range c.Adopts {
			if !validRepo(a.Upstream) {
				return fmt.Errorf("%s: adopts upstream %q must look like org/name", where, a.Upstream)
			}
			if a.Component == "" {
				return fmt.Errorf("%s: adopts %q needs a component", where, a.Upstream)
			}
			if a.Mode != "" && a.Mode != ModeBlock && a.Mode != ModeParallel {
				return fmt.Errorf("%s: adopts %q has invalid mode %q (want block or parallel)", where, a.Upstream, a.Mode)
			}
			if err := nonEmptyEntries(where+": adopts "+a.Upstream+" sequence", a.Sequence); err != nil {
				return err
			}
		}
	}
	return nil
}

// Component returns the named component, or nil.
func (r *Release) Component(name string) *Component {
	for i := range r.Components {
		if r.Components[i].Name == name {
			return &r.Components[i]
		}
	}
	return nil
}

// MatchesPath reports whether a changed file path belongs to the component.
// Patterns use doublestar syntax: "*" and "?" stay within a path segment and
// "**" crosses segments ("dir/**" matches everything below dir, "**/x"
// matches "x" at any depth). Patterns are checked by Validate, so a pattern
// that fails to match here is simply a non-match.
func (c *Component) MatchesPath(p string) bool {
	for _, pat := range c.Paths {
		if ok, _ := doublestar.Match(pat, p); ok {
			return true
		}
	}
	return false
}

// MatchesBranch reports whether events on the branch count for the component.
func (c *Component) MatchesBranch(b string) bool {
	for _, x := range c.Branches {
		if x == b {
			return true
		}
	}
	return false
}

// Edge is the result of evaluating the consent rule for one source component.
type Edge struct {
	Allowed bool
	// Branches are the target branches that receive PRs (from the source's
	// targets entry). Every event on a source branch yields a PR on each of
	// them; there is no per-branch mapping (DESIGN.md Section 13).
	Branches []string
	// TargetComponent is the target's component that adopts the source one.
	TargetComponent string
	// Mode is how the target wants PRs from this source ordered: ModeBlock or
	// ModeParallel. Never empty on an allowed edge.
	Mode string
	// Sequence is the target's branch order for this edge (see Adopt.Sequence).
	Sequence []string
	// Reason explains a denial, for the broken-edge report.
	Reason string
}

// Consent evaluates the consent rule (DESIGN.md Section 2): the edge
// srcRepo/srcComponent -> dstRepo exists only if the source lists dstRepo in
// its targets and dst adopts srcRepo's component. dst may be nil when the
// target repository has no release.md.
func Consent(srcRepo string, src *Release, srcComponent, dstRepo string, dst *Release) Edge {
	deny := func(format string, a ...any) Edge {
		return Edge{Reason: fmt.Sprintf(format, a...)}
	}
	if src == nil {
		return deny("%s has no release.md", srcRepo)
	}
	sc := src.Component(srcComponent)
	if sc == nil {
		return deny("%s has no component %q", srcRepo, srcComponent)
	}
	var target *Target
	for i := range sc.Targets {
		if sc.Targets[i].Repo == dstRepo {
			target = &sc.Targets[i]
		}
	}
	if target == nil {
		return deny("%s component %q does not list %s as a target", srcRepo, srcComponent, dstRepo)
	}
	if dst == nil {
		return deny("%s has no release.md, so it cannot adopt %s/%s", dstRepo, srcRepo, srcComponent)
	}
	for _, c := range dst.Components {
		for _, a := range c.Adopts {
			if a.Upstream == srcRepo && a.Component == srcComponent {
				mode := a.Mode
				if mode == "" {
					mode = ModeBlock
				}
				return Edge{
					Allowed:         true,
					Branches:        append([]string(nil), target.Branches...),
					TargetComponent: c.Name,
					Mode:            mode,
					Sequence:        append([]string(nil), a.Sequence...),
				}
			}
		}
	}
	return deny("%s does not adopt %s component %q", dstRepo, srcRepo, srcComponent)
}

// nonEmptyEntries rejects blank and repeated entries of a list that may itself
// be empty.
func nonEmptyEntries(what string, values []string) error {
	seen := map[string]bool{}
	for _, value := range values {
		switch {
		case strings.TrimSpace(value) == "":
			return fmt.Errorf("%s has an empty entry", what)
		case seen[value]:
			return fmt.Errorf("%s lists %q twice", what, value)
		}
		seen[value] = true
	}
	return nil
}
