package service

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/IceWhaleTech/CasaOS-Common/utils/logger"
	"gotest.tools/assert"
)

func TestReleaseMountPointsKeepsFilesItCannotUnmount(t *testing.T) {
	base := filepath.Join(t.TempDir(), "192.0.2.10")
	busy := filepath.Join(base, "busy")
	assert.NilError(t, os.MkdirAll(busy, 0o755))
	assert.NilError(t, os.Mkdir(filepath.Join(base, "free"), 0o755))
	assert.NilError(t, os.WriteFile(filepath.Join(busy, "photo.jpg"), []byte("x"), 0o644))

	err := ReleaseMountPoints(base, func(path string) error {
		if path == busy {
			return errors.New("device or resource busy")
		}
		return nil
	})

	assert.ErrorContains(t, err, "resource busy")
	_, err = os.Stat(filepath.Join(busy, "photo.jpg"))
	assert.NilError(t, err)
	_, err = os.Stat(filepath.Join(base, "free"))
	assert.Assert(t, os.IsNotExist(err))
}

func TestReleaseMountPointsKeepsLocalFiles(t *testing.T) {
	base := filepath.Join(t.TempDir(), "192.0.2.10")
	assert.NilError(t, os.MkdirAll(filepath.Join(base, "share"), 0o755))
	local := filepath.Join(base, "share", "written-while-offline.txt")
	assert.NilError(t, os.WriteFile(local, []byte("x"), 0o644))

	assert.NilError(t, ReleaseMountPoints(base, func(string) error { return nil }))
	_, err := os.Stat(local)
	assert.NilError(t, err)
	assert.NilError(t, ReleaseMountPoints(filepath.Join(base, "missing"), nil))
}

func TestMountShares(t *testing.T) {
	logger.LogInitConsoleOnly()
	base := filepath.Join(t.TempDir(), "host")
	mountOnly := func(names ...string) func(share, mountPoint string) error {
		return func(share, mountPoint string) error {
			for _, name := range names {
				if share == name {
					return nil
				}
			}
			return errors.New("permission denied")
		}
	}

	if err := MountShares(base, []string{"photos", "private", "IPC$"}, mountOnly("photos")); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(base)
	if len(entries) != 1 || entries[0].Name() != "photos" {
		t.Fatalf("got %v", entries)
	}

	base = filepath.Join(t.TempDir(), "other")
	if err := MountShares(base, []string{"photos"}, mountOnly()); err == nil {
		t.Fatal("a server without any usable share must be an error")
	}
	if _, err := os.Stat(base); !os.IsNotExist(err) {
		t.Fatal("an empty folder was left")
	}
}

func TestCifsOptions(t *testing.T) {
	got := cifsOptions("ana", "a,b", "10.0.0.2", "1445")
	if want := "ip=10.0.0.2,username=ana,file_mode=0777,dir_mode=0777,port=1445,password=a,,b"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
