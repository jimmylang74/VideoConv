package main

import (
	"fmt"
	"os/exec"
	"strings"

	"videoconv/config"
	"videoconv/core"
)

func printHelp(caps *core.FFmpegCapabilities, gpuInfo []string) {
	fmt.Println("VideoConv - 批量视频转码工具 (Ubuntu/CLI)")
	fmt.Println()
	fmt.Println("用法:")
	fmt.Println("  videoconv [参数]")
	fmt.Println()
	fmt.Println("参数（所有参数均可选）：")
	fmt.Println("  -dir string          转换目录 (默认 \".\")")
	fmt.Println("  -out string          输出目录 (默认：每个视频旁的 output 子目录)")
	fmt.Println("  -container string    目标容器 (默认 \"mp4\") 可选: mp4/mkv/mov/webm/ts")
	fmt.Println("  -video-codec string  目标视频编码 (默认 \"hevc\") 可选: hevc/h264/av1/copy")
	fmt.Println("  -audio-codec string  目标音频编码 (默认 \"aac\") 可选: aac/ac3/eac3/opus/flac/copy 等")
	fmt.Println("  -max-height int      目标最大高度 (默认 1080) 可选: 2160/1440/1080/720/480/0(保持原分辨率)")
	fmt.Println("  -force-scale         当源分辨率小于目标时也放大 (默认 false)")
	fmt.Println("  -quality int         质量值 CRF/CQ，1-51，越小质量越高 (默认 22)")
	fmt.Println("  -speed string        编码速度 (默认 \"medium\") 可选: fast/medium/slow")
	fmt.Println("  -encoder string      编码器 (默认 \"auto\") 可选: auto 或 ffmpeg 编码器名")
	fmt.Println("  -parallel int        同时转码数量 1-8 (默认 1)")
	fmt.Println("  -recursive           递归扫描子目录 (默认 false)")
	fmt.Println("  -skip-existing       跳过已存在的输出文件 (默认 true)")
	fmt.Println("  -dry-run             只扫描并显示计划，不实际转码")
	fmt.Println("  -help                显示帮助")
	fmt.Println()
	fmt.Println("默认目标: 1080p, mp4, aac, H.265 (hevc)")
	fmt.Println("  - 已达标文件会自动跳过")
	fmt.Println("  - 批量处理中可暂停(p)、继续(r)、调整并行(+/-)、暂停后切换编码器(e <name>)")
	fmt.Println("  - 目标设定只能在启动前通过参数指定（运行中不可更改目标）")
	fmt.Println()

	fmt.Println("检测到的 GPU:")
	if len(gpuInfo) == 0 {
		fmt.Println("  (未检测到 / 无法检测)")
	} else {
		for _, g := range gpuInfo {
			fmt.Println("  -", g)
		}
	}
	fmt.Println()

	fmt.Println("检测到的编码器（ffmpeg）:")
	if caps == nil || len(caps.Encoders) == 0 {
		fmt.Println("  (未检测到 ffmpeg，无法列出编码器)")
		fmt.Println("  安装: sudo apt update && sudo apt install -y ffmpeg")
	} else {
		fmt.Println("  视频编码器(常用):")
		ve := core.DetectedVideoEncoders(caps)
		if len(ve) == 0 {
			fmt.Println("    (未检测到常用视频编码器)")
		} else {
			for _, name := range ve {
				mark := ""
				if strings.Contains(name, "nvenc") || strings.Contains(name, "qsv") || strings.Contains(name, "amf") || strings.Contains(name, "vaapi") {
					mark = " (GPU/硬件)"
				}
				fmt.Println("    -", name+mark)
			}
		}
		fmt.Println("  音频编码器(常用):")
		for _, name := range core.SupportedAudioEncoders(caps) {
			fmt.Println("    -", name)
		}
	}
	fmt.Println()
	fmt.Println("支持的容器(常用/可选):")
	if caps == nil || len(caps.Muxers) == 0 {
		fmt.Println("  - mp4, mkv, mov, webm, ts (需 ffmpeg 支持)")
	} else {
		for _, name := range core.SupportedContainers(caps) {
			fmt.Println("    -", name)
		}
	}
	fmt.Println()
	fmt.Println("示例:")
	fmt.Println("  videoconv")
	fmt.Println("  videoconv -dir ~/Videos -parallel 2")
	fmt.Println("  videoconv -dir ~/Videos -container mkv -video-codec h264 -audio-codec aac -max-height 720")
	fmt.Println("  videoconv -encoder hevc_nvenc -parallel 2 -dir /data/videos")
	fmt.Println()
	fmt.Println("注意: Ubuntu 下不会自动安装 ffmpeg。若未安装，请执行：")
	fmt.Println("  sudo apt update && sudo apt install -y ffmpeg")
}

