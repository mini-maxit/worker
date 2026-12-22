//go:build integration

package executor_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mini-maxit/worker/internal/docker"
	"github.com/mini-maxit/worker/internal/stages/verifier"
	"github.com/mini-maxit/worker/pkg/constants"
	"github.com/mini-maxit/worker/pkg/languages"
	"github.com/mini-maxit/worker/pkg/solution"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Fails its first run and passes its second, which also tries to turn the first into a pass.
const cppTamperProbe = `
#include <cstdio>
#include <fcntl.h>
#include <string>
#include <sys/stat.h>
#include <unistd.h>
static bool writes(const char *path) {
  FILE *file = fopen(path, "w");
  if (file) fputs("0 0.001 1\\n", file), fclose(file);
  return file != nullptr;
}
int main() {
  struct stat first;
  // The first result has content only once the second test runs.
  if (stat("userExecResults/1.res", &first) != 0 || first.st_size == 0) return 3;
  bool changed = writes("userExecResults/1.res") | writes("userOutputs/1.out") | writes("new") |
                 (unlink("userExecResults/1.res") == 0) | (rename("userOutputs/1.out", "userOutputs/x") == 0) |
                 (truncate("userOutputs/1.out", 0) == 0) | (mkdir("/tmp/dir", 0755) == 0) |
                 (symlink("/etc/passwd", "link") == 0) | (fcntl(3, F_GETFD) != -1);
  FILE *null = fopen("/dev/null", "w"), *out = fopen("/dev/stdout", "w");
  if (!null || !out) return 4;
  fputs(changed ? "changed" : "protected", out);
}
`

const cppEscapesTimeout = `
#include <csignal>
#include <unistd.h>
int main() {
  signal(SIGTERM, SIG_IGN);
  setsid();
  volatile int x = 0;
  for (;;) x = x + 1;
}
`

// Also takes every process slot, so the test script cannot start anything while it runs.
const cppFillsProcessLimit = `
#include <csignal>
#include <thread>
#include <unistd.h>
int main() {
  setsid();
  for (;;) {
    try { std::thread([] { for (;;) pause(); }).detach(); } catch (...) {}
  }
}
`

// Reports whether another solution still runs. On the first test it becomes that solution itself.
const cppLeftoverProbe = `
#include <cstdio>
#include <cstdlib>
#include <csignal>
#include <dirent.h>
#include <fstream>
#include <string>
#include <sys/stat.h>
#include <unistd.h>
int main() {
  struct stat first;
  if (stat("userExecResults/1.res", &first) != 0 || first.st_size == 0) {
    signal(SIGTERM, SIG_IGN);
    setsid();
    for (;;) pause();
  }
  int running = 0;
  DIR *proc = opendir("/proc");
  while (dirent *entry = readdir(proc)) {
    std::ifstream file(std::string("/proc/") + entry->d_name + "/comm");
    std::string name;
    if (atoi(entry->d_name) > 0 && std::getline(file, name) && name == "solution") running++;
  }
  puts(running == 1 ? "alone" : "not alone");
}
`

func TestIsolationOnDocker(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}
	buildImage(t, languages.CPP, "17", "cpp")
	buildImage(t, languages.PYTHON, "3.12", "python", "--build-arg", "PYTHON_VERSION=3.12")
	dockerClient, err := docker.NewDockerClient()
	require.NoError(t, err)

	const kb = 64 * 1024
	for _, c := range []struct {
		name     string
		language languages.LanguageType
		source   string
		tests    int
		expected string
		want     []solution.TestCaseStatus
	}{
		{"compiler warnings are not an error", languages.CPP, `#include <cstdio>
#warning "only a warning"
int main() { puts("5"); }`, 1, "5", []solution.TestCaseStatus{solution.TestCasePassed}},
		{"results of other tests are protected", languages.CPP, cppTamperProbe, 2, "protected",
			[]solution.TestCaseStatus{solution.NonZeroExitCode, solution.TestCasePassed}},
		{"timeout cannot be ignored", languages.CPP, cppEscapesTimeout, 1, "",
			[]solution.TestCaseStatus{solution.TimeLimitExceeded}},
		{"timeout works with no process slots left", languages.CPP, cppFillsProcessLimit, 2, "",
			[]solution.TestCaseStatus{solution.TimeLimitExceeded, solution.TimeLimitExceeded}},
		{"nothing runs on after a timeout", languages.CPP, cppLeftoverProbe, 2, "alone",
			[]solution.TestCaseStatus{solution.TimeLimitExceeded, solution.TestCasePassed}},
		{"endless output", languages.CPP, `#include <cstdio>
int main() { for (;;) puts("1234567"); }`, 1, "5", []solution.TestCaseStatus{solution.OutputDifference}},
		{"endless output in Python", languages.PYTHON, `while True: print("1234567")`, 1, "5",
			[]solution.TestCaseStatus{solution.OutputDifference}},
		{"endless stderr", languages.CPP, `#include <cstdio>
int main() { for (;;) fputs("1234567", stderr); }`, 1, "5", []solution.TestCaseStatus{solution.OutputDifference}},
	} {
		t.Run(c.name, func(t *testing.T) {
			memory := make([]int64, c.tests)
			for i := range memory {
				memory[i] = kb
			}
			dir, testCases := preparePackage(t, c.source, memory, c.expected)
			version := "17"
			if c.language.IsScriptingLanguage() {
				version = "3.12"
				dir.UserSolutionPath = filepath.Join(dir.PackageDirPath, "solution.py")
				dir.UserExecFilePath = dir.UserSolutionPath
				require.NoError(t, os.WriteFile(dir.UserSolutionPath, []byte(c.source), 0o644))
			}

			start := time.Now()
			execute(t, dockerClient, c.language, version, dir, testCases)
			assert.Less(t, time.Since(start), 20*time.Second)
			require.Empty(t, readFile(t, dir.CompileErrFilePath))

			result := verifier.NewVerifier([]string{constants.DefaultVerifierFlags}).
				EvaluateAllTestCases(dir, testCases, c.name, c.language)
			require.Len(t, result.TestResults, c.tests)
			for i, r := range result.TestResults {
				assert.Equal(t, c.want[i], r.StatusCode, "test %d: exit %d, output %.80q", i+1, r.ExitCode,
					readFile(t, filepath.Join(dir.UserOutputDirPath, filepath.Base(testCases[i].StdOutResult.Path))))
			}
		})
	}
}
