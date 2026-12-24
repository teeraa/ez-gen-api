package videoprocessing

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// ExtractPoster returns a cover picture of a video: a JPEG at most 960 px wide or high, taken a second
// in, because the first frame is often black or fading in. A shorter video gives its first frame.
func (p *FFmpegProcessor) ExtractPoster(ctx context.Context, video []byte) ([]byte, error) {
	if len(video) == 0 || len(video) > 300<<20 {
		return nil, errors.New("video size outside extraction limit")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	dir, e := os.MkdirTemp("", "video-poster-")
	if e != nil {
		return nil, e
	}
	defer os.RemoveAll(dir)
	input, output := filepath.Join(dir, "video.mp4"), filepath.Join(dir, "poster.jpg")
	if e = os.WriteFile(input, video, 0600); e != nil {
		return nil, e
	}
	for _, at := range []string{"1", "0"} {
		// Decoder diagnostics are discarded: they may include untrusted metadata.
		cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-max_alloc", "67108864", "-threads", "1", "-ss", at, "-i", input, "-map", "0:v:0", "-an", "-sn", "-dn", "-frames:v", "1", "-vf", "scale=w='min(iw,960)':h='min(ih,960)':force_original_aspect_ratio=decrease", "-q:v", "4", "-threads", "1", "-f", "image2", "-y", output)
		if e = cmd.Run(); e != nil {
			e = fmt.Errorf("decode video frame: %w", e)
			continue
		}
		// Seeking past the end succeeds without writing a frame.
		if data, err := os.ReadFile(output); err == nil && len(data) > 0 {
			return data, nil
		}
		e = errors.New("video contains no decodable frame")
	}
	return nil, e
}
