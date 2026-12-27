package snapshot

import (
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/apistudio"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

// BundleSchemaVersion identifies the portable team snapshot format version.
const BundleSchemaVersion = "zenit-ops-blueprint/v1"

// WorkspaceBundle is a 100% secret-free portable JSON snapshot of a Zenit Ops workspace setup
// (policies, pinned ADRs/memory, custom services, API requests, layers) ready for team sharing or backup.
type WorkspaceBundle struct {
	SchemaVersion  string                          `json:"schemaVersion"`
	ExportedAt     time.Time                       `json:"exportedAt"`
	SourceVersion  string                          `json:"sourceVersion"`
	WorkspaceName  string                          `json:"workspaceName"`
	Group          string                          `json:"group,omitempty"`
	Description    string                          `json:"description,omitempty"`
	DefaultProv    string                          `json:"defaultProvider,omitempty"`
	Policy         config.PolicyConfig             `json:"policy"`
	Layers         []PortableLayer                 `json:"layers"`
	PinnedMemory   []memory.Entry                  `json:"pinnedMemory"`
	CustomServices []devstack.CreateServiceRequest `json:"customServices"`
	SavedRequests  []apistudio.SavedRequest        `json:"savedRequests"`
	RedactedNotes  []string                        `json:"redactedNotes"`
}

// PortableLayer stores relative path & role metadata without leaking machine-specific absolute paths.
type PortableLayer struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Role          string   `json:"role"`
	RelativePath  string   `json:"relativePath"`
	Provider      string   `json:"provider,omitempty"`
	Model         string   `json:"model,omitempty"`
	Effort        string   `json:"effort,omitempty"`
	DefaultBranch string   `json:"defaultBranch,omitempty"`
	PostHook      string   `json:"postHook,omitempty"`
	ContractFile  string   `json:"contractFile,omitempty"`
	Triggers      []string `json:"triggers,omitempty"`
	UseWorktree   bool     `json:"useWorktree,omitempty"`
}

// ImportRequest controls what parts of a WorkspaceBundle to merge into an existing workspace.
type ImportRequest struct {
	Bundle            WorkspaceBundle `json:"bundle"`
	ImportPolicy      bool            `json:"importPolicy"`
	ImportMemory      bool            `json:"importMemory"`
	ImportServices    bool            `json:"importServices"`
	ImportAPIRequests bool            `json:"importApiRequests"`
	ImportLayers      bool            `json:"importLayers,omitempty"`
	ImportMetadata    bool            `json:"importMetadata,omitempty"`
	DryRun            bool            `json:"dryRun,omitempty"`
}

// ImportResult summarizes a team blueprint import (or dry-run preview).
type ImportResult struct {
	DryRun          bool     `json:"dryRun"`
	PolicyUpdated   bool     `json:"policyUpdated"`
	LayersImported  int      `json:"layersImported,omitempty"`
	MetadataUpdated bool     `json:"metadataUpdated,omitempty"`
	MemoryImported  int      `json:"memoryImported"`
	MemorySkipped   int      `json:"memorySkipped"`
	ServicesAdded   int      `json:"servicesAdded"`
	RequestsAdded   int      `json:"requestsAdded"`
	RequestsSkipped int      `json:"requestsSkipped,omitempty"`
	Warnings        []string `json:"warnings"`
	Message         string   `json:"message"`
}
