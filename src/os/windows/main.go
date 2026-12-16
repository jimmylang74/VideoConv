package main

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/lxn/walk"
	. "github.com/lxn/walk/declarative"
)

//go:embed app.png
var appIconPNG []byte

var (
	encoderNames = []string{
		"CPU · libx265（体积最小）",
		"NVIDIA · hevc_nvenc",
		"Intel · hevc_qsv",
		"AMD · hevc_amf",
	}
	speedNames    = []string{"快", "平衡", "慢"}
	audioNames    = []string{"保留原声道（AAC）", "立体声 2.0（AAC 192k）"}
	parallelNames = []string{"1（逐个）", "2", "3", "4"}
	resNames      = []string{
		"1080p（小于 1080p 不放大）",
		"1080p（强制放大）",
		"保持原分辨率",
	}
)

type App struct {
	mw    *walk.MainWindow
	tv    *walk.TableView
	model VideoModel

	srcEdit, outEdit, qualityEdit *walk.LineEdit
	encCombo, speedCombo          *walk.ComboBox
	audioCombo, resCombo          *walk.ComboBox
	containerCombo, vcodecCombo, acodecCombo *walk.ComboBox
	parallelCombo                 *walk.ComboBox
	recursiveCB, skipCB           *walk.CheckBox
	scanBtn, startBtn, pauseBtn, stopBtn *walk.PushButton
	srcBrowseBtn, outBrowseBtn    *walk.PushButton
	progress                      *walk.ProgressBar
	statusLbl, selLbl             *walk.Label
	icon                          *walk.Icon

	ffmpeg, ffprobe string

	running  bool
	paused   bool
	scanBusy bool
	cancel   context.CancelFunc
	pauseCh  chan struct{}
	failures []string
	mu       sync.Mutex
}

func main() {
	defer func() {
		if r := recover(); r != nil {
			walk.MsgBox(nil, "程序异常", fmt.Sprint(r), walk.MsgBoxIconError)
		}
	}()

	cfg := loadConfig()
	a := &App{}
	a.icon = loadAppIcon()
	a.pauseCh = make(chan struct{})
	close(a.pauseCh)
	a.ffmpeg, a.ffprobe = findTools()

	// 缺少 FFmpeg 时先询问是否安装内置包；装好后重新检测，成功则继续进入主界面。
	if a.ffmpeg == "" || a.ffprobe == "" {
		if !a.ensureFFmpeg() {
			return
		}
	}

	if err := a.buildUI(cfg); err != nil {
		walk.MsgBox(nil, "启动失败", err.Error(), walk.MsgBoxIconError)
		return
	}
	a.statusLbl.SetText("就绪 · " + a.ffmpeg)

	tgt := normalizeTarget(cfg.Target)
	a.containerCombo.SetText(tgt.Container)
	a.vcodecCombo.SetText(tgt.VideoCodec)
	a.acodecCombo.SetText(tgt.AudioCodec)
	if cfg.LastDir != "" && dirExists(cfg.LastDir) {
		a.srcEdit.SetText(cfg.LastDir)
		a.scan()
	}
	a.mw.Run()
}

