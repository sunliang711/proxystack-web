package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"proxystack-web/internal/configdoc"
	"proxystack-web/internal/store/dbq"
)

func TestGlobalNodesAndProvidersMigration(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "legacy.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, st.Close()) })

	provider, err := newProvider(st.DB)
	require.NoError(t, err)
	_, err = provider.UpTo(ctx, 34)
	require.NoError(t, err)

	_, err = st.DB.ExecContext(ctx, `
		INSERT INTO stacks (id, position, name, enabled, desired_running, role, labels, xray_enabled, xray_loglevel, xray_api, xray_stats, xray_policy, xray_api_port, outbound_type, outbound_server, outbound_port, outbound_username, outbound_password, outbound_private_direct, mihomo_enabled, mihomo_mode, mihomo_loglevel, controller_port, controller_secret, rule_profile, rule_final, rule_extra)
		VALUES
			(1, 0, 's1', 1, 1, 'edge', '[]', 1, 'warning', 'on', 'on', 'on', 10085, 'mihomo', '', 0, '', '', 0, 1, 'Rule', 'info', 9090, 'sec1', 'default', 'AllProxy', '[]'),
			(2, 1, 's2', 1, 1, 'edge', '[]', 1, 'warning', 'on', 'on', 'on', 10086, 'mihomo', '', 0, '', '', 0, 1, 'Rule', 'info', 9091, 'sec2', 'default', 'AllProxy', '[]');
		INSERT INTO mihomo_upstreams (id, stack_id, position, enabled, name, type, raw_config)
		VALUES
			(10, 1, 0, 1, 'hk', 'raw', '{"type":"vmess","server":"1.1.1.1","port":443,"uuid":"11111111-1111-4111-8111-111111111111","network":"ws"}'),
			(11, 2, 0, 1, 'hk', 'raw', '{"type":"vmess","server":"2.2.2.2","port":443,"uuid":"22222222-2222-4222-8222-222222222222","network":"ws"}');
		INSERT INTO mihomo_providers (id, stack_id, position, config)
		VALUES
			(20, 1, 0, '{"name":"airport","url":"https://a.example.com/sub","fetch_mode":"direct","auto_update":false,"interval":3600}'),
			(21, 2, 0, '{"name":"airport","url":"https://b.example.com/sub","fetch_mode":"direct","auto_update":false,"interval":3600}');
		INSERT INTO mihomo_groups (id, stack_id, position, name, type, proxies, url, interval, strategy, provider_use)
		VALUES
			(30, 1, 0, 'AllProxy', 'select', '["hk","DIRECT"]', '', 0, '', '["airport"]'),
			(31, 2, 0, 'AllProxy', 'select', '["hk","DIRECT"]', '', 0, '', '["airport"]');
		INSERT INTO mihomo_provider_state (provider_id, config_hash, last_attempt_at, last_success_at, last_error)
		VALUES (20, 'h1', 100, 99, ''), (21, 'h2', 200, 199, 'err');
	`)
	require.NoError(t, err)

	require.NoError(t, st.Migrate(ctx))

	require.NoError(t, st.InTx(ctx, func(q *dbq.Queries) error {
		doc, err := LoadDocument(ctx, q)
		require.NoError(t, err)
		require.Len(t, doc.StandaloneNodes, 2)
		require.Equal(t, "hk", doc.StandaloneNodes[0].Name)
		require.Equal(t, "s2-hk", doc.StandaloneNodes[1].Name)
		require.Equal(t, "node", doc.Stacks[0].Mihomo.Upstreams[0].Type)
		require.Equal(t, "hk", doc.Stacks[0].Mihomo.Upstreams[0].Node)
		require.Equal(t, "node", doc.Stacks[1].Mihomo.Upstreams[0].Type)
		require.Equal(t, "s2-hk", doc.Stacks[1].Mihomo.Upstreams[0].Node)

		require.Len(t, doc.Providers, 2)
		require.Equal(t, int64(20), doc.Providers[0].ID)
		require.Equal(t, "airport", doc.Providers[0].Name)
		require.Equal(t, int64(21), doc.Providers[1].ID)
		require.Equal(t, "s2-airport", doc.Providers[1].Name)
		require.Equal(t, []string{"airport"}, doc.Stacks[0].Mihomo.ProviderRefs)
		require.Equal(t, []string{"s2-airport"}, doc.Stacks[1].Mihomo.ProviderRefs)
		require.Equal(t, []string{"airport"}, doc.Stacks[0].Mihomo.Groups[0].Use)
		require.Equal(t, []string{"s2-airport"}, doc.Stacks[1].Mihomo.Groups[0].Use)

		states, err := q.ListMihomoProviderState(ctx)
		require.NoError(t, err)
		require.Len(t, states, 2)
		return nil
	}))
}

func TestSaveDocumentSwapsStandaloneNodeAndProviderNames(t *testing.T) {
	s, err := Open(":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	ctx := context.Background()
	require.NoError(t, s.Migrate(ctx))

	var doc configdoc.Document
	var cfgA, cfgB configdoc.RawMapping
	require.NoError(t, json.Unmarshal([]byte(`{"type":"socks5","server":"1.1.1.1","port":1080}`), &cfgA))
	require.NoError(t, json.Unmarshal([]byte(`{"type":"socks5","server":"2.2.2.2","port":1081}`), &cfgB))
	doc.StandaloneNodes = []configdoc.StandaloneNode{
		{Name: "node-a", Config: cfgA},
		{Name: "node-b", Config: cfgB},
	}
	doc.Providers = []configdoc.Provider{
		{Name: "prov-a", URL: "https://example.com/a", FetchMode: "direct", Interval: 3600},
		{Name: "prov-b", URL: "https://example.com/b", FetchMode: "direct", Interval: 3600},
	}
	doc.Normalize()

	require.NoError(t, s.InTx(ctx, func(q *dbq.Queries) error {
		return SaveDocument(ctx, q, &doc)
	}))
	idA, idB := doc.StandaloneNodes[0].ID, doc.StandaloneNodes[1].ID
	pidA, pidB := doc.Providers[0].ID, doc.Providers[1].ID

	// Swap names across existing IDs.
	doc.StandaloneNodes[0].Name, doc.StandaloneNodes[1].Name = "node-b", "node-a"
	doc.Providers[0].Name, doc.Providers[1].Name = "prov-b", "prov-a"
	require.NoError(t, s.InTx(ctx, func(q *dbq.Queries) error {
		return SaveDocument(ctx, q, &doc)
	}))

	var loaded *configdoc.Document
	require.NoError(t, s.InTx(ctx, func(q *dbq.Queries) error {
		var loadErr error
		loaded, loadErr = LoadDocument(ctx, q)
		return loadErr
	}))
	require.NoError(t, err)
	require.Equal(t, idA, loaded.StandaloneNodes[0].ID)
	require.Equal(t, "node-b", loaded.StandaloneNodes[0].Name)
	require.Equal(t, idB, loaded.StandaloneNodes[1].ID)
	require.Equal(t, "node-a", loaded.StandaloneNodes[1].Name)
	require.Equal(t, pidA, loaded.Providers[0].ID)
	require.Equal(t, "prov-b", loaded.Providers[0].Name)
	require.Equal(t, pidB, loaded.Providers[1].ID)
	require.Equal(t, "prov-a", loaded.Providers[1].Name)
}
