package videoprocessing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// ErrNotCopyable means the clips cannot be joined without encoding the picture again.
var ErrNotCopyable = errors.New("videoprocessing: clips cannot be joined by copying")

// copyStream is what must be equal for H.264 streams to play as one: ExtraData is a hash of the
// SPS and PPS, which an MP4 stores once for the whole track.
type copyStream struct {
	Codec     string `json:"codec_name"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	FrameRate string `json:"r_frame_rate"`
	TimeBase  string `json:"time_base"`
	ExtraData string `json:"extradata_hash"`
}

// JoinCopy writes dst: whole clips one after another with their picture copied bit for bit (no
// scaling, grading or encoding), so it takes about as long as reading the files. Only the audio is
// encoded: every clip's sound is cut or padded to its picture, then tracks are mixed over it. It
// returns ErrNotCopyable, writing nothing useful, when a clip is trimmed, faded, changed or blended
// or when the clips were not encoded alike; Merge handles those.
func JoinCopy(ctx context.Context, clips []Clip, tracks []AudioTrack, dst string) error {
	if len(clips) == 0 {
		return fmt.Errorf("videoprocessing: no clips")
	}
	var first copyStream
	lengths, sound := make([]float64, len(clips)), make([]bool, len(clips))
	total := 0.0
	for i, c := range clips {
		if c.Volume != nil && (!finite(*c.Volume) || *c.Volume < 0 || *c.Volume > 1) {
			return fmt.Errorf("clip %d invalid audio volume", i)
		}
		if c.TrimStart != 0 || c.TrimEnd != 0 || clipSpeed(c.Speed) != 1 || c.FadeIn != 0 || c.FadeOut != 0 || c.Look != (ClipLook{}) || c.Transition != "" {
			return fmt.Errorf("%w: clip %d is edited", ErrNotCopyable, i)
		}
		s, seconds, audio, e := probeCopy(ctx, c.Path)
		if e != nil {
			return fmt.Errorf("probe clip %d: %w", i, e)
		}
		if i == 0 {
			first = s
		}
		if s.Codec != "h264" || s.ExtraData == "" || s != first {
			return fmt.Errorf("%w: clip %d is %+v, clip 0 is %+v", ErrNotCopyable, i, s, first)
		}
		lengths[i], sound[i] = seconds, audio
		total += seconds
	}
	dir, e := os.MkdirTemp("", "join-copy-*")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	var list strings.Builder
	list.WriteString("ffconcat version 1.0\n")
	args := []string{}
	parts, inputs := []string{}, ""
	for i, c := range clips {
		path, e := filepath.Abs(c.Path)
		if e != nil {
			return e
		}
		// duration places the next clip right after this one's picture, whatever its audio length.
		fmt.Fprintf(&list, "file '%s'\nduration %.6f\n", strings.ReplaceAll(path, "'", `'\''`), lengths[i])
		args = append(args, "-i", c.Path)
		if sound[i] {
			volume := 1.0
			if c.Volume != nil {
				volume = *c.Volume
			}
			parts = append(parts, fmt.Sprintf("[%d:a:0]aresample=48000:async=1:first_pts=0,aformat=sample_fmts=fltp:channel_layouts=stereo,volume=%.6f,apad,atrim=duration=%.6f[a%d]", i+1, volume, lengths[i], i))
		} else {
			parts = append(parts, fmt.Sprintf("anullsrc=r=48000:cl=stereo,atrim=duration=%.6f[a%d]", lengths[i], i))
		}
		inputs += fmt.Sprintf("[a%d]", i)
	}
	listPath := filepath.Join(dir, "clips.ffconcat")
	if e = os.WriteFile(listPath, []byte(list.String()), 0o600); e != nil {
		return e
	}
	parts = append(parts, fmt.Sprintf("%sconcat=n=%d:v=0:a=1[ca]", inputs, len(clips)))
	trackArgs, placed, e := trackInputs(ctx, tracks, total, len(clips)+1)
	if e != nil {
		return e
	}
	mix, audio := audioMixParts(-1, 0, total, placed)
	parts = append(parts, mix...)
	args = append(append([]string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-f", "concat", "-safe", "0", "-i", listPath}, args...), trackArgs...)
	args = append(args, "-filter_complex", strings.Join(parts, ";"), "-map", "0:v:0", "-map", audio, "-c:v", "copy", "-c:a", "aac", "-b:a", "192k", "-ar", "48000", "-movflags", "+faststart", dst)
	if out, e := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput(); e != nil {
		return fmt.Errorf("videoprocessing: join: %w: %s", e, lastLines(string(out), 8))
	}
	info, e := probe(ctx, dst)
	if e != nil || info.Width != first.Width || info.Height != first.Height || !info.Audio || math.Abs(info.Duration-total) > 0.15 {
		return fmt.Errorf("videoprocessing: join: invalid output")
	}
	return nil
}

// probeCopy reads the stream parameters JoinCopy compares, the picture's length and whether the
// clip has sound.
func probeCopy(ctx context.Context, path string) (copyStream, float64, bool, error) {
	out, e := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_streams", "-show_data_hash", "MD5", "-of", "json", path).Output()
	if e != nil {
		return copyStream{}, 0, false, fmt.Errorf("ffprobe failed: %w", e)
	}
	var raw struct {
		Streams []struct {
			copyStream
			Type     string `json:"codec_type"`
			Duration string `json:"duration"`
		} `json:"streams"`
	}
	if e = json.Unmarshal(out, &raw); e != nil {
		return copyStream{}, 0, false, e
	}
	var video copyStream
	seconds, audio := 0.0, false
	for _, s := range raw.Streams {
		switch {
		case s.Type == "audio":
			audio = true
		case s.Type == "video" && video.Codec == "":
			video = s.copyStream
			if seconds, e = strconv.ParseFloat(s.Duration, 64); e != nil {
				seconds = 0
			}
		}
	}
	if video.Codec == "" || !finite(seconds) || seconds <= 0 {
		return copyStream{}, 0, false, fmt.Errorf("no video stream of known length")
	}
	return video, seconds, audio, nil
}
