// Contract: cross-origin browser writes to mounted routes are rejected,
// while same-origin writes pass, via the standard library
// http.CrossOriginProtection applied to the same routes as the Host check.
// Defect: a missing or misordered wrapper would let a malicious site issue
// state-changing requests from a victim browser, or block legit same-origin
// calls. No stronger test covers this: nothing else posts cross-site.
package httpserver

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestCrossOrigin(t *testing.T) {
	var setupDone atomic.Bool
	setupDone.Store(true)
	handler := testHandler(&setupDone, nil)
	cases := []struct {
		name string
		site string
		want int
	}{
		{"cross-site post rejected", "cross-site", 403},
		{"same-origin post allowed", "same-origin", 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/test", nil)
			req.Host = "localhost:8080"
			req.Header.Set("Sec-Fetch-Site", tc.site)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("POST with Sec-Fetch-Site %q = %d, want %d", tc.site, rec.Code, tc.want)
			}
		})
	}
}
