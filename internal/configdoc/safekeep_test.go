package configdoc_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"proxystack-web/internal/configdoc"
)

func TestSafekeepRoundTripSecretsAndImport(t *testing.T) {
	doc := loadExampleDoc(t)
	doc.Safekeep = &configdoc.Safekeep{
		Enabled:    false,
		Schedule:   "15 */6 * * *",
		Timeout:    450,
		URL:        " https://safekeep.example.com/ ",
		APIKey:     " sk_live_secret ",
		Path:       "/prod/edge/",
		Targets:    []string{" s3 ", "", "b2"},
		Passphrase: "backup-passphrase",
	}

	subset, err := configdoc.Subset(doc, configdoc.ExportScope{Scope: configdoc.ScopeAll}, time.Now())
	require.NoError(t, err)
	require.NoError(t, configdoc.ApplySecrets(subset, configdoc.SecretsEncrypted, "export-passphrase"))
	require.Contains(t, subset.Safekeep.APIKey, "enc:")
	require.Contains(t, subset.Safekeep.Passphrase, "enc:")

	raw, err := configdoc.Marshal(subset, configdoc.FormatYAML)
	require.NoError(t, err)
	incoming, err := configdoc.Parse(raw)
	require.NoError(t, err)
	require.Equal(t, "https://safekeep.example.com/", incoming.Safekeep.URL)
	require.Equal(t, "prod/edge", incoming.Safekeep.Path)
	require.Equal(t, []string{"s3", "b2"}, incoming.Safekeep.Targets)

	require.Error(t, configdoc.Decrypt(incoming, "wrong-pass"))
	require.NoError(t, configdoc.Decrypt(incoming, "export-passphrase"))
	require.Equal(t, "sk_live_secret", incoming.Safekeep.APIKey)
	require.Equal(t, "backup-passphrase", incoming.Safekeep.Passphrase)
	require.Empty(t, configdoc.Validate(incoming))

	// 导入计划包含 safekeep 条目，且支持按 key 排除。
	target := loadExampleDoc(t)
	plan, err := configdoc.PlanImport(target, incoming, configdoc.ImportOptions{Mode: configdoc.ImportMerge, Conflict: configdoc.ConflictSkip, Ports: configdoc.PortsKeep})
	require.NoError(t, err)
	require.NotNil(t, plan.Result.Safekeep)
	require.Equal(t, "sk_live_secret", plan.Result.Safekeep.APIKey)

	excluded, err := configdoc.PlanImport(target, incoming, configdoc.ImportOptions{
		Mode: configdoc.ImportMerge, Conflict: configdoc.ConflictSkip, Ports: configdoc.PortsKeep, Exclude: []string{"safekeep"},
	})
	require.NoError(t, err)
	require.Nil(t, excluded.Result.Safekeep)

	// 差异比较会遮蔽 API Key 和加密口令。
	diffs := configdoc.Diff(target, plan.Result)
	var skDiff *configdoc.DiffEntry
	for index := range diffs {
		if diffs[index].Kind == "safekeep" {
			skDiff = &diffs[index]
		}
	}
	require.NotNil(t, skDiff)
	require.Equal(t, "added", skDiff.Change)
	for _, field := range skDiff.Fields {
		if field.Path == "api_key" || field.Path == "passphrase" {
			require.Equal(t, `"******"`, field.New)
		}
	}

	// Omitted 模式下外部凭据保留。
	omittedSubset, err := configdoc.Subset(doc, configdoc.ExportScope{Scope: configdoc.ScopeAll}, time.Now())
	require.NoError(t, err)
	require.NoError(t, configdoc.ApplySecrets(omittedSubset, configdoc.SecretsOmitted, ""))
	require.Equal(t, "sk_live_secret", omittedSubset.Safekeep.APIKey)
	require.Equal(t, "backup-passphrase", omittedSubset.Safekeep.Passphrase)
}

func TestSafekeepValidation(t *testing.T) {
	doc := loadExampleDoc(t)
	doc.Safekeep = &configdoc.Safekeep{
		Enabled:    true,
		Schedule:   "bad cron",
		Timeout:    -1,
		URL:        "ftp://safekeep.example.com",
		Passphrase: "short",
	}
	issues := configdoc.Validate(doc)
	paths := make([]string, 0, len(issues))
	for _, issue := range issues {
		paths = append(paths, issue.Path)
	}
	require.Contains(t, paths, "safekeep.schedule")
	require.Contains(t, paths, "safekeep.timeout")
	require.Contains(t, paths, "safekeep.url")
	require.Contains(t, paths, "safekeep.passphrase")
}
