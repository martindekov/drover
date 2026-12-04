package contract

import (
	"reflect"
	"strings"
	"testing"
)

const releaseB = `---
drover: v1
components:
  - name: component-a
    paths: [charts/component-a/**]
    trigger: merge
    branches: [release]
    targets:
      - repo: org/repo-c
        branches: [master]
    adopts:
      - upstream: org/repo-a
        component: component-a
---
# Release plan: repo-b

Free-form notes.
`

const releaseA = `---
drover: v1
components:
  - name: component-a
    paths: [charts/component-a/**]
    trigger: merge
    branches: [master]
    targets:
      - repo: org/repo-b
        branches: [master, release]
---
# Release plan: repo-a
`

const releaseC = `---
drover: v1
components:
  - name: consumer
    adopts:
      - upstream: org/repo-b
        component: component-a
---
`

func TestParseRelease(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantErr string
	}{
		{"aggregator", releaseB, ""},
		{"source", releaseA, ""},
		{"terminal adopt-only", releaseC, ""},
		{"no frontmatter", "# hi\n", "missing frontmatter"},
		{"unterminated", "---\ndrover: v1\n", "unterminated"},
		{"malformed yaml", "---\ndrover: [v1\n---\n", "invalid frontmatter"},
		{"empty frontmatter", "---\n---\n", "empty frontmatter"},
		{"missing version", "---\ncomponents: []\n---\n", "missing"},
		{"unknown version", "---\ndrover: v2\ncomponents: []\n---\n", "unsupported drover version"},
		{"unknown field", "---\ndrover: v1\nbogus: 1\ncomponents: []\n---\n", "bogus"},
		{"no components", "---\ndrover: v1\n---\n", "no components"},
		{"empty paths with targets", `---
drover: v1
components:
  - name: x
    trigger: merge
    branches: [master]
    targets: [{repo: org/y, branches: [master]}]
---
`, "paths must not be empty"},
		{"invalid path pattern", `---
drover: v1
components:
  - name: x
    paths: ["a/[b"]
    trigger: merge
    branches: [master]
---
`, "invalid path pattern"},
		{"bad trigger", `---
drover: v1
components:
  - name: x
    paths: [a/**]
    trigger: cron
    branches: [master]
---
`, "invalid trigger"},
		{"bad repo", `---
drover: v1
components:
  - name: x
    paths: [a/**]
    trigger: merge
    branches: [master]
    targets: [{repo: nope, branches: [master]}]
---
`, "org/name"},
		{"target without branches", `---
drover: v1
components:
  - name: x
    paths: [a/**]
    trigger: merge
    branches: [master]
    targets: [{repo: org/y}]
---
`, "no branches"},
		{"adopts parallel", `---
drover: v1
components:
  - name: x
    adopts: [{upstream: org/y, component: z, mode: parallel}]
---
`, ""},
		{"adopts invalid mode", `---
drover: v1
components:
  - name: x
    adopts: [{upstream: org/y, component: z, mode: fast}]
---
`, "invalid mode"},
		{"duplicate component", `---
drover: v1
components:
  - name: x
  - name: x
---
`, "duplicate component"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rel, err := ParseRelease(strings.NewReader(tt.in))
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if rel.Body == "" && tt.in == releaseB {
					t.Error("body not kept")
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestParseReleaseFields(t *testing.T) {
	rel, err := ParseRelease(strings.NewReader(releaseB))
	if err != nil {
		t.Fatal(err)
	}
	c := rel.Component("component-a")
	if c == nil || c.Trigger != TriggerMerge || len(c.Targets) != 1 || c.Targets[0].Repo != "org/repo-c" {
		t.Fatalf("unexpected component: %+v", c)
	}
	if !strings.Contains(rel.Body, "Free-form notes.") {
		t.Errorf("body = %q", rel.Body)
	}
	if !c.MatchesBranch("release") || c.MatchesBranch("master") {
		t.Error("branch matching wrong: only release events count")
	}
	if !c.MatchesPath("charts/component-a/Chart.yaml") || c.MatchesPath("charts/component-b/Chart.yaml") {
		t.Error("path matching wrong")
	}
}

func mustRelease(t *testing.T, s string) *Release {
	t.Helper()
	r, err := ParseRelease(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestComponentMatchesPath(t *testing.T) {
	tests := []struct {
		pattern, path string
		want          bool
	}{
		{"charts/component-a/**", "charts/component-a/Chart.yaml", true},
		{"charts/component-a/**", "charts/component-a/templates/deploy.yaml", true},
		{"charts/component-a/**", "charts/component-a", true},
		{"charts/component-a/**", "charts/component-ab/Chart.yaml", false},
		{"charts/*/Chart.yaml", "charts/component-a/Chart.yaml", true},
		{"charts/*/Chart.yaml", "charts/a/b/Chart.yaml", false},
		{"**/Chart.yaml", "Chart.yaml", true},
		{"**/Chart.yaml", "charts/a/Chart.yaml", true},
		{"**/Chart.yaml", "charts/a/Chart.yaml.bak", false},
		{"a/**/z", "a/z", true},
		{"a/**/z", "a/b/c/z", true},
		{"VERSION", "VERSION", true},
		{"VERSION", "sub/VERSION", false},
		{"v?.txt", "v1.txt", true},
		{"v?.txt", "v/.txt", false},
		{"a.b", "axb", false},
		{".github/workflows/**", ".github/workflows/ci.yml", true},
	}
	for _, tt := range tests {
		c := Component{Paths: []string{tt.pattern}}
		if got := c.MatchesPath(tt.path); got != tt.want {
			t.Errorf("pattern %q path %q = %v, want %v", tt.pattern, tt.path, got, tt.want)
		}
	}
}

func TestComponentMatchesBranch(t *testing.T) {
	c := Component{Branches: []string{"release"}}
	if !c.MatchesBranch("release") || c.MatchesBranch("master") {
		t.Error("only release should match")
	}
}

func TestReleaseComponentLookup(t *testing.T) {
	r := &Release{Components: []Component{{Name: "a"}, {Name: "b"}}}
	if r.Component("b") == nil || r.Component("nope") != nil {
		t.Error("lookup wrong")
	}
}

func TestConsent(t *testing.T) {
	a, b, c := mustRelease(t, releaseA), mustRelease(t, releaseB), mustRelease(t, releaseC)

	t.Run("a to b allowed with both branches", func(t *testing.T) {
		e := Consent("org/repo-a", a, "component-a", "org/repo-b", b)
		if !e.Allowed || e.TargetComponent != "component-a" || strings.Join(e.Branches, ",") != "master,release" {
			t.Fatalf("edge = %+v", e)
		}
	})
	t.Run("b to c allowed", func(t *testing.T) {
		e := Consent("org/repo-b", b, "component-a", "org/repo-c", c)
		if !e.Allowed || e.TargetComponent != "consumer" || strings.Join(e.Branches, ",") != "master" {
			t.Fatalf("edge = %+v", e)
		}
	})
	t.Run("mode defaults to block", func(t *testing.T) {
		if e := Consent("org/repo-a", a, "component-a", "org/repo-b", b); e.Mode != ModeBlock {
			t.Fatalf("mode = %q", e.Mode)
		}
	})
	t.Run("target asks for parallel", func(t *testing.T) {
		parallel := mustRelease(t, strings.Replace(releaseB,
			"component: component-a", "component: component-a\n        mode: parallel", 1))
		if e := Consent("org/repo-a", a, "component-a", "org/repo-b", parallel); !e.Allowed || e.Mode != ModeParallel {
			t.Fatalf("edge = %+v", e)
		}
	})
	t.Run("source does not list target", func(t *testing.T) {
		e := Consent("org/repo-a", a, "component-a", "org/repo-c", c)
		if e.Allowed || !strings.Contains(e.Reason, "does not list") {
			t.Fatalf("edge = %+v", e)
		}
	})
	t.Run("target does not adopt", func(t *testing.T) {
		// repo-b adopts nothing from repo-a in this variant.
		noAdopt := mustRelease(t, "---\ndrover: v1\ncomponents:\n  - name: component-a\n---\n")
		e := Consent("org/repo-a", a, "component-a", "org/repo-b", noAdopt)
		if e.Allowed || !strings.Contains(e.Reason, "does not adopt") {
			t.Fatalf("edge = %+v", e)
		}
	})
	t.Run("adopts wrong component", func(t *testing.T) {
		e := Consent("org/repo-a", a, "component-a", "org/repo-b",
			mustRelease(t, strings.Replace(releaseB, "component: component-a", "component: other", 1)))
		if e.Allowed {
			t.Fatalf("edge = %+v", e)
		}
	})
	t.Run("target has no release.md", func(t *testing.T) {
		if e := Consent("org/repo-a", a, "component-a", "org/repo-b", nil); e.Allowed {
			t.Fatalf("edge = %+v", e)
		}
	})
	t.Run("unknown source component", func(t *testing.T) {
		if e := Consent("org/repo-a", a, "nope", "org/repo-b", b); e.Allowed {
			t.Fatalf("edge = %+v", e)
		}
	})
}

func TestAdoptSequenceIsParsedValidatedAndCarriedOnTheEdge(t *testing.T) {
	const head = "---\ndrover: v1\ncomponents:\n  - name: c\n    adopts:\n      - upstream: org/repo-a\n        component: component-a\n"
	release, err := ParseRelease(strings.NewReader(head + "        sequence: [master, release]\n---\n"))
	if err != nil {
		t.Fatal(err)
	}
	source, err := ParseRelease(strings.NewReader("---\ndrover: v1\ncomponents:\n  - name: component-a\n    paths: [x/**]\n    trigger: merge\n    branches: [master]\n    targets:\n      - repo: org/repo-b\n        branches: [master, release]\n---\n"))
	if err != nil {
		t.Fatal(err)
	}
	edge := Consent("org/repo-a", source, "component-a", "org/repo-b", release)
	if !edge.Allowed || !reflect.DeepEqual(edge.Sequence, []string{"master", "release"}) {
		t.Errorf("edge = %+v", edge)
	}
	for name, sequence := range map[string]string{"empty entry": "[master, '']", "duplicate": "[master, master]"} {
		if _, err := ParseRelease(strings.NewReader(head + "        sequence: " + sequence + "\n---\n")); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
