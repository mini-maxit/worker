package executor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mini-maxit/worker/internal/stages/packager"
	"github.com/mini-maxit/worker/pkg/constants"
	customErr "github.com/mini-maxit/worker/pkg/errors"
	"github.com/mini-maxit/worker/pkg/languages"
	"github.com/mini-maxit/worker/pkg/messages"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func compileCfg(lang languages.LanguageType, version string) CommandConfig {
	return CommandConfig{
		LanguageType:    lang,
		LanguageVersion: version,
		SourceFilePath:  "/pkg/src/solution.cpp",
		DirConfig: &packager.TaskDirConfig{
			UserExecFilePath:   "/pkg/solution",
			CompileErrFilePath: "/pkg/compile.err",
		},
	}
}

func TestBuildCompileCommand(t *testing.T) {
	cmd, err := buildCompileCommand(compileCfg(languages.CPP, "20"))
	require.NoError(t, err)
	assert.Equal(t, []string{"g++", "-o", "solution", "-std=c++20", "solution.cpp"}, cmd)

	_, err = buildCompileCommand(compileCfg(languages.CPP, "98"))
	require.ErrorIs(t, err, customErr.ErrInvalidVersion)

	cmd, err = buildCompileCommand(compileCfg(languages.PYTHON, "3.11"))
	require.NoError(t, err)
	assert.Empty(t, cmd)

	cmd, err = buildCompileCommand(compileCfg(languages.LanguageType(99), ""))
	require.NoError(t, err)
	assert.Empty(t, cmd)
}

func TestBuildEnvironmentVariables_Compiled(t *testing.T) {
	cfg := compileCfg(languages.CPP, "17")
	cfg.RequiresCompiling = true
	cfg.TestCases = []messages.TestCase{
		{Order: 1, TimeLimitMs: 100, MemoryLimitKB: 1024, InputFile: messages.FileLocation{Path: "in/1.in"}},
		{Order: 2, TimeLimitMs: 200, MemoryLimitKB: 2048, InputFile: messages.FileLocation{Path: "in/2.in"}},
	}

	env, err := buildEnvironmentVariables(cfg)
	require.NoError(t, err)
	joined := strings.Join(env, "\n")
	assert.Contains(t, joined, "TIME_LIMITS_MS=100 200")
	assert.Contains(t, joined, "MEM_LIMITS_KB=1024 2048")
	assert.Contains(t, joined, "REQUIRES_COMPILATION=true")
	assert.Contains(t, joined, "COMPILE_CMD=g++ -o solution -std=c++17 solution.cpp")
	assert.Contains(t, joined, "EXEC_FILE=solution")
	assert.Contains(t, joined, "COMPILE_ERR_FILE=compile.err")
}

func TestBuildEnvironmentVariables_Errors(t *testing.T) {
	cfg := compileCfg(languages.CPP, "98")
	cfg.RequiresCompiling = true
	_, err := buildEnvironmentVariables(cfg)
	require.ErrorIs(t, err, customErr.ErrInvalidVersion, "bad compiler version is surfaced")

	cfg = compileCfg(languages.PYTHON, "3.11")
	cfg.DirConfig.UserExecFilePath = "/pkg/bad;name"
	_, err = buildEnvironmentVariables(cfg)
	require.Error(t, err, "unsafe executable name is rejected")
}

func TestRunTimeout_LeavesEveryTestItsLimit(t *testing.T) {
	testCases := make([]messages.TestCase, 20)
	for i := range testCases {
		testCases[i].TimeLimitMs = 5000
	}
	timeout := (&executor{maxRunTimeSec: constants.ContainerMaxRunTime}).runTimeout(testCases)
	assert.Equal(t, 140*time.Second, timeout) // 30 s + 20 * (5 s + 0.5 s)
}

func TestOutputLimitKB(t *testing.T) {
	for _, c := range []struct {
		expected int64
		want     int64
	}{
		{expected: 10, want: constants.MinOutputLimitKB},
		{expected: 4 << 20, want: 4505}, // 4 MB + 10%
		{expected: 10 << 20, want: 10240},
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "1.out")
		require.NoError(t, os.WriteFile(path, nil, 0o600))
		require.NoError(t, os.Truncate(path, c.expected))

		assert.Equal(t, c.want, outputLimitKB(CommandConfig{
			DirConfig: &packager.TaskDirConfig{OutputDirPath: dir},
			TestCases: []messages.TestCase{{ExpectedOutput: messages.FileLocation{Path: "task/1/1.out"}}},
		}))
	}
}
