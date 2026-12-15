// Package declarative manages declarative Relay configuration manifests (relay.yaml).
package declarative

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"gopkg.in/yaml.v3"

	"github.com/abn/relay/internal/auth"
	"github.com/abn/relay/internal/dataplane"
	"github.com/abn/relay/internal/store"
	"github.com/abn/relay/internal/store/gen"
)

var appNameRegex = regexp.MustCompile(`^[a-z0-9\-_]{3,256}$`)

// Config represents a declarative Relay configuration document.
type Config struct {
	Version      string               `yaml:"version"`
	Organisation string               `yaml:"organisation,omitempty"`
	DomainClaims []DomainClaim        `yaml:"domain_claims,omitempty"`
	Applications []Application        `yaml:"applications,omitempty"`
	AlertRules   []AlertRule          `yaml:"alert_rules,omitempty"`
	DataPlanes   map[string]DataPlane `yaml:"data_plane,omitempty"`
}

// DomainClaim represents an organisation domain claim. It does not carry a
// role: claim enrollment always assigns the viewer role.
type DomainClaim struct {
	Domain string `yaml:"domain"`
}

// NormalizeDomain trims and lowercases a domain claim and validates that it is
// a bare domain name. CLI commands and manifests share this rule.
func NormalizeDomain(raw string) (string, error) {
	domain := strings.ToLower(strings.TrimSpace(raw))
	if domain == "" {
		return "", errors.New("domain is required")
	}
	if strings.IndexFunc(domain, unicode.IsSpace) >= 0 {
		return "", fmt.Errorf("invalid domain %q: must not contain whitespace", raw)
	}
	if strings.Contains(domain, ":") {
		return "", fmt.Errorf("invalid domain %q: must not include a scheme", raw)
	}
	if strings.ContainsAny(domain, "/\\") {
		return "", fmt.Errorf("invalid domain %q: must not include a path", raw)
	}
	if strings.Contains(domain, "@") {
		return "", fmt.Errorf("invalid domain %q: must not include '@'", raw)
	}
	if !strings.Contains(domain, ".") {
		return "", fmt.Errorf("invalid domain %q: must contain a dot", raw)
	}
	return domain, nil
}

func normalizedDomainClaims(claims []DomainClaim) ([]string, error) {
	seen := make(map[string]bool, len(claims))
	domains := make([]string, 0, len(claims))
	for _, claim := range claims {
		domain, err := NormalizeDomain(claim.Domain)
		if err != nil {
			return nil, err
		}
		if seen[domain] {
			return nil, fmt.Errorf("duplicate domain claim %q", domain)
		}
		seen[domain] = true
		domains = append(domains, domain)
	}
	return domains, nil
}

// Application represents an application definition.
type Application struct {
	Name                string `yaml:"name"`
	Description         string `yaml:"description,omitempty"`
	StuckSLASecs        int32  `yaml:"stuck_sla_secs,omitempty"`
	ExecutorTimeoutSecs int64  `yaml:"executor_timeout_secs,omitempty"`
}

// AlertRule represents a declarative alerting rule.
type AlertRule struct {
	App             string         `yaml:"app"`
	RuleType        string         `yaml:"rule_type"`
	ReceivingApp    string         `yaml:"receiving_app,omitempty"`
	MinIntervalSecs int32          `yaml:"min_interval_secs,omitempty"`
	Metadata        map[string]any `yaml:"metadata,omitempty"`
}

// ConnectionSource specifies dynamic resolution of a secret connection string.
type ConnectionSource struct {
	Env  string `yaml:"env,omitempty"`
	File string `yaml:"file,omitempty"`
}

// DataPlane defines data-plane connection settings for an application.
type DataPlane struct {
	ConnectionURL        string            `yaml:"connection_url,omitempty"`
	ConnectionStringFrom *ConnectionSource `yaml:"connection_string_from,omitempty"`
	Mode                 string            `yaml:"mode,omitempty"`
	Integration          string            `yaml:"integration,omitempty"`
	StatementTimeoutSecs int               `yaml:"statement_timeout_secs,omitempty"`
	MaxConnections       int               `yaml:"max_connections,omitempty"`
}

