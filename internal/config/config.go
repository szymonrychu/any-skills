// Package config defines the typed configuration, its loaders and validation.
package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Config is the single source of truth for every setting.
type Config struct {
	DataDir  string   `koanf:"data_dir" yaml:"data_dir"` // Directory for the default sqlite database and per-tenant database files.
	Database Database `koanf:"database" yaml:"database"` // Store selection.
	Log      Log      `koanf:"log" yaml:"log"`           // Logging.
	Auth     Auth     `koanf:"auth" yaml:"auth"`         // Authentication.
	Tenancy  Tenancy  `koanf:"tenancy" yaml:"tenancy"`   // Tenant derivation.
	Access   Access   `koanf:"access" yaml:"access"`     // Role groups; a tenant's own access block overrides it when non-empty.
	Local    Local    `koanf:"local" yaml:"local"`       // Local command identity.
	Remote   Remote   `koanf:"remote" yaml:"remote"`     // Remote instance.
	Server   Server   `koanf:"server" yaml:"server"`     // HTTP server.
	UI       UI       `koanf:"ui" yaml:"ui"`             // Web UI.
	RAG      RAG      `koanf:"rag" yaml:"rag"`           // any-rag push target.
}

// ErrInvalid marks an error caused by invalid configuration; the CLI maps it to
// the config exit code (78) wherever it surfaces.
var ErrInvalid = errors.New("invalid config")

// Database selects the store: sqlite or postgres.
type Database struct {
	Driver string `koanf:"driver" yaml:"driver"` // Store backend: sqlite or postgres.
	URL    string `koanf:"url" yaml:"url"`       // Database URL; a sqlite file: URL or a postgres:// URL.
}

// Log configures the stderr logger.
type Log struct {
	Level  string `koanf:"level" yaml:"level"`   // Log level: debug, info, warn or error.
	Format string `koanf:"format" yaml:"format"` // Log format: text or json.
}

// Auth configures OIDC and claim mapping.
type Auth struct {
	OIDC   OIDC   `koanf:"oidc" yaml:"oidc"`     // OIDC identity provider.
	Claims Claims `koanf:"claims" yaml:"claims"` // Claim mapping.
}

// OIDC identifies the identity provider.
type OIDC struct {
	Issuer   string `koanf:"issuer" yaml:"issuer"`       // OIDC issuer URL (https, or http on a loopback host); empty disables token authentication.
	Audience string `koanf:"audience" yaml:"audience"`   // Expected token audience.
	ClientID string `koanf:"client_id" yaml:"client_id"` // Client ID used by login and the UI.
}

// Claims names the token claim that carries groups and how they are renamed.
type Claims struct {
	Groups       string            `koanf:"groups" yaml:"groups"`               // Token claim that carries the group names: a top-level claim name, else a dotted path such as realm_access.roles.
	GroupsPrefix string            `koanf:"groups_prefix" yaml:"groups_prefix"` // Prefix stripped from group names that carry it, before groups_map applies.
	GroupsMap    map[string]string `koanf:"groups_map" yaml:"groups_map"`       // Renames token groups to the group names used in access blocks; a target may not be empty or "*".
}

// Tenancy configures tenant derivation.
type Tenancy struct {
	DefaultTenant string         `koanf:"default_tenant" yaml:"default_tenant"` // Tenant used when no tenants are declared.
	Tenants       []TenantConfig `koanf:"tenants" yaml:"tenants"`               // Tenants declared in config, merged by name across layers; a caller selects one of those its groups admit; enabled: false removes one.
}

// TenantConfig declares one tenant and the groups admitted to it.
type TenantConfig struct {
	Name   string   `koanf:"name" yaml:"name"`     // Tenant id: lowercase letters, digits, - and _, at most 64 characters; unique.
	Groups []string `koanf:"groups" yaml:"groups"` // Token groups admitted to the tenant; at least one, never *.
	Access Access   `koanf:"access" yaml:"access"` // Role groups within the tenant; an empty block falls back to the top-level access block.
}

// Access names the groups holding each role. Admins hold every role.
type Access struct {
	Readers   []string `koanf:"readers" yaml:"readers"`     // Groups allowed to read specs, documents and tasks.
	Writers   []string `koanf:"writers" yaml:"writers"`     // Groups allowed to create and change specs, documents and tasks.
	Approvers []string `koanf:"approvers" yaml:"approvers"` // Groups allowed to approve or reject a spec in review.
	Admins    []string `koanf:"admins" yaml:"admins"`       // Groups with every role.
}

