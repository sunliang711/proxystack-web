package store_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"proxystack-web/internal/store"
	"proxystack-web/internal/store/dbq"
)

// TestLegacyCronTimezoneIgnored 验证旧数据库沿用基本时区，保存后清除独立任务时区。
func TestLegacyCronTimezoneIgnored(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	require.NoError(t, st.InTx(ctx, func(q *dbq.Queries) error {
		return store.PutJSON(ctx, q, store.SettingBasic, map[string]string{
			"timezone":      "Asia/Shanghai",
			"cron_timezone": "UTC",
		})
	}))
	settings, err := store.LoadSettings(ctx, st.Q)
	require.NoError(t, err)
	require.Equal(t, "Asia/Shanghai", settings.Basic.Timezone)
	basic, err := store.GetBasicSettings(ctx, st.Q)
	require.NoError(t, err)
	require.Equal(t, "Asia/Shanghai", basic.Timezone)
	require.NoError(t, st.InTx(ctx, func(q *dbq.Queries) error {
		return store.SaveSettings(ctx, q, settings)
	}))
	var saved map[string]any
	require.NoError(t, store.GetJSON(ctx, st.Q, store.SettingBasic, &saved))
	require.Equal(t, "Asia/Shanghai", saved["timezone"])
	require.NotContains(t, saved, "cron_timezone")
}
