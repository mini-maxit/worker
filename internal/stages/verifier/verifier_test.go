package verifier_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/mini-maxit/worker/internal/stages/packager"
	. "github.com/mini-maxit/worker/internal/stages/verifier"
	"github.com/mini-maxit/worker/pkg/constants"
	"github.com/mini-maxit/worker/pkg/languages"
	"github.com/mini-maxit/worker/pkg/messages"
	"github.com/mini-maxit/worker/pkg/solution"
	"github.com/mini-maxit/worker/tests"
)

const testOutputFileName = "out.txt"

func TestEvaluateAllTestCases_AllPass(t *testing.T) {
	dir := t.TempDir()
	userOutDir := filepath.Join(dir, "userOut")
	expectedOutDir := filepath.Join(dir, "expected")
	userDiffDir := filepath.Join(dir, "userDiff")
	userErrDir := filepath.Join(dir, "userErr")
	execResDir := filepath.Join(dir, "execRes")

	// prepare files: expected and user output identical
	tests.WriteFile(t, expectedOutDir, testOutputFileName, "hello\n")
	tests.WriteFile(t, userOutDir, testOutputFileName, "hello\n")
	tests.WriteFile(t, execResDir, "1."+constants.ExecutionResultFileExt, "0 0.100 0\n")

	cfg := &packager.TaskDirConfig{
		UserOutputDirPath:     userOutDir,
		OutputDirPath:         expectedOutDir,
		UserDiffDirPath:       userDiffDir,
		UserErrorDirPath:      userErrDir,
		UserExecResultDirPath: execResDir,
	}

	ver := NewVerifier([]string{})

	tc := messages.TestCase{
		Order:          1,
		StdOutResult:   messages.FileLocation{Path: testOutputFileName},
		ExpectedOutput: messages.FileLocation{Path: testOutputFileName}}

	res := ver.EvaluateAllTestCases(cfg, []messages.TestCase{tc}, "msg1", languages.PYTHON)
	if res.StatusCode != solution.Success {
		t.Fatalf("expected success, got: %v, message: %s", res.StatusCode, res.Message)
	}
	if len(res.TestResults) != 1 || !res.TestResults[0].Passed {
		t.Fatalf("expected test passed, got %+v", res.TestResults)
	}
	if res.TestResults[0].ExitCode != constants.ExitCodeSuccess {
		t.Fatalf("expected exit code %d, got %d", constants.ExitCodeSuccess, res.TestResults[0].ExitCode)
	}
	if res.Message != constants.SolutionMessageSuccess {
		t.Fatalf("expected message %q, got %q", constants.SolutionMessageSuccess, res.Message)
	}
}

func TestEvaluateAllTestCases_OutputDifference(t *testing.T) {
	dir := t.TempDir()
	userOutDir := filepath.Join(dir, "userOut")
	expectedOutDir := filepath.Join(dir, "expected")
	userDiffDir := filepath.Join(dir, "userDiff")
	userErrDir := filepath.Join(dir, "userErr")
	execResDir := filepath.Join(dir, "execRes")

	tests.WriteFile(t, expectedOutDir, testOutputFileName, "hello\n")
	tests.WriteFile(t, userOutDir, testOutputFileName, "hi\n")
	tests.WriteFile(t, execResDir, "1."+constants.ExecutionResultFileExt, "0 0.050 0\n")

	cfg := &packager.TaskDirConfig{
		UserOutputDirPath:     userOutDir,
		OutputDirPath:         expectedOutDir,
		UserDiffDirPath:       userDiffDir,
		UserErrorDirPath:      userErrDir,
		UserExecResultDirPath: execResDir,
	}

	ver := NewVerifier([]string{})
	tc := messages.TestCase{
		Order:          1,
		StdOutResult:   messages.FileLocation{Path: testOutputFileName},
		ExpectedOutput: messages.FileLocation{Path: testOutputFileName}}
	res := ver.EvaluateAllTestCases(cfg, []messages.TestCase{tc}, "msg2", languages.PYTHON)
	if res.StatusCode != solution.TestFailed {
		t.Fatalf("expected test failed, got: %v", res.StatusCode)
	}
	if res.TestResults[0].StatusCode != solution.OutputDifference {
		t.Fatalf("expected output difference code, got: %v", res.TestResults[0].StatusCode)
	}
	if res.TestResults[0].ExitCode != constants.ExitCodeSuccess {
		t.Fatalf("expected exit code %d, got %d", constants.ExitCodeSuccess, res.TestResults[0].ExitCode)
	}
	expectedMsg := "1. " + constants.SolutionMessageOutputDifference + "."
	if res.Message != expectedMsg {
		t.Fatalf("expected message %q, got %q", expectedMsg, res.Message)
	}
}

