package storage_test

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/mini-maxit/worker/internal/storage"
	"github.com/mini-maxit/worker/pkg/constants"
	"github.com/mini-maxit/worker/pkg/messages"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testBucketName = "test-bucket"
	testBucketOne  = "bucket1"
)

// createTestFile creates a temporary file with test content.
func createTestFile(t *testing.T, content string) string {
	tempFile, err := os.CreateTemp(t.TempDir(), "test-file-*.txt")
	require.NoError(t, err)
	defer tempFile.Close()

	_, err = tempFile.WriteString(content)
	require.NoError(t, err)

	return tempFile.Name()
}

func TestNewFileCache(t *testing.T) {
	cache := storage.NewFileCache("")
	require.NotNil(t, cache)
}

func TestFileCache_InitCache(t *testing.T) {
	cachedir := t.TempDir()
	cache := storage.NewFileCache(cachedir)

	err := cache.InitCache()
	require.NoError(t, err)

	// Verify cache directory was created
	info, err := os.Stat(cachedir)
	require.NoError(t, err)
	assert.True(t, info.IsDir())
}

func TestFileCache_CacheFile(t *testing.T) {
	cachedir := t.TempDir()
	cache := storage.NewFileCache(cachedir)

	err := cache.InitCache()
	require.NoError(t, err)

	// Create a test file
	testContent := "test file content"
	testFile := createTestFile(t, testContent)
	defer os.Remove(testFile)

	fileLocation := messages.FileLocation{
		Bucket: testBucketName,
		Path:   "test/path/file.txt",
	}

	// Cache the file
	err = cache.CacheFile(fileLocation, testFile)
	require.NoError(t, err)

	// Verify the cached file exists and has correct content
	cachedPath, found, err := cache.GetCachedFile(fileLocation)
	require.NoError(t, err)
	assert.True(t, found)
	assert.NotEmpty(t, cachedPath)

	// Verify content
	content, err := os.ReadFile(cachedPath)
	require.NoError(t, err)
	assert.Equal(t, testContent, string(content))
}

func TestFileCache_GetCachedFile_NotFound(t *testing.T) {
	cachedir := t.TempDir()
	cache := storage.NewFileCache(cachedir)

	err := cache.InitCache()
	require.NoError(t, err)

	fileLocation := messages.FileLocation{
		Bucket: testBucketName,
		Path:   "nonexistent/file.txt",
	}

	cachedPath, found, err := cache.GetCachedFile(fileLocation)
	require.NoError(t, err)
	assert.False(t, found)
	assert.Empty(t, cachedPath)
}

func TestFileCache_GetCachedFile_Success(t *testing.T) {
	cachedir := t.TempDir()
	cache := storage.NewFileCache(cachedir)

	err := cache.InitCache()
	require.NoError(t, err)

	// Create and cache a file
	testContent := "successful cache test"
	testFile := createTestFile(t, testContent)
	defer os.Remove(testFile)

	fileLocation := messages.FileLocation{
		Bucket: testBucketName,
		Path:   "test/success.txt",
	}

	err = cache.CacheFile(fileLocation, testFile)
	require.NoError(t, err)

	// Get cached file
	cachedPath, found, err := cache.GetCachedFile(fileLocation)
	require.NoError(t, err)
	assert.True(t, found)
	assert.NotEmpty(t, cachedPath)

	// Verify file exists
	_, err = os.Stat(cachedPath)
	require.NoError(t, err)
}

func TestFileCache_MultipleCacheEntries(t *testing.T) {
	cachedir := t.TempDir()
	cache := storage.NewFileCache(cachedir)

	err := cache.InitCache()
	require.NoError(t, err)

	// Create and cache multiple files
	files := []struct {
		location messages.FileLocation
		content  string
	}{
		{
			location: messages.FileLocation{Bucket: testBucketOne, Path: "path1/file1.txt"},
			content:  "content 1",
		},
		{
			location: messages.FileLocation{Bucket: "bucket2", Path: "path2/file2.txt"},
			content:  "content 2",
		},
		{
			location: messages.FileLocation{Bucket: testBucketOne, Path: "path3/file3.txt"},
			content:  "content 3",
		},
	}

	for _, f := range files {
		testFile := createTestFile(t, f.content)
		defer os.Remove(testFile)

		err := cache.CacheFile(f.location, testFile)
		require.NoError(t, err)
	}

	// Verify all files are cached correctly
	for _, f := range files {
		cachedPath, found, err := cache.GetCachedFile(f.location)
		require.NoError(t, err)
		assert.True(t, found, "File not found: %s/%s", f.location.Bucket, f.location.Path)

		content, err := os.ReadFile(cachedPath)
		require.NoError(t, err)
		assert.Equal(t, f.content, string(content))
	}
}