// IsZero reports whether no group is set in any role.
func (a Access) IsZero() bool {
	return len(a.Readers)+len(a.Writers)+len(a.Approvers)+len(a.Admins) == 0
}

// Local is the identity used by local, unauthenticated commands.
type Local struct {
	Principal Principal `koanf:"principal" yaml:"principal"` // Identity of local, unauthenticated commands.
}

// Principal is a subject with group memberships.
type Principal struct {
	Subject string   `koanf:"subject" yaml:"subject"` // Subject name.
	Groups  []string `koanf:"groups" yaml:"groups"`   // Group memberships; * (local only) matches every role group and is rejected everywhere else.
}

// Remote points the CLI at a remote instance when URL is set.
type Remote struct {
	URL   string `koanf:"url" yaml:"url"`     // Base URL of a remote any-skills instance; when set, commands run against it.
	Token string `koanf:"token" yaml:"token"` // Bearer token sent to the remote; normally set through ANY_SKILLS_REMOTE__TOKEN.
}

// Server configures the HTTP listener and the roles it serves.
type Server struct {
	Listen    string   `koanf:"listen" yaml:"listen"`         // HTTP listen address.
	Roles     []string `koanf:"roles" yaml:"roles"`           // Roles the server runs: api, mcp, ui, worker.
	PublicURL string   `koanf:"public_url" yaml:"public_url"` // Externally visible base URL, used in OAuth metadata and links.
}

// Has reports whether the server runs role r.
func (s Server) Has(r Role) bool { return slices.Contains(s.Roles, string(r)) }

// UI configures the web UI.
type UI struct {
	SessionKey string `koanf:"session_key" yaml:"session_key"` // Secret that signs UI session cookies, at least 32 characters; normally ANY_SKILLS_UI_SESSION_KEY.
}

// RAG configures pushing rendered specs and tasks into an any-rag instance.
type RAG struct {
	URL          string        `koanf:"url" yaml:"url"`                     // Base URL of the any-rag instance; required by the worker role and rag push.
	Token        string        `koanf:"token" yaml:"token"`                 // Bearer token sent to any-rag; normally set through ANY_SKILLS_RAG__TOKEN. Refused with an http rag.url other than loopback.
	TokenURL     string        `koanf:"token_url" yaml:"token_url"`         // OAuth token endpoint for the client credentials grant; with client_id and client_secret, replaces token.
	ClientID     string        `koanf:"client_id" yaml:"client_id"`         // OAuth client id for the client credentials grant.
	ClientSecret string        `koanf:"client_secret" yaml:"client_secret"` // OAuth client secret; normally set through ANY_SKILLS_RAG__CLIENT_SECRET. Exclusive with token; refused with an http rag.url or token_url other than loopback.
	Collection   string        `koanf:"collection" yaml:"collection"`       // any-rag collection the rendered documents are uploaded to.
	Interval     time.Duration `koanf:"interval" yaml:"interval"`           // Pause between worker pushes, at least 1s.
}

// Default returns the configuration used when nothing else is set.
func Default() Config {
	return Config{
		DataDir:  defaultDataDir(),
		Database: Database{Driver: "sqlite"},
		Log:      Log{Level: "info", Format: "text"},
		Auth:     Auth{Claims: Claims{Groups: "groups"}},
		Tenancy:  Tenancy{DefaultTenant: "default"},
		Local:    Local{Principal: Principal{Subject: "local", Groups: []string{"*"}}},
		Server:   Server{Listen: "127.0.0.1:8080", Roles: []string{string(RoleAPI), string(RoleMCP), string(RoleUI)}},
		UI:       UI{SessionKey: varOpen + envSessionKey + "}"},
		RAG:      RAG{Collection: "skills", Interval: 30 * time.Second},
	}
}

func defaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", "any-skills")
	}
	return filepath.Join(home, ".local", "share", "any-skills")
}

// Role is one thing a server instance does.
type Role string

// Server roles.
const (
	RoleAPI    Role = "api"
	RoleMCP    Role = "mcp"
	RoleUI     Role = "ui"
	RoleWorker Role = "worker"
)
