package streaming

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Source struct {
	ID, Owner          int64
	Path, Video, Audio string
	Duration           float64
	Height, MaxHeight  int
	Mbps, MobileMbps   int
	MaxTranscodes      int
	Codec              string
}

func (s Source) Limit(q string) string {
	h, _ := strconv.Atoi(q)
	if s.MaxHeight > 0 && (h > s.MaxHeight || h == 0 && (s.Height == 0 || s.Height > s.MaxHeight)) {
		return strconv.Itoa(s.MaxHeight)
	}
	return q
}
func (s Source) Mode(quality string) string {
	if s.Mbps > 0 || s.Limit(quality) != "original" || !strings.EqualFold(s.Video, "h264") {
		return "transcode"
	}
	switch strings.ToLower(filepath.Ext(s.Path)) {
	case ".mp4", ".m4v":
		switch strings.ToLower(s.Audio) {
		case "", "aac", "mp3":
			return "direct"
		}
	}
	return "remux"
}
func Open(root, path string) (*os.File, error) {
	rel, ok := strings.CutPrefix(path, "/media/")
	if !ok || filepath.Clean(path) != path || !filepath.IsLocal(rel) {
		return nil, os.ErrPermission
	}
	f, err := os.OpenInRoot(root, rel)
	if err != nil {
		return nil, err
	}
	if st, e := f.Stat(); e != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, os.ErrInvalid
	}
	return f, nil
}

// Probe a real encoder session. The encoder list alone cannot establish driver access.
func Probe(ctx context.Context, mode string) bool {
	if mode != "auto" && mode != "nvenc" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=size=256x256", "-frames:v", "1", "-c:v", "h264_nvenc", "-f", "null", "-").Run() == nil
}
func Input() []string {
	return []string{"-protocol_whitelist", "file", "-format_whitelist", "mov,matroska,webm,avi,mpeg,mpegts,flv,asf,ogg", "-i", "/proc/self/fd/3"}
}

var rates = map[string]string{"original": "8M", "1080": "5M", "720": "2800k", "480": "1400k"}

func Quality(q string) (string, error) {
	q = strings.TrimSuffix(strings.ToLower(q), "p")
	if q == "" {
		q = "original"
	}
	if rates[q] == "" {
		return "", errors.New("invalid quality")
	}
	return q, nil
}

