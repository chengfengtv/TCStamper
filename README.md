# TCStamper（时码嵌入器）

无损读取视频音频轨中的 **LTC 时间码**（如大疆 DJI Mic 3 等设备录制到音频声道的时码信号），并通过 `ffmpeg` 重新封装（Remux），直接将标准 `tmcd` 时码轨写入 `.MOV` 视频文件——**不转码、无画质损失、秒级完成**。

支持 **macOS（SwiftUI 原生）** 和 **Windows 64 位（Go + Win32 原生）**。

## 功能特点
- **拖拽即用**：支持拖入单个/多个 `.mp4` / `.mov` / `.m4v` 文件或整个文件夹，也支持直接拖到 App 图标上。
- **自动识别 LTC**：自动检测左/右声道中的 LTC 时码信号，并按视频帧率换算首帧时码。
- **不转码、极速输出**：视频和音频流原样复制（`-c copy`），66 MB 素材不到 1 秒完成。
- **不与原片混杂**：默认在原视频同级新建 `带时码/` 文件夹存放输出，保留原文件修改时间。
- **可选去掉 LTC 声道**：取消勾选「保留 LTC 声道」后，自动剔除带时码声道并将另一声道复制为立体声（仅音频重编码为 AAC 256k，视频仍不转码）。
- **可选替换原文件**：生成同名 `.MOV`，原文件安全移入废纸篓 / 回收站。
- **实时进度条与随时取消**：显示单项与总进度，取消后自动清理临时文件。
- **记住设置**：自动保存勾选状态。

## 下载与依赖
可在右侧 **Releases** 下载已编译的 `TCStamper-macOS.zip` 或 `TCStamper-win64.zip`。

本工具依赖 `ffmpeg` / `ffprobe`：
- **macOS**：`brew install ffmpeg`
- **Windows**：将 `ffmpeg.exe` 与 `ffprobe.exe` 放到 `TCStamper.exe` 同级目录，或运行 `winget install Gyan.FFmpeg`

## 从源码构建

### macOS
```bash
./build.sh
# 产物：build/TCStamper.app
```

### Windows（可在 macOS 上交叉编译）
需要 Go 1.22+ 和 `x86_64-w64-mingw32-windres`：
```bash
cd win && ./build_win.sh
# 产物：build/TCStamper-win64/TCStamper.exe
```
