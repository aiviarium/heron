package lsp

import (
	"os"
	"testing"
)

// The language server's tests check its own diagnostics; Vale's are the
// prose tool's to test.
func TestMain(m *testing.M) {
	os.Setenv("HERON_VALE", "off")
	os.Exit(m.Run())
}
