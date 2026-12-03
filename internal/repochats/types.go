package repochats

import "time"

const (
	// StatusIdle indicates no turn is currently running for this repo chat session.
	StatusIdle = "IDLE"
	// StatusRunning indicates an agent turn is actively streaming in this repo chat session.
	StatusRunning = "RUNNING"
	// StatusError indicates the most recent agent turn ended with an error.
	StatusError = "ERROR"
)

// ToolCall represents a single tool invocation observed while streaming an assistant reply.
type ToolCall struct {
	Name      string    `json:"name"`
	Detail    string    `json:"detail,omitempty"`
	Status    string    `json:"status,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// QuestionOption represents a selectable answer option for an interactive clarifying question.
type QuestionOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Recommended bool   `json:"recommended,omitempty"`
}

// ChatQuestion represents a structured or Markdown-extracted clarifying question from an assistant turn.
type ChatQuestion struct {
	ID          string           `json:"id"`
	Header      string           `json:"header,omitempty"`
	Question    string           `json:"question"`
	MultiSelect bool             `json:"multiSelect,omitempty"`
	Source      string           `json:"source"` // "tool" | "markdown"
	Options     []QuestionOption `json:"options"`
	Answered    bool             `json:"answered,omitempty"`
	AnswerText  string           `json:"answerText,omitempty"`
}

// QuestionAnswerInput captures a user's selected option labels and/or custom text for a single question.
type QuestionAnswerInput struct {
	QuestionID     string   `json:"questionId"`
	Question       string   `json:"question,omitempty"`
	SelectedLabels []string `json:"selectedLabels,omitempty"`
	CustomText     string   `json:"customText,omitempty"`
}

// AnswerRequest submits structured answers (or a raw override message) for pending questions on one layer.
type AnswerRequest struct {
	Answers    []QuestionAnswerInput `json:"answers"`
	RawMessage string                `json:"rawMessage,omitempty"`
	Provider   string                `json:"provider,omitempty"`
	Model      string                `json:"model,omitempty"`
	Effort     string                `json:"effort,omitempty"`
}

// BatchAnswerItem pairs a target layer ID with its structured question answers for a parallel batch reply.
type BatchAnswerItem struct {
	LayerID    string                `json:"layerId"`
	Answers    []QuestionAnswerInput `json:"answers"`
	RawMessage string                `json:"rawMessage,omitempty"`
}

// BatchAnswerRequest submits per-layer question answers across multiple repo chat sessions in parallel.
type BatchAnswerRequest struct {
	Items    []BatchAnswerItem `json:"items"`
	Provider string            `json:"provider,omitempty"`
	Model    string            `json:"model,omitempty"`
	Effort   string            `json:"effort,omitempty"`
}

// Message represents a single user, assistant, or system message in a persistent repo chat.
type Message struct {
	ID          string         `json:"id"`
	Role        string         `json:"role"` // "user" | "assistant" | "system"
	Content     string         `json:"content"`
	ToolCalls   []ToolCall     `json:"toolCalls,omitempty"`
	Questions   []ChatQuestion `json:"questions,omitempty"`
	Provider    string         `json:"provider,omitempty"`
	Model       string         `json:"model,omitempty"`
	Tokens      int64          `json:"tokens,omitempty"`
	CostUSD     float64        `json:"costUsd,omitempty"`
	DurationSec float64        `json:"durationSec,omitempty"`
	Error       string         `json:"error,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
}

// Session represents a persistent per-repository (or Steuerer-Hub) chat thread with native
// provider session resumption and a ready-to-run interactive terminal command.
type Session struct {
	ID                string         `json:"id"`
	WorkspaceID       string         `json:"workspaceId"`
	LayerID           string         `json:"layerId"`
	RepoName          string         `json:"repoName"`
	RepoPath          string         `json:"repoPath"`
	Role              string         `json:"role"`
	ReadOnly          bool           `json:"readOnly,omitempty"`
	Provider          string         `json:"provider"`
	Model             string         `json:"model,omitempty"`
	Effort            string         `json:"effort,omitempty"`
	ProviderSessionID string         `json:"providerSessionId,omitempty"`
	Status            string         `json:"status"` // "IDLE" | "RUNNING" | "ERROR"
	ActiveMessageID   string         `json:"activeMessageId,omitempty"`
	LastError         string         `json:"lastError,omitempty"`
	Messages          []Message      `json:"messages"`
	PendingQuestions  []ChatQuestion `json:"pendingQuestions,omitempty"`
	TotalTokens       int64          `json:"totalTokens,omitempty"`
	TotalCostUSD      float64        `json:"totalCostUsd,omitempty"`
	ResumeCommand     string         `json:"resumeCommand"`
	UpdatedAt         time.Time      `json:"updatedAt"`
	CreatedAt         time.Time      `json:"createdAt"`
}

// SendRequest sends a chat message to one or more repository chat sessions in parallel.
type SendRequest struct {
	LayerIDs     []string `json:"layerIds,omitempty"`
	Message      string   `json:"message"`
	Provider     string   `json:"provider,omitempty"`
	Model        string   `json:"model,omitempty"`
	Effort       string   `json:"effort,omitempty"`
	ResetSession bool     `json:"resetSession,omitempty"`
}

// TerminalLaunchResult reports the outcome of launching (or preparing) a native interactive
// terminal session to continue a repo chat directly in the CLI.
type TerminalLaunchResult struct {
	LayerID           string `json:"layerId"`
	RepoName          string `json:"repoName"`
	RepoPath          string `json:"repoPath"`
	Provider          string `json:"provider"`
	ProviderSessionID string `json:"providerSessionId,omitempty"`
	Command           string `json:"command"`
	Launched          bool   `json:"launched"`
	Terminal          string `json:"terminal,omitempty"`
	Error             string `json:"error,omitempty"`
}

func cloneQuestions(src []ChatQuestion) []ChatQuestion {
	if len(src) == 0 {
		return nil
	}
	out := make([]ChatQuestion, len(src))
	for i, q := range src {
		if len(q.Options) > 0 {
			opts := make([]QuestionOption, len(q.Options))
			copy(opts, q.Options)
			q.Options = opts
		} else {
			q.Options = []QuestionOption{}
		}
		out[i] = q
	}
	return out
}

func cloneSession(s *Session) Session {
	if s == nil {
		return Session{Messages: []Message{}}
	}
	cp := *s
	if len(s.Messages) == 0 {
		cp.Messages = []Message{}
	} else {
		cp.Messages = make([]Message, len(s.Messages))
		for i, m := range s.Messages {
			if len(m.ToolCalls) > 0 {
				tcs := make([]ToolCall, len(m.ToolCalls))
				copy(tcs, m.ToolCalls)
				m.ToolCalls = tcs
			}
			if len(m.Questions) > 0 {
				m.Questions = cloneQuestions(m.Questions)
			} else {
				m.Questions = nil
			}
			cp.Messages[i] = m
		}
	}
	if len(s.PendingQuestions) > 0 {
		cp.PendingQuestions = cloneQuestions(s.PendingQuestions)
	} else {
		cp.PendingQuestions = nil
	}
	return cp
}
