package storage

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestEvictOldestEntry(t *testing.T) {
	dir := t.TempDir()
	mk := func(name string) string {
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, []byte(name), 0644))
		return p
	}
	now := time.Now()
	c := &fileCache{
		logger:       zap.NewNop().Sugar(),
		cacheDirPath: dir,
		metadata: &CacheMetadata{Entries: map[string]CacheEntry{
			"new":    {FilePath: mk("new"), CachedAt: now},
			"oldest": {FilePath: mk("oldest"), CachedAt: now.Add(-2 * time.Hour)},
			"old":    {FilePath: mk("old"), CachedAt: now.Add(-1 * time.Hour)},
		}},
	}

	c.evictOldestEntry()

	assert.NotContains(t, c.metadata.Entries, "oldest")
	assert.Len(t, c.metadata.Entries, 2)
	assert.NoFileExists(t, filepath.Join(dir, "oldest"))
	assert.FileExists(t, filepath.Join(dir, "old"))
}

func TestEvictOldestEntry_MissingFileAndEmpty(t *testing.T) {
	c := &fileCache{
		logger: zap.NewNop().Sugar(),
		metadata: &CacheMetadata{Entries: map[string]CacheEntry{
			"gone": {FilePath: filepath.Join(t.TempDir(), "missing"), CachedAt: time.Now()},
		}},
	}
	c.evictOldestEntry()
	assert.Empty(t, c.metadata.Entries, "entry is dropped even if its file is already gone")

	assert.NotPanics(t, c.evictOldestEntry, "empty cache is a no-op")
}
