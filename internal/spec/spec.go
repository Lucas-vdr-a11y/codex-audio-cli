// Package spec is the single source of truth for the codex-audio CLI surface.
// The command tree defined here drives --help, `capabilities --json`, argument
// validation and dispatch, so the published contract and the binary cannot
// drift apart.
package spec

// Kind describes how a flag value is parsed and validated.
type Kind string

const (
	KindBool        Kind = "bool"
	KindString      Kind = "string"
	KindInt         Kind = "int"
	KindFloat       Kind = "float"
	KindDuration    Kind = "duration"
	KindPath        Kind = "path"
	KindEnum        Kind = "enum"
	KindStringArray Kind = "string_array"
)

// Flag is one named option.
type Flag struct {
	Name        string   `json:"name"`
	Short       string   `json:"short,omitempty"`
	Kind        Kind     `json:"type"`
	Enum        []string `json:"enum,omitempty"`
	Default     any      `json:"default,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Repeatable  bool     `json:"repeatable,omitempty"`
	Description string   `json:"description"`
}

// Arg is one positional argument.
type Arg struct {
	Name        string `json:"name"`
	Required    bool   `json:"required"`
	Description string `json:"description"`
}

// Handler names a built-in implementation. Commands without a handler are
// contract-only until the backend is wired up and answer with not_implemented.
type Handler string

const (
	HandlerVersion      Handler = "builtin.version"
	HandlerCapabilities Handler = "builtin.capabilities"

	HandlerAuthStatus    Handler = "auth.status"
	HandlerSoundGenerate Handler = "sound.generate"
	HandlerSoundContinue Handler = "sound.continue"
	HandlerSoundStatus   Handler = "sound.status"
	HandlerSoundGet      Handler = "sound.get"
	HandlerSoundDownload Handler = "sound.download"
	HandlerSoundHistory  Handler = "sound.history"
	HandlerVoicesDesign  Handler = "voices.design"
	HandlerVoicesList    Handler = "voices.list"
	HandlerVoicesGet     Handler = "voices.get"
	HandlerVoicesPreview Handler = "voices.preview"
	HandlerVoicesSave    Handler = "voices.save"
	HandlerVoicesSearch  Handler = "voices.search"
	HandlerSections      Handler = "sections"
	HandlerTranscript    Handler = "transcript"
	HandlerUsage         Handler = "usage"
)

// Command is one node of the command tree.
type Command struct {
	Name        string     `json:"name"`
	Path        string     `json:"path"`
	Aliases     []string   `json:"aliases,omitempty"`
	Summary     string     `json:"summary"`
	Description string     `json:"description,omitempty"`
	Args        []Arg      `json:"args,omitempty"`
	Flags       []Flag     `json:"flags,omitempty"`
	Subcommands []*Command `json:"subcommands,omitempty"`
	Handler     Handler    `json:"handler,omitempty"`
	Output      string     `json:"output,omitempty"`
	Network     bool       `json:"network,omitempty"`
	Mutates     bool       `json:"mutates,omitempty"`
	WritesFiles bool       `json:"writes_files,omitempty"`
}

// Status reports whether the command is implemented in this build.
func (c *Command) Status() string {
	if c.Handler != "" {
		return "implemented"
	}
	if len(c.Subcommands) > 0 {
		return "group"
	}
	return "planned"
}

// Walk visits every node depth-first, including the root.
func Walk(root *Command, fn func(*Command)) {
	fn(root)
	for _, sub := range root.Subcommands {
		Walk(sub, fn)
	}
}

// GlobalFlags are accepted by every command, before or after the command name.
var GlobalFlags = []Flag{
	{Name: "json", Kind: KindBool, Default: false, Description: "Emit the machine-readable JSON envelope on stdout. Errors are also emitted as a JSON envelope on stdout, never on stderr."},
	{Name: "quiet", Short: "q", Kind: KindBool, Default: false, Description: "Suppress human-readable progress and success text. Errors and (with --json) the JSON envelope are still printed."},
	{Name: "out", Kind: KindPath, Description: "Where to write produced files (file or directory, depending on the command). Defaults to the current directory; file names are derived from the generation id and format."},
	{Name: "auth-file", Kind: KindPath, Description: "Path to the Codex credentials file. Defaults to $CODEX_AUDIO_AUTH_FILE, then the config file, then ~/.codex/auth.json."},
	{Name: "api-base", Kind: KindString, Description: "Override the Sound backend base URL. Defaults to $CODEX_AUDIO_API_BASE, then the config file, then the value pinned in specs/protocol.md. Never printed in output."},
	{Name: "timeout", Kind: KindDuration, Default: "10m", Description: "Maximum wall-clock time for the whole command, including polling for completion (Go duration syntax, e.g. 30s, 5m)."},
	{Name: "version", Kind: KindBool, Default: false, Description: "Print the version and exit."},
	{Name: "help", Short: "h", Kind: KindBool, Default: false, Description: "Print help for the current command and exit."},
}

// repeated flag helper for provider passthrough.
func setFlag() Flag {
	return Flag{
		Name:        "set",
		Kind:        KindStringArray,
		Repeatable:  true,
		Description: "Raw Sound service parameter override as key=value (repeatable). Keys and accepted values are pinned in specs/protocol.md; unknown keys are rejected or forwarded verbatim as documented there.",
	}
}

func typeEnum() Flag {
	return Flag{
		Name:        "type",
		Kind:        KindEnum,
		Enum:        []string{"music", "sfx", "ambience", "speech"},
		Required:    true,
		Description: "Kind of audio to generate. music: instrumental or vocal music; sfx: one-shot or short sound effects; ambience: loopable background beds; speech: spoken audio in a chosen voice.",
	}
}

// Tree returns the root of the canonical command tree.
func Tree() *Command {
	return &Command{
		Name:        "codex-audio",
		Path:        "",
		Summary:     "Generate and manage music, sound effects, ambience and speech with the OpenAI Codex Sound service.",
		Description: "codex-audio is a standalone, agent-friendly CLI for the OpenAI Codex Sound audio-generation service. It authenticates with the Codex credentials already on this machine (no OpenAI API key), speaks JSON by default to automation, and exposes the whole surface through `capabilities --json`.",
		Subcommands: []*Command{
			{
				Name:    "version",
				Path:    "version",
				Summary: "Print the CLI version, commit and build date.",
				Handler: HandlerVersion,
				Output:  "VersionInfo",
				Flags: []Flag{
					{Name: "short", Kind: KindBool, Default: false, Description: "Print only the semantic version (same as --version)."},
				},
			},
			{
				Name:        "capabilities",
				Path:        "capabilities",
				Summary:     "Describe every command, argument, flag, output schema, exit code and error code as machine-readable JSON.",
				Description: "The discovery contract for agents. `codex-audio capabilities --json` returns the complete command tree with parameter types, enums, defaults and required markers, plus the JSON output envelopes, the exit-code table, the error-code table, the config resolution order and the auth model. Use `--command` to narrow to one command path.",
				Handler:     HandlerCapabilities,
				Output:      "Capabilities",
				Flags: []Flag{
					{Name: "command", Kind: KindString, Description: "Restrict the output to one command path (for example \"sound generate\") and its direct children."},
				},
			},
			{
				Name:        "auth",
				Path:        "auth",
				Summary:     "Inspect Codex authentication state used by the Sound service.",
				Description: "Credentials come from the local Codex auth file (or --auth-file). Tokens are never printed, logged or stored by this CLI.",
				Subcommands: []*Command{
					{
						Name:        "status",
						Path:        "auth status",
						Summary:     "Report whether usable Codex credentials are present, who they belong to, and when they expire.",
						Description: "Reads the auth file, checks the token shape and expiry, and reports account and plan metadata when they are present. Never prints the token, refresh token or cookie values; only whether they exist and when they expire. Reports not_implemented until the auth layer lands.",
						Output:      "AuthStatus",
						Handler:     HandlerAuthStatus,
					},
				},
			},
			{
				Name:        "sound",
				Path:        "sound",
				Summary:     "Create and manage audio generations: generate, continue/extend, status, get, download, history.",
				Description: "Everything around one Sound generation: create it, extend it, poll it, fetch its record and metadata, download its audio files and search past generations.",
				Subcommands: []*Command{
					{
						Name:        "generate",
						Path:        "sound generate",
						Summary:     "Generate a new piece of audio (music, sfx, ambience or speech).",
						Description: "Starts a generation with the Sound service and, unless --no-wait is given, waits for it to finish. Unless --no-download is given, the resulting audio file is written under --out. Returns a SoundGeneration record.",
						Network:     true,
						Mutates:     true,
						WritesFiles: true,
						Output:      "SoundGeneration",
						Handler:     HandlerSoundGenerate,
						Flags: []Flag{
							typeEnum(),
							{Name: "prompt", Short: "p", Kind: KindString, Description: "Text description of the audio to generate. Required unless --prompt-file is given.", Required: false},
							{Name: "prompt-file", Kind: KindPath, Description: "Read the prompt from a UTF-8 file (for long or multi-line prompts). Mutually exclusive with --prompt."},
							{Name: "duration", Kind: KindFloat, Description: "Target duration in seconds. Accepted range is validated by the service and pinned in specs/protocol.md; out-of-range values surface as usage_error."},
							{Name: "format", Kind: KindString, Description: "Output container/codec for the returned audio (for example the codec the service offers). Accepted values are pinned in specs/protocol.md; invalid values surface as usage_error."},
							{Name: "voice", Kind: KindString, Description: "Voice to use for speech (service voice id from `voices list`, or a locally saved custom voice name from `voices save`)."},
							{Name: "instrumental", Kind: KindBool, Description: "music only: request an instrumental with no vocals."},
							{Name: "language", Kind: KindString, Description: "BCP-47 language hint for speech or sung vocals (for example en, nl, en-US)."},
							{Name: "seed", Kind: KindInt, Description: "Deterministic seed hint when the service supports one (pinned in specs/protocol.md)."},
							{Name: "no-wait", Kind: KindBool, Default: false, Description: "Return immediately with the generation id once accepted instead of polling until completion."},
							{Name: "no-download", Kind: KindBool, Default: false, Description: "Do not download the audio file after completion; return metadata only."},
							{Name: "force", Kind: KindBool, Default: false, Description: "Overwrite an existing file at the computed --out path."},
							setFlag(),
						},
					},
					{
						Name:        "continue",
						Aliases:     []string{"extend"},
						Path:        "sound continue",
						Summary:     "Continue or extend an existing generation from a point or with new direction.",
						Description: "Creates a new generation derived from an existing one (chaining the same style). Returns a SoundGeneration with parent_id set to the source id.",
						Args:        []Arg{{Name: "id", Required: true, Description: "Id of the generation to continue or extend."}},
						Network:     true,
						Mutates:     true,
						WritesFiles: true,
						Output:      "SoundGeneration",
						Handler:     HandlerSoundContinue,
						Flags: []Flag{
							{Name: "prompt", Short: "p", Kind: KindString, Description: "Additional direction for the continuation. Optional; defaults to continuing in the same direction."},
							{Name: "duration", Kind: KindFloat, Description: "Duration in seconds of the extension."},
							{Name: "from-seconds", Kind: KindFloat, Description: "Timestamp in the source generation to continue from (seconds). Defaults to the end of the source."},
							{Name: "format", Kind: KindString, Description: "Output container/codec; accepted values are pinned in specs/protocol.md."},
							{Name: "no-wait", Kind: KindBool, Default: false, Description: "Return immediately with the new generation id instead of polling until completion."},
							{Name: "no-download", Kind: KindBool, Default: false, Description: "Do not download the audio file after completion; return metadata only."},
							{Name: "force", Kind: KindBool, Default: false, Description: "Overwrite an existing file at the computed --out path."},
							setFlag(),
						},
					},
					{
						Name:    "status",
						Path:    "sound status",
						Summary: "Poll the current status of a generation.",
						Args:    []Arg{{Name: "id", Required: true, Description: "Generation id."}},
						Network: true,
						Output:  "JobStatus",
						Handler: HandlerSoundStatus,
					},
					{
						Name:        "get",
						Path:        "sound get",
						Summary:     "Fetch the full record of a generation: parameters, status, metadata and output descriptors.",
						Description: "Merges the live service receipt (status, files, duration) with the metadata this CLI persisted when it created the generation (type, prompt, voice, params, parent_id). For ids this CLI did not create, the fields the service does not report are omitted rather than guessed.",
						Args:        []Arg{{Name: "id", Required: true, Description: "Generation id."}},
						Network:     true,
						Output:      "SoundGeneration",
						Handler:     HandlerSoundGet,
					},
					{
						Name:        "download",
						Path:        "sound download",
						Summary:     "Download the audio file of a finished generation to disk.",
						Description: "Writes the audio to --out (a file path or a directory; defaults to the current directory with a name derived from the id and format) and reports the absolute path, byte size and format.",
						Args:        []Arg{{Name: "id", Required: true, Description: "Generation id."}},
						Network:     true,
						WritesFiles: true,
						Output:      "DownloadResult",
						Handler:     HandlerSoundDownload,
						Flags: []Flag{
							{Name: "force", Kind: KindBool, Default: false, Description: "Overwrite an existing file."},
						},
					},
					{
						Name:        "history",
						Aliases:     []string{"search"},
						Path:        "sound history",
						Summary:     "List or search past generations, newest first.",
						Description: "Returns one page of past generations with a cursor for the next page. Each item is a reduced listing record (id, status, prompt preview, created_at); call `sound get <id>` for the full SoundGeneration. Filter by --query (free text), --type and --status.",
						Network:     true,
						Output:      "HistoryPage",
						Handler:     HandlerSoundHistory,
						Flags: []Flag{
							{Name: "query", Kind: KindString, Description: "Free-text search over prompts and names."},
							{Name: "type", Kind: KindEnum, Enum: []string{"music", "sfx", "ambience", "speech"}, Description: "Only return generations of this type."},
							{Name: "status", Kind: KindString, Description: "Only return generations in this state (queued, running, succeeded, failed, cancelled)."},
							{Name: "limit", Kind: KindInt, Default: 20, Description: "Maximum number of generations to return in one page."},
							{Name: "cursor", Kind: KindString, Description: "Opaque cursor from a previous page's next_cursor."},
						},
					},
				},
			},
			{
				Name:        "voices",
				Path:        "voices",
				Summary:     "Design custom voices and browse the voices available for speech.",
				Description: "Custom voices are text-designed synthetic voices that this CLI saves and reuses locally. Service voices are the Sound service's own catalog (VoiceCaster).",
				Subcommands: []*Command{
					{
						Name:    "design",
						Path:    "voices design",
						Summary: "Design a new custom voice from a text description.",
						Network: true,
						Mutates: true,
						Output:  "VoiceDesign",
						Handler: HandlerVoicesDesign,
						Flags: []Flag{
							{Name: "prompt", Short: "p", Kind: KindString, Required: true, Description: "Text description of the voice (age, timbre, accent, delivery)."},
							{Name: "name", Kind: KindString, Description: "Local name for the designed voice so it can be reused via --voice."},
							{Name: "sample-text", Kind: KindString, Description: "Text to speak in the preview sample of the designed voice."},
							{Name: "save", Kind: KindBool, Default: false, Description: "Persist the designed voice locally under --name after creation."},
							setFlag(),
						},
					},
					{
						Name:    "list",
						Path:    "voices list",
						Summary: "List the service's available voices (and locally saved custom voices).",
						Network: true,
						Output:  "VoiceList",
						Handler: HandlerVoicesList,
						Flags: []Flag{
							{Name: "limit", Kind: KindInt, Default: 50, Description: "Maximum number of voices to return."},
							{Name: "cursor", Kind: KindString, Description: "Opaque cursor from a previous page."},
							{Name: "source", Kind: KindEnum, Enum: []string{"all", "service", "custom"}, Default: "all", Description: "Restrict to service voices, locally saved custom voices, or both."},
						},
					},
					{
						Name:    "get",
						Path:    "voices get",
						Summary: "Fetch one voice's metadata and capabilities.",
						Args:    []Arg{{Name: "id", Required: true, Description: "Voice id."}},
						Network: true,
						Output:  "Voice",
						Handler: HandlerVoicesGet,
					},
					{
						Name:        "preview",
						Path:        "voices preview",
						Summary:     "Render a short speech sample of a voice.",
						Description: "Generates a short sample with the chosen voice, saves it under --out and returns its path.",
						Args:        []Arg{{Name: "id", Required: true, Description: "Voice id or locally saved voice name."}},
						Network:     true,
						Mutates:     true,
						WritesFiles: true,
						Output:      "DownloadResult",
						Handler:     HandlerVoicesPreview,
						Flags: []Flag{
							{Name: "text", Kind: KindString, Description: "Text to speak. Defaults to the service's standard sample text."},
							{Name: "format", Kind: KindString, Description: "Output container/codec; accepted values are pinned in specs/protocol.md."},
							{Name: "force", Kind: KindBool, Default: false, Description: "Overwrite an existing file."},
						},
					},
					{
						Name:        "save",
						Path:        "voices save",
						Summary:     "Save a voice locally under a short name so it can be reused with --voice.",
						Description: "Stores a local alias (name -> voice id, plus the design prompt when known) in the CLI's local state so later `sound generate --type speech --voice <name>` calls resolve it.",
						Args:        []Arg{{Name: "id", Required: true, Description: "Voice id (or designed voice id) to save."}},
						Output:      "VoiceSaveResult",
						Handler:     HandlerVoicesSave,
						Flags: []Flag{
							{Name: "name", Kind: KindString, Required: true, Description: "Short local name to save the voice under."},
							{Name: "force", Kind: KindBool, Default: false, Description: "Replace an existing saved voice with the same name."},
						},
					},
					{
						Name:    "search",
						Path:    "voices search",
						Summary: "Search voices by name, description or tag.",
						Network: true,
						Output:  "VoiceList",
						Handler: HandlerVoicesSearch,
						Flags: []Flag{
							{Name: "query", Kind: KindString, Required: true, Description: "Free-text query."},
							{Name: "limit", Kind: KindInt, Default: 20, Description: "Maximum number of voices to return."},
							{Name: "cursor", Kind: KindString, Description: "Opaque cursor from a previous page."},
						},
					},
				},
			},
			{
				Name:        "sections",
				Path:        "sections",
				Summary:     "Show the structural sections (intro, verse, chorus, drop, ...) of a generated piece.",
				Description: "Returns the section breakdown the Sound service reports for a generation id: labels with start and end times.",
				Args:        []Arg{{Name: "id", Required: true, Description: "Generation id."}},
				Network:     true,
				Output:      "Sections",
				Handler:     HandlerSections,
			},
			{
				Name:        "transcript",
				Path:        "transcript",
				Summary:     "Show the timed transcript (lyrics or speech) of a generated piece.",
				Description: "Returns the transcript the Sound service reports for a generation id, as timed segments plus the full text.",
				Args:        []Arg{{Name: "id", Required: true, Description: "Generation id."}},
				Network:     true,
				Output:      "Transcript",
				Handler:     HandlerTranscript,
				Flags: []Flag{
					{Name: "words", Kind: KindBool, Default: false, Description: "Request word-level timing inside each segment when the service provides it."},
				},
			},
			{
				Name:    "usage",
				Path:    "usage",
				Summary: "Show Sound usage and remaining allowance for the authenticated account.",
				Network: true,
				Output:  "UsageReport",
				Handler: HandlerUsage,
			},
		},
	}
}
