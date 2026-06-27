package stack

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

type Status struct {
	Services []ServiceStatus
	Raw      string
}

type ServiceStatus struct {
	Name   string
	State  string
	Health string
	Ports  string
}

func run(args ...string) (string, error) {
	cmd := exec.Command("docker", args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s: %s", err, errb.String())
	}
	return out.String(), nil
}

func Up() error   { _, err := run("compose", "up", "-d"); return err }
func Down() error { _, err := run("compose", "down"); return err }
func Stop() error { _, err := run("compose", "stop"); return err }
func Pause() error { _, err := run("compose", "pause"); return err }
func Unpause() error { _, err := run("compose", "unpause"); return err }

func PS() (Status, error) {
	out, err := run("compose", "ps", "--format", "table {{.Name}}\t{{.State}}\t{{.Health}}\t{{.Ports}}")
	if err != nil {
		return Status{}, err
	}
	s := Status{Raw: out}
	for i, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if i == 0 { // header
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 2 {
			continue
		}
		svc := ServiceStatus{Name: parts[0]}
		if len(parts) > 1 { svc.State = parts[1] }
		if len(parts) > 2 { svc.Health = parts[2] }
		if len(parts) > 3 { svc.Ports = parts[3] }
		s.Services = append(s.Services, svc)
	}
	return s, nil
}

func PullModel(model string) error {
	_, err := run("compose", "exec", "-T", "ollama", "ollama", "pull", model)
	return err
}

func Smoke() (string, error) {
	cmd := exec.Command("curl", "-sf", "http://localhost:4000/health/liveliness")
	out, err := cmd.Output()
	return string(out), err
}

func StateColor(state string) string {
	switch strings.ToLower(state) {
	case "running":
		return "running"
	case "exited", "dead":
		return "exited"
	case "paused":
		return "paused"
	default:
		return "unknown"
	}
}
