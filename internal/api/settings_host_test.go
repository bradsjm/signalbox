// Contract: a settings change of the public URL or the extra allowed hosts
// fails with 422 when the Host check would then refuse the host of the
// request that made it, and succeeds when that host stays allowed.
// Defect: saving a new public URL from a host that only the old public URL
// allowed locked the admin out of the UI with 403 on every request, with no
// way back short of an environment change and a restart.
// No stronger test covers this: the HTTP tests use 127.0.0.1, which the
// configured public URL always allows, so they cannot reach a lockout.
package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"signalbox/internal/store"
)

func TestSettings_RefuseChangeThatBlocksCurrentHost(t *testing.T) {
	e := newEnv(t)
	// svc checks settings changes against a chosen request host.
	svc := &service{Deps: Deps{Store: e.st, PublicURL: "http://localhost:8080"}}
	// ctx carries a LAN host that only the stored public URL allows.
	ctx := context.WithValue(context.Background(), hostKey{}, "192.168.1.10:8080")
	if _, err := e.st.UpdateSettings(ctx, map[string]string{store.SettingPublicURL: "http://192.168.1.10:8080"}); err != nil {
		t.Fatalf("store LAN public URL = %v", err)
	}
	// check returns the HTTP status that the host guard gives one change.
	check := func(body SettingsPatch) int {
		t.Helper()
		err := svc.keepsRequestHost(ctx, body)
		if err == nil {
			return http.StatusOK
		}
		var se huma.StatusError
		if !errors.As(err, &se) {
			t.Fatalf("keepsRequestHost() = %v, want a status error", err)
		}
		return se.GetStatus()
	}
	// domain is the new public URL that does not cover the LAN host.
	domain := "https://mcp.example.com"
	if got := check(SettingsPatch{PublicURL: &domain}); got != http.StatusUnprocessableEntity {
		t.Fatalf("switch to domain from the LAN host = %d, want 422", got)
	}
	// extra keeps the LAN host allowed after the switch.
	extra := []string{"192.168.1.10"}
	if got := check(SettingsPatch{PublicURL: &domain, ExtraAllowedHosts: &extra}); got != http.StatusOK {
		t.Fatalf("switch to domain with the LAN host in extra hosts = %d, want 200", got)
	}
	// lan is a public URL change that keeps the LAN host.
	lan := "https://192.168.1.10"
	if got := check(SettingsPatch{PublicURL: &lan}); got != http.StatusOK {
		t.Fatalf("change scheme on the LAN host = %d, want 200", got)
	}
	// none clears the extra hosts while the stored public URL still allows the host.
	none := []string{}
	if got := check(SettingsPatch{ExtraAllowedHosts: &none}); got != http.StatusOK {
		t.Fatalf("clear extra hosts under the LAN public URL = %d, want 200", got)
	}
}
