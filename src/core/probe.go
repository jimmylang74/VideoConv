package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"videoconv/config"
)

var VideoExts = map[string]bool{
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

func ProbeFile(ffprobe, path string) (*VideoItem, error) {
	return ProbeFileWithTarget(ffprobe, path, config.DefaultTarget())
}

func ProbeFileWithTarget(ffprobe, path string, target config.TargetConfig) (*VideoItem, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffprobe, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", path)
	cmd.SysProcAttr = HiddenWindow()
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			msg := strings.TrimSpace(string(ee.Stderr))
			if msg != "" {
				return nil, fmt.Errorf("%s", Tail(msg, 300))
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
				it.Width, it.Height, it.VCodec = s.Width, s.Height, s.CodecName
				it.HDR = s.ColorTransfer == "smpte2084" || s.ColorTransfer == "arib-std-b67" || s.ColorTransfer == "smpte428"
			}
		case "audio":
			if !it.HasAudio {
				it.HasAudio, it.ACodec, it.Channels = true, s.CodecName, s.Channels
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
	ApplyTargetCompliance(it, target)
	return it, nil
}

func isTextSubtitle(codec string) bool {
	switch strings.ToLower(codec) {
	case "subrip", "srt", "ass", "ssa", "mov_text", "webvtt", "text", "microdvd", "subviewer", "subviewer1", "sami", "realtext", "stl", "eia_608":
		return true
	}
	return false
}

func ApplyTargetCompliance(it *VideoItem, target config.TargetConfig) {
	target = config.NormalizeTarget(target)
	it.ResOK = true
	if target.MaxHeight > 0 && it.Height > 0 && it.Width > 0 {
		limitW, limitH := config.TargetBox(target.MaxHeight)
		if target.ForceScale {
			it.ResOK = it.Width > 0 && it.Height > 0 && it.Width <= limitW && it.Height <= limitH && (it.Width == limitW || it.Height == limitH)
		} else {
			it.ResOK = it.Width <= limitW && it.Height <= limitH
		}
	}
	videoCodec := config.NormalizeVideoCodecName(it.VCodec)
	wantVideo := config.NormalizeVideoCodecName(target.VideoCodec)
	it.CopyVideo = wantVideo != "copy" && config.CodecMatches(wantVideo, videoCodec) && it.ResOK
	if wantVideo == "copy" && it.VCodec != "" {
		it.CopyVideo = true
	}
	wantAudio := strings.ToLower(target.AudioCodec)
	it.CopyAudio = wantAudio != "copy" && it.HasAudio && config.AudioCodecMatches(wantAudio, it.ACodec)
	if wantAudio == "copy" && it.HasAudio {
		it.CopyAudio = true
	}
	containerOK := config.ContainerMatchesFile(it.Path, target.Container)
	videoOK := (wantVideo == "copy" && it.VCodec != "") || (config.CodecMatches(wantVideo, videoCodec) && it.ResOK)
	audioOK := !it.HasAudio || (it.HasAudio && config.AudioCodecMatches(wantAudio, it.ACodec)) || wantAudio == "copy"
	if !it.HasAudio {
		audioOK = true
	}
	it.Compliant = containerOK && videoOK && audioOK
}

func CollectPaths(dir string, recursive bool) ([]string, error) {
	var paths []string
	add := func(p string) {
		if !VideoExts[strings.ToLower(filepath.Ext(p))] {
			return
		}
		lower := strings.ToLower(p)
		if strings.HasSuffix(lower, ".tmp.mp4") || strings.HasSuffix(lower, ".tmp.mkv") || strings.HasSuffix(lower, ".tmp.mov") || strings.HasSuffix(lower, ".tmp.webm") || strings.HasSuffix(lower, ".tmp.ts") {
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

func OutputPathForTarget(in, outDir string, target config.TargetConfig) string {
	return config.OutputPathForTarget(in, outDir, target)
}

func IsConvertedName(name string) bool {
	base := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
	return strings.HasSuffix(base, "_hevc1080p") || strings.HasSuffix(base, "_videoconv")
}

func FindTools() (ffmpeg, ffprobe string) {
	ffName, fpName := ToolNames()
	var dirs []string
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		dirs = append(dirs, d, filepath.Join(d, "bin"), filepath.Join(d, "ffmpeg", "bin"))
	}
	if dir, err := os.UserCacheDir(); err == nil && dir != "" {
		dirs = append(dirs, filepath.Join(dir, "VideoConv", "ffmpeg", "bin"))
	}
	dirs = append(dirs, `D:\ffmpeg-bin-win32`, `C:\ffmpeg\bin`)
	for _, dir := range dirs {
		ff := filepath.Join(dir, ffName)
		fp := filepath.Join(dir, fpName)
		if FileExists(ff) && FileExists(fp) {
			return ff, fp
		}
	}
	for _, dir := range dirs {
		if ff := filepath.Join(dir, ffName); FileExists(ff) {
			ffmpeg = ff
			break
		}
	}
	if ffmpeg == "" {
		if p, err := exec.LookPath(ffName); err == nil {
			ffmpeg = p
		}
	}
	if p, err := exec.LookPath(fpName); err == nil {
		ffprobe = p
	}
	if ffprobe == "" && ffmpeg != "" {
		fp := filepath.Join(filepath.Dir(ffmpeg), fpName)
		if FileExists(fp) {
			ffprobe = fp
		}
	}
	return ffmpeg, ffprobe
}

func ToolNames() (string, string) {
	if runtime.GOOS == "windows" {
		return "ffmpeg.exe", "ffprobe.exe"
	}
	return "ffmpeg", "ffprobe"
}

func FileExists(p string) bool { st, err := os.Stat(p); return err == nil && !st.IsDir() }
func DirExists(p string) bool  { st, err := os.Stat(p); return err == nil && st.IsDir() }
