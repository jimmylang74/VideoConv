package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"videoconv/config"
	"videoconv/core"
)

type batchControl struct {
	mu       sync.Mutex
	paused   bool
	parallel int
	encoder  string
	pauseCh  chan struct{}
}

func newBatchControl(parallel int, encoder string) *batchControl {
	if parallel < 1 { parallel = 1 }
	if parallel > 8 { parallel = 8 }
	bc := &batchControl{parallel: parallel, encoder: encoder, pauseCh: make(chan struct{})}
	close(bc.pauseCh)
	return bc
}
func (bc *batchControl) Pause() { bc.mu.Lock(); defer bc.mu.Unlock(); if bc.paused { return }; bc.paused = true; bc.pauseCh = make(chan struct{}) }
func (bc *batchControl) Resume() { bc.mu.Lock(); defer bc.mu.Unlock(); if !bc.paused { return }; bc.paused = false; close(bc.pauseCh) }
func (bc *batchControl) IsPaused() bool { bc.mu.Lock(); defer bc.mu.Unlock(); return bc.paused }
func (bc *batchControl) WaitIfPaused(ctx context.Context) error {
	for { bc.mu.Lock(); paused:=bc.paused; ch:=bc.pauseCh; bc.mu.Unlock(); if !paused { return nil }; select { case <-ctx.Done(): return ctx.Err(); case <-ch: } }
}
func (bc *batchControl) SetParallel(n int) { if n<1 { n=1 }; if n>8 { n=8 }; bc.mu.Lock(); bc.parallel=n; bc.mu.Unlock() }
func (bc *batchControl) Parallel() int { bc.mu.Lock(); defer bc.mu.Unlock(); return bc.parallel }
func (bc *batchControl) SetEncoder(name string) { bc.mu.Lock(); bc.encoder=name; bc.mu.Unlock() }
func (bc *batchControl) Encoder() string { bc.mu.Lock(); defer bc.mu.Unlock(); return bc.encoder }

func readControlCommands(ctrl *batchControl, cancel context.CancelFunc) {
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" { continue }
		switch {
		case line=="p" || line=="pause":
			ctrl.Pause(); fmt.Println("[控制] 已暂停：当前正在执行的文件会完成，后续任务暂停调度。可用 r 继续，+/- 调整并行，e <encoder> 切换编码器，q 停止。")
		case line=="r" || line=="resume":
			ctrl.Resume(); fmt.Println("[控制] 继续...")
		case line=="+": ctrl.SetParallel(ctrl.Parallel()+1); fmt.Println("[控制] 并行数:", ctrl.Parallel())
		case line=="-": ctrl.SetParallel(ctrl.Parallel()-1); fmt.Println("[控制] 并行数:", ctrl.Parallel())
		case strings.HasPrefix(line,"e "):
			if !ctrl.IsPaused() { fmt.Println("[控制] 只能在暂停时切换编码器（先输入 p）"); continue }
			name := strings.TrimSpace(strings.TrimPrefix(line,"e ")); if name!="" { ctrl.SetEncoder(name); fmt.Println("[控制] 编码器已设置为:", name, "（继续后生效）") }
		case line=="q" || line=="quit" || line=="stop":
			fmt.Println("[控制] 停止..."); cancel(); return
		default:
			fmt.Println("[控制] 未知命令:", line, "（可用: p/r/+/-/e <encoder>/q）")
		}
	}
}

func main() { os.Exit(runCLI(os.Args[1:])) }