func (a *App) buildUI(cfg *Config) error {
	mw := MainWindow{
		AssignTo: &a.mw,
		Title:    "视频批量转码（目标可配置）",
		Size:     Size{Width: 1260, Height: 780},
		MinSize:  Size{Width: 1000, Height: 620},
		Layout:   VBox{},
		Children: []Widget{
			Composite{
				Layout: HBox{},
				Children: []Widget{
					Label{Text: "源目录："},
					LineEdit{AssignTo: &a.srcEdit, ReadOnly: true, StretchFactor: 1},
					PushButton{AssignTo: &a.srcBrowseBtn, Text: "浏览…", OnClicked: a.onBrowseSrc},
					PushButton{AssignTo: &a.scanBtn, Text: "扫描视频", OnClicked: a.onScan},
				},
			},
			Composite{
				Layout: HBox{},
				Children: []Widget{
					Label{Text: "输出目录："},
					LineEdit{AssignTo: &a.outEdit, CueBanner: "留空 = 每个视频所在目录下的 output 子目录", StretchFactor: 1},
					PushButton{AssignTo: &a.outBrowseBtn, Text: "选择…", OnClicked: a.onBrowseOut},
					PushButton{Text: "恢复默认", OnClicked: func() { a.outEdit.SetText("") }},
				},
			},
			GroupBox{
				Title:  "转码设置",
				Layout: VBox{},
				Children: []Widget{
					Composite{
						Layout: HBox{},
						Children: []Widget{
							Label{Text: "编码器："},
							ComboBox{AssignTo: &a.encCombo, Model: encoderNames, CurrentIndex: cfg.Encoder, MinSize: Size{Width: 230, Height: 0}},
							Label{Text: "质量(CRF/CQ)："},
							LineEdit{AssignTo: &a.qualityEdit, Text: cfg.Quality, MaxLength: 2, MinSize: Size{Width: 50, Height: 0}},
							Label{Text: "速度："},
							ComboBox{AssignTo: &a.speedCombo, Model: speedNames, CurrentIndex: cfg.Speed, MinSize: Size{Width: 80, Height: 0}},
							Label{Text: "音频："},
							ComboBox{AssignTo: &a.audioCombo, Model: audioNames, CurrentIndex: cfg.Audio, MinSize: Size{Width: 200, Height: 0}},
							Label{Text: "分辨率："},
							ComboBox{AssignTo: &a.resCombo, Model: resNames, CurrentIndex: cfg.Res, MinSize: Size{Width: 220, Height: 0}},
						},
					},
					Composite{
						Layout: HBox{},
						Children: []Widget{
							Label{Text: "目标容器："},
							ComboBox{AssignTo: &a.containerCombo, Model: []string{"mp4","mkv","mov","webm","ts"}, Editable: true, MinSize: Size{Width: 75, Height: 0}},
							Label{Text: "视频："},
							ComboBox{AssignTo: &a.vcodecCombo, Model: []string{"hevc","h264","av1","copy"}, Editable: true, MinSize: Size{Width: 80, Height: 0}},
							Label{Text: "音频："},
							ComboBox{AssignTo: &a.acodecCombo, Model: []string{"aac","ac3","eac3","opus","flac","copy"}, Editable: true, MinSize: Size{Width: 80, Height: 0}},
							CheckBox{AssignTo: &a.recursiveCB, Text: "包含子目录", Checked: cfg.Recursive},
							CheckBox{AssignTo: &a.skipCB, Text: "跳过已存在输出", Checked: cfg.SkipExisting},
							Label{Text: "同时转码："},
							ComboBox{AssignTo: &a.parallelCombo, Model: parallelNames, CurrentIndex: clampInt(cfg.Parallel-1, 0, len(parallelNames)-1), MinSize: Size{Width: 80, Height: 0}},
						},
					},
					Composite{Layout: HBox{}, Children: []Widget{Label{Text: "提示：按当前目标自动跳过；运行中可暂停，暂停后仅可改编码器/并发，目标需停止后修改。"}, HSpacer{}}},
				},
			},
			TableView{
				AssignTo:                 &a.tv,
				Model:                    &a.model,
				AlternatingRowBG:         true,
				MultiSelection:           true,
				NotSortableByHeaderClick: true,
				OnSelectedIndexesChanged: a.onSelectionChanged,
				StretchFactor:            1,
				Columns: []TableViewColumn{
					{Title: "文件", Width: 400},
					{Title: "时长", Width: 78},
					{Title: "分辨率", Width: 100},
					{Title: "视频", Width: 78},
					{Title: "音频", Width: 110},
					{Title: "大小", Width: 92},
					{Title: "状态", Width: 120},
					{Title: "进度", Width: 64},
					{Title: "速度 / 剩余", Width: 130},
				},
			},
			Composite{
				Layout: VBox{},
				Children: []Widget{
					Label{AssignTo: &a.statusLbl, Text: "就绪"},
					ProgressBar{AssignTo: &a.progress, MinValue: 0, MaxValue: 100, Value: 0},
				},
			},
			Composite{
				Layout: HBox{},
				Children: []Widget{
					PushButton{AssignTo: &a.startBtn, Text: "开始转码", MinSize: Size{Width: 110, Height: 34}, Enabled: false, OnClicked: a.onStart},
					PushButton{AssignTo: &a.pauseBtn, Text: "暂停", MinSize: Size{Width: 90, Height: 34}, Enabled: false, OnClicked: a.onPauseResume},
					PushButton{AssignTo: &a.stopBtn, Text: "停止", MinSize: Size{Width: 90, Height: 34}, Enabled: false, OnClicked: a.onStop},
					Label{AssignTo: &a.selLbl, Text: "未选择 = 转换全部待处理"},
					HSpacer{},
					PushButton{Text: "打开输出目录", OnClicked: a.onOpenOut},
				},
			},
		},
	}
	if a.icon != nil {
		mw.Icon = a.icon
	}
	if err := mw.Create(); err != nil {
		return err
	}

	a.mw.Closing().Attach(a.onClose)
	// 目标/音频设置变化后，重新判定列表中的“已达标”状态，
	// 避免切换音频模式（如改为立体声）后多声道源仍被跳过。
	for _, cb := range []*walk.ComboBox{a.audioCombo, a.containerCombo, a.vcodecCombo, a.acodecCombo, a.resCombo} {
		cb.CurrentIndexChanged().Attach(a.reapplyCompliance)
	}
	return nil
}

