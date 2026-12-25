package v1

import (
	"archive/zip"
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
)

func get(t *testing.T, handler echo.HandlerFunc, query url.Values) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/?"+query.Encode(), nil)
	require.NoError(t, handler(echo.New().NewContext(req, rec)))
	return rec
}

func zipNames(t *testing.T, body []byte) []string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	names := []string{}
	for _, f := range r.File {
		names = append(names, f.Name)
	}
	return names
}

func TestDownloadArchive(t *testing.T) {
	dir := t.TempDir()
	one, two := filepath.Join(dir, "one, two.txt"), filepath.Join(dir, "três.txt")
	require.NoError(t, os.WriteFile(one, []byte("1"), 0o600))
	require.NoError(t, os.WriteFile(two, []byte("2"), 0o600))

	rec := get(t, GetDownloadFile, url.Values{"files": {one + "," + two}})
	require.Equal(t, http.StatusOK, rec.Code)
	require.ElementsMatch(t, []string{"one, two.txt", "três.txt"}, zipNames(t, rec.Body.Bytes()))
	require.Equal(t, "attachment; filename*=utf-8''_"+filepath.Base(dir)+".zip", rec.Header().Get("Content-Disposition"))
}

func TestDownloadFolderWithLinkToItself(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a"), []byte("a"), 0o600))
	require.NoError(t, os.Symlink(dir, filepath.Join(dir, "loop")))

	rec := get(t, GetDownloadFile, url.Values{"files": {dir}})
	require.Equal(t, []string{"a"}, zipNames(t, rec.Body.Bytes()))
}

func TestDownloadSingleFile(t *testing.T) {
	name := filepath.Join(t.TempDir(), "olá mundo.txt")
	require.NoError(t, os.WriteFile(name, []byte("content"), 0o600))

	for _, rec := range []*httptest.ResponseRecorder{
		get(t, GetDownloadFile, url.Values{"files": {name}}),
		get(t, GetDownloadSingleFile, url.Values{"path": {name}}),
	} {
		require.Equal(t, "content", rec.Body.String())
		require.Equal(t, "attachment; filename*=utf-8''ol%C3%A1%20mundo.txt", rec.Header().Get("Content-Disposition"))
	}
	require.NotEqual(t, http.StatusOK, get(t, GetDownloadSingleFile, url.Values{"path": {name + "x"}}).Code)
}

func TestThumbnailIsSmall(t *testing.T) {
	name := filepath.Join(t.TempDir(), "a.png")
	var original bytes.Buffer
	require.NoError(t, png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 2000, 1000))))
	require.NoError(t, os.WriteFile(name, original.Bytes(), 0o600))

	rec := get(t, GetFileImage, url.Values{"path": {name}, "type": {"thumbnail"}})
	thumbnail, _, err := image.Decode(bytes.NewReader(rec.Body.Bytes()))
	require.NoError(t, err)
	require.Equal(t, 100, thumbnail.Bounds().Dx())
	require.False(t, bytes.Contains(rec.Body.Bytes(), original.Bytes()), "the original must not follow the thumbnail")

	rec = get(t, GetFileImage, url.Values{"path": {name}})
	require.Equal(t, original.Bytes(), rec.Body.Bytes())
}
