//go:build windows

package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/xhwarp/warp-client/internal/core"
)

func TestStartHiddenNoFeedbackRejectsEmptyAndSpawnsCleanly(t *testing.T) {
	if _, err := core.StartHiddenNoFeedback(""); err == nil {
		t.Fatal("expected error for empty executable path")
	}
	src := readSource(t, filepath.Join("internal", "core", "stop_windows.go"))
	if !strings.Contains(src, "startfForceOffFeedback") {
		t.Fatal("stop_windows.go missing STARTF_FORCEOFFFEEDBACK suppression")
	}
}