func (a *App) ui(f func()) {
	a.mw.Synchronize(f)
}

func (a *App) onSelectionChanged() {
	if a.tv == nil || a.selLbl == nil {
		return
	}
	sel := a.tv.SelectedIndexes()
	convertible := 0
	for _, i := range sel {
		if i >= 0 && i < len(a.model.items) && !a.model.items[i].SkipAlways {
			convertible++
		}
	}
	switch {
	case len(a.model.items) == 0:
		a.selLbl.SetText("")
	case convertible > 0:
		a.selLbl.SetText(fmt.Sprintf("已选 %d 个，只转选中项", convertible))
	case len(sel) > 0:
		a.selLbl.SetText("所选项目均已达标或跳过")
	default:
		a.selLbl.SetText("未选择 = 转换全部待处理")
	}
}

// reapplyCompliance 按当前目标/音频设置重新判定列表中各项的达标与跳过状态。
// 扫描之后用户可能修改了音频（如切到“立体声 2.0”）或目标设置，此时旧的
// “已达标，跳过”标记可能已失效：不再达标的项恢复为“就绪”，否则多声道
// 源（如 5.1 音轨）会被错误跳过而降混不会执行。
// 只重判扫描时标记的“已达标，跳过”项；“已有输出，跳过”、探测失败以及
// 已完成/失败等状态不受影响。
func (a *App) reapplyCompliance() {
	if a.tv == nil || a.running || a.scanBusy || len(a.model.items) == 0 {
		return
	}
	target := a.getTarget()
	audioMode := a.audioCombo.CurrentIndex()
	unskipped := false
	for _, it := range a.model.items {
		if it.Status == "探测失败" {
			continue
		}
		// 同步刷新复制标记，保证转码使用与当前目标一致的 -c:v/-c:a 决策。
		applyCompliance(it, target, audioMode)
		if it.Status == "已达标，跳过" && !it.Compliant {
			switch {
			case isConvertedName(it.Name):
				it.Status = "已有输出，跳过"
			default:
				it.SkipAlways = false
				it.Done = false
				it.Progress = 0
				it.Status = "就绪"
				unskipped = true
			}
			a.model.PublishRowChanged(it.row)
		}
	}
	if unskipped {
		nReady, nSkip := 0, 0
		for _, it := range a.model.items {
			if it.SkipAlways {
				nSkip++
			} else {
				nReady++
			}
		}
		a.statusLbl.SetText(fmt.Sprintf("就绪：待转换 %d 个，已达标/跳过 %d 个", nReady, nSkip))
		a.onSelectionChanged()
	}
}

// pickQueue 计算本次要转换的文件：
// selected 为空时包含全部待处理项；否则只包含选中且未标记跳过的项。
func pickQueue(items []*VideoItem, selected []int) []*VideoItem {
	queue := make([]*VideoItem, 0, len(items))
	if len(selected) > 0 {
		seen := make(map[int]bool, len(selected))
		for _, idx := range selected {
			if idx < 0 || idx >= len(items) || seen[idx] {
				continue
			}
			seen[idx] = true
			if it := items[idx]; !it.SkipAlways {
				queue = append(queue, it)
			}
		}
		return queue
	}
	for _, it := range items {
		if !it.SkipAlways {
			queue = append(queue, it)
		}
	}
	return queue
}

const (
	ffmpegDownloadURL = "https://www.gyan.dev/ffmpeg/builds/"
)

