package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"signalbox/internal/store"
)

// Settings holds the admin-editable gateway settings.
type Settings struct {
	// ClientAuthMode is token (bearer tokens required) or none (anonymous access).
	ClientAuthMode string `json:"clientAuthMode" enum:"token,none"`
	// ToolSeparator joins the server slug and the upstream tool name.
	ToolSeparator string `json:"toolSeparator" enum:"__,-"`
	// PublicURL is the public base URL used for cookies and snippets.
	PublicURL string `json:"publicURL"`
	// ExtraAllowedHosts lists extra host names that the Host check accepts.
	ExtraAllowedHosts []string `json:"extraAllowedHosts"`
	// PayloadCapture selects whether the gateway stores the arguments and result of each call.
	PayloadCapture bool `json:"payloadCapture"`
	// MetricsEnabled selects whether the gateway serves Prometheus metrics at /metrics.
	MetricsEnabled bool `json:"metricsEnabled"`
	// DefaultCallTimeoutMs bounds an upstream call of a server without its own call timeout.
	DefaultCallTimeoutMs int `json:"defaultCallTimeoutMs" minimum:"1000" maximum:"600000"`
}

// SettingsOutput wraps the settings.
type SettingsOutput struct {
	// Body holds the current settings.
	Body Settings
}

// SettingsPatch changes the settings that it names.
type SettingsPatch struct {
	// ClientAuthMode is token or none.
	ClientAuthMode *string `json:"clientAuthMode,omitempty" enum:"token,none"`
	// ToolSeparator is "__" or "-"; a change re-syncs every profile.
	ToolSeparator *string `json:"toolSeparator,omitempty" enum:"__,-"`
	// PublicURL is an absolute http or https URL.
	PublicURL *string `json:"publicURL,omitempty" format:"uri" pattern:"^https?://"`
	// ExtraAllowedHosts replaces the extra allowed host names.
	ExtraAllowedHosts *[]string `json:"extraAllowedHosts,omitempty"`
	// PayloadCapture turns payload capture on or off.
	PayloadCapture *bool `json:"payloadCapture,omitempty"`
	// MetricsEnabled turns the /metrics endpoint on or off.
	MetricsEnabled *bool `json:"metricsEnabled,omitempty"`
	// DefaultCallTimeoutMs sets the default upstream call timeout, 1000 to 600000.
	DefaultCallTimeoutMs *int `json:"defaultCallTimeoutMs,omitempty" minimum:"1000" maximum:"600000"`
}

