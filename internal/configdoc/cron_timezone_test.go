package configdoc_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"proxystack-web/internal/configdoc"
)

// TestCronTimezoneRoundTrip 验证定时任务时区随配置导入导出保留。
func TestCronTimezoneRoundTrip(t *testing.T) {
	doc := loadExampleDoc(t)
	doc.Settings.Basic.CronTimezone = "UTC"
	for _, format := range []string{configdoc.FormatYAML, configdoc.FormatJSON} {
		data, err := configdoc.Marshal(doc, format)
		require.NoError(t, err)
		parsed, err := configdoc.Parse(data)
		require.NoError(t, err)
		require.Empty(t, configdoc.Validate(parsed))
		require.Equal(t, "UTC", parsed.Settings.Basic.CronTimezone)
		require.Equal(t, doc.Settings.Basic.Timezone, parsed.Settings.Basic.Timezone)
	}
}

// TestSafekeepUsesSystemTimezone 验证导入的备份计划不能通过表达式覆盖系统时区。
func TestSafekeepUsesSystemTimezone(t *testing.T) {
	doc := loadExampleDoc(t)
	doc.Safekeep = &configdoc.Safekeep{Schedule: "CRON_TZ=UTC 0 3 * * *", Timeout: 60}
	issues := configdoc.Validate(doc)
	require.Contains(t, issues.Error(), "safekeep.schedule")
	require.Contains(t, issues.Error(), "system settings")
}
