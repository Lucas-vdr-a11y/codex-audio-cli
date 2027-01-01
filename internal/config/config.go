// Package config resolves the CLI settings (auth file, API base, timeout,
// output directory, JSON/quiet mode) from flag > env > config file > default,
// and owns the small local state file holding saved custom voices.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/errs"
)

// DefaultAPIBase is the ChatGPT backend base URL that serves the Sound MCP
// endpoint at /ps/mcp.
const DefaultAPIBase = "https://chatgpt.com/backend-api"

// Config is the resolved runtime configuration.
type Config struct {
	Home     string
	AuthFile string
	APIBase  string
	Timeout  time.Duration
	Out      string
	JSON     bool
	Quiet    bool
}

// Input carries the command-line flags and which of them were explicitly set.
type Input struct {
	Flags    map[string]any
	Provided map[string]bool
}

type fileConfig struct {
	AuthFile string `json:"auth_file"`
	APIBase  string `json:"api_base"`
	Timeout  string `json:"timeout"`
	Out      string `json:"out"`
	JSON     *bool  `json:"json"`
	Quiet    *bool  `json:"quiet"`
}

var allowedKeys = map[string]bool{
	"auth_file": true, "api_base": true, "timeout": true, "out": true, "json": true, "quiet": true,
}

// Resolve computes the effective configuration for one invocation.
func Resolve(in Input) (*Config, error) {
	home, err := homeDir()
	if err != nil {
		return nil, err
	}
	fc, err := readConfigFile(filepath.Join(home, "config.json"))
	if err != nil {
		return nil, err
	}
	c := &Config{
		Home:     home,
		AuthFile: filepath.Join(userHomeDir(), ".codex", "auth.json"),
		APIBase:  DefaultAPIBase,
		Timeout:  10 * time.Minute,
	}
	if wd, err := os.Getwd(); err == nil {
		c.Out = wd
	}
	if fc != nil {
		if fc.AuthFile != "" {
			c.AuthFile = expandHome(fc.AuthFile)
		}
		if fc.APIBase != "" {
			c.APIBase = fc.APIBase
		}
		if fc.Timeout != "" {
			if d, err := time.ParseDuration(fc.Timeout); err == nil && d > 0 {
				c.Timeout = d
			} else {
				return nil, errs.New(errs.Usage, fmt.Sprintf("config file timeout %q is not a valid duration", fc.Timeout))
			}
		}
		if fc.Out != "" {
			c.Out = expandHome(fc.Out)
		}
		if fc.JSON != nil {
			c.JSON = *fc.JSON
		}
		if fc.Quiet != nil {
			c.Quiet = *fc.Quiet
		}
	}
	if v := os.Getenv("CODEX_AUDIO_AUTH_FILE"); v != "" {
		c.AuthFile = expandHome(v)
	}
	if v := os.Getenv("CODEX_AUDIO_API_BASE"); v != "" {
		c.APIBase = v
	}
	if v := os.Getenv("CODEX_AUDIO_OUT"); v != "" {
		c.Out = expandHome(v)
	}
	if v := os.Getenv("CODEX_AUDIO_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return nil, errs.New(errs.Usage, fmt.Sprintf("CODEX_AUDIO_TIMEOUT %q is not a valid duration", v))
		}
		c.Timeout = d
	}
	switch strings.ToLower(os.Getenv("CODEX_AUDIO_JSON")) {
	case "1", "true", "yes":
		c.JSON = true
	}

	if in.Provided["auth-file"] {
		if v, ok := in.Flags["auth-file"].(string); ok && v != "" {
			c.AuthFile = expandHome(v)
		}
	}
	if in.Provided["api-base"] {
		if v, ok := in.Flags["api-base"].(string); ok && v != "" {
			c.APIBase = strings.TrimRight(v, "/")
		}
	}
	if in.Provided["out"] {
		if v, ok := in.Flags["out"].(string); ok && v != "" {
			c.Out = expandHome(v)
		}
	}
	if in.Provided["timeout"] {
		if v, ok := in.Flags["timeout"].(string); ok && v != "" {
			d, err := time.ParseDuration(v)
			if err != nil || d <= 0 {
				return nil, errs.New(errs.Usage, fmt.Sprintf("flag --timeout expects a positive duration, got %q", v))
			}
			c.Timeout = d
		}
	}
	if in.Provided["json"] {
		if v, ok := in.Flags["json"].(bool); ok {
			c.JSON = v
		}
	}
	if in.Provided["quiet"] {
		if v, ok := in.Flags["quiet"].(bool); ok {
			c.Quiet = v
		}
	}
	c.APIBase = strings.TrimRight(c.APIBase, "/")
	return c, nil
}

