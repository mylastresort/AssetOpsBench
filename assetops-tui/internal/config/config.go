package config

import (
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

type Config struct {
	DefaultModel  string            `yaml:"default_model"`
	DefaultAgent  string            `yaml:"default_agent"`
	LiteLLMBase   string            `yaml:"litellm_base_url"`
	LiteLLMKey    string            `yaml:"litellm_api_key"`
	OllamaBase    string            `yaml:"ollama_base_url"`
	CouchDBURL    string            `yaml:"couchdb_url"`
	AgentFlags    []string          `yaml:"agent_flags"`
	Models        []string          `yaml:"models"` // pinned models to show
	Env           map[string]string `yaml:"env"`
}

func Defaults() Config {
	return Config{
		DefaultModel: "litellm_proxy/qwen2.5:7b",
		DefaultAgent: "plan-execute",
		LiteLLMBase:  "http://localhost:4000",
		LiteLLMKey:   "sk-local",
		OllamaBase:   "http://localhost:11434",
		CouchDBURL:   "http://localhost:5984",
		AgentFlags:   []string{"--show-trajectory"},
	}
}

func Dir() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "assetops")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "assetops")
}

func CacheDir() string {
	if xdg := os.Getenv("XDG_CACHE_HOME"); xdg != "" {
		return filepath.Join(xdg, "assetops")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "assetops")
}

func Path() string { return filepath.Join(Dir(), "config.yaml") }

func Load(path string) (Config, error) {
	cfg := Defaults()
	if path == "" {
		path = Path()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil // use defaults silently
		}
		return cfg, err
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	// env overrides
	if v := os.Getenv("LITELLM_BASE_URL"); v != "" {
		cfg.LiteLLMBase = v
	}
	if v := os.Getenv("LITELLM_API_KEY"); v != "" {
		cfg.LiteLLMKey = v
	}
	if v := os.Getenv("OLLAMA_HOST"); v != "" {
		cfg.OllamaBase = v
	}
	return cfg, nil
}

func WriteDefault(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	cfg := Defaults()
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	header := "# AssetOpsBench config — see `assetops help` for all keys\n"
	return os.WriteFile(path, append([]byte(header), data...), 0o644)
}
