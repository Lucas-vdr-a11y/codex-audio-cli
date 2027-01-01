// Package sound maps the seven Sound MCP tools onto the CLI's commands and
// normalises their results into the stable output schemas.
package sound

import (
	"encoding/json"
	"regexp"
	"strconv"
)

// File is one audio or continuation file produced by a generation.
type File struct {
	Path            string   `json:"path,omitempty"`
	Format          string   `json:"format,omitempty"`
	Bytes           int64    `json:"bytes,omitempty"`
	DurationSeconds *float64 `json:"duration_seconds,omitempty"`

	Name        string `json:"-"`
	URI         string `json:"-"`
	DownloadURL string `json:"-"`
	MimeType    string `json:"-"`
	Kind        string `json:"-"` // wav | dat
}

// GenerationError describes why a generation failed.
type GenerationError struct {
	Code      string `json:"code,omitempty"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

// Generation is the normalised record of one Sound generation.
type Generation struct {
	ID              string           `json:"id"`
	Type            string           `json:"type,omitempty"`
	Status          string           `json:"status"`
	Prompt          string           `json:"prompt,omitempty"`
	ParentID        string           `json:"parent_id,omitempty"`
	CreatedAt       string           `json:"created_at,omitempty"`
	CompletedAt     string           `json:"completed_at,omitempty"`
	DurationSeconds *float64         `json:"duration_seconds,omitempty"`
	Format          string           `json:"format,omitempty"`
	Voice           string           `json:"voice,omitempty"`
	Instrumental    *bool            `json:"instrumental,omitempty"`
	Language        string           `json:"language,omitempty"`
	Seed            *int64           `json:"seed,omitempty"`
	Params          map[string]any   `json:"params,omitempty"`
	Files           []File           `json:"files,omitempty"`
	Error           *GenerationError `json:"error,omitempty"`
}

// JobStatus is the short state view returned by `sound status`.
type JobStatus struct {
	ID       string         `json:"id"`
	Status   string         `json:"status"`
	Progress *float64       `json:"progress,omitempty"`
	Error    map[string]any `json:"error,omitempty"`
}

// DownloadResult reports one written audio file.
type DownloadResult struct {
	ID              string   `json:"id,omitempty"`
	Path            string   `json:"path"`
	Bytes           int64    `json:"bytes"`
	Format          string   `json:"format,omitempty"`
	DurationSeconds *float64 `json:"duration_seconds,omitempty"`
	Overwritten     bool     `json:"overwritten,omitempty"`
}

// HistoryPage is one page of past generations.
type HistoryPage struct {
	Items      []Generation `json:"items"`
	NextCursor *string      `json:"next_cursor"`
	Total      *int         `json:"total,omitempty"`
}

// Voice is one castable or locally saved voice.
type Voice struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Source      string   `json:"source,omitempty"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	CreatedAt   string   `json:"created_at,omitempty"`
}

// VoiceList is one page of voices.
type VoiceList struct {
	Items      []Voice `json:"items"`
	NextCursor *string `json:"next_cursor,omitempty"`
}

// VoiceDesign is the result of designing (creating) a synthetic voice.
type VoiceDesign struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Status      string `json:"status"`
	VoiceID     string `json:"voice_id,omitempty"`
	Saved       bool   `json:"saved,omitempty"`
}

// Sections is the structural breakdown of a generation.
type Sections struct {
	ID       string           `json:"id"`
	Sections []SectionSummary `json:"sections"`
}

// SectionSummary is one section of a generation.
type SectionSummary struct {
	Index        int     `json:"index"`
	Label        string  `json:"label,omitempty"`
	StartSeconds float64 `json:"start_seconds"`
	EndSeconds   float64 `json:"end_seconds"`
	Summary      string  `json:"summary,omitempty"`
}

// Transcript is the timed transcript of a generation.
type Transcript struct {
	ID       string              `json:"id"`
	Language string              `json:"language,omitempty"`
	Text     string              `json:"text"`
	Segments []TranscriptSegment `json:"segments"`
}

// TranscriptSegment is one timed line.
type TranscriptSegment struct {
	StartSeconds float64          `json:"start_seconds"`
	EndSeconds   float64          `json:"end_seconds"`
	Text         string           `json:"text"`
	Speaker      string           `json:"speaker,omitempty"`
	Words        []TranscriptWord `json:"words,omitempty"`
}

// TranscriptWord is one word with timing.
type TranscriptWord struct {
	Text         string  `json:"text"`
	StartSeconds float64 `json:"start_seconds"`
	EndSeconds   float64 `json:"end_seconds"`
}

var (
	taskIDPattern     = regexp.MustCompile(`\b(?:audiogen|ag)_[a-f0-9]{32}\b`)
	voiceIDPattern    = regexp.MustCompile(`voice_[A-Za-z0-9_-]+`)
	fileNameDuration  = regexp.MustCompile(`(?:music|sound|sfx|ambience|speech)-(\d+(?:\.\d+)?)s-`)
	wavHeaderBytes    = int64(44)
	bytesPerSecondWAV = int64(48000 * 2 * 2)
)

// deriveType is a hint only: the service names clips music-* or sound-*
// regardless of the requested type, so an unknown type stays empty rather than
// being guessed.
func deriveType(files []File) string {
	return ""
}

func durationFromFiles(files []File) *float64 {
	for _, f := range files {
		if f.Kind != "wav" {
			continue
		}
		if m := fileNameDuration.FindStringSubmatch(f.Name); len(m) == 2 {
			if v, err := strconv.ParseFloat(m[1], 64); err == nil {
				return &v
			}
		}
		if f.Bytes > wavHeaderBytes {
			v := float64(f.Bytes-wavHeaderBytes) / float64(bytesPerSecondWAV)
			v = float64(int(v*10+0.5)) / 10
			return &v
		}
	}
	return nil
}

func stringPtr(s string) *string { return &s }

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func toJSONMap(v any) map[string]any {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil
	}
	return out
}
