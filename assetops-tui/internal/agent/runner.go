package agent

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"assetops/internal/config"
)

type RunResult struct {
	Plan       string
	Trajectory string
	Answer     string
	Err        string
	Duration   time.Duration
}

type StreamLine struct {
	Text    string
	IsError bool
	Done    bool
	Result  *RunResult
}

// Agents maps display name → uv entry point
var Agents = []string{
	"plan-execute",
	"claude-agent",
	"openai-agent",
	"deep-agent",
	"stirrup-agent",
	"opencode-agent",
	"direct-llm-agent",
}

// Run executes the agent and streams lines to ch. Sends Done sentinel when finished.
func Run(cfg config.Config, agent, modelID, query string, extraFlags []string, ch chan<- StreamLine) {
	args := buildArgs(cfg, agent, modelID, query, extraFlags)
	cmd := exec.Command("uv", args...)
	cmd.Dir = findProjectRoot()
	cmd.Env = buildEnv(cfg)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		ch <- StreamLine{IsError: true, Text: "pipe error: " + err.Error(), Done: true}
		return
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		ch <- StreamLine{IsError: true, Text: "pipe error: " + err.Error(), Done: true}
		return
	}

	if err := cmd.Start(); err != nil {
		ch <- StreamLine{IsError: true, Text: "start error: " + err.Error(), Done: true}
		return
	}

	start := time.Now()

	// stream both pipes
	done := make(chan struct{}, 2)
	stream := func(r io.Reader, isErr bool) {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			ch <- StreamLine{Text: sc.Text(), IsError: isErr}
		}
		done <- struct{}{}
	}
	go stream(stdout, false)
	go stream(stderr, true)

	<-done
	<-done
	cmd.Wait()

	ch <- StreamLine{
		Done: true,
		Result: &RunResult{
			Duration: time.Since(start),
		},
	}
}

// RunCapture runs the agent and returns a structured result by parsing sections.
func RunCapture(cfg config.Config, agent, modelID, query string, extraFlags []string) RunResult {
	ch := make(chan StreamLine, 256)
	go Run(cfg, agent, modelID, query, extraFlags, ch)

	var lines []string
	for l := range ch {
		if l.Done {
			break
		}
		lines = append(lines, l.Text)
	}

	return parseOutput(strings.Join(lines, "\n"))
}

func buildArgs(cfg config.Config, agent, modelID, query string, extra []string) []string {
	args := []string{"run", agent}
	args = append(args, "--model-id", modelID)
	args = append(args, "--show-plan", "--show-trajectory")
	args = append(args, extra...)
	args = append(args, query)
	return args
}

func buildEnv(cfg config.Config) []string {
	env := os.Environ()
	set := func(k, v string) {
		env = append(env, fmt.Sprintf("%s=%s", k, v))
	}
	set("LITELLM_BASE_URL", cfg.LiteLLMBase)
	set("LITELLM_API_KEY", cfg.LiteLLMKey)
	set("COUCHDB_URL", cfg.CouchDBURL)
	for k, v := range cfg.Env {
		set(k, v)
	}
	return env
}

func findProjectRoot() string {
	// walk up from cwd looking for pyproject.toml or Makefile
	cwd, _ := os.Getwd()
	dir := cwd
	for {
		if fileExists(filepath.Join(dir, "pyproject.toml")) || fileExists(filepath.Join(dir, "Makefile")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return cwd
		}
		dir = parent
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// parseOutput splits stdout into Plan / Trajectory / Answer sections.
func parseOutput(raw string) RunResult {
	var r RunResult
	var cur *string
	for _, line := range strings.Split(raw, "\n") {
		switch {
		case strings.Contains(line, "Plan") && strings.Contains(line, "────"):
			cur = &r.Plan
		case strings.Contains(line, "Trajectory") && strings.Contains(line, "────"):
			cur = &r.Trajectory
		case strings.Contains(line, "Answer") && strings.Contains(line, "────"):
			cur = &r.Answer
		case cur != nil:
			*cur += line + "\n"
		}
	}
	return r
}