func TestFileCache_OverwriteExistingCache(t *testing.T) {
	cachedir := t.TempDir()
	cache := storage.NewFileCache(cachedir)

	err := cache.InitCache()
	require.NoError(t, err)

	fileLocation := messages.FileLocation{
		Bucket: testBucketName,
		Path:   "test/overwrite.txt",
	}

	// Cache first version
	testFile1 := createTestFile(t, "first content")
	defer os.Remove(testFile1)
	err = cache.CacheFile(fileLocation, testFile1)
	require.NoError(t, err)

	// Cache second version (overwrite)
	testFile2 := createTestFile(t, "second content")
	defer os.Remove(testFile2)
	err = cache.CacheFile(fileLocation, testFile2)
	require.NoError(t, err)

	// Get cached file and verify it has the second content
	cachedPath, found, err := cache.GetCachedFile(fileLocation)
	require.NoError(t, err)
	assert.True(t, found)

	content, err := os.ReadFile(cachedPath)
	require.NoError(t, err)
	assert.Equal(t, "second content", string(content))
}

func TestFileCache_DifferentBucketsSamePath(t *testing.T) {
	cachedir := t.TempDir()
	cache := storage.NewFileCache(cachedir)

	err := cache.InitCache()
	require.NoError(t, err)

	samePath := "common/file.txt"

	// Cache file in bucket1
	testFile1 := createTestFile(t, "bucket1 content")
	defer os.Remove(testFile1)
	location1 := messages.FileLocation{Bucket: testBucketOne, Path: samePath}
	err = cache.CacheFile(location1, testFile1)
	require.NoError(t, err)

	// Cache file in bucket2 with same path
	testFile2 := createTestFile(t, "bucket2 content")
	defer os.Remove(testFile2)
	location2 := messages.FileLocation{Bucket: "bucket2", Path: samePath}
	err = cache.CacheFile(location2, testFile2)
	require.NoError(t, err)

	// Verify both are cached separately
	cachedPath1, found1, err := cache.GetCachedFile(location1)
	require.NoError(t, err)
	assert.True(t, found1)

	cachedPath2, found2, err := cache.GetCachedFile(location2)
	require.NoError(t, err)
	assert.True(t, found2)

	// Verify they have different content
	content1, err := os.ReadFile(cachedPath1)
	require.NoError(t, err)
	assert.Equal(t, "bucket1 content", string(content1))

	content2, err := os.ReadFile(cachedPath2)
	require.NoError(t, err)
	assert.Equal(t, "bucket2 content", string(content2))

	// Verify they are different files
	assert.NotEqual(t, cachedPath1, cachedPath2)
}

func TestFileCache_CacheWithDifferentExtensions(t *testing.T) {
	cachedir := t.TempDir()
	cache := storage.NewFileCache(cachedir)

	err := cache.InitCache()
	require.NoError(t, err)

	extensions := []string{".txt", ".cpp", ".py", ".java", ".go"}

	for _, ext := range extensions {
		fileLocation := messages.FileLocation{
			Bucket: testBucketName,
			Path:   "test/file" + ext,
		}

		testFile := createTestFile(t, "content for "+ext)
		defer os.Remove(testFile)

		err := cache.CacheFile(fileLocation, testFile)
		require.NoError(t, err)

		// Verify the cached file preserves the extension
		cachedPath, found, err := cache.GetCachedFile(fileLocation)
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, ext, filepath.Ext(cachedPath), "Extension mismatch for %s", ext)
	}
}

func TestFileCache_GetCachedFile_FileDeleted(t *testing.T) {
	cachedir := t.TempDir()
	cache := storage.NewFileCache(cachedir)

	err := cache.InitCache()
	require.NoError(t, err)

	// Create and cache a file
	testContent := "deleted file test"
	testFile := createTestFile(t, testContent)
	defer os.Remove(testFile)

	fileLocation := messages.FileLocation{
		Bucket: testBucketName,
		Path:   "test/deleted.txt",
	}

	err = cache.CacheFile(fileLocation, testFile)
	require.NoError(t, err)

	// Get the cached file path
	cachedPath, found, err := cache.GetCachedFile(fileLocation)
	require.NoError(t, err)
	require.True(t, found)

	// Delete the cached file
	err = os.Remove(cachedPath)
	require.NoError(t, err)

	// Try to get again - should return not found
	cachedPath2, found2, err := cache.GetCachedFile(fileLocation)
	require.NoError(t, err)
	assert.False(t, found2)
	assert.Empty(t, cachedPath2)
}

