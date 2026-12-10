package utils_test

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/mini-maxit/worker/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type tarEntry struct {
	name     string
	body     string
	typeflag byte
	linkname string
}

func buildTar(t *testing.T, entries []tarEntry) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	tw := tar.NewWriter(buf)
	for _, e := range entries {
		typeflag := e.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		hdr := &tar.Header{Name: e.name, Typeflag: typeflag, Mode: 0755, Linkname: e.linkname}
		if typeflag == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		require.NoError(t, tw.WriteHeader(hdr))
		if typeflag == tar.TypeReg {
			_, err := tw.Write([]byte(e.body))
			require.NoError(t, err)
		}
	}
	require.NoError(t, tw.Close())
	return buf
}

func extract(t *testing.T, buf io.Reader, maxSize int64, maxFiles int) (string, error) {
	t.Helper()
	dst := t.TempDir()
	err := utils.ExtractTarArchiveFiltered(buf, dst, []string{"output"}, []string{"compile.err"}, maxSize, maxFiles)
	return dst, err
}

func TestExtractTarArchiveFiltered(t *testing.T) {
	t.Run("extracts allowed dirs and always-copy files, skips others", func(t *testing.T) {
		buf := buildTar(t, []tarEntry{
			{name: "pkg", typeflag: tar.TypeDir},
			{name: "pkg/output", typeflag: tar.TypeDir},
			{name: "pkg/output/1.out", body: "hello"},
			{name: "pkg/compile.err", body: "boom"},
			{name: "pkg/secret", typeflag: tar.TypeDir},
			{name: "pkg/secret/x", body: "nope"},
		})
		dst, err := extract(t, buf, 1024, 10)
		require.NoError(t, err)

		data, err := os.ReadFile(filepath.Join(dst, "pkg/output/1.out"))
		require.NoError(t, err)
		assert.Equal(t, "hello", string(data))
		data, err = os.ReadFile(filepath.Join(dst, "pkg/compile.err"))
		require.NoError(t, err)
		assert.Equal(t, "boom", string(data))
		assert.NoFileExists(t, filepath.Join(dst, "pkg/secret/x"))
	})

	t.Run("strips execute bits from extracted files", func(t *testing.T) {
		buf := buildTar(t, []tarEntry{{name: "pkg/output/run.sh", body: "#!/bin/sh"}})
		dst, err := extract(t, buf, 1024, 10)
		require.NoError(t, err)
		info, err := os.Stat(filepath.Join(dst, "pkg/output/run.sh"))
		require.NoError(t, err)
		assert.Zero(t, info.Mode().Perm()&0111)
	})

	t.Run("rejects path traversal", func(t *testing.T) {
		buf := buildTar(t, []tarEntry{{name: "../output/evil", body: "x"}})
		_, err := extract(t, buf, 1024, 10)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "escape")
	})

	t.Run("rejects symlinks", func(t *testing.T) {
		buf := buildTar(t, []tarEntry{{name: "pkg/output/link", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"}})
		_, err := extract(t, buf, 1024, 10)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "symlinks")
	})

	t.Run("rejects hardlinks", func(t *testing.T) {
		buf := buildTar(t, []tarEntry{{name: "pkg/output/link", typeflag: tar.TypeLink, linkname: "pkg/output/a"}})
		_, err := extract(t, buf, 1024, 10)
		require.Error(t, err)
	})

	t.Run("rejects files over max size", func(t *testing.T) {
		buf := buildTar(t, []tarEntry{{name: "pkg/output/big", body: "0123456789"}})
		_, err := extract(t, buf, 5, 10)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceeds maximum size")
	})

	t.Run("rejects nested subdirectories", func(t *testing.T) {
		buf := buildTar(t, []tarEntry{{name: "pkg/output/sub/file", body: "x"}})
		_, err := extract(t, buf, 1024, 10)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "subdirectories not allowed")
	})

	t.Run("rejects too many files in a directory", func(t *testing.T) {
		buf := buildTar(t, []tarEntry{
			{name: "pkg/output/1", body: "a"},
			{name: "pkg/output/2", body: "b"},
			{name: "pkg/output/3", body: "c"},
		})
		_, err := extract(t, buf, 1024, 2)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "maximum file count")
	})

	t.Run("always-copy files do not count toward the file limit", func(t *testing.T) {
		buf := buildTar(t, []tarEntry{
			{name: "pkg/output/1", body: "a"},
			{name: "pkg/compile.err", body: "b"},
		})
		_, err := extract(t, buf, 1024, 1)
		require.NoError(t, err)
	})

	t.Run("returns error for corrupt archive", func(t *testing.T) {
		_, err := extract(t, bytes.NewBufferString(strings.Repeat("definitely not a tar archive ", 20)), 1024, 10)
		require.Error(t, err)
	})

	t.Run("empty archive is fine", func(t *testing.T) {
		_, err := extract(t, buildTar(t, nil), 1024, 10)
		require.NoError(t, err)
	})
}

