package core

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"videoconv/config"
)

type ConvertOptions struct {
	Encoder      int
	EncoderName  string
	Quality      int
	Speed        int
	Audio        int // 0 keep channels, 1 stereo
	ResMode      int // 0 no upscale, 1 force, 2 keep original
	SkipExisting bool
	OutDir       string
	Parallel     int
	Target       config.TargetConfig
	Caps         *FFmpegCapabilities
}

func BuildArgs(it *VideoItem, out string, o ConvertOptions) []string {
	target := config.NormalizeTarget(o.Target)
	args := []string{"-hide_banner", "-nostdin", "-y", "-i", it.Path, "-map", "0:v:0", "-map", "0:a:0?", "-map_chapters", "0", "-map_metadata", "0", "-dn"}
	if len(it.SubTextIdx) > 0 {
		for _, idx := range it.SubTextIdx {
			args = append(args, "-map", fmt.Sprintf("0:%d", idx))
		}
		switch target.Container {
		case "mkv", "webm":
			args = append(args, "-c:s", "srt")
		default:
			args = append(args, "-c:s", "mov_text")
		}
	}
	if !it.CopyVideo {
		if f := VideoFilter(it, o); f != "" {
			args = append(args, "-vf", f)
		}
	}
	args = append(args, VideoArgs(it, o)...)
	args = append(args, AudioArgs(it, o)...)
	if target.Container == "mp4" || target.Container == "mov" {
		args = append(args, "-movflags", "+faststart")
	}
	args = append(args, "-progress", "pipe:1", "-nostats", "-loglevel", "error", out)
	return args
}

