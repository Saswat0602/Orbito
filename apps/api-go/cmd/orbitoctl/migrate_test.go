package main

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEmbeddedMigrationsMatchKnownPrismaSet(t *testing.T) {
	require.NoError(t, configureGoose())

	collected, err := goose.CollectMigrations(migrationsFSDir, 0, goose.MaxVersion)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(collected), len(knownPrismaMigrations))

	versions := make(map[int64]bool, len(collected))
	for _, m := range collected {
		versions[m.Version] = true
	}

	for name, ver := range knownPrismaMigrations {
		assert.True(t, versions[ver], "expected embedded migration %s (%d)", name, ver)
	}
	assert.True(t, versions[20261228120000], "expected single-active-sprint migration")
	assert.False(t, versions[20261217145112], "destructive drift migration must not be embedded")
}

func TestParseTargetVersion(t *testing.T) {
	ver, err := parseTargetVersion([]string{"20261210150000"}, "up-to")
	require.NoError(t, err)
	assert.Equal(t, int64(20261210150000), ver)

	_, err = parseTargetVersion(nil, "up-to")
	assert.Error(t, err)

	_, err = parseTargetVersion([]string{"-1"}, "down-to")
	assert.Error(t, err)

	_, err = parseTargetVersion([]string{"notanumber"}, "down-to")
	assert.Error(t, err)
}

