# VideoConv

视频批量转码工具（Windows GUI + Ubuntu CLI）：按可配置目标批量转换视频，默认目标为 **1080p / H.265 (HEVC) / AAC / MP4**。

- Windows：原生 Win32 GUI（Go + [lxn/walk](https://github.com/lxn/walk)），调用 `ffmpeg` / `ffprobe`
- Ubuntu/Linux：命令行版本（同一套核心转码逻辑），适合脚本/服务器批量处理

## 功能

- 可配置转码目标（容器 / 视频编码 / 音频编码 / 分辨率上限）
  - 默认：`mp4 / hevc / aac / 1080p`
  - 低于目标分辨率默认不放大（可选强制放大）
  - 已经符合当前目标的文件会自动跳过
- 从 ffmpeg 能力中选择/校验目标（容器/编码器以 ffmpeg 实际支持为准）
- 批量处理支持暂停/继续（Windows GUI + Ubuntu CLI）
  - 运行中可暂停，暂停后可调整：编码器、并发数
  - 目标参数需停止后再修改（避免批次中途语义混乱）
- `hevc_amf` 编码时自动检测 ffmpeg 是否支持 `-smart_access_video`，支持才添加 `-smart_access_video 1`
- 多选转换（Windows）：选中项优先，否则转换全部待处理项
- 并行转码（1~4 路 GUI / 1~8 路 CLI）
- 输出目录可自定义；默认输出到源视频旁的 `output` 子目录
- 能复制就不重编码（视频/音频已符合目标时 copy）
- 文本字幕尝试转为可容器化字幕（MP4 使用 `mov_text`）；不兼容字幕会跳过
- 硬件编码失败自动回退 CPU 编码
- HDR（HDR10 / HLG）转 SDR（tonemap），避免发灰
- 先写临时文件，成功后改名，避免中断留下坏文件

## 目录结构

```text
src/
  config/          # 配置/目标参数
  core/            # 探测、能力检测、转码参数、批处理控制
  os/
    windows/       # Windows GUI
    ubuntu/        # Ubuntu/Linux CLI
dist/              # 构建产物
```

## Windows 版（GUI）

### 下载

已编译的 Windows x64 版本见 [Releases](https://github.com/jimmylang74/VideoConv/releases/latest)：

- `VideoConv.exe` — Windows GUI 单文件程序（内置 FFmpeg 包）
- `videoconv-linux-amd64` — Ubuntu/Linux CLI（不内置 ffmpeg）

> 如果 Release 资产未更新，可按下方“构建”章节自行生成。

### 运行

- 需要 Windows 10/11 x64
- 程序会自动查找 `ffmpeg.exe` / `ffprobe.exe`（PATH / 常见目录 / 程序目录）
- 若系统未安装 FFmpeg，程序可从内置压缩包解压安装（无需联网）

### 使用

1. 启动 `dist/VideoConv.exe`（或 Release 下载的 `VideoConv.exe`）
2. 选择源目录并扫描
3. 设置目标（容器/视频编码/音频编码/分辨率）和编码器/质量/并发
4. 点击“开始转码”
5. 需要调整并发/编码器时可先“暂停”，修改后“继续”；要修改目标请先“停止”

## Ubuntu / Linux 版（CLI）

### 依赖

Ubuntu 上**不会自动安装 ffmpeg**。未检测到 `ffmpeg/ffprobe` 时程序会报错并给出安装命令，例如：

```bash
sudo apt update && sudo apt install -y ffmpeg
```

### 构建

```bash
./build_linux.sh
```

产物：`dist/videoconv-linux-amd64`

### 常用命令

```bash
# 查看帮助（包含参数默认值和检测到的编码器/容器）
./dist/videoconv-linux-amd64 --help

# 默认：当前目录，1080p/mp4/aac/H.265，并发1，自动选择最佳GPU编码器
./dist/videoconv-linux-amd64

# 指定目录/目标/并发
./dist/videoconv-linux-amd64 \
  --dir /path/to/videos \
  --container mp4 \
  --video-codec hevc \
  --audio-codec aac \
  --max-height 1080 \
  --parallel 2

# 仅扫描并查看计划（不实际转码）
./dist/videoconv-linux-amd64 --dir /path/to/videos --dry-run
```

### CLI 交互控制（批处理运行中）

- `p`：暂停（当前文件完成后暂停后续调度）
- `r`：继续
- `+` / `-`：增减并发
- `e <encoder>`：暂停时切换编码器（继续后生效）
- `q`：停止

> 目标参数（容器/编码/分辨率）请通过启动参数设置；批处理中如需更换目标，请停止后重新启动命令。

## 构建（Windows GUI）

Windows 上：

```bat
build_windows.bat
```

或 Linux/WSL 交叉编译：

```bash
mkdir -p dist
(cd src && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H=windowsgui" -o ../dist/VideoConv.exe ./os/windows)
```

### Windows 内置 FFmpeg 包

`src/os/windows/bundle/ffmpeg-essentials.zip` 会被 `//go:embed` 打进 Windows GUI 程序，因此 `VideoConv.exe` 体积较大（正常）。

仓库不提交该 zip（体积大）。如需自行构建 Windows GUI，请先下载：

```bash
mkdir -p src/os/windows/bundle
curl -L -o src/os/windows/bundle/ffmpeg-essentials.zip \
  https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip
```

## 测试 / 验证（开发）

```bash
cd src
go test ./config ./core
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H=windowsgui" -o ../dist/VideoConv.exe ./os/windows
go build -trimpath -ldflags "-s -w" -o ../dist/videoconv-linux-amd64 ./os/ubuntu
```

## 已知限制

- Windows GUI / CLI 的部分场景仍依赖 ffmpeg 对具体编码器/容器的支持情况（以 `--help` / 实际探测为准）
- 仅处理首个音轨（多音轨文件可能丢失其他音轨）
- 图形字幕（PGS/DVD）通常无法直接封装进 MP4
- 转码中“停止”会中断当前 ffmpeg 进程（已完成文件和临时文件清理逻辑保留）