func VideoFilter(it *VideoItem, o ConvertOptions) string {
	var parts []string
	if it.HDR {
		parts = append(parts,
			"zscale=t=linear:npl=100",
			"format=gbrpf32le",
			"zscale=p=bt709",
			"tonemap=tonemap=hable:desat=0",
			"zscale=t=bt709:m=bt709:r=tv",
			"format=yuv420p")
	}
	target := config.NormalizeTarget(o.Target)
	scale := false
	limitW, limitH := 1920, 1080
	if target.MaxHeight > 0 {
		limitW, limitH = config.TargetBox(target.MaxHeight)
	}
	switch o.ResMode {
	case 0:
		scale = target.MaxHeight > 0 && (it.Width > limitW || it.Height > limitH)
	case 1:
		scale = target.MaxHeight > 0
	case 2:
		scale = false
	}
	if scale {
		parts = append(parts, fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease:force_divisible_by=2", limitW, limitH), "setsar=1")
	}
	return strings.Join(parts, ",")
}

func VideoArgs(it *VideoItem, o ConvertOptions) []string {
	target := config.NormalizeTarget(o.Target)
	if it.CopyVideo || o.EncoderName == "copy" || config.NormalizeVideoCodecName(target.VideoCodec) == "copy" {
		args := []string{"-c:v", "copy"}
		if config.NormalizeVideoCodecName(it.VCodec) == "hevc" && (target.Container == "mp4" || target.Container == "mov") {
			args = append(args, "-tag:v", "hvc1")
		}
		return args
	}
	q := strconv.Itoa(o.Quality)
	speed := ClampInt(o.Speed, 0, 2)
	enc := o.EncoderName
	if enc == "" {
		enc = EncoderNameFromIndex(o.Encoder)
	}
	args := []string{"-c:v", enc}
	switch enc {
	case "libx265":
		presets := []string{"fast", "medium", "slow"}
		args = append(args, "-preset", presets[speed], "-crf", q, "-pix_fmt", "yuv420p", "-tag:v", "hvc1", "-x265-params", "log-level=error")
	case "libx264":
		presets := []string{"fast", "medium", "slow"}
		args = append(args, "-preset", presets[speed], "-crf", q, "-pix_fmt", "yuv420p")
	case "hevc_nvenc":
		presets := []string{"p4", "p5", "p6"}
		args = append(args, "-preset", presets[speed], "-tune", "hq", "-rc", "vbr", "-cq", q, "-b:v", "0", "-pix_fmt", "yuv420p", "-tag:v", "hvc1")
	case "h264_nvenc":
		presets := []string{"p4", "p5", "p6"}
		args = append(args, "-preset", presets[speed], "-tune", "hq", "-rc", "vbr", "-cq", q, "-b:v", "0", "-pix_fmt", "yuv420p")
	case "hevc_qsv":
		presets := []string{"fast", "medium", "slow"}
		args = append(args, "-preset", presets[speed], "-global_quality", q, "-pix_fmt", "yuv420p", "-tag:v", "hvc1")
	case "h264_qsv", "av1_qsv":
		presets := []string{"fast", "medium", "slow"}
		args = append(args, "-preset", presets[speed], "-global_quality", q, "-pix_fmt", "yuv420p")
	case "hevc_amf":
		quals := []string{"speed", "balanced", "quality"}
		args = append(args, "-quality", quals[speed], "-rc", "cqp", "-qp_i", q, "-qp_p", q, "-pix_fmt", "yuv420p", "-tag:v", "hvc1")
		if o.Caps != nil && o.Caps.EncoderSupportsOption("hevc_amf", "smart_access_video") {
			args = append(args, "-smart_access_video", "1")
		}
	case "h264_amf":
		quals := []string{"speed", "balanced", "quality"}
		args = append(args, "-quality", quals[speed], "-rc", "cqp", "-qp_i", q, "-qp_p", q, "-pix_fmt", "yuv420p")
	case "av1_amf":
		quals := []string{"speed", "balanced", "quality"}
		args = append(args, "-quality", quals[speed], "-rc", "cqp", "-qp_i", q, "-qp_p", q, "-pix_fmt", "yuv420p")
	case "av1_nvenc":
		presets := []string{"p4", "p5", "p6"}
		args = append(args, "-preset", presets[speed], "-tune", "hq", "-rc", "vbr", "-cq", q, "-b:v", "0", "-pix_fmt", "yuv420p")
	case "libsvtav1":
		presets := []string{"10", "8", "5"}
		args = append(args, "-preset", presets[speed], "-crf", q, "-pix_fmt", "yuv420p")
	case "libaom-av1":
		args = append(args, "-crf", q, "-b:v", "0", "-pix_fmt", "yuv420p")
	default:
		presets := []string{"fast", "medium", "slow"}
		args = append(args, "-preset", presets[speed], "-crf", q, "-pix_fmt", "yuv420p")
	}
	if (target.Container == "mp4" || target.Container == "mov") && config.NormalizeVideoCodecName(enc) == "hevc" {
		hasTag := false
		for i := 0; i < len(args)-1; i++ {
			if args[i] == "-tag:v" {
				hasTag = true
				break
			}
		}
		if !hasTag {
			args = append(args, "-tag:v", "hvc1")
		}
	}
	return args
}

func AudioArgs(it *VideoItem, o ConvertOptions) []string {
	if !it.HasAudio {
		return nil
	}
	target := config.NormalizeTarget(o.Target)
	if it.CopyAudio && (target.AudioCodec == "copy" || config.AudioCodecMatches(target.AudioCodec, it.ACodec)) && (o.Audio == 0 || (o.Audio == 1 && it.Channels <= 2)) {
		return []string{"-c:a", "copy"}
	}
	codec := strings.ToLower(target.AudioCodec)
	if codec == "" || codec == "copy" {
		codec = "aac"
	}
	if o.Audio == 1 {
		return []string{"-c:a", codec, "-b:a", "192k", "-ac", "2"}
	}
	if codec == "aac" || codec == "libfdk_aac" {
		if it.Channels >= 6 {
			return []string{"-c:a", codec, "-b:a", "384k"}
		}
		return []string{"-c:a", codec, "-b:a", "192k"}
	}
	if codec == "libopus" {
		if it.Channels >= 6 {
			return []string{"-c:a", codec, "-b:a", "256k"}
		}
		return []string{"-c:a", codec, "-b:a", "160k"}
	}
	return []string{"-c:a", codec}
}

func RunFFmpeg(ctx context.Context, bin string, args []string, dur float64, onProgress func(pct int, speed, eta string)) (string, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.SysProcAttr = HiddenWindow()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", err
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	var us int64
	var speed string
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		switch k {
		case "out_time_us", "out_time_ms":
			if n, e := strconv.ParseInt(v, 10, 64); e == nil {
				us = n
			}
			if dur > 0 {
				pct := int(float64(us) / 1e6 / dur * 100)
				pct = ClampInt(pct, 0, 99)
				onProgress(pct, speed, ETAText(dur, us, speed))
			}
		case "speed":
			speed = v
		case "progress":
			if v == "end" {
				onProgress(100, "", "")
			}
		}
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return stderr.String(), ctx.Err()
	}
	if waitErr != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = waitErr.Error()
		}
		return stderr.String(), fmt.Errorf("%s", Tail(msg, 500))
	}
	return stderr.String(), nil
}

func ETAText(dur float64, us int64, speed string) string {
	sp, err := strconv.ParseFloat(strings.TrimSuffix(speed, "x"), 64)
	if err != nil || sp <= 0.001 {
		return ""
	}
	remain := dur - float64(us)/1e6
	if remain < 0 {
		remain = 0
	}
	return ClockFromSeconds(int(remain/sp + 0.5))
}

func LooksLikeHwError(s string) bool {
	s = strings.ToLower(s)
	for _, k := range []string{"nvenc", "qsv", "amf", "vaapi", "cannot load", "no capable", "not supported", "unsupported", "initializeencoder", "encode session", "no device", "driver"} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

func EncoderNameFromIndex(idx int) string {
	switch idx {
	case 1:
		return "hevc_nvenc"
	case 2:
		return "hevc_qsv"
	case 3:
		return "hevc_amf"
	default:
		return "libx265"
	}
}

func EncoderIndexFromName(name string) int {
	switch name {
	case "libx265":
		return 0
	case "hevc_nvenc":
		return 1
	case "hevc_qsv":
		return 2
	case "hevc_amf":
		return 3
	default:
		return 0
	}
}

func CPUFallbackForTarget(videoCodec string) string {
	switch config.NormalizeVideoCodecName(videoCodec) {
	case "h264":
		return "libx264"
	case "av1":
		return "libsvtav1"
	default:
		return "libx265"
	}
}
