package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestResolvePrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_AUDIO_HOME", home)
	t.Setenv("CODEX_AUDIO_AUTH_FILE", "/env/auth.json")
	t.Setenv("CODEX_AUDIO_API_BASE", "https://env.example/backend/")
	t.Setenv("CODEX_AUDIO_TIMEOUT", "2m")
	t.Setenv("CODEX_AUDIO_JSON", "1")

	cfgFile := `{"auth_file": "/file/auth.json", "api_base": "https://file.example", "timeout": "30s", "out": "/file/out"}`
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(cfgFile), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Resolve(Input{Flags: map[string]any{}, Provided: map[string]bool{}})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if cfg.AuthFile != "/env/auth.json" {
		t.Errorf("auth file = %q, want env value", cfg.AuthFile)
	}
	if cfg.APIBase != "https://env.example/backend" {
		t.Errorf("api base = %q, want env value without trailing slash", cfg.APIBase)
	}
	if cfg.Timeout != 2*time.Minute {
		t.Errorf("timeout = %v, want 2m from env", cfg.Timeout)
	}
	if !cfg.JSON {
		t.Error("json should be enabled by env")
	}
	if cfg.Out != "/file/out" {
		t.Errorf("out = %q, want config file value", cfg.Out)
	}

	cfg, err = Resolve(Input{
		Flags:    map[string]any{"auth-file": "/flag/auth.json", "api-base": "https://flag.example/", "timeout": "45s"},
		Provided: map[string]bool{"auth-file": true, "api-base": true, "timeout": true},
	})
	if err != nil {
		t.Fatalf("resolve flags: %v", err)
	}
	if cfg.AuthFile != "/flag/auth.json" || cfg.APIBase != "https://flag.example" || cfg.Timeout != 45*time.Second {
		t.Errorf("flags did not win: %+v", cfg)
	}
}

func TestResolveRejectsUnknownConfigKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_AUDIO_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"typo_key": true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(Input{Flags: map[string]any{}, Provided: map[string]bool{}}); err == nil {
		t.Fatal("unknown config key should be rejected")
	}
}

func TestSaveVoiceState(t *testing.T) {
	home := t.TempDir()
	replaced, err := SaveVoice(home, "narrator", SavedVoice{VoiceID: "voice_abc"}, false)
	if err != nil || replaced {
		t.Fatalf("first save: replaced=%v err=%v", replaced, err)
	}
	if _, err := SaveVoice(home, "narrator", SavedVoice{VoiceID: "voice_def"}, false); err == nil {
		t.Fatal("second save without force should conflict")
	}
	replaced, err = SaveVoice(home, "narrator", SavedVoice{VoiceID: "voice_def"}, true)
	if err != nil || !replaced {
		t.Fatalf("force save: replaced=%v err=%v", replaced, err)
	}
	voices, err := LoadVoices(home)
	if err != nil || voices["narrator"].VoiceID != "voice_def" {
		t.Fatalf("load: %v %+v", err, voices)
	}
	info, err := os.Stat(filepath.Join(home, "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("state.json mode = %o, want 600", info.Mode().Perm())
	}
}
