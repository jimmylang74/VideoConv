package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

var videoExts = map[string]bool{
	".mp4": true, ".mkv": true, ".avi": true, ".mov": true, ".wmv": true,
	".flv": true, ".ts": true, ".m2ts": true, ".mts": true, ".webm": true,
	".m4v": true, ".mpg": true, ".mpeg": true, ".rmvb": true, ".rm": true,
	".3gp": true, ".vob": true, ".asf": true, ".f4v": true, ".ogv": true,
}

type probeJSON struct {
	Format struct {
		Duration string `json:"duration"`
		Size     string `json:"size"`
	} `json:"format"`
	Streams []probeStream `json:"streams"`
}

type probeStream struct {
	Index         int    `json:"index"`
	CodecType     string `json:"codec_type"`
	CodecName     string `json:"codec_name"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	Channels      int    `json:"channels"`
	ColorTransfer string `json:"color_transfer"`
	Disposition   struct {
		AttachedPic int `json:"attached_pic"`
	} `json:"disposition"`
}

// probeFile 读取媒体信息，并计算是否已达标、视频/音频能否直接复制。
// audioMode：0=保留原声道 1=立体声 2.0（影响达标判定，见 applyCompliance）。
func probeFile(ffprobe, path string, target TargetConfig, audioMode int) (*VideoItem, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, ffprobe,
		"-v", "error", "-print_format", "json",
		"-show_format", "-show_streams", path)
	cmd.SysProcAttr = hiddenWindow()
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			msg := strings.TrimSpace(string(ee.Stderr))
			if msg != "" {
				return nil, fmt.Errorf("%s", tail(msg, 300))
			}
		}
		return nil, err
	}

	var p probeJSON
	if err := json.Unmarshal(out, &p); err != nil {
		return nil, err
	}

	it := &VideoItem{Path: path, Name: filepath.Base(path)}
	it.Duration, _ = strconv.ParseFloat(p.Format.Duration, 64)
	it.Size, _ = strconv.ParseInt(p.Format.Size, 10, 64)

	hasVideo := false
	for _, s := range p.Streams {
		switch s.CodecType {
		case "video":
			if s.Disposition.AttachedPic != 0 {
				continue
			}
			if !hasVideo {
				hasVideo = true
				it.Width = s.Width
				it.Height = s.Height
				it.VCodec = s.CodecName
				it.HDR = s.ColorTransfer == "smpte2084" ||
					s.ColorTransfer == "arib-std-b67" ||
					s.ColorTransfer == "smpte428"
			}
		case "audio":
			if !it.HasAudio {
				it.HasAudio = true
				it.ACodec = s.CodecName
				it.Channels = s.Channels
			}
		case "subtitle":
			if isTextSubtitle(s.CodecName) {
				it.SubTextIdx = append(it.SubTextIdx, s.Index)
			} else {
				it.SubBitmap++
			}
		}
	}
	if !hasVideo {
		return nil, fmt.Errorf("没有找到视频流")
	}

	applyCompliance(it, target, audioMode)
	return it, nil
}

// applyCompliance 根据目标设置与音频模式判定“已达标 / 可无损处理”标记。
// audioMode：0=保留原声道 1=立体声 2.0。选择立体声时，多于 2 声道的源需要
// 降混重编码音频，不能算已达标（否则 5.1 音轨的文件会被错误跳过）。
// 该函数可重复调用：探测后、或目标/音频设置变化后均可重新判定。
func applyCompliance(it *VideoItem, target TargetConfig, audioMode int) {
	target = normalizeTarget(target)
	maxH := target.MaxHeight
	if maxH <= 0 { maxH = 100000 }
	it.ResOK = (it.Width == 0 && it.Height == 0) || it.Height <= maxH
	if target.ForceScale && maxH < 100000 && it.Height > 0 { it.ResOK = it.Height == maxH }

	vc := strings.ToLower(it.VCodec)
	ac := strings.ToLower(it.ACodec)
	isTargetVideo := vc == target.VideoCodec || (target.VideoCodec == "hevc" && (vc=="hevc"||vc=="h265")) || (target.VideoCodec=="h264" && (vc=="h264"||vc=="avc")) || target.VideoCodec=="copy"
	isTargetAudio := (!it.HasAudio) || ac == target.AudioCodec || (target.AudioCodec=="aac" && ac=="aac") || target.AudioCodec=="copy" || (target.AudioCodec=="libopus" && ac=="opus")
	it.CopyVideo = isTargetVideo && it.ResOK
	it.CopyAudio = isTargetAudio

	ext := strings.ToLower(filepath.Ext(it.Path))
	containerOK := ext == "."+target.Container
	// 立体声模式下，多声道（>2）源必须降混重编码，不算达标。
	audioChOK := !it.HasAudio || (it.CopyAudio && (audioMode != 1 || it.Channels <= 2))
	it.Compliant = containerOK && it.CopyVideo && audioChOK && it.SubBitmap == 0
}

func isTextSubtitle(codec string) bool {
	switch strings.ToLower(codec) {
	case "subrip", "srt", "ass", "ssa", "mov_text", "webvtt",
		"text", "microdvd", "subviewer", "subviewer1", "sami",
		"realtext", "stl", "eia_608":
		return true
	}
	return false
}

// collectPaths 返回目录下所有候选视频，已排序。
func collectPaths(dir string, recursive bool) ([]string, error) {
	var paths []string

	add := func(p string) {
		if !videoExts[strings.ToLower(filepath.Ext(p))] {
			return
		}
		if strings.HasSuffix(strings.ToLower(p), ".tmp.mp4") {
			return
		}
		paths = append(paths, p)
	}

	if recursive {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				base := filepath.Base(p)
				if p != dir && (strings.HasPrefix(base, ".") || strings.EqualFold(base, "output")) {
					return fs.SkipDir
				}
				return nil
			}
			add(p)
			return nil
		})
		if err != nil {
			return nil, err
		}
	} else {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if !e.IsDir() {
				add(filepath.Join(dir, e.Name()))
			}
		}
	}

	sort.Strings(paths)
	return paths, nil
}

// outputPath 生成目标文件路径，避免出现 _hevc1080p_hevc1080p。
// outDir 为空时，输出到源文件所在目录的 output 子目录；否则统一输出到 outDir。
func outputPath(in, outDir string) string {
	base := strings.TrimSuffix(filepath.Base(in), filepath.Ext(in))
	if strings.HasSuffix(strings.ToLower(base), "_hevc1080p") {
		base = base[:len(base)-len("_hevc1080p")]
	}
	dir := outDir
	if dir == "" {
		dir = filepath.Join(filepath.Dir(in), "output")
	}
	return filepath.Join(dir, base+"_hevc1080p.mp4")
}

func isConvertedName(name string) bool {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	return strings.HasSuffix(strings.ToLower(base), "_hevc1080p")
}

func findTools() (ffmpeg, ffprobe string) {
	// 优先找同时包含 ffmpeg.exe 和 ffprobe.exe 的目录。
	var dirs []string
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		dirs = append(dirs,
			d,
			filepath.Join(d, "bin"),
			// 程序自带的自动安装目录
			filepath.Join(d, "ffmpeg", "bin"))
	}
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		dirs = append(dirs, filepath.Join(dir, "VideoConv", "ffmpeg", "bin"))
	}
	dirs = append(dirs,
		`D:\ffmpeg-bin-win32`,
		`C:\ffmpeg\bin`)

	for _, dir := range dirs {
		ff := filepath.Join(dir, "ffmpeg.exe")
		fp := filepath.Join(dir, "ffprobe.exe")
		if fileExists(ff) && fileExists(fp) {
			return ff, fp
		}
	}

	// 其次允许一个在固定目录、另一个在 PATH 里。
	for _, dir := range dirs {
		if ff := filepath.Join(dir, "ffmpeg.exe"); fileExists(ff) {
			ffmpeg = ff
			break
		}
	}
	if ffmpeg == "" {
		if p, err := exec.LookPath("ffmpeg.exe"); err == nil {
			ffmpeg = p
		}
	}
	if p, err := exec.LookPath("ffprobe.exe"); err == nil {
		ffprobe = p
	}
	if ffprobe == "" && ffmpeg != "" {
		fp := filepath.Join(filepath.Dir(ffmpeg), "ffprobe.exe")
		if fileExists(fp) {
			ffprobe = fp
		}
	}
	return ffmpeg, ffprobe
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