func TestFileCache_CacheFile_InvalidSourcePath(t *testing.T) {
	cachedir := t.TempDir()
	cache := storage.NewFileCache(cachedir)

	err := cache.InitCache()
	require.NoError(t, err)

	fileLocation := messages.FileLocation{
		Bucket: testBucketName,
		Path:   "test/invalid.txt",
	}

	// Try to cache a non-existent file
	err = cache.CacheFile(fileLocation, "/non/existent/file.txt")
	assert.Error(t, err)
}

func TestFileCache_CleanExpiredCache_NoExpiredEntries(t *testing.T) {
	cachedir := t.TempDir()
	cache := storage.NewFileCache(cachedir)

	err := cache.InitCache()
	require.NoError(t, err)

	// Cache a fresh file
	testContent := "fresh cache test"
	testFile := createTestFile(t, testContent)
	defer os.Remove(testFile)

	fileLocation := messages.FileLocation{
		Bucket: testBucketName,
		Path:   "test/fresh.txt",
	}

	err = cache.CacheFile(fileLocation, testFile)
	require.NoError(t, err)

	// Clean expired cache
	err = cache.CleanExpiredCache()
	require.NoError(t, err)

	// Verify the file is still cached
	cachedPath, found, err := cache.GetCachedFile(fileLocation)
	require.NoError(t, err)
	assert.True(t, found)
	assert.NotEmpty(t, cachedPath)
}

func TestFileCache_SpecialCharactersInPath(t *testing.T) {
	cachedir := t.TempDir()
	cache := storage.NewFileCache(cachedir)

	err := cache.InitCache()
	require.NoError(t, err)

	// File location with special characters
	fileLocation := messages.FileLocation{
		Bucket: testBucketName,
		Path:   "test/файл с пробелами and special-chars_123.txt",
	}

	testContent := "special characters test"
	testFile := createTestFile(t, testContent)
	defer os.Remove(testFile)

	err = cache.CacheFile(fileLocation, testFile)
	require.NoError(t, err)

	// Verify cached file can be retrieved
	cachedPath, found, err := cache.GetCachedFile(fileLocation)
	require.NoError(t, err)
	assert.True(t, found)

	content, err := os.ReadFile(cachedPath)
	require.NoError(t, err)
	assert.Equal(t, testContent, string(content))
}

func TestFileCache_EvictionWhenFull(t *testing.T) {
	cache := storage.NewFileCache(t.TempDir())
	require.NoError(t, cache.InitCache())
	src := createTestFile(t, "content")
	defer os.Remove(src)

	loc := func(i int) messages.FileLocation {
		return messages.FileLocation{Bucket: testBucketName, Path: fmt.Sprintf("test/file%d.txt", i)}
	}

	// Fill the cache exactly to its limit, then add one more to force an eviction.
	for i := range constants.CacheMaxEntries {
		require.NoError(t, cache.CacheFile(loc(i), src))
	}
	oldestPath, found, err := cache.GetCachedFile(loc(0))
	require.NoError(t, err)
	require.True(t, found, "cache must hold CacheMaxEntries entries before eviction")

	require.NoError(t, cache.CacheFile(loc(constants.CacheMaxEntries), src))

	_, found, err = cache.GetCachedFile(loc(0))
	require.NoError(t, err)
	assert.False(t, found, "oldest entry should be evicted")
	assert.NoFileExists(t, oldestPath, "evicted file should be removed from disk")

	for _, i := range []int{1, constants.CacheMaxEntries} {
		_, found, err = cache.GetCachedFile(loc(i))
		require.NoError(t, err)
		assert.True(t, found, "entry %d should still be cached", i)
	}

	// Re-caching an existing key must not evict anything.
	require.NoError(t, cache.CacheFile(loc(1), src))
	_, found, _ = cache.GetCachedFile(loc(2))
	assert.True(t, found, "re-caching an existing key should not evict")
}

// Run with -race: all workers share one cache.
func TestFileCache_ConcurrentUse(t *testing.T) {
	cacheDir := t.TempDir()
	cache := storage.NewFileCache(cacheDir)
	require.NoError(t, cache.InitCache())
	src := createTestFile(t, "content")

	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			loc := messages.FileLocation{Bucket: testBucketName, Path: fmt.Sprintf("file%d.txt", i%4)}
			if err := cache.CacheFile(loc, src); err != nil {
				t.Errorf("cache file: %v", err)
			}
			path, found, err := cache.GetCachedFile(loc)
			if err != nil || !found {
				t.Errorf("expected a hit, got %v, %v", found, err)
			}
			// Another worker must never see a half-written file.
			if content, err := os.ReadFile(path); err != nil || string(content) != "content" {
				t.Errorf("got %q, %v", content, err)
			}
		})
	}
	wg.Wait()

	files, err := os.ReadDir(cacheDir)
	require.NoError(t, err)
	assert.Len(t, files, 4, "temporary files must not stay behind")
}
