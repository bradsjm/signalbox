// Contract: the sweep removes a cache volume only when its server no longer
// exists and the volume is older than 10 minutes; a volume with an
// unreadable creation time is kept.
// Defect: removing a volume of an existing server deletes its package cache;
// removing a young volume deletes the cache of a wizard test right before the
// user creates the server; never removing old volumes leaks one volume per
// deleted server.
// No stronger test covers this: the integration test cannot wait 10 minutes
// for the age boundary, so only this test varies the creation time.
package docker

import (
	"testing"
	"time"

	"github.com/moby/moby/api/types/volume"
)

// TestSweepableVolume checks the sweep decision with literal times and slugs.
func TestSweepableVolume(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	keep := func(slug string) bool { return slug == "kept" }
	cases := []struct {
		name    string
		slug    string
		created string
		want    bool
	}{
		{name: "deleted server, 11 min old", slug: "gone", created: "2026-12-06T11:49:00Z", want: true},
		{name: "deleted server, 10 min old", slug: "gone", created: "2026-12-06T11:50:00Z", want: false},
		{name: "deleted server, 1 min old", slug: "gone", created: "2026-12-06T11:59:00Z", want: false},
		{name: "existing server, 1 day old", slug: "kept", created: "2026-12-05T12:00:00Z", want: false},
		{name: "deleted server, other time zone, 2 h old", slug: "gone", created: "2026-12-06T05:00:00-05:00", want: true},
		{name: "deleted server, unreadable time", slug: "gone", created: "", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := volume.Volume{
				Name:      "sb-cache-" + tc.slug,
				CreatedAt: tc.created,
				Labels:    map[string]string{LabelServer: tc.slug},
			}
			if got := sweepableVolume(v, keep, now); got != tc.want {
				t.Fatalf("sweepableVolume() = %v, want %v", got, tc.want)
			}
		})
	}
}
