package library

import (
	"context"
	"os"

	"github.com/hyperion-cs/appleseum/applekit/ipa"

	"appleseum/backend/internal/db"
	"appleseum/backend/internal/fault"
	"appleseum/backend/internal/wire"
)

// EnsureNormalized normalizes ZIP headers on disk for any ready packages in input
// created with legacy non-normalized headers, updating their recorded DB sizes.
func (s *Service) EnsureNormalized(ctx context.Context, scope db.Scope, input wire.Selection) error {
	entries, err := s.db.SelectReadyEntries(ctx, scope, input)
	if err != nil {
		return err
	}
	var ids []string
	for _, entry := range entries {
		if entry.Status == wire.Done {
			ids = append(ids, entry.Id)
		}
	}
	return s.ensureNormalizedIds(ctx, ids)
}

func (s *Service) ensureNormalizedIds(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	var dirty []string
	s.files.RLock()
	for _, id := range ids {
		needs, err := ipa.NeedsZipNormalization(s.db.PackagePath(id))
		if err == nil && needs {
			dirty = append(dirty, id)
		}
	}
	s.files.RUnlock()
	if len(dirty) == 0 {
		return nil
	}

	if !s.files.TryLock() {
		return fault.FilesInUse
	}
	defer s.files.Unlock()

	for _, id := range dirty {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := s.db.PackagePath(id)
		needs, err := ipa.NeedsZipNormalization(path)
		if err != nil || !needs {
			continue
		}
		changed, err := ipa.RepackIpa(ctx, path, path, ipa.RepackOptions{NormalizeZip: true})
		if err != nil {
			if ctx.Err() == nil {
				s.StorageFailure(err)
			}
			return err
		}
		if changed {
			stat, err := os.Stat(path)
			if err != nil {
				s.StorageFailure(err)
				return err
			}
			if err := s.db.UpdatePackageSize(ctx, id, stat.Size()); err != nil {
				return err
			}
		}
	}
	return nil
}