func TestEvaluateAllTestCases_TimeAndMemoryAndRuntime(t *testing.T) {
	dir := t.TempDir()
	userOutDir := filepath.Join(dir, "userOut")
	expectedOutDir := filepath.Join(dir, "expected")
	userDiffDir := filepath.Join(dir, "userDiff")
	userErrDir := filepath.Join(dir, "userErr")
	execResDir := filepath.Join(dir, "execRes")

	tests.WriteFile(t, expectedOutDir, testOutputFileName, "whatever\n")
	tests.WriteFile(t, userOutDir, testOutputFileName, "whatever\n")
	// time limit exceeded (exit code 143)
	tests.WriteFile(t, execResDir, "1."+constants.ExecutionResultFileExt, "143 0.0 0\n")

	cfg := &packager.TaskDirConfig{
		UserOutputDirPath:     userOutDir,
		OutputDirPath:         expectedOutDir,
		UserDiffDirPath:       userDiffDir,
		UserErrorDirPath:      userErrDir,
		UserExecResultDirPath: execResDir,
	}
	ver := NewVerifier([]string{})
	tc := messages.TestCase{
		Order:          1,
		StdOutResult:   messages.FileLocation{Path: testOutputFileName},
		ExpectedOutput: messages.FileLocation{Path: testOutputFileName},
		TimeLimitMs:    5,
	}
	res := ver.EvaluateAllTestCases(cfg, []messages.TestCase{tc}, "msg3", languages.PYTHON)
	if res.TestResults[0].StatusCode != solution.TimeLimitExceeded {
		t.Fatalf("expected time limit status, got: %v", res.TestResults[0].StatusCode)
	}
	if res.TestResults[0].ExitCode != constants.ExitCodeTimeLimitExceeded {
		t.Fatalf("expected exit code %d, got %d", constants.ExitCodeTimeLimitExceeded, res.TestResults[0].ExitCode)
	}
	expectedMsg := "1. " + constants.SolutionMessageTimeout + "."
	if res.Message != expectedMsg {
		t.Fatalf("expected message %q, got %q", expectedMsg, res.Message)
	}

	// runtime error (exit code 2)
	tests.WriteFile(t, execResDir, "1."+constants.ExecutionResultFileExt, "2 0.0 0\n")
	res = ver.EvaluateAllTestCases(cfg, []messages.TestCase{tc}, "msg5", languages.PYTHON)
	if res.TestResults[0].StatusCode != solution.NonZeroExitCode {
		t.Fatalf("expected runtime error status, got: %v", res.TestResults[0].StatusCode)
	}
	if res.TestResults[0].ExitCode != 2 {
		t.Fatalf("expected exit code 2, got %d", res.TestResults[0].ExitCode)
	}
	expectedMsg = "1. " + constants.SolutionMessageNonZeroExitCode + "."
	if res.Message != expectedMsg {
		t.Fatalf("expected message %q, got %q", expectedMsg, res.Message)
	}
}

func setupMLETestCase(
	t *testing.T,
	exitCode int,
	peakMem int64,
	execTime float64,
) (*packager.TaskDirConfig, messages.TestCase) {
	dir := t.TempDir()
	userOutDir := filepath.Join(dir, "userOut")
	expectedOutDir := filepath.Join(dir, "expected")
	userDiffDir := filepath.Join(dir, "userDiff")
	userErrDir := filepath.Join(dir, "userErr")
	execResDir := filepath.Join(dir, "execRes")

	tests.WriteFile(t, expectedOutDir, testOutputFileName, "output\n")
	tests.WriteFile(t, userOutDir, testOutputFileName, "output\n")
	tests.WriteFile(
		t,
		execResDir,
		"1."+constants.ExecutionResultFileExt,
		fmt.Sprintf("%d %.2f %d\n", exitCode, execTime, peakMem),
	)

	cfg := &packager.TaskDirConfig{
		UserOutputDirPath:     userOutDir,
		OutputDirPath:         expectedOutDir,
		UserDiffDirPath:       userDiffDir,
		UserErrorDirPath:      userErrDir,
		UserExecResultDirPath: execResDir,
	}

	tc := messages.TestCase{
		Order:          1,
		StdOutResult:   messages.FileLocation{Path: testOutputFileName},
		ExpectedOutput: messages.FileLocation{Path: testOutputFileName},
		MemoryLimitKB:  1000,
	}

	return cfg, tc
}