func runCLI(args []string) int {
	fs := flag.NewFlagSet("videoconv", flag.ContinueOnError)
	fs.SetOutput(os.Stdout)
	dir := fs.String("dir", ".", "转换目录")
	outDir := fs.String("out", "", "输出目录（默认：每个视频旁的 output 子目录）")
	container := fs.String("container", "mp4", "目标容器（mp4/mkv/mov/webm/ts）")
	videoCodec := fs.String("video-codec", "hevc", "目标视频编码（hevc/h264/av1/copy）")
	audioCodec := fs.String("audio-codec", "aac", "目标音频编码（aac/ac3/opus/copy 等）")
	maxHeight := fs.Int("max-height", 1080, "目标最大高度（1080/720/480/2160；0=保持原分辨率）")
	forceScale := fs.Bool("force-scale", false, "当源分辨率小于目标时也放大")
	quality := fs.Int("quality", 22, "质量值 CRF/CQ（1-51）")
	speed := fs.String("speed", "medium", "编码速度（fast/medium/slow）")
	encoder := fs.String("encoder", "auto", "编码器（auto 或 ffmpeg 编码器名）")
	parallel := fs.Int("parallel", 1, "同时转码数量（1-8）")
	recursive := fs.Bool("recursive", false, "递归扫描子目录")
	skipExisting := fs.Bool("skip-existing", true, "跳过已存在的输出文件")
	dryRun := fs.Bool("dry-run", false, "只扫描并显示计划，不实际转码")
	showHelp := fs.Bool("help", false, "显示帮助")
	fs.Usage = func() { printHelp(nil, nil) }
	if err := fs.Parse(args); err != nil { if errors.Is(err, flag.ErrHelp) { return 0 }; fmt.Fprintln(os.Stderr, "参数错误:", err); return 2 }
	for _, a := range args { if a=="-h"||a=="--help" { *showHelp=true; break } }

	ffmpeg, ffprobe := core.FindTools()
	caps := core.ProbeFFmpegCapabilities(ffmpeg)
	gpuInfo := detectGPUs()
	if *showHelp { printHelp(caps, gpuInfo); return 0 }
	if ffmpeg=="" || ffprobe=="" {
		fmt.Fprintln(os.Stderr, "错误：未检测到 ffmpeg / ffprobe。")
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "请先安装 FFmpeg：")
		fmt.Fprintln(os.Stderr, "  Ubuntu/Debian: sudo apt update && sudo apt install -y ffmpeg")
		fmt.Fprintln(os.Stderr, "  Arch:          sudo pacman -S ffmpeg")
		fmt.Fprintln(os.Stderr, "  Fedora:        sudo dnf install ffmpeg")
		fmt.Fprintln(os.Stderr)
		fmt.Fprintln(os.Stderr, "安装后确认：ffmpeg -version && ffprobe -version")
		return 1
	}

	target := config.NormalizeTarget(config.TargetConfig{Container:*container, VideoCodec:*videoCodec, AudioCodec:*audioCodec, MaxHeight:*maxHeight, ForceScale:*forceScale})
	if len(caps.Muxers)>0 && !caps.HasMuxer(target.Container) { fmt.Fprintf(os.Stderr, "错误：ffmpeg 不支持目标容器 %q。支持的容器: %s\n", target.Container, strings.Join(core.SupportedContainers(caps), ", ")); return 2 }
	switch config.NormalizeVideoCodecName(target.VideoCodec) { case "hevc","h264","av1","copy": default: fmt.Fprintf(os.Stderr, "错误：不支持的目标视频编码 %q（支持: hevc, h264, av1, copy）\n", target.VideoCodec); return 2 }
	if *quality<1 || *quality>51 { fmt.Fprintln(os.Stderr,"错误：quality 必须在 1-51 之间"); return 2 }
	speedIdx, err := parseSpeed(*speed); if err != nil { fmt.Fprintln(os.Stderr,"错误:",err); return 2 }
	if *parallel<1 { *parallel=1 }; if *parallel>8 { *parallel=8 }
	encName, encNote := resolveEncoder(*encoder, target.VideoCodec, caps, gpuInfo)
	if encName=="" { fmt.Fprintln(os.Stderr,"错误：未找到可用编码器。请用 --help 查看检测到的编码器。"); return 2 }
	if encName!="copy" && !caps.HasEncoder(encName) { fmt.Fprintf(os.Stderr,"错误：ffmpeg 不支持编码器 %q\n", encName); fmt.Fprintf(os.Stderr,"检测到的相关编码器: %s\n", strings.Join(core.DetectedVideoEncoders(caps), ", ")); return 2 }

	srcDir := filepath.Clean(*dir)
	if st, err := os.Stat(srcDir); err!=nil || !st.IsDir() { fmt.Fprintln(os.Stderr,"错误：目录不存在:", srcDir); return 2 }
	if *outDir != "" { if err := os.MkdirAll(*outDir,0755); err!=nil { fmt.Fprintln(os.Stderr,"错误：无法创建输出目录:", err); return 2 } }
	paths, err := core.CollectPaths(srcDir, *recursive); if err!=nil { fmt.Fprintln(os.Stderr,"扫描失败:", err); return 1 }

	fmt.Println("VideoConv (CLI)")
	fmt.Println("  ffmpeg:  ", ffmpeg)
	fmt.Println("  ffprobe: ", ffprobe)
	fmt.Println("  目录:    ", srcDir)
	fmt.Println("  目标:    ", target.DisplayName())
	fmt.Println("  编码器:  ", encName, encNote)
	fmt.Println("  质量:    ", *quality)
	fmt.Println("  速度:    ", *speed)
	fmt.Println("  并行:    ", *parallel)
	if *outDir != "" { fmt.Println("  输出:    ", *outDir) } else { fmt.Println("  输出:     每个视频旁的 output 子目录") }
	if len(gpuInfo)>0 { fmt.Println("  GPU:     ", strings.Join(gpuInfo, "; ")) }
	fmt.Println()

	items := make([]*core.VideoItem,0,len(paths))
	for _, p := range paths {
		it := &core.VideoItem{Path:p, Name:filepath.Base(p), Status:"探测中"}
		if st,e := os.Stat(p); e==nil { it.Size = st.Size() }
		info, perr := core.ProbeFileWithTarget(ffprobe, p, target)
		if perr != nil { it.Status="探测失败"; it.Failed=true } else {
			it.Duration=info.Duration; if it.Size==0 { it.Size=info.Size }; it.Width,it.Height=info.Width,info.Height; it.VCodec,it.ACodec=info.VCodec,info.ACodec
			it.Channels,it.HasAudio=info.Channels,info.HasAudio; it.SubTextIdx,it.SubBitmap=info.SubTextIdx,info.SubBitmap; it.HDR=info.HDR
			it.ResOK,it.CopyVideo,it.CopyAudio,it.Compliant=info.ResOK,info.CopyVideo,info.CopyAudio,info.Compliant
			if info.Compliant { it.SkipAlways=true; it.Done=true; it.Progress=100; it.Status="已达标，跳过" } else if core.IsConvertedName(it.Name) { it.SkipAlways=true; it.Done=true; it.Progress=100; it.Status="已有输出，跳过" } else { it.Status="就绪" }
		}
		items = append(items, it)
	}
	var ready []*core.VideoItem
	for _, it := range items {
		fmt.Printf("- %s [%s] %s", it.Name, it.ResString(), it.Status)
		if it.VCodec!="" || it.ACodec!="" { fmt.Printf(" (v=%s a=%s)", it.VCodec, it.ACodec) }
		fmt.Println()
		if !it.SkipAlways && !it.Failed { ready = append(ready, it) }
	}
	fmt.Printf("\n共 %d 个文件，待转换 %d 个，跳过 %d 个。\n", len(items), len(ready), len(items)-len(ready))
	if len(ready)==0 || *dryRun { if *dryRun { fmt.Println("dry-run 模式，不执行转码。") }; return 0 }

	o := core.ConvertOptions{EncoderName:encName, Quality:*quality, Speed:speedIdx, Audio:0, ResMode:resModeFromTarget(target), SkipExisting:*skipExisting, OutDir:*outDir, Parallel:*parallel, Target:target, Caps:caps}
	ctx, cancel := context.WithCancel(context.Background()); defer cancel()
	sigCh := make(chan os.Signal,2); signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM); defer signal.Stop(sigCh)
	ctrl := newBatchControl(o.Parallel, o.EncoderName)
	go readControlCommands(ctrl, cancel)
	go func(){ for range sigCh { fmt.Fprintln(os.Stderr, "\n收到中断信号，正在停止..."); cancel(); return } }()
	fmt.Println(); fmt.Println("控制: p=暂停  r=继续  +=增加并行  -=减少并行  q=停止（暂停时可调整并行/编码器）"); fmt.Println("      编码器切换: e <encoder-name> （仅暂停时生效）"); fmt.Println()
	failed := runBatch(ctx, ready, ffmpeg, ffprobe, o, ctrl)
	if ctx.Err()!=nil { fmt.Println("已取消。"); return 130 }
	if failed>0 { fmt.Fprintf(os.Stderr, "完成，但有 %d 个文件失败。\n", failed); return 1 }
	fmt.Println("全部完成。"); return 0
}

