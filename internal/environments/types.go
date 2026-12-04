package environments

import "time"

// EnvKind classifies a deployment/runtime environment.
type EnvKind string

const (
	KindProd    EnvKind = "prod"
	KindStaging EnvKind = "staging"
	KindDev     EnvKind = "dev"
	KindQA      EnvKind = "qa"
	KindCustom  EnvKind = "custom"
)

// DBAccessMode defines how Zenit Ops connects to an environment's PostgreSQL database.
type DBAccessMode string

const (
	DBAccessDirect     DBAccessMode = "direct"
	DBAccessSSHTunnel  DBAccessMode = "ssh_tunnel"
	DBAccessSSHK8sExec DBAccessMode = "ssh_k8s_exec"
)

// PasswordMask is the canonical masked placeholder returned by Redacted() and recognized on Update().
const PasswordMask = "••••••••"

// Credential stores a test or operator account for browser tests and agent context.
// Raw passwords are persisted locally with 0600 permissions inside ~/.zenit-ops/environments/
// and masked via Redacted() for API/MCP responses.
type Credential struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	Role          string `json:"role,omitempty"`
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
	HasPassword   bool   `json:"hasPassword"`
	ClearPassword bool   `json:"clearPassword,omitempty"`
	LoginURL      string `json:"loginUrl,omitempty"`
	Context       string `json:"context,omitempty"`
}

// Redacted returns a safe copy of the credential with Password masked and HasPassword populated.
func (c Credential) Redacted() Credential {
	out := c
	out.ClearPassword = false
	if out.Password != "" {
		out.HasPassword = true
		out.Password = PasswordMask
	} else if out.HasPassword {
		out.Password = PasswordMask
	}
	return out
}

// KnowledgeEntry captures persistent environment-specific operational, auth, DB, or testing knowledge.
type KnowledgeEntry struct {
	ID        string    `json:"id"`
	Category  string    `json:"category"` // auth, architecture, database, testing, incident, general
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Tags      []string  `json:"tags,omitempty"`
	Source    string    `json:"source,omitempty"` // user, agent, browser
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// DatabaseConfig holds connection settings for an environment's PostgreSQL database.
type DatabaseConfig struct {
	Enabled        bool         `json:"enabled"`
	Engine         string       `json:"engine,omitempty"` // default: "postgres"
	AccessMode     DBAccessMode `json:"accessMode,omitempty"`
	Host           string       `json:"host,omitempty"`
	Port           int          `json:"port,omitempty"` // default: 5432
	Database       string       `json:"database,omitempty"`
	Username       string       `json:"username,omitempty"`
	Password       string       `json:"password,omitempty"`
	HasPassword    bool         `json:"hasPassword"`
	ClearPassword  bool         `json:"clearPassword,omitempty"`
	SSLMode        string       `json:"sslMode,omitempty"` // default: "prefer"
	ReadOnly       bool         `json:"readOnly"`
	SSHHostID      string       `json:"sshHostId,omitempty"`
	K8sService     string       `json:"k8sService,omitempty"`
	K8sPodSelector string       `json:"k8sPodSelector,omitempty"`
	K8sContainer   string       `json:"k8sContainer,omitempty"`
	Notes          string       `json:"notes,omitempty"`
}

// Redacted returns a safe copy of the database configuration with Password masked.
func (d DatabaseConfig) Redacted() DatabaseConfig {
	out := d
	out.ClearPassword = false
	if out.Password != "" {
		out.HasPassword = true
		out.Password = PasswordMask
	} else if out.HasPassword {
		out.Password = PasswordMask
	}
	return out
}

// ResourceLink connects an environment to repositories, K8s services, SSH hosts, URLs, DBs, or peer environments.
type ResourceLink struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"` // repo, k8s_service, ssh_host, url, database, environment
	Label       string `json:"label"`
	Target      string `json:"target"`
	Description string `json:"description,omitempty"`
}

// Environment describes a freely configurable workspace environment (prod, staging, dev, qa, custom)
// including K8s namespace, browser-test context, credentials, PostgreSQL connection, knowledge base, and links.
type Environment struct {
	ID            string           `json:"id"`
	WorkspaceID   string           `json:"workspaceId"`
	Name          string           `json:"name"`
	Slug          string           `json:"slug"`
	Kind          EnvKind          `json:"kind"`
	Description   string           `json:"description,omitempty"`
	Protected     bool             `json:"protected"`
	KubeContext   string           `json:"kubeContext,omitempty"`
	KubeNamespace string           `json:"kubeNamespace,omitempty"`
	BaseURL       string           `json:"baseUrl,omitempty"`
	HealthURL     string           `json:"healthUrl,omitempty"`
	LoginURL      string           `json:"loginUrl,omitempty"`
	TestRoutes    []string         `json:"testRoutes,omitempty"`
	Credentials   []Credential     `json:"credentials,omitempty"`
	Database      DatabaseConfig   `json:"database"`
	Knowledge     []KnowledgeEntry `json:"knowledge,omitempty"`
	Links         []ResourceLink   `json:"links,omitempty"`
	CreatedAt     time.Time        `json:"createdAt"`
	UpdatedAt     time.Time        `json:"updatedAt"`
}

// Clone returns a deep copy of the Environment (preserving raw passwords for internal use).
func (e Environment) Clone() Environment {
	out := e
	if e.TestRoutes != nil {
		out.TestRoutes = append([]string(nil), e.TestRoutes...)
	}
	if e.Credentials != nil {
		out.Credentials = make([]Credential, len(e.Credentials))
		copy(out.Credentials, e.Credentials)
	}
	if e.Knowledge != nil {
		out.Knowledge = make([]KnowledgeEntry, len(e.Knowledge))
		for i, k := range e.Knowledge {
			if k.Tags != nil {
				k.Tags = append([]string(nil), k.Tags...)
			}
			out.Knowledge[i] = k
		}
	}
	if e.Links != nil {
		out.Links = make([]ResourceLink, len(e.Links))
		copy(out.Links, e.Links)
	}
	return out
}

// Redacted returns a safe deep copy of the Environment with all credential and DB passwords masked.
func (e Environment) Redacted() Environment {
	out := e.Clone()
	for i := range out.Credentials {
		out.Credentials[i] = out.Credentials[i].Redacted()
	}
	out.Database = out.Database.Redacted()
	return out
}

// DBQueryResult captures the structured result of a PostgreSQL query execution.
type DBQueryResult struct {
	OK         bool       `json:"ok"`
	AccessPath string     `json:"accessPath,omitempty"`
	Columns    []string   `json:"columns,omitempty"`
	Rows       [][]string `json:"rows,omitempty"`
	RowCount   int        `json:"rowCount"`
	DurationMs int64      `json:"durationMs"`
	Truncated  bool       `json:"truncated,omitempty"`
	RawOutput  string     `json:"rawOutput,omitempty"`
	Error      string     `json:"error,omitempty"`
}

// DBTableInfo summarizes a PostgreSQL table/view returned by ListPostgresTables.
type DBTableInfo struct {
	Schema      string `json:"schema"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	RowEstimate string `json:"rowEstimate,omitempty"`
}
