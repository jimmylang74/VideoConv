# VideoConv

Windows 批量视频转码工具：把选定目录里的视频统一转成 **1080p / H.265 (HEVC) / AAC / MP4**。

界面用 Go + [lxn/walk](https://github.com/lxn/walk) 写的原生 Win32 控件，转码引擎调用 `ffmpeg.exe`。

## 功能

- 选择目录，自动扫描 `mp4 / mkv / avi / mov / wmv / flv / ts / m2ts / webm / rmvb ...`
- 表格显示时长、分辨率、视频/音频编码、大小、状态、进度、速度/剩余时间
- **多选转换**：在列表里选中一个或多个文件，点“开始转码”只转选中的；不选则转换全部待处理文件
- **同时转码多个文件**：可选 1～4 路并行（硬件编码器建议开 2～4 路）
- **输出到独立目录**：默认输出到每个视频所在目录的 `output` 子目录，也可指定统一输出目录
- **已达标自动跳过**：MP4 容器 + HEVC 视频 + 1080p 档 + AAC 音频，不重复转码
- **能复制就不重编码**：视频已是 HEVC 1080p → `-c:v copy`；音频已是 AAC → `-c:a copy`
  - 例如 HEVC/AAC 的 MKV 会秒级重封装成 MP4
- 文本字幕自动转 `mov_text` 放进 MP4；PGS 等图形字幕无法进 MP4，会被丢弃
- CPU（libx265）与硬件编码（NVENC / QSV / AMF），硬编失败自动回退 CPU
- HDR（HDR10 / HLG）自动 tonemap 到 SDR，避免转出来发灰
- 先写 `.tmp.mp4`，成功后再改名，中断不会留下坏文件
- 记忆上次目录和设置
- exe 和窗口都带应用图标

## 下载

已编译的 Windows x64 版本在 [Releases](https://github.com/jimmylang74/VideoConv/releases/latest)：

- `VideoConv.exe` — 自包含单文件程序，已内置 FFmpeg
- `VideoConv.exe.sha256` — SHA-256 校验值

## 运行

需要 Windows 10/11 x64。**FFmpeg 已经打包进程序，不需要另外下载或安装。**

第一次启动时如果系统里没有检测到 `ffmpeg.exe` / `ffprobe.exe`，程序会询问是否安装：

- 点“是” → 直接从 exe 内置的压缩包里解压出 `ffmpeg.exe` 和 `ffprobe.exe`，**全程不需要联网**
- 解压位置（优先选第一个可写的）：
  1. `VideoConv.exe` 所在目录下的 `ffmpeg\bin\`
  2. `%LOCALAPPDATA%\VideoConv\ffmpeg\bin\`（程序目录不可写时，例如装在 `Program Files`）
- 安装完成后自动重新检测，直接进入主界面
- 点“否” → 退出程序

因为内置了完整的 FFmpeg 压缩包，`VideoConv.exe` 体积约 120 MB，这是正常的。

如果系统里已经有 FFmpeg，程序会直接使用，不会重复解压。查找顺序：

1. 程序目录下的 `ffmpeg.exe`
2. 程序目录下的 `bin\ffmpeg.exe`
3. 程序目录下的 `ffmpeg\bin\ffmpeg.exe`（自动安装位置）
4. `%LOCALAPPDATA%\VideoConv\ffmpeg\bin\ffmpeg.exe`（自动安装位置）
5. `D:\ffmpeg-bin-win32\ffmpeg.exe`
6. `C:\ffmpeg\bin\ffmpeg.exe`
7. 系统 `PATH`

## 使用

1. 双击 `VideoConv.exe`
2. 点“浏览…”选择视频目录（会自动扫描）
3. 按需调整编码器、质量、速度、音频、分辨率、同时转码路数
4. 只想转其中几个文件时，在列表里按住 Ctrl（或 Shift）多选
5. 点“开始转码”（有选中项时只转选中项，否则转全部待处理项）

输出文件名为 `原文件名_hevc1080p.mp4`：

- **默认**输出到每个视频所在目录的 `output` 子目录，例如
  `D:\剧集\第01集.mkv` → `D:\剧集\output\第01集_hevc1080p.mp4`
- 在“输出目录”里选择一个目录后，所有文件都会输出到该目录
- 点“恢复默认”清空自定义目录，回到每个视频旁的 `output`

递归扫描时会自动忽略 `output` 目录，避免把上一次的转换结果再转一遍。

## 转换规则

### 已达标跳过

同时满足以下条件时直接跳过，不产生新文件：

- 扩展名 `.mp4` 或 `.m4v`
- 视频编码为 HEVC
- 分辨率不超过 1920×1080，且宽度或高度达到 1920 / 1080
- 第一个音轨为 AAC

### 输出文件已存在

- 已存在且内容达标 → 跳过
- 勾选“跳过已存在的输出文件” → 跳过
- 否则覆盖

### 编码选择

| 设置 | 说明 |
|---|---|
| CPU · libx265 | 体积最小，速度最慢；CRF 22 左右 |
| NVIDIA · hevc_nvenc | 快，需要 N 卡；CQ 24 左右 |
| Intel · hevc_qsv | 快，需要 Intel 核显 |
| AMD · hevc_amf | 快，需要 A 卡 |

速度：快 / 平衡 / 慢，分别对应各编码器的 preset。

分辨率：

- `1080p（小于 1080p 不放大）`：只把超过 1080p 的降下来，720p 保持 720p
- `1080p（强制放大）`：统一缩放到 1920×1080 档，小分辨率会放大
- `保持原分辨率`：只换编码和容器

音频：

- `保留原声道`：5.1 输出 AAC 5.1（384k），其余 192k
- `立体声 2.0`：统一 AAC 192k 双声道

### 并行转码

`同时转码` 可选 1～4 个文件：

- `1（逐个）`：最稳，适合 CPU 编码
- `2～4`：适合 NVENC / QSV / AMF 等硬件编码；CPU libx265 开多路会互相抢核心，
  总耗时不一定缩短，还更吃内存

并行时整体进度条按所有文件的完成度合计计算，“停止”会同时结束所有正在运行的 ffmpeg。

## 构建

已验证环境：Go 1.18.1（Linux/WSL 交叉编译），产物为 Windows x64 单文件 exe。

构建前需要 `bundle/ffmpeg-essentials.zip` 存在（gyan.dev 官方 `release essentials` 包）。
它会被 `//go:embed` 打进 exe，所以最终文件约 120 MB。更新 FFmpeg 版本时重新下载覆盖即可：

```bash
curl -L -o bundle/ffmpeg-essentials.zip \
  https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip
```

> 仓库不提交 `bundle/ffmpeg-essentials.zip`（约 114 MiB）和编译产物 `VideoConv.exe`，
> 因为都超过 GitHub 的单文件 100 MiB 限制。克隆后按上面的命令下载压缩包即可构建。

Windows 上：

```bat
build.bat
```

或者：

```bat
go build -trimpath -ldflags "-s -w -H=windowsgui" -o VideoConv.exe .
```

Linux / WSL 交叉编译：

```bash
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H=windowsgui" -o VideoConv.exe .
```

`-H=windowsgui` 让程序不弹控制台窗口；调用 ffmpeg 时也用了 `CREATE_NO_WINDOW`。

### Manifest 与图标

`rsrc_windows_amd64.syso` 已包含 `app.manifest`（Common Controls v6、PerMonitorV2 DPI、长路径支持）
和应用图标 `app.ico`，构建时会自动链接。修改 `app.manifest` 或 `app.ico` 后重新生成：

```bash
rsrc -manifest app.manifest -ico app.ico -arch amd64 -o rsrc_windows_amd64.syso
```

图标包含 16～256 像素多个尺寸，exe 图标和窗口标题栏图标都会使用它。
`app.ico` / `app.png` 由 `tools/make_icon.py` 生成（需要 Pillow 和 numpy），也可以直接换成你自己的图标后重新执行上面的 `rsrc` 命令。

### 依赖版本

`golang.org/x/sys` 固定在 `v0.5.0`。新版 `x/sys` 要求 Go 1.26，和 Go 1.18 不兼容；
如果升级 Go 工具链，可以再执行 `go get -u`。

## 代码结构

| 文件 | 作用 |
|---|---|
| `main.go` | 窗口、控件、事件、扫描与批处理流程 |
| `probe.go` | ffprobe 探测、目录扫描、达标判断、ffmpeg 查找 |
| `convert.go` | ffmpeg 参数拼装、执行、进度解析、失败回退 |
| `install.go` | 从内置压缩包安装 FFmpeg、进度对话框 |
| `model.go` | 表格数据模型与格式化 |
| `config.go` | 配置读写（`%APPDATA%\VideoConv\config.json`） |
| `probe_test.go` / `queue_test.go` / `install_test.go` | 输出路径、扫描过滤、选中队列、解压安装的单元测试 |
| `bundle/ffmpeg-essentials.zip` | 内置的官方 FFmpeg 压缩包（约 120 MB） |
| `app.manifest` | Windows 清单（DPI、长路径、控件主题） |
| `app.ico` / `app.png` | 应用图标 / 窗口图标源图 |
| `tools/make_icon.py` | 生成图标的脚本 |

## 已知限制

- 只处理第一个音轨（多音轨文件的其他音轨会丢弃）
- PGS / DVD 等图形字幕无法放进 MP4，会被丢弃；需要保留只能改成烧录
- 没有“暂停”，只有“停止”（Windows 下无法优雅暂停 ffmpeg）
- 文件名本身以 `_hevc1080p` 结尾的源文件会被当作输出文件跳过，避免生成双重后缀
- 硬编码失败会自动用 CPU 重试一次

## 测试记录

用 4 个片段做过端到端验证：

- 1080p H.264 + EAC3 5.1 + SRT 字幕的 MKV → HEVC 1920×1080 + AAC 5.1 + mov_text
- 4K H.264 → 降到 1920×1080 HEVC
- HEVC + AAC 的 MKV → 无损重封装为 MP4
- 已达标 MP4 → 跳过

结果：完成 3 个，跳过 1 个，失败 0 个，无残留临时文件。

界面自动化测试：

- 只选中第 1 个文件 → 仅转换该文件，输出到 `testdata\output\`，其余文件未动
- 同时转码设为 3 路、转换全部 → 观察到 3 个 ffmpeg 同时运行，完成 3 个、失败 0 个
- 单元测试覆盖：默认/自定义输出路径、递归扫描跳过 `output`、多选队列计算、内置 FFmpeg 解压
- 缺少 FFmpeg 的模拟环境 → 弹出“是否安装内置 FFmpeg”，点“是”后解压到程序目录并自动进入主界面