// hostNamePattern matches a bare DNS host name: dot-separated labels of
// letters, digits, and inner hyphens, with no scheme, port, or path.
var hostNamePattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*$`)

// Resolve rejects extra allowed hosts that are not a bare host name or IP
// literal, because the Host check compares the host without its port.
func (p *SettingsPatch) Resolve(_ huma.Context, prefix *huma.PathBuffer) []error {
	if p.ExtraAllowedHosts == nil {
		return nil
	}
	// errs collects one error for each invalid entry.
	var errs []error
	// i and h hold one entry with its index.
	for i, h := range *p.ExtraAllowedHosts {
		if net.ParseIP(h) == nil && !hostNamePattern.MatchString(h) {
			errs = append(errs, &huma.ErrorDetail{
				Location: prefix.With("extraAllowedHosts[" + strconv.Itoa(i) + "]"),
				Message:  "must be a host name or IP address without scheme or port", Value: h,
			})
		}
	}
	return errs
}

// PatchSettingsInput is the settings update request.
type PatchSettingsInput struct {
	// Body holds the settings to change.
	Body SettingsPatch
}

// registerSettings registers the /settings operations.
func (s *service) registerSettings(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-settings", Method: http.MethodGet, Path: "/settings",
		Summary: "Get the gateway settings", Tags: []string{"settings"}, Security: authed,
	}, s.getSettings)
	huma.Register(api, huma.Operation{
		OperationID: "update-settings", Method: http.MethodPatch, Path: "/settings",
		Summary: "Change gateway settings", Tags: []string{"settings"}, Security: authed,
	}, s.patchSettings)
}

// setting returns the stored value of key, or def when the key is absent.
func (s *service) setting(ctx context.Context, key, def string) (string, error) {
	// raw holds the stored value.
	raw, err := s.Store.GetSetting(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return def, nil
	}
	if err != nil {
		return "", err
	}
	return raw, nil
}

// previousSetting returns the value a write replaced, or def when the key was absent.
func previousSetting(previous map[string]string, key, def string) string {
	if v, ok := previous[key]; ok {
		return v
	}
	return def
}

// loadSettings reads every setting with its default.
func (s *service) loadSettings(ctx context.Context) (Settings, error) {
	// out holds the settings under construction.
	out := Settings{ExtraAllowedHosts: []string{}}
	// err reports the first failed read.
	var err error
	if out.ClientAuthMode, err = s.setting(ctx, store.SettingClientAuthMode, "token"); err != nil {
		return out, err
	}
	if out.ToolSeparator, err = s.setting(ctx, store.SettingToolSeparator, "__"); err != nil {
		return out, err
	}
	out.PublicURL = s.publicURL(ctx)
	// hosts holds the stored JSON array of extra host names.
	hosts, err := s.setting(ctx, store.SettingExtraAllowedHosts, "")
	if err != nil {
		return out, err
	}
	if hosts != "" {
		if err := json.Unmarshal([]byte(hosts), &out.ExtraAllowedHosts); err != nil || out.ExtraAllowedHosts == nil {
			out.ExtraAllowedHosts = []string{}
		}
	}
	// capture holds the stored payload capture flag.
	capture, err := s.setting(ctx, store.SettingPayloadCapture, "false")
	if err != nil {
		return out, err
	}
	out.PayloadCapture = capture == "true"
	// metricsOn holds the stored metrics flag.
	metricsOn, err := s.setting(ctx, store.SettingMetricsEnabled, "false")
	if err != nil {
		return out, err
	}
	out.MetricsEnabled = metricsOn == "true"
	// timeout holds the stored default call timeout text.
	timeout, err := s.setting(ctx, store.SettingDefaultCallTimeoutMs, "120000")
	if err != nil {
		return out, err
	}
	if out.DefaultCallTimeoutMs, err = strconv.Atoi(timeout); err != nil {
		out.DefaultCallTimeoutMs = 120000
	}
	return out, nil
}

// getSettings returns the current settings.
func (s *service) getSettings(ctx context.Context, _ *struct{}) (*SettingsOutput, error) {
	// cur holds the settings read from the store.
	cur, err := s.loadSettings(ctx)
	if err != nil {
		return nil, err
	}
	return &SettingsOutput{Body: cur}, nil
}

// keepsRequestHost rejects a public URL or extra hosts change after which the
// Host check would refuse the host that the admin uses for this request, so
// a save cannot lock the admin out of the UI. The allowed hosts after the
// change are the configured public URL host, the new or current stored
// public URL host, and the new or current extra hosts.
func (s *service) keepsRequestHost(ctx context.Context, p SettingsPatch) error {
	// host holds the host of this request as the Host check compares it.
	host := requestHostOf(ctx)
	if host == "" {
		return nil
	}
	// cur holds the stored settings that the patch leaves unchanged.
	cur, err := s.loadSettings(ctx)
	if err != nil {
		return err
	}
	// public and extra hold the values the Host check reads after the change.
	public, extra := cur.PublicURL, cur.ExtraAllowedHosts
	if p.PublicURL != nil {
		public = *p.PublicURL
	}
	if p.ExtraAllowedHosts != nil {
		extra = *p.ExtraAllowedHosts
	}
	// raw holds one URL whose host the Host check allows.
	for _, raw := range []string{s.PublicURL, public} {
		if u, uerr := url.Parse(raw); uerr == nil && strings.EqualFold(u.Hostname(), host) {
			return nil
		}
	}
	// h holds one extra allowed host name.
	for _, h := range extra {
		if strings.EqualFold(strings.TrimSpace(h), host) {
			return nil
		}
	}
	// The forms send both fields, so the error goes to the field whose value
	// changed: a new public URL needs the host in the extra hosts, and a
	// shorter extra hosts list removed it.
	if p.PublicURL != nil && *p.PublicURL != cur.PublicURL {
		return fieldError("body.publicURL", "Blocks the current host "+host+". Add it to Extra allowed hosts first.")
	}
	return fieldError("body.extraAllowedHosts", "Removes the current host "+host+".")
}

// patchSettings stores the named settings. A separator change re-syncs every
// profile, because exposed tool names embed the separator.
func (s *service) patchSettings(ctx context.Context, in *PatchSettingsInput) (*SettingsOutput, error) {
	// p holds the requested changes.
	p := in.Body
	if p.PublicURL != nil && !validPublicURL(*p.PublicURL) {
		return nil, fieldError("body.publicURL", "must be an absolute http or https URL")
	}
	if p.PublicURL != nil || p.ExtraAllowedHosts != nil {
		if err := s.keepsRequestHost(ctx, p); err != nil {
			return nil, err
		}
	}
	// updates holds every requested change, keyed by setting name.
	updates := map[string]string{}
	if p.ClientAuthMode != nil {
		updates[store.SettingClientAuthMode] = *p.ClientAuthMode
	}
	if p.ToolSeparator != nil {
		updates[store.SettingToolSeparator] = *p.ToolSeparator
	}
	if p.PublicURL != nil {
		updates[store.SettingPublicURL] = *p.PublicURL
	}
	if p.ExtraAllowedHosts != nil {
		// raw holds the JSON array form that the Host check reads.
		raw, err := json.Marshal(*p.ExtraAllowedHosts)
		if err != nil {
			return nil, err
		}
		updates[store.SettingExtraAllowedHosts] = string(raw)
	}
	if p.PayloadCapture != nil {
		// flag holds the stored text form of the payload capture flag.
		flag := "false"
		if *p.PayloadCapture {
			flag = "true"
		}
		updates[store.SettingPayloadCapture] = flag
	}
	if p.MetricsEnabled != nil {
		// flag holds the stored text form of the metrics flag.
		flag := "false"
		if *p.MetricsEnabled {
			flag = "true"
		}
		updates[store.SettingMetricsEnabled] = flag
	}
	if p.DefaultCallTimeoutMs != nil {
		updates[store.SettingDefaultCallTimeoutMs] = strconv.Itoa(*p.DefaultCallTimeoutMs)
	}
	// previous holds the values the committed write replaced, so the
	// transition checks below see the true committed change.
	previous, err := s.Store.UpdateSettings(ctx, updates)
	if err != nil {
		return nil, err
	}
	// postCtx outlives a request that is cancelled after the commit.
	postCtx, cancel := postCommitContext(ctx)
	defer cancel()
	// Anonymous streams and calls must not outlive the switch to token auth.
	if p.ClientAuthMode != nil && *p.ClientAuthMode == "token" && previousSetting(previous, store.SettingClientAuthMode, "token") == "none" {
		s.Gateway.DisconnectClient(anonymousClientID)
	}
	if p.ToolSeparator != nil && *p.ToolSeparator != previousSetting(previous, store.SettingToolSeparator, "__") {
		s.syncAll(postCtx)
	}
	s.audit(ctx, "settings.updated", "settings", "", "Settings changed")
	return s.getSettings(ctx, nil)
}
