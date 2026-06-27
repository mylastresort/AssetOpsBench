package ollama

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	Base string
	HTTP *http.Client
}

func New(base string) *Client {
	return &Client{
		Base: strings.TrimRight(base, "/"),
		HTTP: &http.Client{Timeout: 10 * time.Second},
	}
}

// ── Model types ───────────────────────────────────────────────────────────────

type ModelInfo struct {
	Name       string    `json:"name"`
	ModifiedAt time.Time `json:"modified_at"`
	Size       int64     `json:"size"`
	Digest     string    `json:"digest"`
	Details    struct {
		Family            string   `json:"family"`
		ParameterSize     string   `json:"parameter_size"`
		QuantizationLevel string   `json:"quantization_level"`
		Format            string   `json:"format"`
		Families          []string `json:"families"`
	} `json:"details"`
}

type PullProgress struct {
	Status    string `json:"status"`
	Digest    string `json:"digest"`
	Total     int64  `json:"total"`
	Completed int64  `json:"completed"`
	Error     string `json:"error"`
}

// ── Registry search (Ollama library tags endpoint) ───────────────────────────

type RegistryModel struct {
	Name        string
	Description string
	Tags        []string
}

// Well-known models good for agentic/tool-calling tasks, curated like Mason
var KnownModels = []RegistryModel{
	{Name: "qwen2.5:7b", Description: "Best tool-calling at 8 GB VRAM — AssetOpsBench top pick", Tags: []string{"tool-use", "agent"}},
	{Name: "qwen3:8b", Description: "Qwen3 with thinking mode toggle (/think, /no_think)", Tags: []string{"tool-use", "reasoning"}},
	{Name: "qwen2.5:14b", Description: "Stronger planning, needs ~8 GB VRAM Q4", Tags: []string{"tool-use"}},
	{Name: "granite3.3:8b", Description: "IBM model — same org as AssetOpsBench", Tags: []string{"enterprise", "tool-use"}},
	{Name: "granite3.1-dense:8b", Description: "IBM Granite 3.1 — benchmarked in AssetOpsBench paper", Tags: []string{"enterprise"}},
	{Name: "granite4.0-dense:8b", Description: "IBM Granite 4.0 — hybrid Mamba-2/transformer, 70% less memory", Tags: []string{"enterprise"}},
	{Name: "llama3.1:8b", Description: "Meta Llama 3.1 — solid baseline", Tags: []string{"general"}},
	{Name: "llama3.1:70b", Description: "Meta Llama 3.1 70B — needs ~40 GB VRAM", Tags: []string{"large"}},
	{Name: "llama4:scout", Description: "10M context MoE — needs ~55 GB VRAM Q4", Tags: []string{"large", "multimodal"}},
	{Name: "mistral:7b", Description: "Fast general-purpose, 40-60 tok/s at 8 GB", Tags: []string{"general"}},
	{Name: "mistral-small3.1", Description: "Near-70B quality at 14 GB — function calling", Tags: []string{"tool-use"}},
	{Name: "phi4-mini", Description: "Microsoft Phi-4 Mini 3.8B — compact, tool capable", Tags: []string{"compact"}},
	{Name: "phi4:14b", Description: "Microsoft Phi-4 — strong structured reasoning", Tags: []string{"reasoning"}},
	{Name: "deepseek-r1:7b", Description: "Chain-of-thought reasoning model", Tags: []string{"reasoning"}},
	{Name: "gemma4:e4b", Description: "Google Gemma 4 — vision + tool calling, 6 GB", Tags: []string{"multimodal", "tool-use"}},
	{Name: "nomic-embed-text", Description: "Embedding model for RAG pipelines", Tags: []string{"embedding"}},
}

// ── API calls ─────────────────────────────────────────────────────────────────

func (c *Client) List() ([]ModelInfo, error) {
	resp, err := c.HTTP.Get(c.Base + "/api/tags")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Models []ModelInfo `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Models, nil
}

func (c *Client) Delete(name string) error {
	body, _ := json.Marshal(map[string]string{"name": name})
	req, _ := http.NewRequest(http.MethodDelete, c.Base+"/api/delete", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("delete failed: %s", b)
	}
	return nil
}

// Pull streams progress via callback; returns when done or on error.
func (c *Client) Pull(name string, progress func(PullProgress)) error {
	body, _ := json.Marshal(map[string]interface{}{"name": name, "stream": true})
	req, _ := http.NewRequest(http.MethodPost, c.Base+"/api/pull", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{} // no timeout for pulls
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		var p PullProgress
		if err := json.Unmarshal(scanner.Bytes(), &p); err != nil {
			continue
		}
		if p.Error != "" {
			return fmt.Errorf("pull error: %s", p.Error)
		}
		progress(p)
		if p.Status == "success" {
			return nil
		}
	}
	return scanner.Err()
}

func (c *Client) Ping() bool {
	resp, err := c.HTTP.Get(c.Base + "/api/tags")
	return err == nil && resp.StatusCode == 200
}

func FormatSize(bytes int64) string {
	const gb = 1 << 30
	const mb = 1 << 20
	switch {
	case bytes >= gb:
		return fmt.Sprintf("%.1f GB", float64(bytes)/float64(gb))
	case bytes >= mb:
		return fmt.Sprintf("%.0f MB", float64(bytes)/float64(mb))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}