func TestMemoryLimitExceeded_SignalBasedWithHighPeakMemory(t *testing.T) {
	// exit code 137 = 128 + 9 (SIGKILL) with high peak memory (950KB near 1000KB limit = 95%)
	cfg, tc := setupMLETestCase(t, 137, 950, 0.05)
	ver := NewVerifier([]string{})
	res := ver.EvaluateAllTestCases(cfg, []messages.TestCase{tc}, "msg-mle-signal-high-mem", languages.PYTHON)
	if res.TestResults[0].StatusCode != solution.MemoryLimitExceeded {
		t.Fatalf("expected memory limit status, got: %v", res.TestResults[0].StatusCode)
	}
	if res.Message != "1. "+constants.SolutionMessageMemoryLimitExceeded+"." {
		t.Fatalf("expected MLE message, got %q", res.Message)
	}
}

func TestNonZeroExitCode_SignalBasedWithLowPeakMemory(t *testing.T) {
	// exit code 137 = 128 + 9 (SIGKILL) but low peak memory (100KB < 90% of 1000KB)
	// Should be classified as NonZeroExitCode, not MLE
	cfg, tc := setupMLETestCase(t, 137, 100, 0.05)
	ver := NewVerifier([]string{})
	res := ver.EvaluateAllTestCases(cfg, []messages.TestCase{tc}, "msg-signal-low-mem", languages.PYTHON)
	if res.TestResults[0].StatusCode != solution.NonZeroExitCode {
		t.Fatalf("expected non-zero exit code status, got: %v", res.TestResults[0].StatusCode)
	}
	if res.Message != "1. "+constants.SolutionMessageNonZeroExitCode+"." {
		t.Fatalf("expected NonZeroExitCode message, got %q", res.Message)
	}
}

func TestMemoryLimitExceeded_LanguageSpecificPattern(t *testing.T) {
	dir := t.TempDir()
	userOutDir := filepath.Join(dir, "userOut")
	expectedOutDir := filepath.Join(dir, "expected")
	userDiffDir := filepath.Join(dir, "userDiff")
	userErrDir := filepath.Join(dir, "userErr")
	execResDir := filepath.Join(dir, "execRes")

	tests.WriteFile(t, expectedOutDir, testOutputFileName, "output\n")
	tests.WriteFile(t, userOutDir, testOutputFileName, "output\n")
	// exit code 1 (generic error) but stderr contains C++ memory limit error pattern
	tests.WriteFile(t, execResDir, "1."+constants.ExecutionResultFileExt, "1 0.05 500\n")
	tests.WriteFile(t, userErrDir, "1.txt", "std::bad_alloc\n")

	cfg := &packager.TaskDirConfig{
		UserOutputDirPath:     userOutDir,
		OutputDirPath:         expectedOutDir,
		UserDiffDirPath:       userDiffDir,
		UserErrorDirPath:      userErrDir,
		UserExecResultDirPath: execResDir,
	}

	ver := NewVerifier([]string{})
	tc := messages.TestCase{
		Order:          1,
		StdOutResult:   messages.FileLocation{Path: testOutputFileName},
		ExpectedOutput: messages.FileLocation{Path: testOutputFileName},
		StdErrResult:   messages.FileLocation{Path: "1.txt"},
		MemoryLimitKB:  1000,
	}

	res := ver.EvaluateAllTestCases(cfg, []messages.TestCase{tc}, "msg-mle-pattern", languages.CPP)
	if res.TestResults[0].StatusCode != solution.MemoryLimitExceeded {
		t.Fatalf("expected memory limit status from error pattern, got: %v", res.TestResults[0].StatusCode)
	}
	if res.Message != "1. "+constants.SolutionMessageMemoryLimitExceeded+"." {
		t.Fatalf("expected MLE message from pattern, got %q", res.Message)
	}
}