// ensureFFmpeg 在缺少 ffmpeg / ffprobe 时询问用户，允许则从内置压缩包安装，
// 安装完成后重新检测；返回 true 表示可以继续进入主界面。
func (a *App) ensureFFmpeg() bool {
	var missing []string
	if a.ffmpeg == "" {
		missing = append(missing, "ffmpeg.exe")
	}
	if a.ffprobe == "" {
		missing = append(missing, "ffprobe.exe")
	}

	base, baseErr := ffmpegInstallBase()
	baseText := exeDir()
	if baseErr == nil {
		baseText = base
	}

	msg := "未检测到 FFmpeg，程序无法转码。\n\n" +
		"缺少：" + strings.Join(missing, "、") + "\n\n" +
		"程序已内置 FFmpeg 安装包，无需联网下载。\n\n" +
		"是否现在安装？\n" +
		"  · 只解压出 ffmpeg.exe 和 ffprobe.exe\n" +
		"  · 安装到：" + baseText + "\n" +
		"  · 安装完成后自动重新检测并进入主界面\n\n" +
		"点“是”立即安装；点“否”退出程序。"

	r := walk.MsgBox(nil, "缺少 FFmpeg", msg,
		walk.MsgBoxYesNo|walk.MsgBoxIconQuestion)
	if r == walk.DlgCmdYes {
		return a.autoInstallFFmpeg(base, baseErr)
	}
	return false
}

// autoInstallFFmpeg 从内置压缩包解压 FFmpeg，成功后重新检测并更新 a.ffmpeg / a.ffprobe。
func (a *App) autoInstallFFmpeg(base string, baseErr error) bool {
	var installedFF, installedFP string

	err := runProgressDialog("正在安装 FFmpeg", a.icon,
		func(ctx context.Context, progress func(pct int, text string)) error {
			if baseErr != nil {
				return fmt.Errorf("无法创建安装目录：%v", baseErr)
			}
			ff, fp, err := installFFmpeg(ctx, base, progress)
			if err != nil {
				return err
			}
			installedFF, installedFP = ff, fp
			return nil
		})

	if err != nil {
		if isCancelled(err) {
			walk.MsgBox(nil, "已取消",
				"已取消安装 FFmpeg，程序将退出。", walk.MsgBoxIconInformation)
			return false
		}
		msg := "自动安装 FFmpeg 失败：\n\n" + err.Error() +
			"\n\n是否打开下载页面手动安装？\n" + ffmpegDownloadURL
		if walk.MsgBox(nil, "安装失败", msg, walk.MsgBoxYesNo|walk.MsgBoxIconError) == walk.DlgCmdYes {
			_ = openURL(ffmpegDownloadURL)
		}
		return false
	}

	// 重新检测：优先用常规查找结果，找不到时直接用刚解压出来的路径。
	if ff, fp := findTools(); ff != "" && fp != "" {
		a.ffmpeg, a.ffprobe = ff, fp
	} else if fileExists(installedFF) && fileExists(installedFP) {
		a.ffmpeg, a.ffprobe = installedFF, installedFP
	}

	if a.ffmpeg == "" || a.ffprobe == "" {
		walk.MsgBox(nil, "安装后仍无法运行",
			"FFmpeg 已解压，但仍未检测到 ffmpeg.exe / ffprobe.exe。\n\n"+
				"请检查安装目录：\n"+base, walk.MsgBoxIconError)
		return false
	}
	return true
}

func loadAppIcon() *walk.Icon {
	img, err := png.Decode(bytes.NewReader(appIconPNG))
	if err != nil {
		return nil
	}
	ic, err := walk.NewIconFromImage(img)
	if err != nil {
		return nil
	}
	return ic
}

func (a *App) onBrowseSrc() {
	// 注意：不要设置 InitialDirPath。walk 会把它经 SHParseDisplayName 设为
	// BROWSEINFO.PidlRoot，导致对话框目录树被锁定在该目录子树内，无法回到
	// 盘符根目录/此电脑。留空则每次从桌面根（可自由导航到任何盘）开始。
	dlg := walk.FileDialog{
		Title: "选择视频所在目录",
	}
	ok, err := dlg.ShowBrowseFolder(a.mw)
	if err != nil {
		walk.MsgBox(a.mw, "选择目录失败", err.Error(), walk.MsgBoxIconError)
		return
	}
	if !ok {
		return
	}
	a.srcEdit.SetText(dlg.FilePath)
	a.scan()
}

func (a *App) onBrowseOut() {
	// 同 onBrowseSrc：不设置 InitialDirPath，避免对话框被锁定在上次目录，
	// 每次从顶层开始选择。
	dlg := walk.FileDialog{Title: "选择输出目录（留空则使用每个视频旁的 output 子目录）"}
	ok, err := dlg.ShowBrowseFolder(a.mw)
	if err != nil {
		walk.MsgBox(a.mw, "选择目录失败", err.Error(), walk.MsgBoxIconError)
		return
	}
	if ok {
		a.outEdit.SetText(dlg.FilePath)
	}
}

