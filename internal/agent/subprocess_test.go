package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A shell script stands in for the agent CLI: it records its stdin and
// environment, then "fixes" a file, so the runner is tested with no model.
func fakeAgent(t *testing.T) (command, recordDir string) {
	t.Helper()
	recordDir = t.TempDir()
	command = filepath.Join(recordDir, "fake-agent")
	script := "#!/bin/sh\ncat > \"" + recordDir + "/prompt\"\nenv > \"" + recordDir + "/env\"\necho fixed > fixed.txt\necho 'Fixed the file.'\n"
	if err := os.WriteFile(command, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return command, recordDir
}

func TestSubprocessRunnerEditsAndKeepsTokensAway(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "secret-token")
	t.Setenv("GH_TOKEN", "secret-token")
	t.Setenv("ANTHROPIC_API_KEY", "model-key")
	command, recordDir := fakeAgent(t)
	workDir := t.TempDir()

	result, err := SubprocessRunner{Command: command, NoSandbox: true}.Run(context.Background(), Task{
		Kind: Adopt, WorkDir: workDir, UpstreamPath: "/tmp/upstream", Component: "component-a", TargetBranch: "master",
		Instructions: "Copy the chart.", Feedback: "gate failed: bad yaml",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Summary != "Fixed the file." {
		t.Errorf("summary = %q", result.Summary)
	}
	if _, err := os.Stat(filepath.Join(workDir, "fixed.txt")); err != nil {
		t.Errorf("the agent did not run in the work directory: %v", err)
	}

	prompt, _ := os.ReadFile(filepath.Join(recordDir, "prompt"))
	for _, want := range []string{"Copy the chart.", "gate failed: bad yaml", "untrusted", "component-a"} {
		if !strings.Contains(string(prompt), want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	environment, _ := os.ReadFile(filepath.Join(recordDir, "env"))
	if strings.Contains(string(environment), "secret-token") {
		t.Error("the agent environment contains a GitHub token")
	}
	if !strings.Contains(string(environment), "ANTHROPIC_API_KEY=model-key") || !strings.Contains(string(environment), "DROVER_COMPONENT=component-a") {
		t.Error("the agent environment lacks the model key or the DROVER_* context")
	}
}

func TestSubprocessRunnerReportsAFailingAgent(t *testing.T) {
	command := filepath.Join(t.TempDir(), "broken")
	if err := os.WriteFile(command, []byte("#!/bin/sh\necho out of credits >&2\nexit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := SubprocessRunner{Command: command, NoSandbox: true}.Run(context.Background(), Task{WorkDir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "out of credits") {
		t.Fatalf("err = %v, want the agent's message", err)
	}
}

func TestSandboxHidesTheRestOfTheMachine(t *testing.T) {
	if output, err := exec.Command("bwrap", "--ro-bind", "/", "/", "true").CombinedOutput(); err != nil {
		t.Skipf("bubblewrap is not usable here: %v: %s", err, output)
	}
	home, _ := os.UserHomeDir()
	secret := filepath.Join(home, ".drover-sandbox-test-secret")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Skip("cannot write to the home directory")
	}
	defer os.Remove(secret)

	scriptDir, workDir, upstream := t.TempDir(), t.TempDir(), t.TempDir()
	sibling := filepath.Join(t.TempDir(), "other-project.txt")
	if err := os.WriteFile(sibling, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	command := filepath.Join(scriptDir, "probe")
	script := "#!/bin/sh\n" +
		"[ -e \"" + secret + "\" ] && echo home-visible\n" +
		"echo x > edit.txt && echo workdir-writable\n" +
		"echo x > \"" + upstream + "/edit.txt\" 2>/dev/null && echo upstream-writable\n" +
		"echo x > /usr/edit.txt 2>/dev/null && echo usr-writable\n" +
		"[ -e \"" + sibling + "\" ] && echo sibling-visible\n" +
		"git --version >/dev/null && echo git-works\n"
	if err := os.WriteFile(command, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	result, err := SubprocessRunner{Command: command}.Run(context.Background(),
		Task{WorkDir: workDir, UpstreamPath: upstream})
	if err != nil {
		t.Fatal(err)
	}
	for _, mustHave := range []string{"workdir-writable", "git-works"} {
		if !strings.Contains(result.Summary, mustHave) {
			t.Errorf("the sandbox broke %q: %s", mustHave, result.Summary)
		}
	}
	for _, mustNotHave := range []string{"home-visible", "upstream-writable", "usr-writable", "sibling-visible"} {
		if strings.Contains(result.Summary, mustNotHave) {
			t.Errorf("the sandbox allowed %q: %s", mustNotHave, result.Summary)
		}
	}
}

// TestLiveClaude runs the real agent CLI in the sandbox on a trivial task. It
// costs a few cents, so it only runs with DROVER_LIVE_AGENT=1.
func TestLiveClaude(t *testing.T) {
	if os.Getenv("DROVER_LIVE_AGENT") != "1" {
		t.Skip("set DROVER_LIVE_AGENT=1 to run the real agent")
	}
	workDir, upstream := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(upstream, "values.yaml"), []byte("replicaCount: 7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "values.yaml"), []byte("replicas: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := SubprocessRunner{MaxBudgetUSD: 0.5}.Run(context.Background(), Task{
		Kind: Adopt, WorkDir: workDir, UpstreamPath: upstream, Component: "component-a", TargetBranch: "master",
		Instructions: "Copy values.yaml from the upstream checkout over the one in the working directory.",
	})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(workDir, "values.yaml"))
	if string(got) != "replicaCount: 7\n" {
		t.Errorf("values.yaml = %q; summary: %s", got, result.Summary)
	}
	t.Logf("summary: %s", result.Summary)
}

func TestEnvironmentIncludesAllowedClaudeSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AWS_REGION", "from-the-shell")
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	settings := `{"env": {"CLAUDE_CODE_USE_BEDROCK": "1", "AWS_PROFILE": "bedrock", "AWS_REGION": "from-settings", "GITHUB_TOKEN": "leak", "CLAUDE_CODE_DISABLE_CRON": "1"}}`
	if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	environment := strings.Join(agentEnvironment(os.Environ(), Task{}), "\n")
	for _, want := range []string{"CLAUDE_CODE_USE_BEDROCK=1", "AWS_PROFILE=bedrock", "AWS_REGION=from-the-shell"} {
		if !strings.Contains(environment, want) {
			t.Errorf("environment lacks %q", want)
		}
	}
	for _, unwanted := range []string{"GITHUB_TOKEN", "from-settings", "DISABLE_CRON"} {
		if strings.Contains(environment, unwanted) {
			t.Errorf("environment has %q", unwanted)
		}
	}
}

func TestPromptExplainsARepairRun(t *testing.T) {
	adopt, heal := Prompt(Task{Kind: Adopt, Instructions: "x"}), Prompt(Task{Kind: Heal, Instructions: "x"})
	if strings.Contains(adopt, "REPAIR run") || !strings.Contains(heal, "REPAIR run") || !strings.Contains(heal, "kept") {
		t.Errorf("adopt:\n%s\nheal:\n%s", adopt, heal)
	}
}
