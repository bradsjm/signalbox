package docker

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
)

// cacheVolumeMinAge protects a young cache volume from the sweep, so the cache
// of a wizard test survives until the user creates the server.
const cacheVolumeMinAge = 10 * time.Minute

// volumeLabels returns the gateway labels for the cache volume of one server.
// The volume outlives container revisions, so it has no revision label.
func (r *Runtime) volumeLabels(slug string) map[string]string {
	return map[string]string{
		LabelManaged: LabelValueTrue,
		LabelInstall: r.installID,
		LabelServer:  slug,
	}
}

// ensureCacheVolume creates the labeled cache volume of a spec before its
// container exists, so the daemon does not create it without labels. It does
// nothing for a spec without a cache volume; an existing volume is kept.
func (r *Runtime) ensureCacheVolume(ctx context.Context, cli *client.Client, spec ContainerSpec) error {
	if spec.CacheVolume == "" {
		return nil
	}
	// createErr reports the daemon volume create failure.
	if _, createErr := cli.VolumeCreate(ctx, client.VolumeCreateOptions{
		Name:   spec.CacheVolume,
		Labels: r.volumeLabels(spec.Slug),
	}); createErr != nil {
		return fmt.Errorf("docker: create volume %q: %w", spec.CacheVolume, createErr)
	}
	return nil
}

// RemoveServerVolumes removes the cache volumes of one server of this
// installation. The caller removes the server containers first; the daemon
// refuses to remove a volume that a container still uses.
func (r *Runtime) RemoveServerVolumes(ctx context.Context, slug string) error {
	// cli holds the connected engine client.
	// cliOK reports whether the runtime is connected.
	cli, cliOK := r.client()
	if !cliOK {
		return fmt.Errorf("docker: not connected")
	}
	// found holds the volumes with this install and server label.
	// listErr reports the daemon volume list failure.
	found, listErr := cli.VolumeList(ctx, client.VolumeListOptions{
		Filters: make(client.Filters).
			Add("label", LabelInstall+"="+r.installID).
			Add("label", LabelServer+"="+slug),
	})
	if listErr != nil {
		return fmt.Errorf("docker: list volumes: %w", listErr)
	}
	// errs collects per-volume removal failures.
	var errs []error
	// item holds one listed volume for removal.
	for _, item := range found.Items {
		// removeErr reports the per-volume removal failure.
		if _, removeErr := cli.VolumeRemove(ctx, item.Name, client.VolumeRemoveOptions{}); removeErr != nil && !errdefs.IsNotFound(removeErr) {
			errs = append(errs, fmt.Errorf("docker: remove volume %q: %w", item.Name, removeErr))
		}
	}
	return errors.Join(errs...)
}

// sweepableVolume reports whether the sweep removes a volume of this
// installation: its server no longer exists and it is older than
// cacheVolumeMinAge. A volume with an unreadable creation time is kept.
func sweepableVolume(v volume.Volume, keepServer func(slug string) bool, now time.Time) bool {
	if keepServer(v.Labels[LabelServer]) {
		return false
	}
	// created holds the daemon creation time of the volume.
	// parseErr reports a creation time that is not RFC 3339.
	created, parseErr := time.Parse(time.RFC3339, v.CreatedAt)
	if parseErr != nil {
		return false
	}
	return now.Sub(created) > cacheVolumeMinAge
}

// sweepVolumes removes the cache volumes of this installation that
// sweepableVolume selects and reports how many it removed. A volume that a
// container still uses stays until a later sweep.
func (r *Runtime) sweepVolumes(ctx context.Context, cli *client.Client, keepServer func(slug string) bool) (int, error) {
	// found holds every volume with the install label.
	// listErr reports the daemon volume list failure.
	found, listErr := cli.VolumeList(ctx, client.VolumeListOptions{
		Filters: make(client.Filters).Add("label", LabelInstall+"="+r.installID),
	})
	if listErr != nil {
		return 0, fmt.Errorf("docker: list volumes: %w", listErr)
	}
	// removed counts the removed volumes.
	removed := 0
	// errs collects per-volume removal failures other than in-use.
	var errs []error
	// now is the sweep time for the age check.
	now := time.Now()
	// item holds one listed volume for the sweep decision.
	for _, item := range found.Items {
		if !sweepableVolume(item, keepServer, now) {
			continue
		}
		// removeErr reports the per-volume removal failure.
		_, removeErr := cli.VolumeRemove(ctx, item.Name, client.VolumeRemoveOptions{})
		switch {
		case removeErr == nil:
			removed++
		case errdefs.IsNotFound(removeErr), errdefs.IsConflict(removeErr):
			// Gone already, or still in use: a later sweep decides again.
		default:
			errs = append(errs, fmt.Errorf("docker: sweep volume %q: %w", item.Name, removeErr))
		}
	}
	return removed, errors.Join(errs...)
}