func TestMemoryLimitExceeded_SignalVariants(t *testing.T) {
	// Test all memory-related signals: SIGKILL(9), SIGSEGV(11), SIGABRT(6), SIGBUS(7)
	signals := []struct {
		name      string
		signal    int
		exitCode  int
		peakMem   int64
		expectMLE bool
	}{
		{"SIGKILL with high mem", 9, 137, 950, true},
		{"SIGSEGV with high mem", 11, 139, 950, true},
		{"SIGABRT with high mem", 6, 134, 950, true},
		{"SIGBUS with high mem", 7, 135, 950, true},
		{"SIGKILL with low mem", 9, 137, 100, false},
	}

	for _, tc := range signals {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			userOutDir := filepath.Join(dir, "userOut")
			expectedOutDir := filepath.Join(dir, "expected")
			userDiffDir := filepath.Join(dir, "userDiff")
			userErrDir := filepath.Join(dir, "userErr")
			execResDir := filepath.Join(dir, "execRes")

			tests.WriteFile(t, expectedOutDir, testOutputFileName, "output\n")
			tests.WriteFile(t, userOutDir, testOutputFileName, "output\n")
			tests.WriteFile(
				t,
				execResDir,
				"1."+constants.ExecutionResultFileExt,
				fmt.Sprintf("%d 0.05 %d\n", tc.exitCode, tc.peakMem),
			)

			cfg := &packager.TaskDirConfig{
				UserOutputDirPath:     userOutDir,
				OutputDirPath:         expectedOutDir,
				UserDiffDirPath:       userDiffDir,
				UserErrorDirPath:      userErrDir,
				UserExecResultDirPath: execResDir,
			}

			ver := NewVerifier([]string{})
			testCase := messages.TestCase{
				Order:          1,
				StdOutResult:   messages.FileLocation{Path: testOutputFileName},
				ExpectedOutput: messages.FileLocation{Path: testOutputFileName},
				MemoryLimitKB:  1000,
			}

			res := ver.EvaluateAllTestCases(cfg, []messages.TestCase{testCase}, "msg-signal", languages.PYTHON)
			expectedStatus := solution.NonZeroExitCode
			if tc.expectMLE {
				expectedStatus = solution.MemoryLimitExceeded
			}
			if res.TestResults[0].StatusCode != expectedStatus {
				t.Fatalf("expected status %v, got %v", expectedStatus, res.TestResults[0].StatusCode)
			}
		})
	}
}

func TestEvaluateAllTestCases_CommandNotFound(t *testing.T) {
	dir := t.TempDir()
	userOutDir := filepath.Join(dir, "userOut")
	expectedOutDir := filepath.Join(dir, "expected")
	userDiffDir := filepath.Join(dir, "userDiff")
	userErrDir := filepath.Join(dir, "userErr")
	execResDir := filepath.Join(dir, "execRes")

	tests.WriteFile(t, expectedOutDir, testOutputFileName, "result\n")
	tests.WriteFile(t, userOutDir, testOutputFileName, "result\n")
	// exit code 127 (command not found, possibly due to memory limit preventing shared library mapping)
	tests.WriteFile(t, execResDir, "1."+constants.ExecutionResultFileExt, "127 0.0 0\n")

	cfg := &packager.TaskDirConfig{
		UserOutputDirPath:     userOutDir,
		OutputDirPath:         expectedOutDir,
		UserDiffDirPath:       userDiffDir,
		UserErrorDirPath:      userErrDir,
		UserExecResultDirPath: execResDir,
	}
	ver := NewVerifier([]string{})
	tc := messages.TestCase{
		Order:          1,
		StdOutResult:   messages.FileLocation{Path: testOutputFileName},
		ExpectedOutput: messages.FileLocation{Path: testOutputFileName},
		MemoryLimitKB:  1024,
	}
	res := ver.EvaluateAllTestCases(cfg, []messages.TestCase{tc}, "msg-cmd-not-found", languages.PYTHON)
	if res.StatusCode != solution.TestFailed {
		t.Fatalf("expected test failed, got: %v", res.StatusCode)
	}
	if res.TestResults[0].StatusCode != solution.NonZeroExitCode {
		t.Fatalf("expected non-zero exit code status, got: %v", res.TestResults[0].StatusCode)
	}
	if res.TestResults[0].ExitCode != constants.ExitCodeCommandNotFound {
		t.Fatalf("expected exit code %d, got %d", constants.ExitCodeCommandNotFound, res.TestResults[0].ExitCode)
	}
	// Verify the error message mentions the possibility of memory limit being exceeded
	if !strings.Contains(res.TestResults[0].ErrorMessage, "possibly exceeded memory limit") {
		t.Fatalf(
			"expected error message to mention 'possibly exceeded memory limit', got: %q",
			res.TestResults[0].ErrorMessage,
		)
	}
	expectedMsg := "1. " + constants.SolutionMessageNonZeroExitCode + "."
	if res.Message != expectedMsg {
		t.Fatalf("expected message %q, got %q", expectedMsg, res.Message)
	}
}

