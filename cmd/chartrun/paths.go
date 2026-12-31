package main

import (
	"os"
	"path/filepath"
	"strings"
)

// defaultHomeDir returns CHARTRUN_HOME if set, otherwise ~/.chartrun (falling back to ./.chartrun).
func defaultHomeDir() string {
	if env := strings.TrimSpace(os.Getenv("CHARTRUN_HOME")); env != "" {
		return env
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, ".chartrun")
	}
	return ".chartrun"
}

func defaultDBPath() string {
	return filepath.Join(defaultHomeDir(), "chartrun.db")
}

func defaultWorkspaceDir() string {
	return filepath.Join(defaultHomeDir(), "workspace")
}

func defaultCacheDir() string {
	return filepath.Join(defaultHomeDir(), "cache")
}

func dataDirForDB(dbPath string) string {
	clean := strings.TrimSpace(dbPath)
	if clean == "" {
		return defaultHomeDir()
	}
	dir := filepath.Dir(clean)
	if dir == "" || dir == "." {
		return defaultHomeDir()
	}
	return dir
}