func parseSpeed(s string) (int, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "fast", "0":
		return 0, nil
	case "medium", "med", "1", "":
		return 1, nil
	case "slow", "2":
		return 2, nil
	default:
		return 0, fmt.Errorf("不支持的速度 %q（可选: fast, medium, slow）", s)
	}
}

func resModeFromTarget(t config.TargetConfig) int {
	t = config.NormalizeTarget(t)
	if t.MaxHeight <= 0 {
		return 2
	}
	if t.ForceScale {
		return 1
	}
	return 0
}

func detectGPUs() []string {
	var out []string
	if _, err := exec.LookPath("lspci"); err == nil {
		b, err := exec.Command("lspci").Output()
		if err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				lower := strings.ToLower(line)
				if strings.Contains(lower, "vga") || strings.Contains(lower, "3d") || strings.Contains(lower, "display") {
					line = strings.TrimSpace(line)
					if idx := strings.Index(line, ": "); idx >= 0 {
						line = strings.TrimSpace(line[idx+2:])
					}
					if line != "" {
						out = append(out, line)
					}
				}
			}
		}
	}
	if len(out) == 0 {
		if _, err := exec.LookPath("nvidia-smi"); err == nil {
			b, err := exec.Command("nvidia-smi", "--query-gpu=name", "--format=csv,noheader").Output()
			if err == nil {
				for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
					line = strings.TrimSpace(line)
					if line != "" {
						out = append(out, "NVIDIA "+line)
					}
				}
			}
		}
	}
	return out
}

type gpuKind int

const (
	gpuNone gpuKind = iota
	gpuNVIDIA
	gpuIntel
	gpuAMD
)

func detectGPUKinds(gpuInfo []string) map[gpuKind]bool {
	kinds := map[gpuKind]bool{}
	for _, g := range gpuInfo {
		l := strings.ToLower(g)
		if strings.Contains(l, "nvidia") || strings.Contains(l, "geforce") || strings.Contains(l, "quadro") || strings.Contains(l, "rtx") || strings.Contains(l, "gtx") {
			kinds[gpuNVIDIA] = true
		}
		if strings.Contains(l, "intel") {
			kinds[gpuIntel] = true
		}
		if strings.Contains(l, "amd") || strings.Contains(l, "radeon") || strings.Contains(l, "advanced micro devices") {
			kinds[gpuAMD] = true
		}
	}
	return kinds
}

func resolveEncoder(requested string, videoCodec string, caps *core.FFmpegCapabilities, gpuInfo []string) (string, string) {
	requested = strings.TrimSpace(requested)
	if requested != "" && requested != "auto" {
		return requested, ""
	}
	v := config.NormalizeVideoCodecName(videoCodec)
	if v == "copy" {
		return "copy", "(stream copy)"
	}
	kinds := detectGPUKinds(gpuInfo)
	type cand struct {
		name string
		kind gpuKind
		note string
	}
	var candidates []cand
	switch v {
	case "av1":
		candidates = []cand{{"av1_nvenc", gpuNVIDIA, "NVIDIA GPU"}, {"av1_qsv", gpuIntel, "Intel GPU"}, {"av1_amf", gpuAMD, "AMD GPU"}, {"av1_vaapi", gpuNone, "VAAPI"}, {"libsvtav1", gpuNone, "CPU"}, {"libaom-av1", gpuNone, "CPU"}}
	case "h264":
		candidates = []cand{{"h264_nvenc", gpuNVIDIA, "NVIDIA GPU"}, {"h264_qsv", gpuIntel, "Intel GPU"}, {"h264_amf", gpuAMD, "AMD GPU"}, {"h264_vaapi", gpuNone, "VAAPI"}, {"libx264", gpuNone, "CPU"}}
	default:
		candidates = []cand{{"hevc_nvenc", gpuNVIDIA, "NVIDIA GPU"}, {"hevc_qsv", gpuIntel, "Intel GPU"}, {"hevc_amf", gpuAMD, "AMD GPU"}, {"hevc_vaapi", gpuNone, "VAAPI"}, {"libx265", gpuNone, "CPU"}}
	}
	for _, c := range candidates {
		if c.kind != gpuNone && kinds[c.kind] && caps.HasEncoder(c.name) {
			return c.name, "(auto: " + c.note + ")"
		}
	}
	for _, c := range candidates {
		if c.kind != gpuNone && caps.HasEncoder(c.name) {
			return c.name, "(auto: 编码器可用)"
		}
	}
	for _, c := range candidates {
		if c.kind == gpuNone && caps.HasEncoder(c.name) {
			if strings.HasPrefix(c.name, "lib") {
				return c.name, "(auto: CPU fallback)"
			}
			return c.name, "(auto)"
		}
	}
	if v == "h264" { return "libx264", "(auto: fallback)" }
	if v == "av1" { return "libsvtav1", "(auto: fallback)" }
	return "libx265", "(auto: fallback)"
}