func (a *App) onScan() {
	a.scan()
}

func (a *App) scan() {
	if a.running || a.scanBusy {
		return
	}
	if a.ffprobe == "" {
		walk.MsgBox(a.mw, "未找到 ffprobe", "缺少 ffprobe.exe，无法读取视频信息。", walk.MsgBoxIconWarning)
		return
	}

	dir := strings.TrimSpace(a.srcEdit.Text())
	if dir == "" {
		walk.MsgBox(a.mw, "提示", "请先选择视频所在目录。", walk.MsgBoxIconInformation)
		return
	}
	if !dirExists(dir) {
		walk.MsgBox(a.mw, "目录不存在", dir, walk.MsgBoxIconWarning)
		return
	}

	recursive := a.recursiveCB.Checked()
	audioMode := a.audioCombo.CurrentIndex()
	a.setBusy(true, "正在扫描目录…")

	go func() {
		defer func() {
			if r := recover(); r != nil {
				a.ui(func() {
					a.setBusy(false, "扫描出错")
					walk.MsgBox(a.mw, "扫描出错", fmt.Sprint(r), walk.MsgBoxIconError)
				})
			}
		}()

		paths, err := collectPaths(dir, recursive)
		if err != nil {
			a.ui(func() {
				a.setBusy(false, "扫描失败")
				walk.MsgBox(a.mw, "扫描失败", err.Error(), walk.MsgBoxIconError)
			})
			return
		}

		items := make([]*VideoItem, 0, len(paths))
		for _, p := range paths {
			it := &VideoItem{Path: p, Name: filepath.Base(p), Status: "探测中"}
			if st, e := os.Stat(p); e == nil {
				it.Size = st.Size()
			}
			items = append(items, it)
		}
		for i, it := range items {
			it.row = i
		}

		a.ui(func() {
			a.model.items = items
			a.model.PublishRowsReset()
			a.onSelectionChanged()
			a.statusLbl.SetText(fmt.Sprintf("找到 %d 个视频，正在读取信息…", len(items)))
		})

		var wg sync.WaitGroup
		sem := make(chan struct{}, 4)
		for i := range items {
			i := i
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				info, perr := probeFile(a.ffprobe, items[i].Path, a.getTarget(), audioMode)
				<-sem

				a.ui(func() {
					it := items[i]
					if perr != nil {
						if isConvertedName(it.Name) {
							it.SkipAlways = true
							it.Done = true
							it.Progress = 100
							it.Status = "已有输出，跳过"
						} else {
							it.Status = "探测失败"
						}
					} else {
						it.Duration = info.Duration
						if it.Size == 0 {
							it.Size = info.Size
						}
						it.Width, it.Height = info.Width, info.Height
						it.VCodec, it.ACodec = info.VCodec, info.ACodec
						it.Channels, it.HasAudio = info.Channels, info.HasAudio
						it.SubTextIdx, it.SubBitmap = info.SubTextIdx, info.SubBitmap
						it.HDR = info.HDR
						it.ResOK, it.CopyVideo, it.CopyAudio = info.ResOK, info.CopyVideo, info.CopyAudio
						it.Compliant = info.Compliant

						switch {
						case info.Compliant:
							it.SkipAlways = true
							it.Done = true
							it.Progress = 100
							it.Status = "已达标，跳过"
						case isConvertedName(it.Name):
							it.SkipAlways = true
							it.Done = true
							it.Progress = 100
							it.Status = "已有输出，跳过"
						default:
							it.Status = "就绪"
						}
					}
					a.model.PublishRowChanged(i)
				})
			}()
		}
		wg.Wait()

		a.ui(func() {
			nReady, nSkip := 0, 0
			for _, it := range items {
				if it.SkipAlways {
					nSkip++
				} else {
					nReady++
				}
			}
			a.setBusy(false, fmt.Sprintf("就绪：待转换 %d 个，已达标/跳过 %d 个", nReady, nSkip))
			a.onSelectionChanged()
		})
	}()
}

