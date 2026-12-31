package scheduler

import "testing"

func TestResolvePipelineSchedule(t *testing.T) {
	boolPtr := func(v bool) *bool { return &v }
	globalOn := DefaultScheduleConfig{Enabled: true, Schedule: "0 9 * * *"}
	globalOff := DefaultScheduleConfig{Enabled: false, Schedule: "0 9 * * *"}

	tests := []struct {
		name     string
		manifest string
		enabled  *bool
		global   DefaultScheduleConfig
		wantCron string
		wantSrc  string
		wantAct  bool
	}{
		{"inherits global default", "", nil, globalOn, "0 9 * * *", "default", true},
		{"custom overrides global", "*/15 * * * *", nil, globalOn, "*/15 * * * *", "custom", true},
		{"explicitly disabled overrides global", "", boolPtr(false), globalOn, "", "disabled", false},
		{"explicitly disabled overrides custom", "*/15 * * * *", boolPtr(false), globalOn, "", "disabled", false},
		{"manual only when global off and no custom", "", nil, globalOff, "", "none", false},
		{"custom works even when global off", "30 8 * * 1-5", boolPtr(true), globalOff, "30 8 * * 1-5", "custom", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cron, src, act := ResolvePipelineSchedule(tc.manifest, tc.enabled, tc.global)
			if cron != tc.wantCron || src != tc.wantSrc || act != tc.wantAct {
				t.Fatalf("got (%q, %q, %v), want (%q, %q, %v)", cron, src, act, tc.wantCron, tc.wantSrc, tc.wantAct)
			}
		})
	}
}

func TestDefaultSchedulePersistence(t *testing.T) {
	dir := t.TempDir()
	got := LoadDefaultSchedule(dir)
	if !got.Enabled || got.Schedule != "0 9 * * *" {
		t.Fatalf("unexpected builtin default: %+v", got)
	}

	want := DefaultScheduleConfig{Enabled: true, Schedule: "30 8 * * 1-5"}
	if err := SaveDefaultSchedule(dir, want); err != nil {
		t.Fatalf("SaveDefaultSchedule failed: %v", err)
	}
	loaded := LoadDefaultSchedule(dir)
	if loaded != want {
		t.Fatalf("loaded %+v, want %+v", loaded, want)
	}

	if err := SaveDefaultSchedule(dir, DefaultScheduleConfig{Enabled: true, Schedule: "bad cron"}); err == nil {
		t.Fatalf("expected invalid cron to fail")
	}
}
