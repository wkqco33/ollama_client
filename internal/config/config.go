package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ollama_client/internal/apperrors"
)

const defaultTimeoutSeconds = 120
const defaultMaxSteps = 6
const defaultContextCharBudget = 12000
const defaultToolMaxOutputBytes = 12000

type MCPServerConfig struct {
	Command   string            `json:"command,omitempty"`
	Args      []string          `json:"args,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	Priority  int               `json:"priority,omitempty"`
	URL       string            `json:"url,omitempty"`
	Transport string            `json:"transport,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
}

type Config struct {
	Host                  string                     `json:"host"`
	Model                 string                     `json:"model"`
	ModelProfile          string                     `json:"model_profile,omitempty"`
	Debug                 bool                       `json:"debug"`
	RequestTimeoutSeconds int                        `json:"request_timeout_seconds"`
	MaxSteps              int                        `json:"max_steps"`
	ContextCharBudget     int                        `json:"context_char_budget"`
	ToolMaxOutputBytes    int                        `json:"tool_max_output_bytes"`
	ShellEnabled          bool                       `json:"shell_enabled"`
	ShellPolicy           string                     `json:"shell_policy,omitempty"`
	HTTPPolicy            string                     `json:"http_policy,omitempty"`
	MCPPolicy             string                     `json:"mcp_policy,omitempty"`
	AllowedTools          []string                   `json:"allowed_tools,omitempty"`
	BlockedShellPatterns  []string                   `json:"blocked_shell_patterns,omitempty"`
	WorkDirSandbox        bool                       `json:"work_dir_sandbox,omitempty"`
	AllowedHTTPDomains    []string                   `json:"allowed_http_domains,omitempty"`
	ToolAliases           map[string]string          `json:"tool_aliases,omitempty"`
	RAGIndexPath          string                     `json:"rag_index_path,omitempty"`
	SessionDir            string                     `json:"session_dir,omitempty"`
	PromptTemplateDir     string                     `json:"prompt_template_dir,omitempty"`
	PromptProfile         string                     `json:"prompt_profile,omitempty"`
	MCPServers            map[string]MCPServerConfig `json:"mcp_servers,omitempty"`
	Think                 *bool                      `json:"think,omitempty"`
	ModelOptions          map[string]any             `json:"model_options,omitempty"`
	MaxToolsInPrompt      int                        `json:"max_tools_in_prompt,omitempty"`
	MemoryRecentLimit     int                        `json:"memory_recent_limit,omitempty"`
	DisableRAG            bool                       `json:"disable_rag,omitempty"`
	JSONSchemaEnabled     bool                       `json:"json_schema_enabled,omitempty"`
	Presets               map[string]string          `json:"presets,omitempty"`
	RAGEmbeddingModel     string                     `json:"rag_embedding_model,omitempty"`
	Path                  string                     `json:"-"`
}

func Default() Config {
	return Config{
		Host:                  "http://127.0.0.1:11434",
		Model:                 "",
		ModelProfile:          "auto",
		Debug:                 false,
		RequestTimeoutSeconds: defaultTimeoutSeconds,
		MaxSteps:              defaultMaxSteps,
		ContextCharBudget:     defaultContextCharBudget,
		ToolMaxOutputBytes:    defaultToolMaxOutputBytes,
		ShellEnabled:          true,
		ShellPolicy:           "allow",
		HTTPPolicy:            "allow",
		MCPPolicy:             "allow",
		AllowedTools:          []string{},
		BlockedShellPatterns:  []string{"rm -rf /", "mkfs", "dd if="},
		WorkDirSandbox:        true,
		AllowedHTTPDomains:    []string{},
		ToolAliases:           map[string]string{},
		ModelOptions:          map[string]any{},
		SessionDir:            "",
		PromptTemplateDir:     "",
		PromptProfile:         "default",
		MCPServers:            map[string]MCPServerConfig{},
		JSONSchemaEnabled:     false,
		Presets:               map[string]string{},
		RAGEmbeddingModel:     "nomic-embed-text",
	}
}

func Load(path string) (Config, error) {
	return LoadWithEnv(path, os.LookupEnv)
}

// LoadWithEnv는 환경변수 조회 함수를 주입할 수 있는 Load다(테스트 격리용).
func LoadWithEnv(path string, lookupEnv func(string) (string, bool)) (Config, error) {
	resolvedPath, err := ResolvePathWithEnv(path, lookupEnv)
	if err != nil {
		return Config{}, err
	}

	cfg := Default()
	cfg.Path = resolvedPath

	data, err := os.ReadFile(resolvedPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return applyResolvedDefaults(cfg, resolvedPath), nil
		}
		return Config{}, apperrors.New(apperrors.KindConfig, "config.Load", "설정 파일을 읽지 못했습니다", err)
	}

	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, apperrors.New(apperrors.KindConfig, "config.Load", "설정 파일 JSON 형식이 올바르지 않습니다", err)
	}

	cfg = expandUserPaths(cfg, lookupEnv)
	return applyResolvedDefaults(cfg, resolvedPath), nil
}

// ResolvePath는 설정 파일 경로를 결정한다.
// 우선순위는 인자 → OLLAC_CONFIG 환경변수 → 사용자 설정 디렉터리(XDG_CONFIG_HOME 등)다.
func ResolvePath(path string) (string, error) {
	return ResolvePathWithEnv(path, os.LookupEnv)
}

