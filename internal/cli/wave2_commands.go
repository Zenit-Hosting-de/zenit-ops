package cli

import (
	"fmt"
	"os"
	"strings"
)

const (
	cliWave2DefaultFederatedHops = 4
	cliWave2DefaultSearchLimit   = 100
	cliWave2DefaultTodoLimit     = 200
)

// ---------------------------------------------------------------------------
// Shared parsing helpers
// ---------------------------------------------------------------------------

func parseCLIBoolArg(arg, prefix string) (bool, error) {
	raw := strings.TrimSpace(strings.TrimPrefix(arg, prefix))
	switch strings.ToLower(raw) {
	case "true", "1", "yes":
		return true, nil
	case "false", "0", "no":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean %q", raw)
	}
}

func parsePositiveIntArg(raw string) (int, error) {
	var n int
	if _, err := fmt.Sscanf(strings.TrimSpace(raw), "%d", &n); err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid positive integer %q", raw)
	}
	if fmt.Sprintf("%d", n) != strings.TrimSpace(raw) {
		return 0, fmt.Errorf("invalid positive integer %q", raw)
	}
	return n, nil
}

func parseNonNegIntArg(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "0" {
		return 0, nil
	}
	return parsePositiveIntArg(trimmed)
}

func isExistingDirPath(raw string) bool {
	expanded := expandHomePath(raw)
	if expanded == "" {
		return false
	}
	info, err := os.Stat(expanded)
	return err == nil && info.IsDir()
}