func runBatch(ctx context.Context, queue []*core.VideoItem, ffmpeg, ffprobe string, o core.ConvertOptions, ctrl *batchControl) int {
	var mu sync.Mutex
	failed, doneCount, total, next, active := 0,0,len(queue),0,0
	type result struct{ it *core.VideoItem; err error }
	resCh := make(chan result, total)
	dispatchOne := func() {
		if ctx.Err()!=nil || next>=total { return }
		it := queue[next]; next++; active++
		localOpts := o; localOpts.EncoderName = ctrl.Encoder(); localOpts.Encoder = core.EncoderIndexFromName(localOpts.EncoderName)
		mu.Lock(); fmt.Printf("[%d/%d] 开始: %s (encoder=%s)\n", next, total, it.Name, localOpts.EncoderName); mu.Unlock()
		go func(it *core.VideoItem, opts core.ConvertOptions){ err := convertOneCLI(ctx, ffmpeg, ffprobe, it, opts); resCh <- result{it:it, err:err} }(it, localOpts)
	}
	for !ctrl.IsPaused() && active < ctrl.Parallel() && next < total && ctx.Err()==nil { dispatchOne() }
	for active>0 {
		select {
		case <-ctx.Done():
			for active>0 { r:=<-resCh; active--; doneCount++; if r.err!=nil { failed++; fmt.Printf("[%d/%d] 失败: %s: %v\n", doneCount,total,r.it.Name,r.err) } else { fmt.Printf("[%d/%d] 完成: %s\n", doneCount,total,r.it.Name) } }; return failed
		case r := <-resCh:
			active--; doneCount++
			if r.err!=nil { failed++; r.it.Failed=true; fmt.Printf("[%d/%d] 失败: %s: %v\n", doneCount,total,r.it.Name,r.err) } else { fmt.Printf("[%d/%d] 完成: %s\n", doneCount,total,r.it.Name) }
			for active < ctrl.Parallel() && next < total && ctx.Err()==nil { if err:=ctrl.WaitIfPaused(ctx); err!=nil { break }; if active>=ctrl.Parallel(){ break }; dispatchOne() }
		}
	}
	return failed
}

