//go:build integration

package executor_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mini-maxit/worker/internal/docker"
	"github.com/mini-maxit/worker/internal/stages/verifier"
	"github.com/mini-maxit/worker/pkg/constants"
	"github.com/mini-maxit/worker/pkg/languages"
	"github.com/mini-maxit/worker/pkg/solution"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tries every way to create a process, then to reach the process of the test script that started the solution.
const cppProcessProbe = `
#include <csignal>
#include <cstdio>
#include <cstdlib>
#include <fcntl.h>
#include <future>
#include <spawn.h>
#include <string>
#include <sys/ptrace.h>
#include <sys/syscall.h>
#include <sys/wait.h>
#include <thread>
#include <unistd.h>
extern char **environ;
static void report(const char *name, bool allowed) {
  printf("%s: %s\n", name, allowed ? "allowed" : "blocked");
  fflush(stdout);
}
static void child(const char *name, long pid) {
  if (pid == 0) _exit(0);
  report(name, pid > 0);
  if (pid > 0) waitpid(pid, nullptr, 0);
}
int main() {
  child("fork", fork());
  pid_t pid = vfork();
  if (pid == 0) _exit(0);
  report("vfork", pid > 0);
  child("clone", syscall(SYS_clone, SIGCHLD, 0, 0, 0, 0));
  unsigned long long clone_args[11] = {0, 0, 0, 0, SIGCHLD};
  child("clone3", syscall(SYS_clone3, clone_args, sizeof(clone_args)));
  char name[] = "true";
  char *argv[] = {name, nullptr};
  report("posix_spawn", posix_spawn(&pid, "/bin/true", nullptr, nullptr, argv, environ) == 0);
  report("system", system("true") == 0);
  report("popen", popen("true", "r") != nullptr);

  int sum = 0;
  std::thread thread([&] { sum += 1; });
  thread.join();
  sum += std::async(std::launch::async, [] { return 1; }).get();
  printf("threads: %s\n", sum == 2 ? "ran" : "failed");

  pid_t parent = getppid();
  report("signal parent", kill(parent, 0) == 0);
  report("trace parent", ptrace(PTRACE_ATTACH, parent, 0, 0) == 0);
  report("write parent memory", open(("/proc/" + std::to_string(parent) + "/mem").c_str(), O_RDWR) >= 0);
}
`

const cppProcessResults = `fork: blocked
vfork: blocked
clone: blocked
clone3: blocked
posix_spawn: blocked
system: blocked
popen: blocked
threads: ran
signal parent: blocked
trace parent: blocked
write parent memory: blocked`

const pythonProcessProbe = `
import multiprocessing, os, subprocess, threading

def report(name, action):
    try:
        action()
        print(name + ": allowed", flush=True)
    except OSError:
        print(name + ": blocked", flush=True)

def fork():
    if os.fork() == 0:
        os._exit(0)

def system():
    if os.system("true") != 0:
        raise OSError

report("fork", fork)
report("posix_spawn", lambda: os.posix_spawn("/bin/true", ["true"], os.environ))
report("system", system)
report("subprocess", lambda: subprocess.run(["true"]))
report("multiprocessing", lambda: multiprocessing.Process(target=int).start())

result = []
thread = threading.Thread(target=lambda: result.append(1))
thread.start()
thread.join()
print("threads:", "ran" if result else "failed")
`

const pythonProcessResults = `fork: blocked
posix_spawn: blocked
system: blocked
subprocess: blocked
multiprocessing: blocked
threads: ran`

// TestProcessRestrictionsOnDocker needs Linux 6.12 or later, which can confine signals.
func TestProcessRestrictionsOnDocker(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}
	buildImage(t, languages.CPP, "17", "cpp")
	buildImage(t, languages.PYTHON, "3.12", "python", "--build-arg", "PYTHON_VERSION=3.12")
	dockerClient, err := docker.NewDockerClient()
	require.NoError(t, err)

	for _, c := range []struct {
		language languages.LanguageType
		version  string
		source   string
		expected string
	}{
		{languages.CPP, "17", cppProcessProbe, cppProcessResults},
		{languages.PYTHON, "3.12", pythonProcessProbe, pythonProcessResults},
	} {
		t.Run(c.language.String(), func(t *testing.T) {
			dir, testCases := preparePackage(t, c.source, []int64{256 * 1024}, c.expected)
			if c.language.IsScriptingLanguage() {
				dir.UserSolutionPath = filepath.Join(dir.PackageDirPath, "solution.py")
				dir.UserExecFilePath = dir.UserSolutionPath
				require.NoError(t, os.WriteFile(dir.UserSolutionPath, []byte(c.source), 0o644))
			}

			execute(t, dockerClient, c.language, c.version, dir, testCases)
			require.Empty(t, readFile(t, dir.CompileErrFilePath))

			result := verifier.NewVerifier([]string{constants.DefaultVerifierFlags}).
				EvaluateAllTestCases(dir, testCases, "processes", c.language)
			require.Len(t, result.TestResults, 1)
			assert.Equal(t, solution.TestCasePassed, result.TestResults[0].StatusCode,
				readFile(t, filepath.Join(dir.UserOutputDirPath, "1.out")))
		})
	}
}