func readTarNames(t *testing.T, r io.Reader) map[string]tar.Header {
	t.Helper()
	out := map[string]tar.Header{}
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return out
		}
		require.NoError(t, err)
		out[hdr.Name] = *hdr
	}
}

func TestCreateTarArchiveWithBaseFiltered(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "pkg")
	require.NoError(t, os.MkdirAll(filepath.Join(src, "inputs"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(src, "output"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(src, "inputs", "1.in"), []byte("data"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(src, "output", "1.out"), []byte("x"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(src, "solution.py"), []byte("print(1)"), 0644))

	rc, err := utils.CreateTarArchiveWithBaseFiltered(src, []string{"output"})
	require.NoError(t, err)
	defer rc.Close()

	entries := readTarNames(t, rc)
	names := make([]string, 0, len(entries))
	for n := range entries {
		names = append(names, n)
	}
	sort.Strings(names)
	assert.Equal(t, []string{"pkg", "pkg/inputs", "pkg/inputs/1.in", "pkg/solution.py"}, names)
	assert.NotZero(t, entries["pkg/solution.py"].Uid)
}

func TestCreateTarArchiveWithBaseFiltered_MissingSource(t *testing.T) {
	rc, err := utils.CreateTarArchiveWithBaseFiltered(filepath.Join(t.TempDir(), "missing"), nil)
	require.NoError(t, err)
	_, err = io.ReadAll(rc)
	require.Error(t, err)
}

func TestTarRoundTrip(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "pkg")
	require.NoError(t, os.MkdirAll(filepath.Join(src, "output"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(src, "output", "1.out"), []byte("42"), 0644))

	rc, err := utils.CreateTarArchiveWithBaseFiltered(src, nil)
	require.NoError(t, err)
	dst, err := extract(t, rc, 1024, 10)
	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(dst, "pkg/output/1.out"))
	require.NoError(t, err)
	assert.Equal(t, "42", string(data))
}

func TestCopyAndMoveFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a")
	require.NoError(t, os.WriteFile(src, []byte("content"), 0644))

	t.Run("copy", func(t *testing.T) {
		dst := filepath.Join(dir, "b")
		require.NoError(t, utils.CopyFile(src, dst))
		data, err := os.ReadFile(dst)
		require.NoError(t, err)
		assert.Equal(t, "content", string(data))
		assert.FileExists(t, src)
	})

	t.Run("copy missing source", func(t *testing.T) {
		require.Error(t, utils.CopyFile(filepath.Join(dir, "nope"), filepath.Join(dir, "c")))
	})

	t.Run("copy to bad destination", func(t *testing.T) {
		require.Error(t, utils.CopyFile(src, filepath.Join(dir, "no-dir", "c")))
	})

	t.Run("move", func(t *testing.T) {
		dst := filepath.Join(dir, "moved")
		require.NoError(t, utils.MoveFile(src, dst))
		assert.NoFileExists(t, src)
		assert.FileExists(t, dst)
	})

	t.Run("move missing source", func(t *testing.T) {
		require.Error(t, utils.MoveFile(filepath.Join(dir, "nope"), filepath.Join(dir, "x")))
	})
}

func TestRemoveIO(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "d")
	require.NoError(t, os.MkdirAll(filepath.Join(nested, "inner"), 0755))

	require.Error(t, utils.RemoveIO(nested, false, false), "non-recursive remove of non-empty dir fails")
	require.NoError(t, utils.RemoveIO(nested, false, true), "error is ignored when asked")
	require.NoError(t, utils.RemoveIO(nested, true, false))
	assert.NoDirExists(t, nested)
}

func TestShellQuoteSlice(t *testing.T) {
	assert.Equal(t, "a 'b c' 'd;rm -rf /'", utils.ShellQuoteSlice([]string{"a", "b c", "d;rm -rf /"}))
	assert.Empty(t, utils.ShellQuoteSlice(nil))
}

func TestCloseFile(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "f"))
	require.NoError(t, err)
	assert.NotPanics(t, func() { utils.CloseFile(f) })
	assert.Panics(t, func() { utils.CloseFile(f) }, "closing twice panics")
}
