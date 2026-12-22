package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"path/filepath"
	"regexp"

	"github.com/docker/docker/api/types/container"

	"github.com/mini-maxit/worker/internal/docker"
	"go.uber.org/zap"

	"github.com/mini-maxit/worker/internal/logger"
	"github.com/mini-maxit/worker/internal/stages/packager"
	"github.com/mini-maxit/worker/pkg/constants"
	customErr "github.com/mini-maxit/worker/pkg/errors"
	"github.com/mini-maxit/worker/pkg/languages"
	"github.com/mini-maxit/worker/pkg/messages"
	"github.com/mini-maxit/worker/utils"
)

var containerNameRegex = regexp.MustCompile("[^a-zA-Z0-9_.-]")

type CommandConfig struct {
	MessageID         string
	DirConfig         *packager.TaskDirConfig
	LanguageType      languages.LanguageType
	LanguageVersion   string
	TestCases         []messages.TestCase
	SourceFilePath    string
	RequiresCompiling bool
}

type ExecutionResult struct {
	ExitCode int
	ExecTime float64
	PeakMem  int64
}

type Executor interface {
	ExecuteCommand(cfg CommandConfig) error
}

type executor struct {
	logger        *zap.SugaredLogger
	docker        docker.DockerClient
	maxRunTimeSec int
}

func NewExecutor(dCli docker.DockerClient, timeoutSec ...int) Executor {
	logger := logger.NewNamedLogger("docker-executor")
	t := constants.ContainerMaxRunTime
	if len(timeoutSec) > 0 && timeoutSec[0] > 0 {
		t = timeoutSec[0]
	}
	return &executor{docker: dCli, logger: logger, maxRunTimeSec: t}
}

func (d *executor) ExecuteCommand(
	cfg CommandConfig,
) error {
	d.logger.Infof("Starting execution  [MsgID: %s]", cfg.MessageID)

	env, err := buildEnvironmentVariables(cfg)
	if err != nil {
		d.logger.Errorf("Failed to build environment variables: %s [MsgID: %s]", err, cfg.MessageID)
		return err
	}

	dockerImage, err := cfg.LanguageType.GetDockerImage(cfg.LanguageVersion)
	if err != nil {
		d.logger.Errorf("Failed to get Docker image for language %s version %s: %s [MsgID: %s]",
			cfg.LanguageType, cfg.LanguageVersion, err, cfg.MessageID)
		return err
	}

	containerCfg := buildContainerConfig(
		cfg.DirConfig.PackageDirPath,
		dockerImage,
		env,
	)

	hostCfg := buildHostConfig(cfg.TestCases, cfg.RequiresCompiling)

	if err := d.ensureImage(dockerImage); err != nil {
		return err
	}

	// Starts after the pull, so a slow download does not use up the time meant for the tests.
	ctx, cancel := context.WithTimeout(context.Background(), d.runTimeout(cfg.TestCases))
	defer cancel()

	containerName := SanitizeContainerName(cfg.MessageID)
	containerID, err := d.docker.CreateContainer(ctx, containerCfg, hostCfg, containerName)
	if err != nil {
		return err
	}

	// Ensure container cleanup
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanupCancel()
		d.docker.ContainerRemove(cleanupCtx, containerID)
	}()

	d.logger.Infof("Copying package to container %s [MsgID: %s]", containerID, cfg.MessageID)
	excludes := []string{constants.OutputDirName}
	err = d.docker.CopyToContainerFiltered(
		ctx,
		containerID,
		cfg.DirConfig.PackageDirPath,
		cfg.DirConfig.TmpDirPath,
		excludes,
	)
	if err != nil {
		return err
	}

	if err := d.runContainer(ctx, containerID, cfg); err != nil {
		return err
	}

	d.logger.Infof("Copying results from container %s [MsgID: %s]", containerID, cfg.MessageID)
	copyCtx, copyCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer copyCancel()

	allowedDirs := []string{
		constants.UserOutputDirName,
		constants.UserErrorDirName,
		constants.UserDiffDirName,
		constants.UserExecResultDirName,
	}

	alwaysCopyFiles := []string{
		filepath.Base(cfg.DirConfig.CompileErrFilePath),
	}

	err = d.docker.CopyFromContainerFiltered(
		copyCtx,
		containerID,
		cfg.DirConfig.PackageDirPath,
		cfg.DirConfig.TmpDirPath,
		allowedDirs,
		alwaysCopyFiles,
		constants.MaxContainerOutputFileSize,
		len(cfg.TestCases),
	)
	if err != nil {
		return err
	}

	d.logger.Infof("Execution completed successfully for message ID %s", cfg.MessageID)
	return nil
}