// ResolveConnectionURL resolves the connection URL expanding environment variables or reading secret files.
func (dp *DataPlane) ResolveConnectionURL() (string, error) {
	if dp.ConnectionStringFrom != nil {
		if dp.ConnectionStringFrom.Env != "" {
			val := os.Getenv(dp.ConnectionStringFrom.Env)
			if val == "" {
				return "", fmt.Errorf("environment variable %q is not set", dp.ConnectionStringFrom.Env)
			}
			return val, nil
		}
		if dp.ConnectionStringFrom.File != "" {
			b, err := os.ReadFile(dp.ConnectionStringFrom.File)
			if err != nil {
				return "", fmt.Errorf("reading secret file %q: %w", dp.ConnectionStringFrom.File, err)
			}
			return strings.TrimSpace(string(b)), nil
		}
	}
	if dp.ConnectionURL != "" {
		return os.ExpandEnv(dp.ConnectionURL), nil
	}
	return "", errors.New("neither connection_url nor connection_string_from provided")
}

func resolveDestinations(meta map[string]any) (map[string]any, error) {
	if meta == nil {
		return nil, nil
	}
	destsRaw, ok := meta["destinations"]
	if !ok {
		return meta, nil
	}
	destsSlice, ok := destsRaw.([]any)
	if !ok {
		return meta, nil
	}
	newMeta := make(map[string]any, len(meta))
	for k, v := range meta {
		newMeta[k] = v
	}
	var resolvedDests []any
	for _, dRaw := range destsSlice {
		dMap, ok := dRaw.(map[string]any)
		if !ok {
			resolvedDests = append(resolvedDests, dRaw)
			continue
		}
		newDMap := make(map[string]any, len(dMap))
		for k, v := range dMap {
			newDMap[k] = v
		}
		if sfRaw, ok := dMap["secret_from"]; ok {
			var cs ConnectionSource
			sfBytes, _ := json.Marshal(sfRaw)
			if err := json.Unmarshal(sfBytes, &cs); err == nil {
				if cs.Env != "" {
					val := os.Getenv(cs.Env)
					if val == "" {
						return nil, fmt.Errorf("environment variable %q is not set", cs.Env)
					}
					newDMap["secret"] = val
				} else if cs.File != "" {
					b, err := os.ReadFile(cs.File)
					if err != nil {
						return nil, fmt.Errorf("reading secret file %q: %w", cs.File, err)
					}
					newDMap["secret"] = strings.TrimSpace(string(b))
				}
				delete(newDMap, "secret_from")
			}
		}
		resolvedDests = append(resolvedDests, newDMap)
	}
	newMeta["destinations"] = resolvedDests
	return newMeta, nil
}

// DiffAction indicates the change action for a resource.
type DiffAction string

const (
	ActionCreate    DiffAction = "CREATE"
	ActionUnchanged DiffAction = "UNCHANGED"
	ActionDelete    DiffAction = "DELETE"
)

// DiffItem describes a single difference between desired and actual state.
type DiffItem struct {
	Action  DiffAction
	Kind    string
	Name    string
	Details string
}

// Plan holds the set of reconciliation actions.
type Plan struct {
	Items         []DiffItem
	GeneratedKeys map[string]string
}

// Summary returns a short summary of plan actions.
func (p *Plan) Summary() string {
	var creates, deletes, unchanged int
	for _, item := range p.Items {
		switch item.Action {
		case ActionCreate:
			creates++
		case ActionDelete:
			deletes++
		case ActionUnchanged:
			unchanged++
		}
	}
	return fmt.Sprintf("Plan: %d to create, %d to delete, %d unchanged.", creates, deletes, unchanged)
}

func (p *Plan) String() string {
	var b strings.Builder
	for _, item := range p.Items {
		var sym string
		switch item.Action {
		case ActionCreate:
			sym = "+"
		case ActionDelete:
			sym = "-"
		case ActionUnchanged:
			sym = " "
		}
		if item.Details != "" {
			fmt.Fprintf(&b, "%s [%s] %s (%s): %s\n", sym, item.Action, item.Kind, item.Name, item.Details)
		} else {
			fmt.Fprintf(&b, "%s [%s] %s (%s)\n", sym, item.Action, item.Kind, item.Name)
		}
	}
	return b.String()
}

// Parse decodes YAML data into a Config.
func Parse(data []byte) (*Config, error) {
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing configuration yaml: %w", err)
	}
	if cfg.Organisation == "" {
		cfg.Organisation = "default"
	}
	for i := range cfg.DomainClaims {
		cfg.DomainClaims[i].Domain = strings.ToLower(strings.TrimSpace(cfg.DomainClaims[i].Domain))
	}
	return &cfg, nil
}