func TestEvaluateAllTestCases_CompareOutputFailure(t *testing.T) {
	dir := t.TempDir()
	userOutDir := filepath.Join(dir, "userOut")
	expectedOutDir := filepath.Join(dir, "expected")
	userDiffDir := filepath.Join(dir, "userDiff")
	userErrDir := filepath.Join(dir, "userErr")
	execResDir := filepath.Join(dir, "execRes")

	tests.WriteFile(t, userOutDir, testOutputFileName, "hello\n")
	// Create expected output file but don't give read permissions (or reference non-existent file)
	// We'll use a path that references a file that doesn't exist
	tests.WriteFile(t, execResDir, "1."+constants.ExecutionResultFileExt, "0 0.100 0\n")

	cfg := &packager.TaskDirConfig{
		UserOutputDirPath:     userOutDir,
		OutputDirPath:         expectedOutDir,
		UserDiffDirPath:       userDiffDir,
		UserErrorDirPath:      userErrDir,
		UserExecResultDirPath: execResDir,
	}

	ver := NewVerifier([]string{})

	tc := messages.TestCase{
		Order:          1,
		StdOutResult:   messages.FileLocation{Path: testOutputFileName},
		ExpectedOutput: messages.FileLocation{Path: "nonexistent.txt"}} // File doesn't exist

	res := ver.EvaluateAllTestCases(cfg, []messages.TestCase{tc}, "msg-compare-fail", languages.PYTHON)
	if res.StatusCode != solution.TestFailed {
		t.Fatalf("expected test failed due to comparison failure, got: %v, message: %s", res.StatusCode, res.Message)
	}
	if len(res.TestResults) != 1 {
		t.Fatalf("expected 1 test result, got %d", len(res.TestResults))
	}
	if res.TestResults[0].StatusCode != solution.InternalErrorStatus {
		t.Fatalf("expected internal error status for test result, got: %v", res.TestResults[0].StatusCode)
	}
	if res.TestResults[0].ErrorMessage == "" {
		t.Fatalf("expected non-empty error message when comparison fails")
	}
	if res.TestResults[0].Passed {
		t.Fatalf("expected test to not pass when comparison fails")
	}
	if res.Message != "1. "+constants.SolutionMessageInternalError+"." {
		t.Fatalf("expected message to contain internal error, got: %q", res.Message)
	}
}

func TestEvaluateAllTestCases_MissingExecResult(t *testing.T) {
	dir := t.TempDir()
	userOutDir := filepath.Join(dir, "userOut")
	expectedOutDir := filepath.Join(dir, "expected")
	userDiffDir := filepath.Join(dir, "userDiff")
	userErrDir := filepath.Join(dir, "userErr")
	execResDir := filepath.Join(dir, "execRes")

	tests.WriteFile(t, expectedOutDir, testOutputFileName, "a\n")
	tests.WriteFile(t, userOutDir, testOutputFileName, "a\n")
	// do NOT create exec result files

	cfg := &packager.TaskDirConfig{
		UserOutputDirPath:     userOutDir,
		OutputDirPath:         expectedOutDir,
		UserDiffDirPath:       userDiffDir,
		UserErrorDirPath:      userErrDir,
		UserExecResultDirPath: execResDir,
	}
	ver := NewVerifier([]string{})
	tc := messages.TestCase{
		Order:          1,
		StdOutResult:   messages.FileLocation{Path: testOutputFileName},
		ExpectedOutput: messages.FileLocation{Path: testOutputFileName}}
	res := ver.EvaluateAllTestCases(cfg, []messages.TestCase{tc}, "msg6", languages.PYTHON)
	if res.StatusCode != solution.InternalError {
		t.Fatalf("expected internal error due to missing exec result, got: %v", res.StatusCode)
	}
	if res.Message == "" {
		t.Fatalf("expected non-empty error message when exec result missing")
	}
}