func (d *executor) ensureImage(dockerImage string) error {
	ctx, cancel := context.WithTimeout(context.Background(), constants.RuntimeImagePullTimeoutMinutes*time.Minute)
	defer cancel()
	return d.docker.EnsureImage(ctx, dockerImage)
}

// runTimeout is how long the container may take in total. It leaves every test its full time limit, so it only
// ends runs that are stuck.
func (d *executor) runTimeout(testCases []messages.TestCase) time.Duration {
	timeout := time.Duration(d.maxRunTimeSec) * time.Second
	for _, tc := range testCases {
		timeout += time.Duration(tc.TimeLimitMs+constants.TestOverheadMs) * time.Millisecond
	}
	return timeout
}

// runContainer runs the test script. A compiled solution takes two runs of the same container:
// the first compiles under the compile memory floor, the second runs the tests under their own limit.
func (d *executor) runContainer(ctx context.Context, containerID string, cfg CommandConfig) error {
	timeout := d.runTimeout(cfg.TestCases)
	exitCode, err := d.startAndWait(ctx, containerID, timeout)
	if err != nil {
		return err
	}

	if cfg.RequiresCompiling && exitCode == constants.ExitCodeCompiled {
		if err := d.docker.SetContainerMemory(ctx, containerID, testMemoryBytes(cfg.TestCases)); err != nil {
			return err
		}
		exitCode, err = d.startAndWait(ctx, containerID, timeout)
		if err != nil {
			return err
		}
	}

	if exitCode != 0 {
		return customErr.ErrContainerFailed
	}

	return nil
}

func (d *executor) startAndWait(ctx context.Context, containerID string, timeout time.Duration) (int64, error) {
	if err := d.docker.StartContainer(ctx, containerID); err != nil {
		return -1, err
	}

	exitCode, err := d.docker.WaitContainer(ctx, containerID, timeout)
	if err != nil {
		if errors.Is(err, customErr.ErrContainerTimeout) {
			d.docker.ContainerKill(ctx, containerID, "SIGKILL")
			return -1, customErr.ErrContainerTimeout
		}
		return -1, err
	}

	return exitCode, nil
}

func SanitizeContainerName(raw string) string {
	cleaned := containerNameRegex.ReplaceAllString(raw, "-")
	if cleaned == "" {
		cleaned = "untitled"
	}
	return "submission-" + cleaned
}

func buildCompileCommand(cfg CommandConfig) ([]string, error) {
	switch cfg.LanguageType {
	case languages.CPP:
		versionFlag, err := languages.GetVersionFlag(languages.CPP, cfg.LanguageVersion)
		if err != nil {
			return []string{}, err
		}
		return []string{
			"g++",
			"-o",
			filepath.Base(cfg.DirConfig.UserExecFilePath),
			"-std=" + versionFlag,
			filepath.Base(cfg.SourceFilePath),
		}, nil
	case languages.PYTHON: // make linter happy.
		return []string{}, nil
	default:
		return []string{}, nil
	}
}

// outputLimitKB is how much a solution may print: three times the longest expected output,
// because extra whitespace does not count as a difference.
func outputLimitKB(cfg CommandConfig) int64 {
	var longest int64
	for _, tc := range cfg.TestCases {
		path := filepath.Join(cfg.DirConfig.OutputDirPath, filepath.Base(tc.ExpectedOutput.Path))
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			longest = max(longest, info.Size())
		}
	}
	return min(max(longest*3/1024, constants.MinOutputLimitKB), constants.MaxContainerOutputFileSize/1024)
}