// LoadFile reads and parses a YAML file from the filesystem.
func LoadFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading file %s: %w", path, err)
	}
	cfg, err := Parse(data)
	if err != nil {
		return nil, err
	}
	if err := Validate(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate checks configuration invariants.
func Validate(cfg *Config) error {
	if cfg.Version != "1" && cfg.Version != "v1" {
		return fmt.Errorf("unsupported configuration version %q, expected '1'", cfg.Version)
	}

	domains, err := normalizedDomainClaims(cfg.DomainClaims)
	if err != nil {
		return err
	}
	for i, domain := range domains {
		cfg.DomainClaims[i].Domain = domain
	}

	appSet := make(map[string]bool)
	for _, app := range cfg.Applications {
		if !appNameRegex.MatchString(app.Name) {
			return fmt.Errorf("invalid application name %q: must match %s", app.Name, appNameRegex.String())
		}
		if appSet[app.Name] {
			return fmt.Errorf("duplicate application name %q", app.Name)
		}
		appSet[app.Name] = true
	}

	for _, rule := range cfg.AlertRules {
		if rule.App == "" {
			return errors.New("alert rule missing required field 'app'")
		}
		if !appSet[rule.App] {
			return fmt.Errorf("alert rule refers to unknown application %q", rule.App)
		}
		if rule.ReceivingApp != "" && !appSet[rule.ReceivingApp] {
			return fmt.Errorf("alert rule receiving_app %q not found in configuration", rule.ReceivingApp)
		}
		switch rule.RuleType {
		case "UnresponsiveApplication", "WorkflowFailure", "SlowQueue":
			// valid
		default:
			return fmt.Errorf("unknown alert rule type %q: must be WorkflowFailure, SlowQueue, or UnresponsiveApplication", rule.RuleType)
		}
	}

	for appName, dp := range cfg.DataPlanes {
		if dp.Integration != "attached" && dp.ConnectionURL == "" && dp.ConnectionStringFrom == nil {
			return fmt.Errorf("data_plane for app %q requires connection_url or connection_string_from", appName)
		}
		if dp.Mode != "" && dp.Mode != "read" && dp.Mode != "read-write" {
			return fmt.Errorf("invalid data_plane mode %q for app %q (must be 'read' or 'read-write')", dp.Mode, appName)
		}
		if dp.Integration != "" && !dataplane.Integration(dp.Integration).Valid() {
			return fmt.Errorf("invalid data_plane integration %q for app %q (must be 'hybrid', 'direct', or 'attached')", dp.Integration, appName)
		}
	}

	return nil
}

// Diff compares the desired configuration with current database state.
func Diff(ctx context.Context, s *store.Store, cfg *Config) (*Plan, error) {
	var items []DiffItem

	desiredDomains, err := normalizedDomainClaims(cfg.DomainClaims)
	if err != nil {
		return nil, err
	}

	orgName := cfg.Organisation
	org, err := s.Queries().GetOrganisationByName(ctx, orgName)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			items = append(items, DiffItem{
				Action: ActionCreate,
				Kind:   "Organisation",
				Name:   orgName,
			})
		} else {
			return nil, fmt.Errorf("fetching organisation %s: %w", orgName, err)
		}
	} else {
		items = append(items, DiffItem{
			Action: ActionUnchanged,
			Kind:   "Organisation",
			Name:   orgName,
		})
	}

	existingApps := make(map[string]gen.Application)
	if org.ID.Valid {
		apps, err := s.Queries().ListApplicationsByOrganisation(ctx, org.ID)
		if err != nil {
			return nil, fmt.Errorf("listing applications: %w", err)
		}
		for _, a := range apps {
			existingApps[a.Name] = a
		}
	}

	for _, app := range cfg.Applications {
		if _, exists := existingApps[app.Name]; exists {
			items = append(items, DiffItem{
				Action: ActionUnchanged,
				Kind:   "Application",
				Name:   app.Name,
			})
		} else {
			items = append(items, DiffItem{
				Action: ActionCreate,
				Kind:   "Application",
				Name:   app.Name,
			})
		}
	}

	for _, rule := range cfg.AlertRules {
		app, exists := existingApps[rule.App]
		if !exists {
			items = append(items, DiffItem{
				Action:  ActionCreate,
				Kind:    "AlertRule",
				Name:    fmt.Sprintf("%s/%s", rule.App, rule.RuleType),
				Details: "application not yet created",
			})
			continue
		}

		recvAppID := app.ID
		if rule.ReceivingApp != "" && rule.ReceivingApp != rule.App {
			recvApp, recvExists := existingApps[rule.ReceivingApp]
			if !recvExists {
				items = append(items, DiffItem{
					Action:  ActionCreate,
					Kind:    "AlertRule",
					Name:    fmt.Sprintf("%s/%s", rule.App, rule.RuleType),
					Details: fmt.Sprintf("receiving application %s not yet created", rule.ReceivingApp),
				})
				continue
			}
			recvAppID = recvApp.ID
		}

		rules, err := s.Queries().ListAlertingRulesByApplication(ctx, app.ID)
		if err != nil {
			return nil, fmt.Errorf("listing rules for %s: %w", rule.App, err)
		}

		found := false
		for _, r := range rules {
			if r.RuleType == rule.RuleType && r.ReceivingApplicationID == recvAppID {
				found = true
				break
			}
		}

		if found {
			items = append(items, DiffItem{
				Action: ActionUnchanged,
				Kind:   "AlertRule",
				Name:   fmt.Sprintf("%s/%s", rule.App, rule.RuleType),
			})
		} else {
			items = append(items, DiffItem{
				Action: ActionCreate,
				Kind:   "AlertRule",
				Name:   fmt.Sprintf("%s/%s", rule.App, rule.RuleType),
			})
		}
	}

	var existingClaims []gen.DomainClaim
	if org.ID.Valid {
		existingClaims, err = s.Queries().ListDomainClaims(ctx, org.ID)
		if err != nil {
			return nil, fmt.Errorf("listing domain claims: %w", err)
		}
	}
	existingClaimDomains := make(map[string]bool, len(existingClaims))
	for _, claim := range existingClaims {
		existingClaimDomains[claim.Domain] = true
	}
	desiredDomainSet := make(map[string]bool, len(desiredDomains))
	for _, domain := range desiredDomains {
		desiredDomainSet[domain] = true
		if existingClaimDomains[domain] {
			items = append(items, DiffItem{
				Action: ActionUnchanged,
				Kind:   "DomainClaim",
				Name:   domain,
			})
			continue
		}
		owner, err := s.Queries().GetDomainClaim(ctx, domain)
		if err == nil {
			if org.ID.Valid && owner.OrganisationID == org.ID {
				items = append(items, DiffItem{
					Action: ActionUnchanged,
					Kind:   "DomainClaim",
					Name:   domain,
				})
				continue
			}
			return nil, fmt.Errorf("domain %q is already claimed by another organisation", domain)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("checking domain claim %s: %w", domain, err)
		}
		detail := ""
		if !org.ID.Valid {
			detail = "organisation not yet created"
		}
		items = append(items, DiffItem{
			Action:  ActionCreate,
			Kind:    "DomainClaim",
			Name:    domain,
			Details: detail,
		})
	}
	for _, claim := range existingClaims {
		if !desiredDomainSet[claim.Domain] {
			items = append(items, DiffItem{
				Action: ActionDelete,
				Kind:   "DomainClaim",
				Name:   claim.Domain,
			})
		}
	}

	for appName, dp := range cfg.DataPlanes {
		mode := dp.Mode
		if mode == "" {
			mode = "read"
		}
		integration := dp.Integration
		if integration == "" {
			integration = "hybrid"
		}
		items = append(items, DiffItem{
			Action:  ActionUnchanged,
			Kind:    "DataPlane",
			Name:    appName,
			Details: fmt.Sprintf("mode=%s, integration=%s, dsn=[REDACTED]", mode, integration),
		})
	}

	return &Plan{Items: items}, nil
}

