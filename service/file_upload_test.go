package service

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gotest.tools/assert"
)

func chunk(t *testing.T, content string) *multipart.FileHeader {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", "chunk")
	assert.NilError(t, err)
	_, err = part.Write([]byte(content))
	assert.NilError(t, err)
	assert.NilError(t, writer.Close())

	request := httptest.NewRequest("POST", "/", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	_, header, err := request.FormFile("file")
	assert.NilError(t, err)
	return header
}

// upload sends one four byte chunk of name.
func upload(t *testing.T, s *FileUploadService, dir, name string, number, total int64, content string) error {
	t.Helper()
	return s.UploadFile(nil, dir, number, 4, int64(len(content)), total, total*4, "id-"+name, name, name, chunk(t, content))
}

func TestUploadFileInAnyOrder(t *testing.T) {
	dir := t.TempDir()
	s := NewFileUploadService()
	assert.NilError(t, upload(t, s, dir, "a.txt", 3, 3, "cc"))
	assert.NilError(t, upload(t, s, dir, "a.txt", 1, 3, "aaaa"))
	assert.NilError(t, upload(t, s, dir, "a.txt", 2, 3, "bbbb"))

	content, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	assert.NilError(t, err)
	assert.Equal(t, string(content), "aaaabbbbcc")
	_, err = os.Stat(filepath.Join(dir, "a.txt.tmp"))
	assert.Assert(t, os.IsNotExist(err))
}

func TestUploadFileConcurrently(t *testing.T) {
	const total = 50
	dir := t.TempDir()
	s := NewFileUploadService()
	want := ""
	errs := make(chan error, total)
	for i := int64(1); i <= total; i++ {
		content := fmt.Sprintf("%04d", i)
		want += content
		header := chunk(t, content)
		go func(number int64) {
			errs <- s.UploadFile(nil, dir, number, 4, 4, total, total*4, "id", "a.txt", "a.txt", header)
		}(i)
	}
	for i := 0; i < total; i++ {
		assert.NilError(t, <-errs)
	}

	content, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	assert.NilError(t, err)
	assert.Equal(t, string(content), want)
}

func TestUploadFileClosesEveryChunk(t *testing.T) {
	if _, err := os.Stat("/proc/self/fd"); err != nil {
		t.Skip("needs /proc")
	}
	dir := t.TempDir()
	s := NewFileUploadService()
	for i := int64(1); i < 20; i++ {
		assert.NilError(t, upload(t, s, dir, "a.txt", i, 20, "aaaa"))
	}

	open := 0
	entries, err := os.ReadDir("/proc/self/fd")
	assert.NilError(t, err)
	for _, entry := range entries {
		if target, _ := os.Readlink("/proc/self/fd/" + entry.Name()); target == filepath.Join(dir, "a.txt.tmp") {
			open++
		}
	}
	assert.Equal(t, open, 0)
}

func TestUploadFileDiscardsLeftovers(t *testing.T) {
	dir := t.TempDir()
	assert.NilError(t, os.WriteFile(filepath.Join(dir, "a.txt.tmp"), []byte("leftover of an older upload"), 0o644))
	assert.NilError(t, upload(t, NewFileUploadService(), dir, "a.txt", 1, 1, "new"))

	content, err := os.ReadFile(filepath.Join(dir, "a.txt"))
	assert.NilError(t, err)
	assert.Equal(t, string(content), "new")
}

func TestUploadFileKeepsFoldersApart(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	s := NewFileUploadService()
	assert.NilError(t, upload(t, s, first, "a.txt", 1, 2, "aaaa"))
	assert.NilError(t, upload(t, s, second, "a.txt", 2, 2, "bbbb"))

	_, err := os.Stat(filepath.Join(second, "a.txt"))
	assert.Assert(t, os.IsNotExist(err), "half a file was reported as complete")
}

func TestUploadFileSurvivesErrors(t *testing.T) {
	dir := t.TempDir()
	s := NewFileUploadService()
	for _, number := range []int64{0, 3} {
		func() {
			defer func() { _ = recover() }() // echo recovers panics as well
			assert.Assert(t, upload(t, s, dir, "a.txt", number, 2, "aaaa") != nil)
		}()
	}

	// A folder with the name of the file makes the final rename fail.
	assert.NilError(t, os.MkdirAll(filepath.Join(dir, "b.txt", "x"), 0o755))
	done := make(chan error, 1)
	go func() { done <- upload(t, s, dir, "b.txt", 1, 1, "bbbb") }()
	select {
	case err := <-done:
		assert.Assert(t, err != nil)
	case <-time.After(5 * time.Second):
		t.Fatal("uploads are blocked after an invalid chunk")
	}
	assert.NilError(t, upload(t, s, dir, "c.txt", 1, 1, "cccc"))
}