func buildEnvironmentVariables(cfg CommandConfig) ([]string, error) {
	timeEnv := make([]string, len(cfg.TestCases))
	memEnv := make([]string, len(cfg.TestCases))
	for i, tc := range cfg.TestCases {
		timeEnv[i] = strconv.FormatInt(tc.TimeLimitMs, 10)
		memEnv[i] = strconv.FormatInt(tc.MemoryLimitKB, 10)
	}

	// Build run command
	bin := filepath.Base(cfg.DirConfig.UserExecFilePath) // e.g. "solution" or "solution.py"
	runCmd, err := cfg.LanguageType.GetRunCommand(bin)
	if err != nil {
		return nil, err
	}

	inputFilePaths := make([]string, len(cfg.TestCases))
	userOutputFilePaths := make([]string, len(cfg.TestCases))
	userErrorFilePaths := make([]string, len(cfg.TestCases))
	userExecResultFilePaths := make([]string, len(cfg.TestCases))

	// Build paths for each test case
	for i, tc := range cfg.TestCases {
		inputFilePaths[i] = filepath.Join(
			cfg.DirConfig.InputDirPath,
			filepath.Base(tc.InputFile.Path))

		userOutputFilePaths[i] = filepath.Join(
			cfg.DirConfig.UserOutputDirPath,
			filepath.Base(tc.StdOutResult.Path))

		userErrorFilePaths[i] = filepath.Join(
			cfg.DirConfig.UserErrorDirPath,
			filepath.Base(tc.StdErrResult.Path))

		userExecResultFilePaths[i] = filepath.Join(
			cfg.DirConfig.UserExecResultDirPath,
			fmt.Sprintf("%d.%s", tc.Order, constants.ExecutionResultFileExt))
	}

	envVars := []string{
		"RUN_CMD=" + utils.ShellQuoteSlice(runCmd),
		"TIME_LIMITS_MS=" + utils.ShellQuoteSlice(timeEnv),
		"MEM_LIMITS_KB=" + utils.ShellQuoteSlice(memEnv),
		"OUTPUT_LIMIT_KB=" + strconv.FormatInt(outputLimitKB(cfg), 10),
		"INPUT_FILES=" + utils.ShellQuoteSlice(inputFilePaths),
		"USER_OUTPUT_FILES=" + utils.ShellQuoteSlice(userOutputFilePaths),
		"USER_ERROR_FILES=" + utils.ShellQuoteSlice(userErrorFilePaths),
		"USER_EXEC_RESULT_FILES=" + utils.ShellQuoteSlice(userExecResultFilePaths),
	}

	if cfg.RequiresCompiling {
		compileCmd, err := buildCompileCommand(cfg)
		if err != nil {
			return nil, err
		}
		envVars = append(envVars,
			"REQUIRES_COMPILATION=true",
			"COMPILE_CMD="+utils.ShellQuoteSlice(compileCmd),
			"SOURCE_FILE="+filepath.Base(cfg.SourceFilePath),
			"EXEC_FILE="+filepath.Base(cfg.DirConfig.UserExecFilePath),
			"COMPILE_ERR_FILE="+filepath.Base(cfg.DirConfig.CompileErrFilePath),
		)
	}

	return envVars, nil
}

func buildContainerConfig(
	userPackageDirPath string,
	dockerImage string,
	env []string,
) *container.Config {
	stopTimeout := int(2)

	return &container.Config{
		Image:       dockerImage,
		Cmd:         []string{"bash", "-lc", constants.DockerTestScript},
		WorkingDir:  userPackageDirPath,
		Env:         env,
		User:        "runner",
		StopTimeout: &stopTimeout,
		StopSignal:  "SIGKILL",
	}
}

// testMemoryBytes is the container memory limit while tests run: the largest test limit plus headroom.
func testMemoryBytes(testCases []messages.TestCase) int64 {
	maxKB := constants.MinContainerMemoryKB
	for _, tc := range testCases {
		if tc.MemoryLimitKB > maxKB {
			maxKB = tc.MemoryLimitKB
		}
	}

	// Headroom: 20% + at least 64MB for runtime/script overhead
	headroomKB := max(maxKB/5, constants.MinContainerHeadroomKB)

	return (maxKB + headroomKB) * 1024
}

func buildHostConfig(testCases []messages.TestCase, requiresCompiling bool) *container.HostConfig {
	containerBytes := testMemoryBytes(testCases)
	// The compiler runs in this container too; runContainer lowers the limit again before the tests.
	if requiresCompiling {
		containerBytes = max(containerBytes, constants.MinCompileContainerMemoryKB*1024)
	}

	return &container.HostConfig{
		AutoRemove:  false,
		NetworkMode: container.NetworkMode("none"),
		Resources: container.Resources{
			Memory:     containerBytes,
			MemorySwap: containerBytes,
			PidsLimit:  func(v int64) *int64 { return &v }(8),
			CPUPeriod:  100_000,
			CPUQuota:   100_000,
		},
		SecurityOpt:  []string{"no-new-privileges"},
		CgroupnsMode: container.CgroupnsModePrivate,
		IpcMode:      container.IpcMode("private"),
		CapDrop:      []string{"ALL"},
	}
}
