package main

import (
	"github.com/charmbracelet/lipgloss"
	"io"
	"net/http"
	"sync/atomic"
	"time"
)

// --- Constants & shared helpers ---
const (
	defaultHost         = "http://localhost:11434"
	contextWindowTokens = 4096 // Ollama's default num_ctx; only used for the context meter
	maxAttachChars      = 20000
	maxAttachBytes      = maxAttachChars * 4 // most bytes read for one text attachment (4 per char covers UTF-8)
	maxXMLBytes         = 4 * 1024 * 1024    // most bytes read from one file inside a DOCX/ODT zip (tags take room too)
	maxImageBytes       = 10 * 1024 * 1024   // most bytes read for one attached image
	maxToolRounds       = 5                  // how many rounds of tool calls one answer may take
)

// limitsDisabled is the :limits off toggle. The caps above are on by default;
// :limits off (console) turns them off for this run only, :limits on brings
// them back. It is a package-level flag so every read path sees the same
// value, also from background commands.
var limitsDisabled atomic.Bool

// limitsOn reports whether the size caps are on right now.
// Every operation takes this value once, at its start, and uses it for all
// of its reads and checks. So a flip of :limits in the middle of an
// operation cannot mix capped and uncapped reads.
func limitsOn() bool { return !limitsDisabled.Load() }

// limitedReader caps a read at n bytes when capped is true.
func limitedReader(r io.Reader, n int64, capped bool) io.Reader {
	if capped {
		return io.LimitReader(r, n)
	}
	return r
}

// apiClient is for the short, non-streaming calls (tags / show) so a dead host
// can't hang the UI forever. Streaming chat builds its own request.
var apiClient = &http.Client{Timeout: 15 * time.Second}

// File extensions that are read as plain text (and can be edited in nano).
var textExts = map[string]bool{
	".txt": true, ".md": true, ".go": true, ".c": true, ".h": true, ".py": true,
	".js": true, ".json": true, ".sh": true, ".yaml": true, ".yml": true,
	".rs": true, ".toml": true, ".ini": true, ".conf": true,
}

// --- Ollama API Structs ---
type OllamaModel struct {
	Name string `json:"name"`
}
type OllamaTags struct {
	Models []OllamaModel `json:"models"`
}

// FIXED: we now talk to /api/chat (which takes the whole conversation) instead
// of /api/generate (which only ever saw the latest prompt).
type OllamaChatMsg struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	Images     []string   `json:"images,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"` // set on an assistant message that asks for tools
	ToolName   string     `json:"tool_name,omitempty"`  // set on a "tool" message: which tool answered
	ToolCallID string     `json:"tool_call_id,omitempty"`
}
type OllamaChatReq struct {
	Model    string                 `json:"model"`
	Messages []OllamaChatMsg        `json:"messages"`
	Stream   bool                   `json:"stream"`
	Think    *bool                  `json:"think,omitempty"`
	Options  map[string]interface{} `json:"options,omitempty"`
	Tools    []ToolDef              `json:"tools,omitempty"`
}

// One streamed line of an /api/chat response.
type OllamaChatRes struct {
	Message struct {
		Content   string     `json:"content"`
		Thinking  string     `json:"thinking,omitempty"`
		ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	} `json:"message"`
	Error           string `json:"error,omitempty"`
	Done            bool   `json:"done"`
	PromptEvalCount int    `json:"prompt_eval_count,omitempty"`
	EvalCount       int    `json:"eval_count,omitempty"`
	EvalDuration    int64  `json:"eval_duration,omitempty"` // nanoseconds
}

// What the streaming goroutine hands over to the UI.
// UsageInfo is what a server reports about the tokens of one reply.
type UsageInfo struct {
	Prompt       int
	Completion   int
	TokensPerSec float64
}

type OllamaGenerateRes struct {
	Response  string
	Thinking  string
	Error     string
	ToolCalls []ToolCall
	Usage     *UsageInfo
}

// --- Tool calling ---

// ToolCall is the model asking us to run one of the tools.
type ToolCallFunction struct {
	Name      string                 `json:"name"`
	Arguments map[string]interface{} `json:"arguments"`
}
type ToolCall struct {
	ID       string           `json:"id,omitempty"` // set by cloud providers; needed to match results to calls
	Function ToolCallFunction `json:"function"`
}

// ToolDef describes one tool to the model (name, what it does, its parameters).
type ToolDefFunction struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters"`
}
type ToolDef struct {
	Type     string          `json:"type"`
	Function ToolDefFunction `json:"function"`
}
type OllamaShowRes struct {
	Capabilities []string               `json:"capabilities"`
	ModelInfo    map[string]interface{} `json:"model_info"`
}

// --- Config & App Models ---
type Config struct {
	SystemPrompt  string   `json:"system_prompt"`
	Temperature   *float64 `json:"temperature,omitempty"` // nil = model default
	TopP          *float64 `json:"top_p,omitempty"`
	TopK          *int     `json:"top_k,omitempty"`
	NumCtx        int      `json:"num_ctx,omitempty"`        // 0 = Ollama default
	Backend       string   `json:"backend,omitempty"`        // "ollama" (default), "openrouter" or "openai"
	OpenRouterKey string   `json:"openrouter_key,omitempty"` // plain text; the config file is only readable by you
	OpenAIKey     string   `json:"openai_key,omitempty"`
}

type ChatMessage struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	Thinking   string     `json:"thinking,omitempty"`
	Context    string     `json:"context,omitempty"`    // text of files attached to this user message
	Elapsed    string     `json:"elapsed,omitempty"`    // how long an AI reply took (shown under it)
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"` // tools the AI asked for in this message
	ToolName   string     `json:"tool_name,omitempty"`  // for "Tool" messages: which tool produced the result
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type Attachment struct {
	Name    string
	Path    string
	Text    string
	IsImage bool
	Base64  string
}

type state int

const (
	stateLoading state = iota
	stateSelectModel
	stateHostInput
	stateChat
	stateHistory
	stateSettings
	stateFileAttach
	stateAttachmentList
	stateModelPull
	stateExplorer
	stateAPIKeys
	stateError
	stateExiting
)

// The steps of the "pull a model" screen.
type pullPhase int

const (
	pullInput         pullPhase = iota // typing the model name and tag
	pullChecking                       // asking the Ollama library whether it exists
	pullCheckingSpace                  // asking the disk how much room is free
	pullConfirm                        // found, enough space: waiting for y/n
	pullBlocked                        // not enough space: download is refused
	pullDownloading                    // downloading, showing the progress bar
)

// --- UI Styles ---
var (
	colorPurple = lipgloss.Color("135")
	colorCyan   = lipgloss.Color("81")
	colorGray   = lipgloss.Color("240")
	colorGreen  = lipgloss.Color("42")
	colorRed    = lipgloss.Color("196")
	colorYellow = lipgloss.Color("220")

	userLabelStyle = lipgloss.NewStyle().Foreground(colorCyan).Bold(true)
	aiLabelStyle   = lipgloss.NewStyle().Foreground(colorPurple).Bold(true)

	headerStyle   = lipgloss.NewStyle().Foreground(colorGray).Border(lipgloss.NormalBorder(), false, false, true, false).Padding(0, 1)
	textareaStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colorGray).Padding(0, 2)
	statusStyle   = lipgloss.NewStyle().Foreground(colorGray).Padding(0, 1)
)
