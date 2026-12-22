#!/bin/bash
set -e
cd "$(dirname "$0")"

if [ ! -f ../Assets/AppIcon.ico ]; then
  python3 ../make_icon.py
fi

# 1. Compile Windows icon + visual-style/DPI manifest into .syso
x86_64-w64-mingw32-windres -i resource.rc -o rsrc_windows_amd64.syso -O coff

# 2. Build Windows 64-bit GUI executable (zero external runtime dependencies)
OUT_DIR="../build/TCStamper-win64"
rm -rf "$OUT_DIR"
mkdir -p "$OUT_DIR"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags "-H=windowsgui -s -w" -o "$OUT_DIR/TCStamper.exe" .

cat > "$OUT_DIR/使用说明.txt" <<'EOF'
时码嵌入器 (TCStamper) Windows 64位版

【首次使用准备】
本工具依赖 ffmpeg.exe 和 ffprobe.exe（不转码、无损封装）：
方法 1（推荐）：将 ffmpeg.exe 和 ffprobe.exe 直接复制到本文件夹（与 TCStamper.exe 同级）。
方法 2：在 PowerShell / CMD 中运行：
    winget install Gyan.FFmpeg
安装完成后重启本程序即可。

【使用方法】
1. 双击 TCStamper.exe，将 MP4 / MOV 文件或整个文件夹拖进窗口（也可点击「添加文件」或直接拖到 exe 图标上）。
2. 自动识别音频里的 LTC 时码并显示在列表中。
3. 点击「转换」，默认输出到原视频同级的「带时码」文件夹内（不改动原文件）。
4. 双击列表里已完成的条目，可在资源管理器中直接定位输出文件。

【选项说明】（自动记住上次设置）
- 拖入即转换：拖入后自动识别并立即转换。
- 替换原文件：不建子文件夹，直接生成同名 .MOV，原文件移入回收站。
- 保留 LTC 声道：默认勾选（全程无损不转码）；取消勾选会去掉带时码的声道，保留另一声道并复制为立体声（仅音频重编码为 AAC 256k，视频仍不转码）。
EOF

echo "Built Windows app: $OUT_DIR/TCStamper.exe"
ls -lh "$OUT_DIR/TCStamper.exe"