func TestEvaluateAllTestCases_WithFlags_IgnoreWhitespace(t *testing.T) {
	dir := t.TempDir()
	userOutDir := filepath.Join(dir, "userOut")
	expectedOutDir := filepath.Join(dir, "expected")
	userDiffDir := filepath.Join(dir, "userDiff")
	userErrDir := filepath.Join(dir, "userErr")
	execResDir := filepath.Join(dir, "execRes")

	// expected and user differ only by whitespace
	tests.WriteFile(t, expectedOutDir, testOutputFileName, "hello\n")
	tests.WriteFile(t, userOutDir, testOutputFileName, "hello \n")
	tests.WriteFile(t, execResDir, "1."+constants.ExecutionResultFileExt, "0 0.010 0\n")

	cfg := &packager.TaskDirConfig{
		UserOutputDirPath:     userOutDir,
		OutputDirPath:         expectedOutDir,
		UserDiffDirPath:       userDiffDir,
		UserErrorDirPath:      userErrDir,
		UserExecResultDirPath: execResDir,
	}

	// without flags -> should detect difference
	verNoFlags := NewVerifier([]string{})
	tc := messages.TestCase{
		Order:          1,
		StdOutResult:   messages.FileLocation{Path: testOutputFileName},
		ExpectedOutput: messages.FileLocation{Path: testOutputFileName}}
	res := verNoFlags.EvaluateAllTestCases(cfg, []messages.TestCase{tc}, "msg-flags-1", languages.PYTHON)
	if res.StatusCode != solution.TestFailed {
		t.Fatalf("expected test failed without flags, got: %v", res.StatusCode)
	}
	expectedMsg := "1. " + constants.SolutionMessageOutputDifference + "."
	if res.Message != expectedMsg {
		t.Fatalf("expected message %q, got %q", expectedMsg, res.Message)
	}

	// with -w flag (ignore whitespace) -> should pass
	verIgnoreWS := NewVerifier([]string{"-w"})
	res2 := verIgnoreWS.EvaluateAllTestCases(cfg, []messages.TestCase{tc}, "msg-flags-2", languages.PYTHON)
	if res2.StatusCode != solution.Success {
		t.Fatalf("expected success with -w flag, got: %v, message: %s", res2.StatusCode, res2.Message)
	}
	if res2.Message != constants.SolutionMessageSuccess {
		t.Fatalf("expected message %q with -w flag, got %q", constants.SolutionMessageSuccess, res2.Message)
	}
}