func (a *App) onStart() {
	if a.running || a.scanBusy {
		return
	}
	if len(a.model.items) == 0 {
		walk.MsgBox(a.mw, "提示", "列表为空，请先选择目录并扫描。", walk.MsgBoxIconInformation)
		return
	}
	if a.ffmpeg == "" || a.ffprobe == "" {
		walk.MsgBox(a.mw, "未找到 FFmpeg", "缺少 ffmpeg.exe / ffprobe.exe。", walk.MsgBoxIconWarning)
		return
	}

	dir := strings.TrimSpace(a.srcEdit.Text())
	if !dirExists(dir) {
		walk.MsgBox(a.mw, "目录不存在", dir, walk.MsgBoxIconWarning)
		return
	}

	q, err := strconv.Atoi(strings.TrimSpace(a.qualityEdit.Text()))
	if err != nil || q < 1 || q > 51 {
		walk.MsgBox(a.mw, "参数错误", "质量值必须是 1～51 的整数（常用 20～26）。", walk.MsgBoxIconWarning)
		return
	}

	outDir := strings.TrimSpace(a.outEdit.Text())
	if outDir != "" {
		if err := os.MkdirAll(outDir, 0755); err != nil {
			walk.MsgBox(a.mw, "无法创建输出目录", err.Error(), walk.MsgBoxIconError)
			return
		}
	}

	// 组队列前按当前设置重判达标状态（扫描后用户可能改过音频/目标设置）。
	a.reapplyCompliance()

	// 有选中行时只转换选中项（支持 Ctrl / Shift 多选），否则转换全部待处理项。
	selected := a.tv.SelectedIndexes()
	queue := pickQueue(a.model.items, selected)
	if len(queue) == 0 {
		if len(selected) > 0 {
			walk.MsgBox(a.mw, "没有可转换的文件",
				"选中的文件都已达标或属于已有输出。\n\n不选中任何行时，会转换全部待处理文件。",
				walk.MsgBoxIconInformation)
		} else {
			walk.MsgBox(a.mw, "没有可转换的文件",
				"列表里的视频都已达标或属于已有输出。",
				walk.MsgBoxIconInformation)
		}
		return
	}

	target := a.getTarget()
	o := ConvertOptions{
		Target:       target,
		Encoder:      a.encCombo.CurrentIndex(),
		Quality:      q,
		Speed:        a.speedCombo.CurrentIndex(),
		Audio:        a.audioCombo.CurrentIndex(),
		ResMode:      a.resCombo.CurrentIndex(),
		SkipExisting: a.skipCB.Checked(),
		OutDir:       outDir,
		Parallel:     a.parallelCombo.CurrentIndex() + 1,
	}

	a.saveCfg()

	for _, it := range queue {
		it.Status = "等待"
		it.Progress = 0
		it.Speed = ""
		it.ETA = ""
		it.Done = false
		it.Failed = false
	}
	a.model.PublishRowsReset()
	a.onSelectionChanged()

	a.failures = nil
	a.progress.SetValue(0)
	a.mu.Lock(); a.paused = false; a.pauseCh = make(chan struct{}); close(a.pauseCh); a.mu.Unlock()
	a.pauseBtn.SetText("暂停")
	a.setRunning(true)
	a.statusLbl.SetText("准备转码…")

	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	go a.convertAll(ctx, queue, o)
}

