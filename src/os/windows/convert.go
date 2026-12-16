package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// CREATE_NO_WINDOW：调用 ffmpeg / ffprobe 时不弹出黑色控制台窗口。
const createNoWindow = 0x08000000

func hiddenWindow() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}

type ConvertOptions struct {
	Target       TargetConfig
	Encoder      int // 0=libx265 1=nvenc 2=qsv 3=amf
	Quality      int // CRF / CQ / global_quality
	Speed        int // 0=快 1=平衡 2=慢
	Audio        int // 0=保留声道 1=立体声
	ResMode      int // 0=不放大 1=强制 1080p 2=保持原分辨率
	SkipExisting bool
	OutDir       string
	Parallel     int // 同时转码的文件数
}

func buildArgs(it *VideoItem, out string, o ConvertOptions) []string {
	args := []string{
		"-hide_banner", "-nostdin", "-y", "-i", it.Path,
		"-map", "0:v:0", "-map", "0:a:0?", "-map_chapters", "0",
		"-map_metadata", "0", "-dn",
	}

	if len(it.SubTextIdx) > 0 {
		for _, idx := range it.SubTextIdx {
			args = append(args, "-map", fmt.Sprintf("0:%d", idx))
		}
		args = append(args, "-c:s", "mov_text")
	}

	if !it.CopyVideo {
		if f := videoFilter(it, o); f != "" {
			args = append(args, "-vf", f)
		}
	}
	args = append(args, videoArgs(it, o)...)
	args = append(args, audioArgs(it, o)...)

	if o.Target.Container == "mp4" || o.Target.Container == "mov" || o.Target.Container == "m4v" {
		args = append(args, "-movflags", "+faststart")
	}
	args = append(args, "-progress", "pipe:1", "-nostats", "-loglevel", "error", out)
	return args
}

func videoFilter(it *VideoItem, o ConvertOptions) string {
	var parts []string

	// HDR -> SDR。仅在需要重新编码时处理，避免 4K HDR 转出来发灰。
	if it.HDR {
		parts = append(parts,
			"zscale=t=linear:npl=100",
			"format=gbrpf32le",
			"zscale=p=bt709",
			"tonemap=tonemap=hable:desat=0",
			"zscale=t=bt709:m=bt709:r=tv",
			"format=yuv420p")
	}

	scale := false
	switch o.ResMode {
	case 0: // 不放大：只处理超过 1080p 的源
		scale = it.Width > 1920 || it.Height > 1080
	case 1: // 强制统一到 1080p 档（小分辨率会放大）
		scale = true
	case 2: // 保持原分辨率
		scale = false
	}
	if scale {
		parts = append(parts,
			"scale=1920:1080:force_original_aspect_ratio=decrease:force_divisible_by=2",
			"setsar=1")
	}

	return strings.Join(parts, ",")
}

func videoArgs(it *VideoItem, o ConvertOptions) []string {
	if it.CopyVideo {
		return []string{"-c:v", "copy", "-tag:v", "hvc1"}
	}

	q := strconv.Itoa(o.Quality)
	speed := clampInt(o.Speed, 0, 2)

	switch o.Encoder {
	case 1: // NVIDIA
		presets := []string{"p4", "p5", "p6"}
		return []string{
			"-c:v", "hevc_nvenc", "-preset", presets[speed],
			"-tune", "hq", "-rc", "vbr", "-cq", q, "-b:v", "0",
			"-pix_fmt", "yuv420p", "-tag:v", "hvc1",
		}
	case 2: // Intel QSV
		presets := []string{"fast", "medium", "slow"}
		return []string{
			"-c:v", "hevc_qsv", "-preset", presets[speed],
			"-global_quality", q,
			"-pix_fmt", "yuv420p", "-tag:v", "hvc1",
		}
	case 3: // AMD AMF
		quals := []string{"speed", "balanced", "quality"}
		return []string{
			"-c:v", "hevc_amf", "-quality", quals[speed],
			"-rc", "cqp", "-qp_i", q, "-qp_p", q,
			"-pix_fmt", "yuv420p", "-tag:v", "hvc1",
		}
	default: // CPU libx265
		presets := []string{"fast", "medium", "slow"}
		return []string{
			"-c:v", "libx265", "-preset", presets[speed],
			"-crf", q, "-pix_fmt", "yuv420p", "-tag:v", "hvc1",
			"-x265-params", "log-level=error",
		}
	}
}

