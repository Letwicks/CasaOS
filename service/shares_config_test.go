package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInitSambaConfigKeepsExistingShares(t *testing.T) {
	path := filepath.Join(t.TempDir(), "smb.conf")
	original := "[global]\n   workgroup = HOME\n   Map To Guest = Never\n[Photos]\n   path = /photos"
	require.NoError(t, os.WriteFile(path, []byte(original), 0o640))

	require.NoError(t, initSambaConfig(path))
	require.NoError(t, initSambaConfig(path))

	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(string(content), original+"\n"))
	require.Equal(t, 1, strings.Count(string(content), "include = "+sharesConfigPath))
	require.NotContains(t, string(content), "map to guest = bad user", "the choice of the user stays")

	backup, err := os.ReadFile(path + ".bak")
	require.NoError(t, err)
	require.Equal(t, original, string(backup))

	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o640), info.Mode().Perm())
}

func TestInitSambaConfigAllowsGuests(t *testing.T) {
	path := filepath.Join(t.TempDir(), "smb.conf")
	require.NoError(t, os.WriteFile(path, []byte("[global]\n;  map to guest = never\n"), 0o644))
	require.NoError(t, initSambaConfig(path))
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(content), "map to guest = bad user")
}

func TestInitSambaConfigKeepsOwnConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "samba", "smb.conf")
	require.NoError(t, initSambaConfig(path))
	require.NoError(t, initSambaConfig(path))
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, defaultSambaConfig, string(content))
}

func TestHasSambaSection(t *testing.T) {
	config := "[global]\n# [Old]\n [Photos] \npath = /photos\n"
	require.True(t, hasSambaSection(config, "photos"))
	require.True(t, hasSambaSection("", "Global"))
	require.False(t, hasSambaSection(config, "Old"))
	require.False(t, hasSambaSection(config, "path"))
}
