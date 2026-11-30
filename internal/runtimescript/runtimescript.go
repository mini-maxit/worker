// Package runtimescript holds the test runner baked into every runtime image: run_tests.sh and the nofork
// program it runs solutions with. Their hash tags those images, so a worker only runs images built with the
// sources it was compiled against.
package runtimescript

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"slices"
)

//go:embed run_tests.sh
var script []byte

//go:embed nofork/nofork.c
var nofork []byte

// ImageTag is the runtime image tag; .github/workflows/runtime-images.yaml derives the same value.
func ImageTag() string {
	sum := sha256.Sum256(slices.Concat(script, nofork))
	return "script-" + hex.EncodeToString(sum[:6])
}
