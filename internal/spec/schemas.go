package spec

// OutputSchemas maps each command's `output` name to a JSON Schema (draft
// 2020-12 subset) describing the `data` member of the success envelope.
// Fields marked with a description that points at specs/protocol.md are
// populated by the protocol layer; their wire names are pinned there and never
// invented here.
var OutputSchemas = map[string]any{
	"VersionInfo": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"version":    map[string]any{"type": "string"},
			"commit":     map[string]any{"type": "string"},
			"build_date": map[string]any{"type": "string"},
			"go_version": map[string]any{"type": "string"},
			"os":         map[string]any{"type": "string"},
			"arch":       map[string]any{"type": "string"},
		},
		"required": []string{"version"},
	},
	"Capabilities": map[string]any{
		"type":        "object",
		"description": "Self-describing contract: commands, flags, envelopes, exit codes, error codes, config and auth model.",
		"properties": map[string]any{
			"schema_version": map[string]any{"type": "string"},
			"cli":            map[string]any{"type": "object"},
			"global_flags":   map[string]any{"type": "array"},
			"commands":       map[string]any{"type": "array"},
			"envelopes":      map[string]any{"type": "object"},
			"exit_codes":     map[string]any{"type": "array"},
			"error_codes":    map[string]any{"type": "array"},
			"config":         map[string]any{"type": "object"},
			"auth":           map[string]any{"type": "object"},
			"output_schemas": map[string]any{"type": "object"},
		},
		"required": []string{"schema_version", "cli", "commands"},
	},
	"AuthStatus": map[string]any{
		"type":        "object",
		"description": "Presence and validity of local Codex credentials. Token, refresh-token and cookie values are never included.",
		"properties": map[string]any{
			"authenticated":    map[string]any{"type": "boolean"},
			"auth_file":        map[string]any{"type": "string", "description": "Path that was inspected (never its contents)."},
			"auth_file_exists": map[string]any{"type": "boolean"},
			"account": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"email":      map[string]any{"type": "string"},
					"plan":       map[string]any{"type": "string"},
					"account_id": map[string]any{"type": "string"},
				},
			},
			"token_present": map[string]any{"type": "boolean"},
			"expires_at":    map[string]any{"type": "string", "format": "date-time"},
			"expired":       map[string]any{"type": "boolean"},
			"refreshable":   map[string]any{"type": "boolean"},
			"can_generate":  map[string]any{"type": "boolean"},
		},
		"required": []string{"authenticated", "auth_file"},
	},
	"SoundGeneration": map[string]any{
		"type":        "object",
		"description": "One Sound generation as returned by the service, normalised to these stable field names. For a generation made through this CLI, the CLI's locally persisted metadata (type, prompt, voice, params, parent_id) is merged back in; for ids this CLI did not create, fields the service does not report are omitted rather than guessed.",
		"properties": map[string]any{
			"id":               map[string]any{"type": "string"},
			"type":             map[string]any{"type": "string", "enum": []string{"music", "sfx", "ambience", "speech"}, "description": "Absent when the service record does not report it and the generation was not made through this CLI."},
			"status":           map[string]any{"type": "string", "enum": []string{"queued", "running", "succeeded", "failed", "cancelled"}},
			"prompt":           map[string]any{"type": "string"},
			"parent_id":        map[string]any{"type": "string", "description": "Set when the generation was created by `sound continue`."},
			"created_at":       map[string]any{"type": "string", "format": "date-time"},
			"completed_at":     map[string]any{"type": "string", "format": "date-time"},
			"duration_seconds": map[string]any{"type": "number"},
			"format":           map[string]any{"type": "string"},
			"voice":            map[string]any{"type": "string"},
			"instrumental":     map[string]any{"type": "boolean"},
			"language":         map[string]any{"type": "string"},
			"seed":             map[string]any{"type": "integer"},
			"params":           map[string]any{"type": "object", "description": "Parameters exactly as accepted by the service (see specs/protocol.md)."},
			"files": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path":             map[string]any{"type": "string", "description": "Local path when the file was downloaded by this call."},
						"format":           map[string]any{"type": "string"},
						"bytes":            map[string]any{"type": "integer"},
						"duration_seconds": map[string]any{"type": "number"},
					},
				},
			},
			"error": map[string]any{"type": "object", "description": "Present when status is failed: {code, message, retryable}."},
		},
		"required": []string{"id", "status"},
	},
	"GenerationSummary": map[string]any{
		"type":        "object",
		"description": "One listing entry of `sound history`. The service reports only the task id, status, prompt preview and creation time; call `sound get <id>` for the full SoundGeneration.",
		"properties": map[string]any{
			"id":         map[string]any{"type": "string"},
			"status":     map[string]any{"type": "string", "enum": []string{"queued", "running", "succeeded", "failed", "cancelled"}},
			"prompt":     map[string]any{"type": "string", "description": "Prompt preview when the service reports one."},
			"created_at": map[string]any{"type": "string", "format": "date-time"},
		},
		"required": []string{"id", "status"},
	},
	"JobStatus": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"id":       map[string]any{"type": "string"},
			"status":   map[string]any{"type": "string", "enum": []string{"queued", "running", "succeeded", "failed", "cancelled"}},
			"progress": map[string]any{"type": "number", "description": "0..1 when the service reports progress."},
			"error":    map[string]any{"type": "object"},
		},
		"required": []string{"id", "status"},
	},
	"DownloadResult": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"id":               map[string]any{"type": "string"},
			"path":             map[string]any{"type": "string", "description": "Absolute path of the written file."},
			"bytes":            map[string]any{"type": "integer"},
			"format":           map[string]any{"type": "string"},
			"duration_seconds": map[string]any{"type": "number"},
			"overwritten":      map[string]any{"type": "boolean"},
		},
		"required": []string{"path", "bytes"},
	},
	"HistoryPage": map[string]any{
		"type":        "object",
		"description": "One page of past generations; each item is a reduced listing record (GenerationSummary).",
		"properties": map[string]any{
			"items":       map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/GenerationSummary"}},
			"next_cursor": map[string]any{"type": []string{"string", "null"}},
			"total":       map[string]any{"type": "integer"},
		},
		"required": []string{"items", "next_cursor"},
	},
	"Voice": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"id":          map[string]any{"type": "string"},
			"name":        map[string]any{"type": "string"},
			"source":      map[string]any{"type": "string", "enum": []string{"service", "custom"}},
			"description": map[string]any{"type": "string"},
			"tags":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"created_at":  map[string]any{"type": "string", "format": "date-time"},
		},
		"required": []string{"id", "name"},
	},
	"VoiceList": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"items":       map[string]any{"type": "array", "items": map[string]any{"$ref": "#/$defs/Voice"}},
			"next_cursor": map[string]any{"type": []string{"string", "null"}},
		},
		"required": []string{"items"},
	},
	"VoiceDesign": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"id":          map[string]any{"type": "string"},
			"name":        map[string]any{"type": "string"},
			"description": map[string]any{"type": "string"},
			"status":      map[string]any{"type": "string"},
			"voice_id":    map[string]any{"type": "string", "description": "Id to pass to `sound generate --voice`."},
			"saved":       map[string]any{"type": "boolean"},
		},
		"required": []string{"status"},
	},
	"VoiceSaveResult": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name":     map[string]any{"type": "string"},
			"voice_id": map[string]any{"type": "string"},
			"saved_at": map[string]any{"type": "string", "format": "date-time"},
			"replaced": map[string]any{"type": "boolean"},
		},
		"required": []string{"name", "voice_id"},
	},
	"Sections": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"id": map[string]any{"type": "string"},
			"sections": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"index":         map[string]any{"type": "integer"},
						"label":         map[string]any{"type": "string"},
						"start_seconds": map[string]any{"type": "number"},
						"end_seconds":   map[string]any{"type": "number"},
						"summary":       map[string]any{"type": "string"},
					},
					"required": []string{"index", "start_seconds", "end_seconds"},
				},
			},
		},
		"required": []string{"id", "sections"},
	},
	"Transcript": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"id":       map[string]any{"type": "string"},
			"language": map[string]any{"type": "string"},
			"text":     map[string]any{"type": "string"},
			"segments": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"start_seconds": map[string]any{"type": "number"},
						"end_seconds":   map[string]any{"type": "number"},
						"text":          map[string]any{"type": "string"},
						"speaker":       map[string]any{"type": "string"},
						"words": map[string]any{"type": "array", "items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"text":          map[string]any{"type": "string"},
								"start_seconds": map[string]any{"type": "number"},
								"end_seconds":   map[string]any{"type": "number"},
							},
						}},
					},
					"required": []string{"start_seconds", "end_seconds", "text"},
				},
			},
		},
		"required": []string{"id", "segments", "text"},
	},
	"UsageReport": map[string]any{
		"type":        "object",
		"description": "Allowance and consumption reported for the authenticated account, normalised where the service exposes it.",
		"properties": map[string]any{
			"plan": map[string]any{"type": "string"},
			"window": map[string]any{"type": "object", "properties": map[string]any{
				"start": map[string]any{"type": "string", "format": "date-time"},
				"end":   map[string]any{"type": "string", "format": "date-time"},
			}},
			"usage":  map[string]any{"type": "object", "description": "Counters reported by the service (exact keys pinned in specs/protocol.md)."},
			"limits": map[string]any{"type": "object", "description": "Limits reported by the service (exact keys pinned in specs/protocol.md)."},
		},
		"required": []string{},
	},
}

