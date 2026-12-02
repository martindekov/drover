package fake

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/martindekov/drover/internal/gh"
	"github.com/martindekov/drover/internal/marker"
	"gopkg.in/yaml.v3"
)

// FixtureFile is the optional file in a fixture directory that adds GitHub
// activity (merged PRs, Drover PRs) on top of the mock repositories' contracts.
const FixtureFile = "fixture.yaml"

// scenarioFile is the YAML shape of a fixture or scenario file.
type scenarioFile struct {
	Owner  string `yaml:"owner"` // default "org"
	Branch string `yaml:"default-branch"`
	// Files overrides or adds a file in a repository's default branch, for
	// example to change a contract for one scenario.
	Files []struct {
		Repo    string `yaml:"repo"`
		Path    string `yaml:"path"`
		Content string `yaml:"content"`
	} `yaml:"files"`
	Merged []struct {
		Repo     string    `yaml:"repo"`
		Branch   string    `yaml:"branch"`
		Number   int       `yaml:"number"`
		SHA      string    `yaml:"sha"`
		Title    string    `yaml:"title"`
		MergedAt time.Time `yaml:"merged-at"`
		Files    []string  `yaml:"files"`
	} `yaml:"merged"`
	PRs []struct {
		Repo   string         `yaml:"repo"`
		Number int            `yaml:"number"`
		State  string         `yaml:"state"` // open (default) or closed
		Merged bool           `yaml:"merged"`
		Labels []string       `yaml:"labels"`
		Marker *marker.Marker `yaml:"marker"` // encoded into the body
		Body   string         `yaml:"body"`   // used as is when marker is unset

		Behind      bool `yaml:"behind"`
		Conflicted  bool `yaml:"conflicted"`
		HumanEdited bool `yaml:"human-edited"`
	} `yaml:"prs"`
}

// LoadFixture builds a Fake from a directory of mock repositories: every
// subdirectory with a .github/drover/ becomes an enrolled repository
// "<owner>/<dir>", and an optional scenario file (default <dir>/fixture.yaml)
// adds merged PRs and Drover PRs. Marker chain IDs may be left empty in the
// file; they are derived from origin and component.
func LoadFixture(dir, scenarioPath string) (*Client, error) {
	if scenarioPath == "" {
		scenarioPath = filepath.Join(dir, FixtureFile)
	}
	scenario, err := readScenario(scenarioPath)
	if err != nil {
		return nil, err
	}

	fake := NewClient()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, entry.Name(), ".github")); err != nil {
			continue
		}
		repo := scenario.Owner + "/" + entry.Name()
		fake.AddRepo(repo, scenario.Branch, "drover")
		if err := fake.LoadDrover(repo, scenario.Branch, filepath.Join(dir, entry.Name())); err != nil {
			return nil, err
		}
	}

	for _, file := range scenario.Files {
		fake.Files[FileKey(file.Repo, scenario.Branch, file.Path)] = []byte(file.Content)
	}
	for _, merged := range scenario.Merged {
		key := merged.Repo + "@" + merged.Branch
		fake.Merged[key] = append(fake.Merged[key], gh.MergedPR{
			Number: merged.Number, Title: merged.Title, Branch: merged.Branch,
			MergeSHA: merged.SHA, MergedAt: merged.MergedAt, Files: merged.Files,
		})
	}
	// ListMergedPRs promises newest first.
	for _, prs := range fake.Merged {
		slices.SortStableFunc(prs, func(first, second gh.MergedPR) int { return second.MergedAt.Compare(first.MergedAt) })
	}

	for _, entry := range scenario.PRs {
		pr := gh.PR{
			Repo: entry.Repo, Number: entry.Number, State: entry.State, Merged: entry.Merged,
			Labels: entry.Labels, Body: entry.Body, Behind: entry.Behind, Conflicted: entry.Conflicted, HumanEdited: entry.HumanEdited,
		}
		if pr.State == "" {
			pr.State = "open"
		}
		if pr.Merged {
			pr.State = "closed"
		}
		if entry.Marker != nil {
			droverMarker := *entry.Marker
			if droverMarker.V == 0 {
				droverMarker.V = marker.Version
			}
			if droverMarker.Chain == "" {
				originRepo, originSHA := droverMarker.OriginRepoSHA()
				droverMarker.Chain = marker.ChainID(originRepo, droverMarker.Component, originSHA)
			}
			pr.Body = "Drover bump.\n\n" + droverMarker.Encode()
			_, pr.Base = droverMarker.HopRepoBranch()
			pr.Head = marker.BranchName(droverMarker.Chain, pr.Base)
		}
		fake.PRs = append(fake.PRs, pr)
	}
	return fake, nil
}

// readScenario parses a scenario file with defaults applied. A missing file is
// an empty scenario: just the mock repositories.
func readScenario(path string) (scenarioFile, error) {
	var scenario scenarioFile
	content, err := os.ReadFile(path)
	switch {
	case err == nil:
		decoder := yaml.NewDecoder(bytes.NewReader(content))
		decoder.KnownFields(true)
		if err := decoder.Decode(&scenario); err != nil {
			return scenario, fmt.Errorf("%s: %w", path, err)
		}
	case !os.IsNotExist(err):
		return scenario, err
	}
	if scenario.Owner == "" {
		scenario.Owner = "org"
	}
	if scenario.Branch == "" {
		scenario.Branch = "master"
	}
	return scenario, nil
}