func convertOneCLI(ctx context.Context, ffmpeg, ffprobe string, it *core.VideoItem, o core.ConvertOptions) error {
	o.Target = config.NormalizeTarget(o.Target)
	out := core.OutputPathForTarget(it.Path, o.OutDir, o.Target)
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil { return err }
	tmp := strings.TrimSuffix(out, filepath.Ext(out)) + ".tmp" + filepath.Ext(out)
	_ = os.Remove(tmp)
	if st, err := os.Stat(out); err == nil && st.Size() > 0 {
		if info, e := core.ProbeFileWithTarget(ffprobe, out, o.Target); e == nil && info.Compliant { it.Status, it.Done, it.Progress = "输出已达标，跳过", true, 100; return nil }
		if o.SkipExisting { it.Status, it.Done, it.Progress = "已存在，跳过", true, 100; return nil }
	}
	o.Encoder = core.EncoderIndexFromName(o.EncoderName)
	args := core.BuildArgs(it, tmp, o)
	stderr, err := core.RunFFmpeg(ctx, ffmpeg, args, it.Duration, func(int, string, string) {})
	if err != nil && ctx.Err() == nil && o.EncoderName != "libx265" && o.EncoderName != "copy" && core.LooksLikeHwError(stderr) {
		_ = os.Remove(tmp)
		fmt.Println("  硬件编码失败，回退到 CPU 编码:", it.Name)
		o2 := o; o2.EncoderName = core.CPUFallbackForTarget(o2.Target.VideoCodec); o2.Encoder = core.EncoderIndexFromName(o2.EncoderName)
		_, err = core.RunFFmpeg(ctx, ffmpeg, core.BuildArgs(it, tmp, o2), it.Duration, func(int, string, string) {})
	}
	if err != nil { _ = os.Remove(tmp); return err }
	if err := os.Rename(tmp, out); err != nil { _ = os.Remove(tmp); return err }
	it.Done, it.Progress, it.Status = true, 100, "完成"
	return nil
}