func (a *App) convertAll(ctx context.Context, queue []*VideoItem, o ConvertOptions) {
	defer func() {
		if r := recover(); r != nil {
			a.ui(func() {
				a.setRunning(false)
				a.statusLbl.SetText("转码出错")
				walk.MsgBox(a.mw, "转码出错", fmt.Sprint(r), walk.MsgBoxIconError)
			})
		}
	}()

	total := len(queue)
	if total == 0 {
		a.ui(func() { a.finish(false, queue) })
		return
	}

	workers := o.Parallel
	if workers < 1 {
		workers = 1
	}
	if workers > total {
		workers = total
	}
	if workers > len(parallelNames) {
		workers = len(parallelNames)
	}

	var mu sync.Mutex
	pcts := make(map[*VideoItem]int, total)
	completed := 0
	updateProgress := func() {
		mu.Lock()
		sum := completed * 100
		for _, p := range pcts {
			sum += p
		}
		mu.Unlock()
		v := 0
		if total > 0 {
			v = sum / total
		}
		a.ui(func() { a.progress.SetValue(clampInt(v, 0, 100)) })
	}

	markCancelled := func(it *VideoItem) {
		a.ui(func() {
			it.Status = "已取消"
			it.Speed = ""
			it.ETA = ""
			a.model.PublishRowChanged(it.row)
		})
	}

	// 带缓冲，避免某个 worker 异常退出时生产者永久阻塞。
	jobs := make(chan *VideoItem, total)
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range jobs {
				it := it
				if ctx.Err() != nil { markCancelled(it); continue }
				if err := a.waitIfPaused(ctx); err != nil { markCancelled(it); continue }
				local := o
				local.Encoder = a.encCombo.CurrentIndex()

				a.ui(func() {
					it.Status = "转码中"
					it.Progress = 0
					it.Speed = ""
					it.ETA = ""
					it.Failed = false
					a.model.PublishRowChanged(it.row)
					if workers > 1 {
						a.statusLbl.SetText(fmt.Sprintf("正在并行转码（%d 路）：%s", workers, it.Name))
					} else {
						a.statusLbl.SetText("正在转码：" + it.Name)
					}
				})

				err := a.convertOne(ctx, it, local, func(pct int, speed, eta string) {
					a.ui(func() {
						it.Progress = pct
						it.Speed = speed
						it.ETA = eta
						a.model.PublishRowChanged(it.row)
					})
					mu.Lock()
					pcts[it] = pct
					mu.Unlock()
					updateProgress()
				})

				if ctx.Err() != nil {
					markCancelled(it)
					continue
				}

				if err != nil {
					errMsg := err.Error()
					a.ui(func() {
						it.Failed = true
						it.Status = "失败"
						it.Speed = ""
						it.ETA = ""
						a.model.PublishRowChanged(it.row)
						a.failures = append(a.failures, it.Name+"："+errMsg)
					})
				} else {
					a.ui(func() {
						it.Speed = ""
						it.ETA = ""
						if !it.Done {
							it.Done = true
							it.Progress = 100
							it.Status = "完成"
						}
						a.model.PublishRowChanged(it.row)
					})
				}

				mu.Lock()
				completed++
				pcts[it] = 100
				mu.Unlock()
				updateProgress()
			}
		}()
	}

	for _, it := range queue {
		jobs <- it
	}
	close(jobs)
	wg.Wait()

	a.ui(func() { a.finish(ctx.Err() != nil, queue) })
}

func (a *App) finish(cancelled bool, items []*VideoItem) {
	a.setRunning(false)
	a.cancel = nil

	var done, skipped, failed, cancelledCount int
	for _, it := range items {
		switch {
		case it.Failed:
			failed++
		case it.Status == "完成":
			done++
		case it.Status == "已取消":
			cancelledCount++
		case it.Done:
			skipped++
		}
	}

	msg := fmt.Sprintf("完成 %d 个，跳过 %d 个，失败 %d 个。", done, skipped, failed)
	if cancelled {
		if left := len(items) - done - skipped - failed - cancelledCount; left > 0 {
			cancelledCount += left
		}
		msg = fmt.Sprintf("任务已取消（未完成 %d 个）。\n%s", cancelledCount, msg)
	}
	if failed > 0 && len(a.failures) > 0 {
		show := a.failures
		if len(show) > 5 {
			show = show[:5]
		}
		msg += "\n\n失败详情：\n" + strings.Join(show, "\n")
		if len(a.failures) > 5 {
			msg += fmt.Sprintf("\n… 其余 %d 个", len(a.failures)-5)
		}
	}

	a.statusLbl.SetText(strings.ReplaceAll(msg, "\n", "  "))
	if !cancelled {
		a.progress.SetValue(100)
	}
	walk.MsgBox(a.mw, "转码结束", msg, walk.MsgBoxIconInformation)
}


