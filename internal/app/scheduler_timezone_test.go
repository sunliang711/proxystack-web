package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"proxystack-web/internal/app"
)

// TestSchedulerTimezoneChange 验证保存时区后重算旧计划，触发时间与预览一致。
func TestSchedulerTimezoneChange(t *testing.T) {
	ctx := context.Background()
	h := newTrafficHarness(t)
	job := jobNamed(t, h, app.JobTrafficPrune)
	doc, err := h.svc.LoadConfig(ctx)
	require.NoError(t, err)
	h.now = time.Date(2026, 12, 4, 2, 59, 50, 0, time.UTC)
	doc.Settings.Basic.Timezone = "UTC"
	_, err = h.svc.UpdateSettings(ctx, h.actor, *doc.Settings)
	require.NoError(t, err)
	h.svc.SchedulerTick(ctx)
	h.svc.WaitJobs()

	// 旧计划即将在 UTC 03:00 到期，切换后应等到上海时间次日 03:00。
	doc.Settings.Basic.Timezone = "Asia/Shanghai"
	_, err = h.svc.UpdateSettings(ctx, h.actor, *doc.Settings)
	require.NoError(t, err)
	h.now = time.Date(2026, 12, 4, 3, 0, 5, 0, time.UTC)
	h.svc.SchedulerTick(ctx)
	h.svc.WaitJobs()
	view := jobNamed(t, h, app.JobTrafficPrune)
	require.Nil(t, view.LastRun)
	require.Equal(t, "Asia/Shanghai", view.Timezone)
	require.True(t, view.NextRuns[0].Equal(time.Date(2026, 12, 4, 19, 0, 0, 0, time.UTC)))

	h.now = time.Date(2026, 12, 4, 19, 0, 5, 0, time.UTC)
	h.svc.SchedulerTick(ctx)
	h.svc.WaitJobs()
	runs, err := h.svc.ListJobRuns(ctx, job.ID)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	require.Equal(t, app.RunSucceeded, runs[0].Status)

	// 再次检查不重复触发，保存的统一时区可重新读取。
	h.svc.SchedulerTick(ctx)
	h.svc.WaitJobs()
	runs, err = h.svc.ListJobRuns(ctx, job.ID)
	require.NoError(t, err)
	require.Len(t, runs, 1)
	loaded, err := h.svc.LoadConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, doc.Settings.Basic.Timezone, loaded.Settings.Basic.Timezone)
}

// TestJobTimezonePreview 验证基本时区、UTC 和夏令时下的未来执行时间。
func TestJobTimezonePreview(t *testing.T) {
	ctx := context.Background()
	h := newTrafficHarness(t)
	doc, err := h.svc.LoadConfig(ctx)
	require.NoError(t, err)
	for _, tc := range []struct {
		name, timezone, effective string
		at, next                  time.Time
	}{
		{"default", "Asia/Shanghai", "Asia/Shanghai", time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 4, 19, 0, 0, 0, time.UTC)},
		{"empty", "", "UTC", time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)},
		{"utc", "UTC", "UTC", time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)},
		{"dst", "America/New_York", "America/New_York", time.Date(2026, 3, 7, 9, 0, 0, 0, time.UTC), time.Date(2026, 3, 8, 7, 0, 0, 0, time.UTC)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc.Settings.Basic.Timezone = tc.timezone
			_, err := h.svc.UpdateSettings(ctx, h.actor, *doc.Settings)
			require.NoError(t, err)
			h.now = tc.at
			times, err := h.svc.JobSchedulePreview(ctx, "0 3 * * *", 2)
			require.NoError(t, err)
			require.Len(t, times, 2)
			require.True(t, times[0].Equal(tc.next), "got %v, want %v", times[0], tc.next)
			require.Equal(t, tc.effective, times[0].Location().String())
		})
	}
}

// TestJobTimezoneValidation 验证无效时区不保存，表达式不能覆盖系统时区。
func TestJobTimezoneValidation(t *testing.T) {
	ctx := context.Background()
	h := newTrafficHarness(t)
	doc, err := h.svc.LoadConfig(ctx)
	require.NoError(t, err)
	for _, tz := range []string{"invalid/timezone", " UTC "} {
		doc.Settings.Basic.Timezone = tz
		_, err = h.svc.UpdateSettings(ctx, h.actor, *doc.Settings)
		var validation *app.ValidationError
		require.ErrorAs(t, err, &validation)
		require.Equal(t, "basic.timezone", validation.Translate()[0].Field)
	}
	loaded, err := h.svc.LoadConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, "Asia/Shanghai", loaded.Settings.Basic.Timezone)
	for _, expr := range []string{"TZ=UTC 0 3 * * *", "CRON_TZ=Asia/Shanghai 0 3 * * *"} {
		_, err := h.svc.JobSchedulePreview(ctx, expr, 1)
		require.ErrorContains(t, err, "system settings")
	}
}

// TestUpgradeWindowUsesSystemTimezone 验证任务中的维护时间窗也按系统时区判断。
func TestUpgradeWindowUsesSystemTimezone(t *testing.T) {
	ctx := context.Background()
	h := newTrafficHarness(t)
	h.now = time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC)
	doc, err := h.svc.LoadConfig(ctx)
	require.NoError(t, err)
	doc.Settings.Basic.Timezone = "UTC"
	doc.Settings.Deps.AutoUpgradeXray = true
	_, err = h.svc.UpdateSettings(ctx, h.actor, *doc.Settings)
	require.NoError(t, err)
	job := jobNamed(t, h, app.JobDepsUpgrade)
	require.NoError(t, h.svc.RunJobNow(ctx, h.actor, job.ID))
	h.svc.WaitJobs()
	run := jobNamed(t, h, app.JobDepsUpgrade).LastRun
	require.NotNil(t, run)
	require.Equal(t, app.RunSucceeded, run.Status)
	require.Contains(t, run.Log, "不在维护时间窗内")
}
