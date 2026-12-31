package workspace

import (
	"fmt"
	"path/filepath"
	"strings"
)

// IsValidSlug reports whether id is a safe single path segment identifier
// (letters, digits, underscores, hyphens; 1..80 chars; no dots or slashes).
func IsValidSlug(id string) bool {
	if id == "" || len(id) > 80 {
		return false
	}
	for _, ch := range id {
		isLower := ch >= 'a' && ch <= 'z'
		isUpper := ch >= 'A' && ch <= 'Z'
		isDigit := ch >= '0' && ch <= '9'
		if !isLower && !isUpper && !isDigit && ch != '_' && ch != '-' {
			return false
		}
	}
	return true
}

// IsWithinDir reports whether targetPath resolves to baseDir or a descendant of baseDir.
func IsWithinDir(baseDir, targetPath string) bool {
	if strings.TrimSpace(baseDir) == "" || strings.TrimSpace(targetPath) == "" {
		return false
	}
	cleanBase := filepath.Clean(baseDir)
	cleanTarget := filepath.Clean(targetPath)
	rel, err := filepath.Rel(cleanBase, cleanTarget)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// SafeJoin joins elems under baseDir and verifies the resulting path stays within baseDir.
func SafeJoin(baseDir string, elems ...string) (string, error) {
	if strings.TrimSpace(baseDir) == "" {
		return "", fmt.Errorf("workspace base directory is empty")
	}
	parts := append([]string{baseDir}, elems...)
	joined := filepath.Join(parts...)
	if !IsWithinDir(baseDir, joined) {
		return "", fmt.Errorf("path %q escapes workspace directory", joined)
	}
	return joined, nil
}
