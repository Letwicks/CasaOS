package service

import (
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"sync"

	"github.com/labstack/echo/v4"
)

type FileInfo struct {
	init             bool
	uploaded         []bool
	uploadedChunkNum int64
}

type FileUploadService struct {
	uploadStatus sync.Map
	lock         sync.RWMutex
}

func NewFileUploadService() *FileUploadService {
	return &FileUploadService{
		uploadStatus: sync.Map{},
		lock:         sync.RWMutex{},
	}
}

// uploadKey tells uploads of the same file to different folders apart, because
// clients build the identifier from the name and the size only.
func uploadKey(target, identifier string) string {
	return target + "\x00" + identifier
}

func (s *FileUploadService) TestChunk(
	c echo.Context,
	path string,
	relativePath string,
	identifier string,
	chunkNumber int64,
) error {
	s.lock.RLock()
	defer s.lock.RUnlock()

	fileInfoTemp, ok := s.uploadStatus.Load(uploadKey(filepath.Join(path, relativePath), identifier))
	if !ok {
		return fmt.Errorf("file not found")
	}

	fileInfo := fileInfoTemp.(*FileInfo)

	if !fileInfo.init {
		return fmt.Errorf("file not init")
	}

	// return StatusNoContent instead of 404
	// the is require by frontend
	if chunkNumber < 1 || chunkNumber > int64(len(fileInfo.uploaded)) || !fileInfo.uploaded[chunkNumber-1] {
		return fmt.Errorf("file not found")
	}

	return nil
}

func (s *FileUploadService) UploadFile(
	c echo.Context,
	path string,
	chunkNumber int64,
	chunkSize int64,
	currentChunkSize int64,
	totalChunks int64,
	totalSize int64,
	identifier string,
	relativePath string,
	fileName string,
	bin *multipart.FileHeader,
) error {
	if chunkNumber < 1 || chunkNumber > totalChunks || chunkSize < 0 {
		return fmt.Errorf("invalid chunk %d of %d", chunkNumber, totalChunks)
	}

	target := filepath.Join(path, relativePath)
	key := uploadKey(target, identifier)

	fileInfo, file, err := s.openUpload(key, target, totalChunks)
	if err != nil {
		return err
	}
	if err := writeChunk(file, bin, (chunkNumber-1)*chunkSize); err != nil {
		return err
	}
	return s.finishChunk(key, target, fileInfo, chunkNumber)
}

// openUpload returns the state of an upload and its temporary file. The first
// chunk to arrive discards what an older upload may have left in that file.
func (s *FileUploadService) openUpload(key, target string, totalChunks int64) (*FileInfo, *os.File, error) {
	s.lock.Lock()
	defer s.lock.Unlock()

	flags := os.O_WRONLY | os.O_CREATE
	var fileInfo *FileInfo
	if fileInfoTemp, ok := s.uploadStatus.Load(key); ok {
		fileInfo = fileInfoTemp.(*FileInfo)
		if int64(len(fileInfo.uploaded)) != totalChunks {
			return nil, nil, fmt.Errorf("upload has %d chunks, not %d", len(fileInfo.uploaded), totalChunks)
		}
	} else {
		fileInfo = &FileInfo{init: true, uploaded: make([]bool, totalChunks)}
		flags |= os.O_TRUNC
	}

	// uploaded file may be in a folder that is uploaded with it
	if err := os.MkdirAll(filepath.Dir(target), os.ModePerm); err != nil {
		return nil, nil, err
	}
	file, err := os.OpenFile(target+".tmp", flags, 0o644)
	if err != nil {
		return nil, nil, err
	}
	s.uploadStatus.Store(key, fileInfo)
	return fileInfo, file, nil
}

// writeChunk writes a chunk and closes the file, also when it fails.
func writeChunk(file *os.File, bin *multipart.FileHeader, offset int64) (err error) {
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()

	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	src, err := bin.Open()
	if err != nil {
		return err
	}
	defer src.Close()

	_, err = io.Copy(file, src)
	return err
}

// finishChunk marks a chunk as written and, after the last one, gives the file
// its final name. If that fails the state is kept, so sending a chunk again
// retries it.
func (s *FileUploadService) finishChunk(key, target string, fileInfo *FileInfo, chunkNumber int64) error {
	s.lock.Lock()
	defer s.lock.Unlock()

	// handle single chunk upload twice
	if !fileInfo.uploaded[chunkNumber-1] {
		fileInfo.uploadedChunkNum++
		fileInfo.uploaded[chunkNumber-1] = true
	}
	if fileInfo.uploadedChunkNum < int64(len(fileInfo.uploaded)) {
		return nil
	}

	if err := os.Rename(target+".tmp", target); err != nil {
		return err
	}
	s.uploadStatus.Delete(key)
	return nil
}
