#!/bin/bash
# 构建 TCStamper.app（无需 Xcode 工程）
set -e
cd "$(dirname "$0")"
APP="build/TCStamper.app"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
if [ ! -f Assets/AppIcon.icns ]; then python3 make_icon.py; fi
cp Assets/AppIcon.icns "$APP/Contents/Resources/AppIcon.icns"
swiftc -O -swift-version 5 -parse-as-library Sources/*.swift -o "$APP/Contents/MacOS/TCStamper"
cat > "$APP/Contents/Info.plist" <<'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>TCStamper</string>
<key>CFBundleDisplayName</key><string>时码嵌入器</string>
<key>CFBundleIdentifier</key><string>local.tcstamper</string>
<key>CFBundleExecutable</key><string>TCStamper</string>
<key>CFBundleIconFile</key><string>AppIcon</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>1.0</string>
<key>CFBundleVersion</key><string>1</string>
<key>LSMinimumSystemVersion</key><string>13.0</string>
<key>NSHighResolutionCapable</key><true/>
<key>CFBundleDocumentTypes</key><array><dict>
  <key>CFBundleTypeName</key><string>Video</string>
  <key>CFBundleTypeRole</key><string>Viewer</string>
  <key>LSHandlerRank</key><string>Alternate</string>
  <key>LSItemContentTypes</key><array>
    <string>public.mpeg-4</string><string>com.apple.quicktime-movie</string><string>public.folder</string>
  </array>
</dict></array>
</dict></plist>
EOF
# 如果本机有 ffmpeg/ffprobe 且是静态版，可放进 Resources 以便脱离 Homebrew；默认使用系统路径
codesign --force --deep -s - "$APP" 2>/dev/null || true
echo "Built: $PWD/$APP"