func TestEvaluateAllTestCases_MultipleStatuses(t *testing.T) {
	dir := t.TempDir()
	userOutDir := filepath.Join(dir, "userOut")
	expectedOutDir := filepath.Join(dir, "expected")
	userDiffDir := filepath.Join(dir, "userDiff")
	userErrDir := filepath.Join(dir, "userErr")
	execResDir := filepath.Join(dir, "execRes")

	// Test case 1: passed
	tests.WriteFile(t, expectedOutDir, "t1.txt", "ok\n")
	tests.WriteFile(t, userOutDir, "t1.txt", "ok\n")

	// Test case 2: output difference
	tests.WriteFile(t, expectedOutDir, "t2.txt", "one\n")
	tests.WriteFile(t, userOutDir, "t2.txt", "two\n")

	// Test case 3: runtime error (exit code != 0 and not mem/time)
	tests.WriteFile(t, expectedOutDir, "t3.txt", "x\n")
	tests.WriteFile(t, userOutDir, "t3.txt", "x\n")

	// Test case 4: memory limit exceeded
	tests.WriteFile(t, expectedOutDir, "t4.txt", "x\n")
	tests.WriteFile(t, userOutDir, "t4.txt", "x\n")

	// Test case 5: time limit exceeded
	tests.WriteFile(t, expectedOutDir, "t5.txt", "x\n")
	tests.WriteFile(t, userOutDir, "t5.txt", "x\n")

	// exec results: 1 -> 0 (pass), 2 -> 0 (diff), 3 -> 2 (runtime), 4 -> 134 (mem), 5 -> 143 (time)
	tests.WriteFile(t, execResDir, "1."+constants.ExecutionResultFileExt, "0 0.001 0\n")
	tests.WriteFile(t, execResDir, "2."+constants.ExecutionResultFileExt, "0 0.002 0\n")
	tests.WriteFile(t, execResDir, "3."+constants.ExecutionResultFileExt, "2 0.003 0\n")
	tests.WriteFile(t, execResDir, "4."+constants.ExecutionResultFileExt, "134 0.004 203\n")
	tests.WriteFile(t, execResDir, "5."+constants.ExecutionResultFileExt, "143 0.005 0\n")

	cfg := &packager.TaskDirConfig{
		UserOutputDirPath:     userOutDir,
		OutputDirPath:         expectedOutDir,
		UserDiffDirPath:       userDiffDir,
		UserErrorDirPath:      userErrDir,
		UserExecResultDirPath: execResDir,
	}

	ver := NewVerifier([]string{})

	tcs := []messages.TestCase{
		{Order: 1, StdOutResult: messages.FileLocation{Path: "t1.txt"},
			ExpectedOutput: messages.FileLocation{Path: "t1.txt"}},
		{Order: 2, StdOutResult: messages.FileLocation{Path: "t2.txt"},
			ExpectedOutput: messages.FileLocation{Path: "t2.txt"}},
		{Order: 3, StdOutResult: messages.FileLocation{Path: "t3.txt"},
			ExpectedOutput: messages.FileLocation{Path: "t3.txt"}},
		{Order: 4, StdOutResult: messages.FileLocation{Path: "t4.txt"},
			ExpectedOutput: messages.FileLocation{Path: "t4.txt"}, MemoryLimitKB: 200},
		{Order: 5, StdOutResult: messages.FileLocation{Path: "t5.txt"},
			ExpectedOutput: messages.FileLocation{Path: "t5.txt"}},
	}

	res := ver.EvaluateAllTestCases(cfg, tcs, "msg-multi", languages.PYTHON)

	if res.StatusCode != solution.TestFailed {
		t.Fatalf("expected overall TestFailed, got: %v, message: %s", res.StatusCode, res.Message)
	}

	if len(res.TestResults) != 5 {
		t.Fatalf("expected 5 test results, got %d", len(res.TestResults))
	}

	// Validate individual statuses
	wantStatuses := []solution.TestCaseStatus{
		solution.TestCasePassed,
		solution.OutputDifference,
		solution.NonZeroExitCode,
		solution.MemoryLimitExceeded,
		solution.TimeLimitExceeded,
	}
	wantPassed := []bool{true, false, false, false, false}
	for i := range 5 {
		if res.TestResults[i].StatusCode != wantStatuses[i] {
			t.Fatalf("test %d: expected status %v, got %v", i+1, wantStatuses[i], res.TestResults[i].StatusCode)
		}
		if res.TestResults[i].Passed != wantPassed[i] {
			t.Fatalf("test %d: expected passed %v, got %v", i+1, wantPassed[i], res.TestResults[i].Passed)
		}
	}

	// Build expected final message: include all messages in order
	msgs := []string{
		constants.SolutionMessageSuccess,
		constants.SolutionMessageOutputDifference,
		constants.SolutionMessageNonZeroExitCode,
		constants.SolutionMessageMemoryLimitExceeded,
		constants.SolutionMessageTimeout,
	}
	expectedMsg := fmt.Sprintf("1. %s, 2. %s, 3. %s, 4. %s, 5. %s.", msgs[0], msgs[1], msgs[2], msgs[3], msgs[4])
	if res.Message != expectedMsg {
		t.Fatalf("expected message %q, got %q", expectedMsg, res.Message)
	}
}