// ConfigModel publishes how every setting is resolved.
type ConfigModel struct {
	ResolutionOrder []string          `json:"resolution_order"`
	Env             map[string]string `json:"env"`
	Files           map[string]string `json:"files"`
	Defaults        map[string]string `json:"defaults"`
}

// Config is the published configuration and environment model.
func Config() ConfigModel {
	return ConfigModel{
		ResolutionOrder: []string{
			"1. command-line flag (highest precedence)",
			"2. environment variable",
			"3. config file key in ~/.config/codex-audio/config.json (or $CODEX_AUDIO_HOME/config.json)",
			"4. built-in default (lowest precedence)",
		},
		Env: map[string]string{
			"CODEX_AUDIO_HOME":      "Directory holding config.json and the saved custom-voice state. Default ~/.config/codex-audio.",
			"CODEX_AUDIO_AUTH_FILE": "Path to the Codex auth.json. Overrides the config file, overridden by --auth-file.",
			"CODEX_AUDIO_API_BASE":  "Sound backend base URL. Overrides the config file, overridden by --api-base.",
			"CODEX_AUDIO_TIMEOUT":   "Default command timeout (Go duration syntax). Overridden by --timeout.",
			"CODEX_AUDIO_OUT":       "Default output directory. Overridden by --out.",
			"CODEX_AUDIO_JSON":      "Set to 1/true to behave as if --json were passed.",
			"NO_COLOR":              "Standard; disables ANSI styling in human output.",
		},
		Files: map[string]string{
			"config":      "~/.config/codex-audio/config.json — keys: auth_file, api_base, timeout, out, json, quiet. Unknown keys are rejected (usage_error) so typos surface early.",
			"state":       "~/.config/codex-audio/state.json — locally saved custom voices (name -> voice id) and small CLI state. Written only by `voices save` and `voices design --save`.",
			"generations": "~/.config/codex-audio/generations.json — metadata (type, prompt, voice, params, parent_id) of generations created through this CLI, so `sound get` returns the full SoundGeneration. Written only by `sound generate`, `sound continue` and `voices preview`; bounded to the 500 newest ids.",
			"auth":        "~/.codex/auth.json — Codex's own credential file, read-only for this CLI. Values are never printed or copied.",
		},
		Defaults: map[string]string{
			"auth_file": "~/.codex/auth.json (expanded per OS home directory)",
			"api_base":  "pinned in specs/protocol.md; not hard-coded in this skeleton",
			"timeout":   "10m",
			"out":       "current working directory",
			"json":      "false",
		},
	}
}

// AuthModel publishes the credential contract.
func AuthModel() map[string]any {
	return map[string]any{
		"source":                         "~/.codex/auth.json (Codex's own login store) or --auth-file / CODEX_AUDIO_AUTH_FILE",
		"api_key_required":               false,
		"secrets_never_printed":          true,
		"token_fields_ignored_in_output": []string{"access_token", "refresh_token", "id_token", "OPENAI_API_KEY", "cookies"},
		"refresh":                        "When the access token is expired and a refresh token is present, the auth layer refreshes it (pinned in specs/protocol.md) and reports auth_refresh_failed on failure.",
		"failure_codes":                  []string{"auth_missing", "auth_expired", "auth_invalid", "auth_refresh_failed"},
	}
}
