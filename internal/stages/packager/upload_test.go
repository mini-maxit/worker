package packager_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/mini-maxit/worker/internal/stages/packager"
	"github.com/mini-maxit/worker/pkg/messages"
	"github.com/mini-maxit/worker/tests/mocks"
	gomock "go.uber.org/mock/gomock"
)

func TestSendSolutionPackage_SkipsEmptyAndMissingFiles(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockStorage := mocks.NewMockStorage(ctrl) // no UploadFile expected

	dir := t.TempDir()
	// Output file exists but is empty; error and diff files are missing entirely.
	if err := os.WriteFile(filepath.Join(dir, "out.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	tc := messages.TestCase{
		StdOutResult: messages.FileLocation{Bucket: "b", Path: "o/out.txt"},
		StdErrResult: messages.FileLocation{Bucket: "b", Path: "e/err.txt"},
		DiffResult:   messages.FileLocation{Bucket: "b", Path: "d/diff.txt"},
	}
	cfg := &packager.TaskDirConfig{UserOutputDirPath: dir, UserErrorDirPath: dir, UserDiffDirPath: dir}

	p := packager.NewPackager(mockStorage, mocks.NewMockFileCache(ctrl))
	if err := p.SendSolutionPackage(cfg, []messages.TestCase{tc}, false, "msg"); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
}

func TestSendSolutionPackage_UploadErrorIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockStorage := mocks.NewMockStorage(ctrl)

	dir := t.TempDir()
	outPath := filepath.Join(dir, "out.txt")
	if err := os.WriteFile(outPath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	uploadErr := errors.New("storage down")
	mockStorage.EXPECT().UploadFile(outPath, "b", "o/out.txt").Return(uploadErr)

	tc := messages.TestCase{StdOutResult: messages.FileLocation{Bucket: "b", Path: "o/out.txt"}}
	cfg := &packager.TaskDirConfig{UserOutputDirPath: dir}

	p := packager.NewPackager(mockStorage, mocks.NewMockFileCache(ctrl))
	if err := p.SendSolutionPackage(cfg, []messages.TestCase{tc}, false, "msg"); !errors.Is(err, uploadErr) {
		t.Fatalf("expected upload error, got %v", err)
	}
}

func TestSendSolutionPackage_CompileErrUploadError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockStorage := mocks.NewMockStorage(ctrl)

	compErr := filepath.Join(t.TempDir(), "compile.err")
	if err := os.WriteFile(compErr, []byte("err"), 0o644); err != nil {
		t.Fatal(err)
	}
	uploadErr := errors.New("storage down")
	mockStorage.EXPECT().UploadFile(compErr, "b", "c.err").Return(uploadErr)

	tc := messages.TestCase{StdErrResult: messages.FileLocation{Bucket: "b", Path: "c.err"}}
	p := packager.NewPackager(mockStorage, mocks.NewMockFileCache(ctrl))
	cfg := &packager.TaskDirConfig{CompileErrFilePath: compErr}
	err := p.SendSolutionPackage(cfg, []messages.TestCase{tc}, true, "msg")
	if !errors.Is(err, uploadErr) {
		t.Fatalf("expected upload error, got %v", err)
	}
}