// Do not infer HDR from bit depth. Many Main 10 recordings are SDR.
func hdrTransfer(ctx context.Context, root string, s Source) string {
	switch strings.ToLower(s.Video) {
	case "hevc", "h265", "h.265":
	default:
		return ""
	}
	f, e := Open(root, s.Path)
	if e != nil {
		return ""
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	probe := []string{"-v", "error", "-select_streams", "V:0", "-show_entries", "stream=color_transfer", "-of", "default=nw=1:nk=1"}
	cmd := exec.CommandContext(ctx, "ffprobe", append(probe, Input()...)...)
	cmd.ExtraFiles = []*os.File{f}
	data, e := cmd.Output()
	if e != nil {
		return ""
	}
	transfer := strings.TrimSpace(string(data))
	switch transfer {
	case "smpte2084", "arib-std-b67":
		return transfer
	}
	return ""
}

func encodeArgs(q, encoder string, offset float64, transfer string, mbps int, hevc bool) []string {
	a := []string{"-nostdin", "-v", "error", "-y", "-threads", "2"}
	if offset > 0 {
		a = append(a, "-ss", strconv.FormatFloat(offset, 'f', 3, 64))
	}
	if encoder == "cuda" {
		a = append(a, "-hwaccel", "cuda", "-hwaccel_output_format", "cuda")
	}
	a = append(a, Input()...)
	a = append(a, "-map", "0:V:0", "-map", "0:a:0?", "-map_metadata", "-1", "-sn", "-dn")
	segment := "4"
	if encoder == "copy" {
		a = append(a, "-c:v", "copy")
	} else {
		segment = "2"
		h := q
		if q == "original" {
			h = "trunc(ih/2)*2"
		}
		filter := fmt.Sprintf("scale=-2:%s:out_range=tv,format=yuv420p", h)
		if transfer != "" {
			// BT.2100 HDR to limited-range BT.709 SDR, before 8-bit quantization.
			filter = fmt.Sprintf("zscale=w=-2:h=%s:pin=bt2020:tin=%s:min=bt2020nc:p=bt2020:t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=mobius:desat=2,zscale=t=bt709:m=bt709:r=limited:d=error_diffusion,format=yuv420p", h, transfer)
			a = append(a, "-color_primaries", "bt709", "-colorspace", "bt709", "-color_trc", "bt709", "-color_range", "tv")
		} else if encoder == "cuda" {
			filter = fmt.Sprintf("scale_cuda=-2:%s:format=nv12", h)
		}
		rate := rates[q]
		if rate == "" {
			rate = rates["original"]
		}
		if mbps > 0 {
			// Leave headroom for AAC and muxing. Limit VBV even for lower target profiles.
			cap := mbps*1000 - 220
			target, _ := strconv.Atoi(rate[:len(rate)-1])
			if strings.HasSuffix(rate, "M") {
				target *= 1000
			}
			rate = strconv.Itoa(min(cap, target)) + "k"
			a = append(a, "-maxrate", strconv.Itoa(cap)+"k", "-bufsize", strconv.Itoa(cap*2)+"k")
		}
		a = append(a, "-vf", filter, "-force_key_frames", "expr:gte(t,n_forced*"+segment+")", "-b:v", rate)
		if hevc {
			if encoder == "cpu" {
				a = append(a, "-c:v", "libx265", "-preset", "veryfast", "-x265-params", "pools=2:frame-threads=2:log-level=error")
			} else {
				a = append(a, "-c:v", "hevc_nvenc", "-preset", "p4")
			}
			a = append(a, "-tag:v", "hvc1")
		} else if encoder == "cpu" {
			a = append(a, "-c:v", "libx264", "-preset", "veryfast", "-threads", "4")
		} else {
			a = append(a, "-c:v", "h264_nvenc", "-preset", "p4")
		}
	}
	return append(a, "-c:a", "aac", "-ac", "2", "-b:a", "160k", "-f", "hls", "-hls_time", segment, "-hls_playlist_type", "event", "-hls_segment_type", "fmp4", "-hls_flags", "temp_file", "-hls_segment_filename", "seg%d.m4s", "index.m3u8")
}

// A copied stream must start on a seekable keyframe. Let the player skip the remaining fraction.
func Keyframe(ctx context.Context, root, path string, at float64) float64 {
	if at <= 0 {
		return 0
	}
	f, e := Open(root, path)
	if e != nil {
		return 0
	}
	defer f.Close()
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	args := []string{"-v", "error", "-select_streams", "V:0", "-read_intervals", fmt.Sprintf("%.3f%%+#1", at), "-show_entries", "packet=pts_time,flags", "-of", "csv=p=0"}
	cmd := exec.CommandContext(ctx, "ffprobe", append(args, Input()...)...)
	cmd.ExtraFiles = []*os.File{f}
	data, e := cmd.Output()
	if e != nil {
		return 0
	}
	stamp, flags, _ := strings.Cut(string(data), ",")
	n, e := strconv.ParseFloat(stamp, 64)
	if e == nil && strings.Contains(flags, "K") && n > 0 && n <= at {
		return n
	}
	return 0
}

// WarmCUDA compiles the scaling kernels on a synthetic frame without opening media.
func WarmCUDA(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-init_hw_device", "cuda=gpu:0", "-filter_hw_device", "gpu", "-f", "lavfi", "-i", "color=size=1920x1080", "-vf", "format=nv12,hwupload,scale_cuda=-2:720:format=nv12,hwdownload,format=nv12", "-frames:v", "1", "-f", "null", "-").Run()
}