// Apply reconciles the database state with the desired configuration.
func Apply(ctx context.Context, s *store.Store, cfg *Config) (*Plan, error) {
	var items []DiffItem
	generatedKeys := make(map[string]string)

	desiredDomains, err := normalizedDomainClaims(cfg.DomainClaims)
	if err != nil {
		return nil, err
	}

	err = s.InTx(ctx, func(tx gen.Querier) error {
		orgName := cfg.Organisation
		org, err := tx.GetOrganisationByName(ctx, orgName)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				org, err = tx.CreateOrganisation(ctx, orgName)
				if err != nil {
					return fmt.Errorf("creating organisation %s: %w", orgName, err)
				}
				items = append(items, DiffItem{Action: ActionCreate, Kind: "Organisation", Name: orgName})
			} else {
				return fmt.Errorf("getting organisation %s: %w", orgName, err)
			}
		} else {
			items = append(items, DiffItem{Action: ActionUnchanged, Kind: "Organisation", Name: orgName})
		}

		apps, err := tx.ListApplicationsByOrganisation(ctx, org.ID)
		if err != nil {
			return fmt.Errorf("listing applications: %w", err)
		}
		appMap := make(map[string]gen.Application)
		for _, a := range apps {
			appMap[a.Name] = a
		}

		for _, app := range cfg.Applications {
			var existingSettings map[string]any
			if existing, exists := appMap[app.Name]; exists && len(existing.Settings) > 0 {
				_ = json.Unmarshal(existing.Settings, &existingSettings)
			}
			if existingSettings == nil {
				existingSettings = make(map[string]any)
			}
			if app.Description != "" {
				existingSettings["description"] = app.Description
			}
			if app.StuckSLASecs > 0 {
				existingSettings["stuck_sla_secs"] = app.StuckSLASecs
			}
			if app.ExecutorTimeoutSecs > 0 {
				existingSettings["executorTimeoutSecs"] = app.ExecutorTimeoutSecs
			}
			settingsJSON, _ := json.Marshal(existingSettings)

			if _, exists := appMap[app.Name]; exists {
				updated, err := tx.UpdateApplicationSettings(ctx, gen.UpdateApplicationSettingsParams{
					OrganisationID: org.ID,
					Name:           app.Name,
					Settings:       settingsJSON,
				})
				if err != nil {
					return fmt.Errorf("updating application settings %s: %w", app.Name, err)
				}
				appMap[app.Name] = updated
				items = append(items, DiffItem{Action: ActionUnchanged, Kind: "Application", Name: app.Name})
			} else {
				created, err := tx.CreateApplication(ctx, gen.CreateApplicationParams{
					OrganisationID: org.ID,
					Name:           app.Name,
					Settings:       settingsJSON,
				})
				if err != nil {
					return fmt.Errorf("creating application %s: %w", app.Name, err)
				}
				appMap[app.Name] = created
				items = append(items, DiffItem{Action: ActionCreate, Kind: "Application", Name: app.Name})
			}
		}

		for _, rule := range cfg.AlertRules {
			app, exists := appMap[rule.App]
			if !exists {
				return fmt.Errorf("rule refers to non-existent application %q", rule.App)
			}

			recvAppID := app.ID
			if rule.ReceivingApp != "" && rule.ReceivingApp != rule.App {
				recvApp, exists := appMap[rule.ReceivingApp]
				if !exists {
					return fmt.Errorf("rule receiving_app %q not found", rule.ReceivingApp)
				}
				recvAppID = recvApp.ID
			}

			existingRules, err := tx.ListAlertingRulesByApplication(ctx, app.ID)
			if err != nil {
				return fmt.Errorf("listing rules for %s: %w", rule.App, err)
			}

			var matchingRule *gen.AlertingRule
			for _, r := range existingRules {
				if r.RuleType == rule.RuleType && r.ReceivingApplicationID == recvAppID {
					matchingRule = &r
					break
				}
			}

			if matchingRule != nil {
				items = append(items, DiffItem{
					Action: ActionUnchanged,
					Kind:   "AlertRule",
					Name:   fmt.Sprintf("%s/%s", rule.App, rule.RuleType),
				})
			} else {
				metaBytes := []byte("{}")
				metaMap, err := resolveDestinations(rule.Metadata)
				if err != nil {
					return fmt.Errorf("resolving rule destinations for %s: %w", rule.RuleType, err)
				}
				if len(metaMap) > 0 {
					metaBytes, _ = json.Marshal(metaMap)
				}
				var minInterval *int32
				if rule.MinIntervalSecs > 0 {
					minInterval = &rule.MinIntervalSecs
				}
				var createErr error
				_, createErr = tx.CreateAlertingRule(ctx, gen.CreateAlertingRuleParams{
					ApplicationID:          app.ID,
					ReceivingApplicationID: recvAppID,
					RuleType:               rule.RuleType,
					RuleMetadata:           metaBytes,
					MinIntervalSecs:        minInterval,
				})
				if createErr != nil {
					return fmt.Errorf("creating rule %s: %w", rule.RuleType, createErr)
				}
				items = append(items, DiffItem{
					Action: ActionCreate,
					Kind:   "AlertRule",
					Name:   fmt.Sprintf("%s/%s", rule.App, rule.RuleType),
				})
			}
		}

		existingClaims, err := tx.ListDomainClaims(ctx, org.ID)
		if err != nil {
			return fmt.Errorf("listing domain claims: %w", err)
		}
		existingClaimDomains := make(map[string]bool, len(existingClaims))
		for _, claim := range existingClaims {
			existingClaimDomains[claim.Domain] = true
		}
		desiredDomainSet := make(map[string]bool, len(desiredDomains))
		for _, domain := range desiredDomains {
			desiredDomainSet[domain] = true
			if existingClaimDomains[domain] {
				items = append(items, DiffItem{
					Action: ActionUnchanged,
					Kind:   "DomainClaim",
					Name:   domain,
				})
				continue
			}
			owner, err := tx.GetDomainClaim(ctx, domain)
			if err == nil {
				if owner.OrganisationID == org.ID {
					items = append(items, DiffItem{
						Action: ActionUnchanged,
						Kind:   "DomainClaim",
						Name:   domain,
					})
					continue
				}
				return fmt.Errorf("domain %q is already claimed by another organisation", domain)
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("checking domain claim %s: %w", domain, err)
			}
			if _, err := tx.CreateDomainClaim(ctx, gen.CreateDomainClaimParams{
				OrganisationID: org.ID,
				Domain:         domain,
			}); err != nil {
				return fmt.Errorf("creating domain claim %s: %w", domain, err)
			}
			items = append(items, DiffItem{
				Action: ActionCreate,
				Kind:   "DomainClaim",
				Name:   domain,
			})
		}
		for _, claim := range existingClaims {
			if desiredDomainSet[claim.Domain] {
				continue
			}
			if _, err := tx.DeleteDomainClaim(ctx, gen.DeleteDomainClaimParams{
				OrganisationID: org.ID,
				Domain:         claim.Domain,
			}); err != nil {
				return fmt.Errorf("deleting domain claim %s: %w", claim.Domain, err)
			}
			items = append(items, DiffItem{
				Action: ActionDelete,
				Kind:   "DomainClaim",
				Name:   claim.Domain,
			})
		}

		for appName, dp := range cfg.DataPlanes {
			mode := dp.Mode
			if mode == "" {
				mode = "read"
			}
			items = append(items, DiffItem{
				Action:  ActionUnchanged,
				Kind:    "DataPlane",
				Name:    appName,
				Details: fmt.Sprintf("mode=%s", mode),
			})
		}

		// Ensure default API key exists for conductor WebSocket connections
		if org.ID.Valid {
			hasKeys, err := tx.HasAnyAPIKey(ctx, org.ID)
			if err == nil && !hasKeys {
				var rawKey string
				var record auth.KeyRecord
				if envKey := os.Getenv("RELAY_API_KEY"); envKey != "" {
					if !strings.HasPrefix(envKey, auth.KeyPrefix) || len(envKey) < 32 {
						return fmt.Errorf("RELAY_API_KEY must start with %q and be at least 32 characters long", auth.KeyPrefix)
					}
					rawKey = envKey
					record = auth.KeyRecord{
						Lookup: auth.Lookup(rawKey),
						Hash:   auth.Hash(rawKey),
					}
				} else {
					var mintErr error
					rawKey, record, mintErr = auth.Mint()
					if mintErr != nil {
						return fmt.Errorf("minting default api key: %w", mintErr)
					}
				}
				_, err = tx.CreateAPIKey(ctx, gen.CreateAPIKeyParams{
					OrganisationID:   org.ID,
					Name:             "default-conductor-key",
					Lookup:           record.Lookup,
					KeyHash:          record.Hash,
					ApplicationNames: []string{},
					Permissions:      []string{"application.read", "application.write", "websocket.connect"},
				})
				if err != nil {
					return fmt.Errorf("creating default api key: %w", err)
				}
				generatedKeys["default-conductor-key"] = rawKey
				items = append(items, DiffItem{
					Action:  ActionCreate,
					Kind:    "APIKey",
					Name:    "default-conductor-key",
					Details: fmt.Sprintf("minted key %s", auth.Lookup(rawKey)+"***"),
				})
			}
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	return &Plan{Items: items, GeneratedKeys: generatedKeys}, nil
}
