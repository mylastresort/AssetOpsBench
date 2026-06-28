package main

import (
	"fmt"
	"os"
	"strings"

	"assetops/internal/agent"
	"assetops/internal/config"
	"assetops/internal/ollama"
	"assetops/internal/stack"
	"assetops/internal/tui"
)

const usage = `assetops — AssetOpsBench CLI & TUI

Usage:
  assetops tui                      Full TUI (default)
  assetops chat [QUERY]             Chat with agent (stdout streaming)
  assetops stack up|down|stop|ps    Stack lifecycle
  assetops models                   List installed Ollama models
  assetops pull MODEL               Pull an Ollama model
  assetops smoke                    Ping LiteLLM proxy
  assetops init                     Write default config to ~/.config/assetops/config.yaml

Flags:
  --config PATH    Config file (default: ~/.config/assetops/config.yaml)
  --agent  NAME    Agent runner (default: plan-execute)
  --model  ID      Model ID (default: from config)

Examples:
  assetops tui
  assetops chat 'What sensors are on Chiller 6?'
  assetops chat --agent claude-agent --model litellm_proxy/qwen3:8b 'List failure modes'
  assetops stack up
  assetops pull qwen3:8b
`

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		args = []string{"tui"}
	}

	cfgPath := ""
	agentName := ""
	modelID := ""
	var rest []string

	// minimal flag parse — no cobra dep needed
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--config":
			i++; cfgPath = args[i]
		case "--agent":
			i++; agentName = args[i]
		case "--model":
			i++; modelID = args[i]
		case "-h", "--help":
			fmt.Print(usage); os.Exit(0)
		default:
			rest = append(rest, args[i])
		}
	}

	cfg, err := config.Load(cfgPath)
	die(err)

	if agentName != "" { cfg.DefaultAgent = agentName }
	if modelID != "" { cfg.DefaultModel = modelID }

	if len(rest) == 0 {
		rest = []string{"tui"}
	}

	switch rest[0] {
	case "tui":
		die(tui.Run(cfg))

	case "chat":
		query := strings.Join(rest[1:], " ")
		if query == "" {
			fmt.Print("Query: ")
			fmt.Scanln(&query)
		}
		runChat(cfg, query)

	case "stack":
		if len(rest) < 2 {
			fmt.Fprintln(os.Stderr, "usage: assetops stack up|down|stop|pause|unpause|ps")
			os.Exit(1)
		}
		runStack(rest[1])

	case "models":
		runModels(cfg)

	case "pull":
		if len(rest) < 2 {
			fmt.Fprintln(os.Stderr, "usage: assetops pull MODEL")
			os.Exit(1)
		}
		runPull(cfg, rest[1])

	case "smoke":
		out, err := stack.Smoke()
		die(err)
		fmt.Println(out)

	case "init":
		p := config.Path()
		die(config.WriteDefault(p))
		fmt.Println("wrote", p)

	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", rest[0])
		fmt.Print(usage)
		os.Exit(1)
	}
}

func runChat(cfg config.Config, query string) {
	ch := make(chan agent.StreamLine, 64)
	go agent.Run(cfg, cfg.DefaultAgent, cfg.DefaultModel, query, []string{"--show-plan", "--show-trajectory"}, ch)
	for l := range ch {
		if l.Done {
			break
		}
		if l.IsError {
			fmt.Fprintln(os.Stderr, l.Text)
		} else {
			fmt.Println(l.Text)
		}
	}
}

func runStack(op string) {
	var err error
	switch op {
	case "up":     err = stack.Up()
	case "down":   err = stack.Down()
	case "stop":   err = stack.Stop()
	case "pause":  err = stack.Pause()
	case "unpause":err = stack.Unpause()
	case "ps":
		s, e := stack.PS()
		die(e)
		if len(s.Services) == 0 {
			fmt.Println("no services running")
			return
		}
		fmt.Printf("%-30s %-10s %-10s %s\n", "NAME", "STATE", "HEALTH", "PORTS")
		for _, svc := range s.Services {
			fmt.Printf("%-30s %-10s %-10s %s\n", svc.Name, svc.State, svc.Health, svc.Ports)
		}
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown stack op: %s\n", op)
		os.Exit(1)
	}
	die(err)
	fmt.Println("ok")
}

func runModels(cfg config.Config) {
	c := ollama.New(cfg.OllamaBase)
	models, err := c.List()
	die(err)
	if len(models) == 0 {
		fmt.Println("no models installed")
		return
	}
	fmt.Printf("%-35s %-10s %s\n", "NAME", "SIZE", "QUANTIZATION")
	for _, m := range models {
		fmt.Printf("%-35s %-10s %s\n", m.Name, ollama.FormatSize(m.Size), m.Details.QuantizationLevel)
	}
}

func runPull(cfg config.Config, model string) {
	c := ollama.New(cfg.OllamaBase)
	fmt.Printf("pulling %s...\n", model)
	err := c.Pull(model, func(p ollama.PullProgress) {
		if p.Total > 0 {
			pct := p.Completed * 100 / p.Total
			fmt.Printf("\r%s  %d%%   ", p.Status, pct)
		} else {
			fmt.Printf("\r%s   ", p.Status)
		}
	})
	fmt.Println()
	die(err)
	fmt.Println("done")
}

func die(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