// ResolvePathWithEnv는 환경변수 조회 함수를 주입할 수 있는 ResolvePath다.
func ResolvePathWithEnv(path string, lookupEnv func(string) (string, bool)) (string, error) {
	if path != "" {
		return ExpandHome(path, lookupEnv), nil
	}

	if env, ok := lookupEnv("OLLAC_CONFIG"); ok && strings.TrimSpace(env) != "" {
		return ExpandHome(strings.TrimSpace(env), lookupEnv), nil
	}

	baseDir, err := os.UserConfigDir()
	if err != nil {
		return "", apperrors.New(apperrors.KindConfig, "config.ResolvePath", "사용자 설정 디렉터리를 찾지 못했습니다", err)
	}

	return filepath.Join(baseDir, "ollama-client", "config.json"), nil
}

// ExpandHome은 경로 첫머리의 ~를 홈 디렉터리로 확장한다.
func ExpandHome(path string, lookupEnv func(string) (string, bool)) string {
	if path != "~" && !strings.HasPrefix(path, "~/") {
		return path
	}

	home, ok := lookupEnv("HOME")
	if !ok || home == "" {
		return path
	}
	if path == "~" {
		return home
	}
	return filepath.Join(home, path[2:])
}

// expandUserPaths는 설정 파일에 직접 적힌 ~ 경로를 확장한다.
func expandUserPaths(cfg Config, lookupEnv func(string) (string, bool)) Config {
	cfg.RAGIndexPath = ExpandHome(cfg.RAGIndexPath, lookupEnv)
	cfg.SessionDir = ExpandHome(cfg.SessionDir, lookupEnv)
	cfg.PromptTemplateDir = ExpandHome(cfg.PromptTemplateDir, lookupEnv)
	return cfg
}

func DefaultRAGIndexPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "rag-index.json")
}

func DefaultMCPCachePath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "mcp-tools-cache.json")
}

func DefaultSessionDir(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "sessions")
}

func DefaultPromptTemplateDir(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "prompts")
}

func DefaultAgentMDPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "AGENT.md")
}

func NormalizePolicy(policy string) string {
	switch policy {
	case "allow", "confirm", "deny":
		return policy
	case "":
		return "allow"
	default:
		return "deny"
	}
}

func applyResolvedDefaults(cfg Config, resolvedPath string) Config {
	cfg.Path = resolvedPath
	if cfg.Host == "" {
		cfg.Host = Default().Host
	}
	if cfg.RequestTimeoutSeconds <= 0 {
		cfg.RequestTimeoutSeconds = defaultTimeoutSeconds
	}
	if cfg.MaxSteps <= 0 {
		cfg.MaxSteps = defaultMaxSteps
	}
	if cfg.ContextCharBudget <= 0 {
		cfg.ContextCharBudget = defaultContextCharBudget
	}
	if cfg.ToolMaxOutputBytes <= 0 {
		cfg.ToolMaxOutputBytes = defaultToolMaxOutputBytes
	}
	if cfg.MCPServers == nil {
		cfg.MCPServers = map[string]MCPServerConfig{}
	}
	if cfg.Presets == nil {
		cfg.Presets = map[string]string{}
	}
	if cfg.RAGIndexPath == "" {
		cfg.RAGIndexPath = DefaultRAGIndexPath(resolvedPath)
	}
	if cfg.SessionDir == "" {
		cfg.SessionDir = DefaultSessionDir(resolvedPath)
	}
	if cfg.PromptProfile == "" {
		cfg.PromptProfile = "default"
	}
	if cfg.PromptTemplateDir == "" {
		cfg.PromptTemplateDir = DefaultPromptTemplateDir(resolvedPath)
	}
	if cfg.ModelProfile == "" {
		cfg.ModelProfile = "auto"
	}
	if cfg.RAGEmbeddingModel == "" {
		cfg.RAGEmbeddingModel = "nomic-embed-text"
	}
	cfg.ShellPolicy = NormalizePolicy(cfg.ShellPolicy)
	cfg.HTTPPolicy = NormalizePolicy(cfg.HTTPPolicy)
	cfg.MCPPolicy = NormalizePolicy(cfg.MCPPolicy)
	return cfg
}

func (c Config) Save(force bool) error {
	if c.Path == "" {
		return apperrors.New(apperrors.KindConfig, "config.Save", "설정 파일 경로가 비어 있습니다", nil)
	}

	if !force {
		if _, err := os.Stat(c.Path); err == nil {
			return apperrors.New(apperrors.KindConfig, "config.Save", "설정 파일이 이미 존재합니다. 덮어쓰려면 --force를 사용하세요", nil)
		} else if !errors.Is(err, os.ErrNotExist) {
			return apperrors.New(apperrors.KindConfig, "config.Save", "설정 파일 상태를 확인하지 못했습니다", err)
		}
	}

	if err := os.MkdirAll(filepath.Dir(c.Path), 0o755); err != nil {
		return apperrors.New(apperrors.KindIO, "config.Save", "설정 디렉터리를 생성하지 못했습니다", err)
	}

	payload, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return apperrors.New(apperrors.KindInternal, "config.Save", "설정을 직렬화하지 못했습니다", err)
	}

	if err := os.WriteFile(c.Path, append(payload, '\n'), 0o644); err != nil {
		return apperrors.New(apperrors.KindIO, "config.Save", "설정 파일을 저장하지 못했습니다", err)
	}

	return nil
}

func (c Config) Timeout() time.Duration {
	seconds := c.RequestTimeoutSeconds
	if seconds <= 0 {
		seconds = defaultTimeoutSeconds
	}

	return time.Duration(seconds) * time.Second
}
