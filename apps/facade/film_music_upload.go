package facade

// Chunked music upload. The web app runs behind a host that refuses request bodies over ~4.5 MB
// before they reach its proxy, so a song is sent in small pieces: PutMusicChunk stores each piece
// on local disk, CompleteMusicUpload joins them in order and stores the song with SetMusic.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	dto "github.com/ez-gen/ez-gen-api/apps/dto"
	req "github.com/ez-gen/ez-gen-api/apps/requests"
)

const (
	// FilmMusicChunkMax is the largest piece one request may carry.
	FilmMusicChunkMax  = 4 << 20
	filmMusicChunksMax = FilmMusicMaxBytes/(1<<20) + 1
	filmMusicUploadTTL = time.Hour
)

func filmMusicUploadDir(user, uploadID string) string {
	return filepath.Join(os.TempDir(), "film-music-uploads", user+"-"+uploadID)
}

// filmSweepMusicUploads removes pieces of uploads that were never completed.
func filmSweepMusicUploads() {
	root := filepath.Join(os.TempDir(), "film-music-uploads")
	items, e := os.ReadDir(root)
	if e != nil {
		return
	}
	for _, it := range items {
		if info, e := it.Info(); e == nil && time.Since(info.ModTime()) > filmMusicUploadTTL {
			_ = os.RemoveAll(filepath.Join(root, it.Name()))
		}
	}
}

// PutMusicChunk stores piece index (0-based) of an upload.
func (f *FilmFacade) PutMusicChunk(c context.Context, projectID, user, uploadID string, index int, data []byte) (map[string]any, error) {
	if !filmUUID(projectID) {
		return nil, ErrFilmNotFound
	}
	if !filmUUID(uploadID) || !filmUUID(user) {
		return nil, directorInvalid("upload")
	}
	if index < 0 || index >= filmMusicChunksMax || len(data) == 0 || len(data) > FilmMusicChunkMax {
		return nil, directorInvalid("chunk")
	}
	if !f.musicAvailable() {
		return nil, &DirectorError{Status: 503, Code: "MUSIC_UNAVAILABLE", Message: "ยังไม่ได้ตั้งค่าระบบเพลงประกอบ"}
	}
	if index == 0 {
		filmSweepMusicUploads()
		if _, _, _, e := f.store.Episode(c, projectID, user); e != nil {
			return nil, e
		}
	}
	dir := filmMusicUploadDir(user, uploadID)
	if e := os.MkdirAll(dir, 0o700); e != nil {
		return nil, e
	}
	if e := os.WriteFile(filepath.Join(dir, strconv.Itoa(index)), data, 0o600); e != nil {
		return nil, e
	}
	return map[string]any{"index": index, "bytes": len(data)}, nil
}

// CompleteMusicUpload joins pieces 0..Total-1 and sets them as the episode's music.
func (f *FilmFacade) CompleteMusicUpload(c context.Context, projectID, user string, in req.FilmMusicCompleteRequest) (dto.FilmEpisode, error) {
	if !filmUUID(in.UploadID) || !filmUUID(user) {
		return dto.FilmEpisode{}, directorInvalid("uploadId")
	}
	if in.Total < 1 || in.Total > filmMusicChunksMax {
		return dto.FilmEpisode{}, directorInvalid("total")
	}
	dir := filmMusicUploadDir(user, in.UploadID)
	data := []byte{}
	for i := 0; i < in.Total; i++ {
		part, e := os.ReadFile(filepath.Join(dir, strconv.Itoa(i)))
		if e != nil {
			return dto.FilmEpisode{}, &DirectorError{Status: 409, Code: "UPLOAD_INCOMPLETE", Message: fmt.Sprintf("ไฟล์เพลงมาไม่ครบ (ส่วนที่ %d) กรุณาอัปโหลดใหม่", i+1)}
		}
		data = append(data, part...)
		if len(data) > FilmMusicMaxBytes {
			_ = os.RemoveAll(dir)
			return dto.FilmEpisode{}, &DirectorError{Status: 413, Code: "FILE_TOO_LARGE", Message: "ไฟล์เพลงใหญ่เกิน 30 MB"}
		}
	}
	out, e := f.SetMusic(c, projectID, user, in.IdempotencyKey, in.Name, data)
	if e == nil {
		_ = os.RemoveAll(dir)
	}
	return out, e
}