func audioArgs(it *VideoItem, o ConvertOptions) []string {
	if !it.HasAudio {
		return nil
	}
	if it.CopyAudio && (o.Audio == 0 || (o.Audio == 1 && it.Channels <= 2)) {
		return []string{"-c:a", "copy"}
	}
	if o.Audio == 1 {
		return []string{"-c:a", "aac", "-b:a", "192k", "-ac", "2"}
	}
	if it.Channels >= 6 {
		return []string{"-c:a", "aac", "-b:a", "384k"}
	}
	return []string{"-c:a", "aac", "-b:a", "192k"}
}

// runFFmpeg 执行命令并从 -progress pipe:1 解析进度。
func runFFmpeg(ctx context.Context, bin string, args []string, dur float64,
	onProgress func(pct int, speed, eta string)) (string, error) {

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.SysProcAttr = hiddenWindow()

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
			// ffmpeg 的 out_time_ms 实际也是微秒。
			if n, e := strconv.ParseInt(v, 10, 64); e == nil {
				us = n
			}
			if dur > 0 {
				pct := int(float64(us) / 1e6 / dur * 100)
				pct = clampInt(pct, 0, 99)
				onProgress(pct, speed, etaText(dur, us, speed))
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
		return stderr.String(), fmt.Errorf("%s", tail(msg, 500))
	}
	return stderr.String(), nil
}

func etaText(dur float64, us int64, speed string) string {
	sp, err := strconv.ParseFloat(strings.TrimSuffix(speed, "x"), 64)
	if err != nil || sp <= 0.001 {
		return ""
	}
	remain := dur - float64(us)/1e6
	if remain < 0 {
		remain = 0
	}
	return clockFromSeconds(int(remain/sp + 0.5))
}

func (a *App) convertOne(ctx context.Context, it *VideoItem, o ConvertOptions,
	onProg func(int, string, string)) error {

	out := outputPath(it.Path, o.OutDir)
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		return err
	}
	tmp := strings.TrimSuffix(out, ".mp4") + ".tmp.mp4"
	_ = os.Remove(tmp)

	// 目标文件已存在时：内容达标则直接跳过；否则按“跳过已存在”设置处理。
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		if info, e := probeFile(a.ffprobe, out, o.Target, o.Audio); e == nil && info.Compliant {
			a.ui(func() {
				it.Status = "输出已达标，跳过"
				it.Progress = 100
				it.Done = true
				a.model.PublishRowChanged(it.row)
			})
			return nil
		}
		if o.SkipExisting {
			a.ui(func() {
				it.Status = "已存在，跳过"
				it.Progress = 100
				it.Done = true
				a.model.PublishRowChanged(it.row)
			})
			return nil
		}
	}

	args := buildArgs(it, tmp, o)
	stderr, err := runFFmpeg(ctx, a.ffmpeg, args, it.Duration, onProg)

	// 硬件编码器不可用时自动退回 CPU，避免整批任务失败。
	if err != nil && ctx.Err() == nil && o.Encoder != 0 && looksLikeHwError(stderr) {
		_ = os.Remove(tmp)
		a.ui(func() {
			it.Status = "硬编不可用，改用 CPU"
			a.model.PublishRowChanged(it.row)
		})
		o2 := o
		o2.Encoder = 0
		stderr, err = runFFmpeg(ctx, a.ffmpeg, buildArgs(it, tmp, o2), it.Duration, onProg)
	}

	if err != nil {
		_ = os.Remove(tmp)
		return err
	}

	// Windows 上 os.Rename 会覆盖已存在的目标文件。
	if err := os.Rename(tmp, out); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func looksLikeHwError(s string) bool {
	s = strings.ToLower(s)
	for _, k := range []string{
		"nvenc", "qsv", "amf", "cannot load", "no capable",
		"not supported", "unsupported", "initializeencoder",
		"encode session", "no device",
	} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}


func encoderSupportsOption(encoder, option string) bool {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil || bin == "" {
		bin, _ = findTools()
	}
	if bin == "" { return false }
	cmd := exec.Command(bin, "-hide_banner", "-h", "encoder="+encoder)
	cmd.SysProcAttr = hiddenWindow()
	out, err2 := cmd.CombinedOutput()
	if err2 != nil && len(out) == 0 { return false }
	return strings.Contains(string(out), option)
}