func homeDir() (string, error) {
	if v := os.Getenv("CODEX_AUDIO_HOME"); v != "" {
		return expandHome(v), nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", errs.Wrap(errs.Internal, "cannot determine the home directory", err)
	}
	return filepath.Join(h, ".config", "codex-audio"), nil
}

func userHomeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

func expandHome(p string) string {
	if p == "~" {
		return userHomeDir()
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(userHomeDir(), p[2:])
	}
	return p
}

func readConfigFile(path string) (*fileConfig, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, errs.Wrap(errs.Usage, fmt.Sprintf("cannot read config file %s", path), err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return &fileConfig{}, nil
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return nil, errs.New(errs.Usage, fmt.Sprintf("config file %s is not valid JSON", path))
	}
	var unknown []string
	for k := range keys {
		if !allowedKeys[k] {
			unknown = append(unknown, k)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, errs.New(errs.Usage, fmt.Sprintf("unknown config key(s) in %s: %s", path, strings.Join(unknown, ", "))).
			WithHint("allowed keys: auth_file, api_base, timeout, out, json, quiet")
	}
	var fc fileConfig
	if err := json.Unmarshal(raw, &fc); err != nil {
		return nil, errs.New(errs.Usage, fmt.Sprintf("config file %s has a wrong value type", path))
	}
	return &fc, nil
}

// SavedVoice is one locally saved custom voice alias.
type SavedVoice struct {
	VoiceID string `json:"voice_id"`
	SavedAt string `json:"saved_at,omitempty"`
	Prompt  string `json:"prompt,omitempty"`
}

type stateFile struct {
	Voices map[string]SavedVoice `json:"voices"`
}

// LoadVoices returns the locally saved voices (name -> voice).
func LoadVoices(home string) (map[string]SavedVoice, error) {
	st, err := readState(home)
	if err != nil {
		return nil, err
	}
	if st.Voices == nil {
		st.Voices = map[string]SavedVoice{}
	}
	return st.Voices, nil
}

// SaveVoice stores (or replaces) a local voice alias and writes state.json with
// mode 0600 atomically.
func SaveVoice(home, name string, v SavedVoice, force bool) (replaced bool, err error) {
	st, err := readState(home)
	if err != nil {
		return false, err
	}
	if st.Voices == nil {
		st.Voices = map[string]SavedVoice{}
	}
	if _, exists := st.Voices[name]; exists {
		if !force {
			return false, errs.New(errs.Conflict, fmt.Sprintf("a saved voice named %q already exists", name)).
				WithHint("pass --force to replace it")
		}
		replaced = true
	}
	st.Voices[name] = v
	if err := writeState(home, st); err != nil {
		return replaced, err
	}
	return replaced, nil
}

func readState(home string) (*stateFile, error) {
	path := filepath.Join(home, "state.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &stateFile{}, nil
		}
		return nil, errs.Wrap(errs.Internal, "cannot read the CLI state file", err)
	}
	var st stateFile
	if len(strings.TrimSpace(string(raw))) == 0 {
		return &st, nil
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, errs.New(errs.Usage, fmt.Sprintf("state file %s is not valid JSON", path))
	}
	return &st, nil
}

func writeState(home string, st *stateFile) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return errs.Wrap(errs.Internal, "cannot create the configuration directory", err)
	}
	body, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return errs.Wrap(errs.Internal, "cannot encode the CLI state", err)
	}
	path := filepath.Join(home, "state.json")
	tmp, err := os.CreateTemp(home, "state-*.tmp")
	if err != nil {
		return errs.Wrap(errs.Internal, "cannot write the CLI state", err)
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil && !os.IsPermission(err) {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return errs.Wrap(errs.Internal, "cannot set state file permissions", err)
	}
	if _, err := tmp.Write(append(body, '\n')); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return errs.Wrap(errs.Internal, "cannot write the CLI state", err)
	}
	_ = tmp.Close()
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return errs.Wrap(errs.Internal, "cannot replace the CLI state", err)
	}
	return nil
}
