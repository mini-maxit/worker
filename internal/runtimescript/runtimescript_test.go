package runtimescript_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"

	"github.com/mini-maxit/worker/internal/runtimescript"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The publish workflow tags images with `script-$(cat run_tests.sh nofork/nofork.c | sha256sum | cut -c1-12)`.
func TestImageTagMatchesWorkflow(t *testing.T) {
	script, err := os.ReadFile("run_tests.sh")
	require.NoError(t, err)
	nofork, err := os.ReadFile("nofork/nofork.c")
	require.NoError(t, err)

	sum := sha256.Sum256(append(script, nofork...))
	assert.Equal(t, "script-"+hex.EncodeToString(sum[:])[:12], runtimescript.ImageTag())
}
