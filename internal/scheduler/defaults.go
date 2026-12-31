package scheduler

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// DefaultScheduleConfig defines the system-wide fallback Cron schedule applied
// to pipelines that do not specify their own custom schedule in manifest.yaml.
type DefaultScheduleConfig struct {
	Enabled  bool   `json:"enabled"`
	Schedule string `json:"schedule"`
}

// BuiltinDefaultSchedule returns the initial global default schedule used when
// no default_schedule.json file has been saved yet.
func BuiltinDefaultSchedule() DefaultScheduleConfig {
	return DefaultScheduleConfig{
		Enabled:  true,
		Schedule: "0 9 * * *",
	}
}

// DefaultSchedulePath returns the persistence path for the global default schedule.
func DefaultSchedulePath(dataDir string) string {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		dir = ".chartrun"
	}
	return filepath.Join(dir, "default_schedule.json")
}

// LoadDefaultSchedule loads the persisted global default schedule from dataDir,
// falling back to BuiltinDefaultSchedule if the file does not exist or is invalid.
func LoadDefaultSchedule(dataDir string) DefaultScheduleConfig {
	raw, err := os.ReadFile(DefaultSchedulePath(dataDir))
	if err != nil {
		return BuiltinDefaultSchedule()
	}
	var cfg DefaultScheduleConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return BuiltinDefaultSchedule()
	}
	cfg.Schedule = strings.TrimSpace(cfg.Schedule)
	return cfg
}

// SaveDefaultSchedule persists the global default schedule to dataDir.
func SaveDefaultSchedule(dataDir string, cfg DefaultScheduleConfig) error {
	cfg.Schedule = strings.TrimSpace(cfg.Schedule)
	if cfg.Schedule != "" {
		if _, err := ParseCron(cfg.Schedule); err != nil {
			return err
		}
	}
	p := DefaultSchedulePath(dataDir)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, raw, 0o644)
}

// ResolvePipelineSchedule determines the effective Cron expression and source
// ("custom", "default", "disabled", or "none") for a single pipeline.
func ResolvePipelineSchedule(manifestSchedule string, manifestEnabled *bool, global DefaultScheduleConfig) (effective string, source string, active bool) {
	if manifestEnabled != nil && !*manifestEnabled {
		return "", "disabled", false
	}
	if custom := strings.TrimSpace(manifestSchedule); custom != "" {
		return custom, "custom", true
	}
	if global.Enabled && strings.TrimSpace(global.Schedule) != "" {
		return strings.TrimSpace(global.Schedule), "default", true
	}
	return "", "none", false
}