func (a *App) getTarget() TargetConfig {
	resIdx := a.resCombo.CurrentIndex()
	maxH, force := 1080, false
	switch resIdx { case 0: maxH, force = 1080, false; case 1: maxH, force = 1080, true; case 2: maxH, force = 0, false }
	return normalizeTarget(TargetConfig{Container: strings.TrimSpace(a.containerCombo.Text()), VideoCodec: strings.TrimSpace(a.vcodecCombo.Text()), AudioCodec: strings.TrimSpace(a.acodecCombo.Text()), MaxHeight: maxH, ForceScale: force})
}
func (a *App) waitIfPaused(ctx context.Context) error {
	for { a.mu.Lock(); paused := a.paused; ch := a.pauseCh; a.mu.Unlock(); if !paused { return nil }; select { case <-ctx.Done(): return ctx.Err(); case <-ch: } }
}
func (a *App) onPauseResume() {
	a.mu.Lock()
	if !a.running { a.mu.Unlock(); return }
	if a.paused { a.paused = false; close(a.pauseCh); a.mu.Unlock(); a.pauseBtn.SetText("暂停"); a.statusLbl.SetText("继续中…"); a.applyRuntimeLocks(true,false); return }
	a.paused = true; a.pauseCh = make(chan struct{}); a.mu.Unlock(); a.pauseBtn.SetText("继续"); a.statusLbl.SetText("已暂停（可修改编码器/并发；目标需停止后修改）"); a.applyRuntimeLocks(true,true)
}
func (a *App) applyRuntimeLocks(running bool, paused bool) {
	allowEnc := running && paused
	allowParallel := running && paused
	a.scanBtn.SetEnabled(!running)
	a.startBtn.SetEnabled(!running)
	a.stopBtn.SetEnabled(running)
	a.pauseBtn.SetEnabled(running)
	a.srcBrowseBtn.SetEnabled(!running)
	a.outBrowseBtn.SetEnabled(!running)
	a.srcEdit.SetEnabled(!running)
	a.outEdit.SetEnabled(!running)
	a.encCombo.SetEnabled(!running || allowEnc)
	a.qualityEdit.SetEnabled(!running)
	a.speedCombo.SetEnabled(!running)
	a.audioCombo.SetEnabled(!running)
	a.resCombo.SetEnabled(!running)
	a.containerCombo.SetEnabled(!running)
	a.vcodecCombo.SetEnabled(!running)
	a.acodecCombo.SetEnabled(!running)
	a.parallelCombo.SetEnabled(!running || allowParallel)
	a.recursiveCB.SetEnabled(!running)
	a.skipCB.SetEnabled(!running)
}
func (a *App) onStop() {
	a.mu.Lock(); if a.paused { a.paused=false; close(a.pauseCh) }; a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
	}
	a.statusLbl.SetText("正在停止…")
	a.stopBtn.SetEnabled(false)
}

func (a *App) onOpenOut() {
	dir := strings.TrimSpace(a.outEdit.Text())
	if dir == "" {
		src := strings.TrimSpace(a.srcEdit.Text())
		if def := filepath.Join(src, "output"); src != "" && dirExists(def) {
			dir = def
		} else {
			dir = src
		}
	}
	if !dirExists(dir) {
		walk.MsgBox(a.mw, "目录不存在", dir, walk.MsgBoxIconWarning)
		return
	}
	_ = exec.Command("explorer.exe", dir).Start()
}

func (a *App) onClose(canceled *bool, reason walk.CloseReason) {
	a.saveCfg()
	if a.running {
		r := walk.MsgBox(a.mw, "退出",
			"正在转码，确定要退出吗？当前文件会被中断。",
			walk.MsgBoxYesNo|walk.MsgBoxIconQuestion)
		if r != walk.DlgCmdYes {
			*canceled = true
			return
		}
		if a.cancel != nil {
			a.cancel()
		}
	}
}

func (a *App) saveCfg() {
	saveConfig(&Config{
		LastDir:      a.srcEdit.Text(),
		OutDir:       strings.TrimSpace(a.outEdit.Text()),
		Encoder:      a.encCombo.CurrentIndex(),
		Quality:      a.qualityEdit.Text(),
		Speed:        a.speedCombo.CurrentIndex(),
		Audio:        a.audioCombo.CurrentIndex(),
		Res:          a.resCombo.CurrentIndex(),
		Recursive:    a.recursiveCB.Checked(),
		SkipExisting: a.skipCB.Checked(),
		Parallel:     a.parallelCombo.CurrentIndex() + 1,
		Target:       a.getTarget(),
	})
}

func (a *App) setBusy(busy bool, status string) {
	a.scanBusy = busy
	a.applyRuntimeLocks(busy || a.running, a.paused)
	if !busy && !a.running { a.startBtn.SetEnabled(len(a.model.items) > 0) }
	if status != "" { a.statusLbl.SetText(status) }
}

func (a *App) setRunning(r bool) {
	a.mu.Lock(); a.running = r; if !r { a.paused = false }; paused := a.paused; a.mu.Unlock()
	a.applyRuntimeLocks(r, paused)
	if !r { a.startBtn.SetEnabled(len(a.model.items) > 0 && !a.scanBusy); a.pauseBtn.SetText("暂停") }
}

func exeDir() string {
	if p, err := os.Executable(); err == nil {
		return filepath.Dir(p)
	}
	return "."
}
