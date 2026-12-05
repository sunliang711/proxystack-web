package configdoc_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"proxystack-web/internal/configdoc"
)

// TestTimezoneRoundTrip 验证统一时区随配置导入导出保留。
func TestTimezoneRoundTrip(t *testing.T) {
	doc := loadExampleDoc(t)
	doc.Settings.Basic.Timezone = "UTC"
	for _, format := range []string{configdoc.FormatYAML, configdoc.FormatJSON} {
		data, err := configdoc.Marshal(doc, format)
		require.NoError(t, err)
		parsed, err := configdoc.Parse(data)
		require.NoError(t, err)
		require.Empty(t, configdoc.Validate(parsed))
		require.Equal(t, "UTC", parsed.Settings.Basic.Timezone)
		require.NotContains(t, string(data), "cron_timezone")
	}
}

// TestLegacyCronTimezoneIgnored 验证旧字段不会覆盖基本时区，也不会继续导出。
func TestLegacyCronTimezoneIgnored(t *testing.T) {
	for _, format := range []string{configdoc.FormatYAML, configdoc.FormatJSON} {
		for _, timezone := range []string{"UTC", "invalid/timezone"} {
			t.Run(format+"/"+timezone, func(t *testing.T) {
				doc := loadExampleDoc(t)
				data, err := configdoc.Marshal(doc, format)
				require.NoError(t, err)
				legacy := withBasicField(string(data), format, "cron_timezone", timezone)
				parsed, err := configdoc.Parse([]byte(legacy))
				require.NoError(t, err)
				require.Empty(t, configdoc.Validate(parsed))
				require.Equal(t, doc.Settings.Basic.Timezone, parsed.Settings.Basic.Timezone)
				exported, err := configdoc.Marshal(parsed, format)
				require.NoError(t, err)
				require.NotContains(t, string(exported), "cron_timezone")
			})
		}
	}
}

// TestBasicSettingsRejectUnknownFields 验证兼容旧任务时区不会放宽其他字段的检查。
func TestBasicSettingsRejectUnknownFields(t *testing.T) {
	for _, format := range []string{configdoc.FormatYAML, configdoc.FormatJSON} {
		t.Run(format, func(t *testing.T) {
			data, err := configdoc.Marshal(loadExampleDoc(t), format)
			require.NoError(t, err)
			invalid := withBasicField(string(data), format, "unknown_timezone", "UTC")
			_, err = configdoc.Parse([]byte(invalid))
			require.ErrorContains(t, err, "unknown_timezone")
		})
	}
}

func withBasicField(data, format, name, value string) string {
	if format == configdoc.FormatJSON {
		return strings.Replace(data, `"basic": {`, `"basic": {"`+name+`": "`+value+`",`, 1)
	}
	return strings.Replace(data, "  basic:\n", "  basic:\n    "+name+": "+value+"\n", 1)
}

// TestSafekeepUsesSystemTimezone 验证导入的备份计划不能通过表达式覆盖系统时区。
func TestSafekeepUsesSystemTimezone(t *testing.T) {
	doc := loadExampleDoc(t)
	doc.Safekeep = &configdoc.Safekeep{Schedule: "CRON_TZ=UTC 0 3 * * *", Timeout: 60}
	issues := configdoc.Validate(doc)
	require.Contains(t, issues.Error(), "safekeep.schedule")
	require.Contains(t, issues.Error(), "system settings")
}