// After a limit edit the backend sent [2 3 4 1]; results must follow each test's order, not its position.
func TestEvaluateAllTestCases_ShuffledOrder(t *testing.T) {
	dir := t.TempDir()
	cfg := &packager.TaskDirConfig{
		UserOutputDirPath:     filepath.Join(dir, "userOut"),
		OutputDirPath:         filepath.Join(dir, "expected"),
		UserDiffDirPath:       filepath.Join(dir, "userDiff"),
		UserErrorDirPath:      filepath.Join(dir, "userErr"),
		UserExecResultDirPath: filepath.Join(dir, "execRes"),
	}
	for _, path := range []string{cfg.UserDiffDirPath, cfg.UserErrorDirPath} {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, execResult := range map[string]string{"1": "3 0.1 0\n", "2": "0 0.2 0\n", "3": "153 0.3 0\n"} {
		tests.WriteFile(t, cfg.UserOutputDirPath, name, "same\n")
		tests.WriteFile(t, cfg.OutputDirPath, name, "same\n")
		tests.WriteFile(t, cfg.UserExecResultDirPath, name+"."+constants.ExecutionResultFileExt, execResult)
	}
	testCase := func(order int) messages.TestCase {
		file := messages.FileLocation{Path: strconv.Itoa(order)}
		return messages.TestCase{Order: order, StdOutResult: file, ExpectedOutput: file, DiffResult: file, StdErrResult: file}
	}

	res := NewVerifier(nil).EvaluateAllTestCases(cfg,
		[]messages.TestCase{testCase(2), testCase(3), testCase(1)}, "shuffled", languages.CPP)

	want := map[int]solution.TestCaseStatus{
		1: solution.NonZeroExitCode, 2: solution.TestCasePassed, 3: solution.OutputDifference,
	}
	if len(res.TestResults) != len(want) {
		t.Fatalf("expected %d results, got %+v", len(want), res)
	}
	for _, r := range res.TestResults {
		if r.StatusCode != want[r.Order] {
			t.Errorf("test %d: expected status %v, got %v", r.Order, want[r.Order], r.StatusCode)
		}
	}
	wantMessage := "2. solution executed successfully, 3. output difference, 1. solution returned non-zero exit code."
	if res.Message != wantMessage {
		t.Errorf("expected message %q, got %q", wantMessage, res.Message)
	}
}

// A diff holds both outputs, so it can be too large for the storage even if each output fits.
func TestEvaluateAllTestCases_LargeDiffIsCut(t *testing.T) {
	dir := t.TempDir()
	cfg := &packager.TaskDirConfig{
		UserOutputDirPath:     filepath.Join(dir, "userOut"),
		OutputDirPath:         filepath.Join(dir, "expected"),
		UserDiffDirPath:       filepath.Join(dir, "userDiff"),
		UserErrorDirPath:      filepath.Join(dir, "userErr"),
		UserExecResultDirPath: filepath.Join(dir, "execRes"),
	}
	for _, path := range []string{cfg.UserDiffDirPath, cfg.UserErrorDirPath} {
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	tests.WriteFile(t, cfg.UserOutputDirPath, "1", strings.Repeat(strings.Repeat("a", 1023)+"\n", 8<<10))
	tests.WriteFile(t, cfg.OutputDirPath, "1", strings.Repeat(strings.Repeat("b", 1023)+"\n", 8<<10))
	tests.WriteFile(t, cfg.UserExecResultDirPath, "1."+constants.ExecutionResultFileExt, "0 0.1 0\n")
	file := messages.FileLocation{Path: "1"}

	res := NewVerifier(nil).EvaluateAllTestCases(cfg, []messages.TestCase{
		{Order: 1, StdOutResult: file, ExpectedOutput: file, DiffResult: file, StdErrResult: file}}, "large", languages.CPP)

	if res.TestResults[0].StatusCode != solution.OutputDifference {
		t.Fatalf("expected output difference, got %+v", res.TestResults[0])
	}
	info, err := os.Stat(filepath.Join(cfg.UserDiffDirPath, "1"))
	if err != nil || info.Size() != constants.MaxContainerOutputFileSize {
		t.Fatalf("expected a diff of exactly %d bytes, got %v, %v", constants.MaxContainerOutputFileSize, info, err)
	}
}
