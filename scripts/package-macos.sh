#!/bin/bash
# Build from the committed embedded UI. The installer only reads existing paths before copying files.
# scripts/package-macos.sh [output-directory]
# scripts/package-macos.sh output-directory --sign 'Developer ID Application: …' 'Developer ID Installer: …'
set -euo pipefail
umask 022

die() { printf '错误：%s\n' "$*" >&2; exit 1; }
[[ $(uname -s) == Darwin ]] || die "请在 macOS 上构建。"
if [[ $# -gt 1 ]]; then
    [[ $# == 4 && $2 == --sign && -n $3 && -n $4 ]] || die "用法：$0 [输出目录 [--sign 应用证书 安装证书]]"
fi
for tool in go clang lipo codesign plutil pkgbuild productbuild; do
    command -v "$tool" >/dev/null || die "未找到 ${tool}，请安装 Go 和 Xcode 命令行工具。"
done

name=Fly-macOS-universal.pkg
output=${1:-$(mktemp -d "${TMPDIR:-/tmp}/fly-release.XXXXXXXX")}
mkdir -p -- "$output"
output=$(cd -- "$output" && pwd -P)
[[ ! -e "$output/$name" && ! -L "$output/$name" ]] || die "已有 ${output}/${name}，请指定新的输出目录。"
work=$(mktemp -d "$output/fly-build.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT
cd -- "$(dirname -- "$0")/.."
version=$(sed -nE 's/^const version = "([0-9]+\.[0-9]+\.[0-9]+)"$/\1/p' main.go)
[[ -n $version ]] || die "无法从 main.go 读取版本号。"
[[ -s internal/server/ui/index.html ]] || die "缺少内嵌前端，请先执行 make frontend。"

id=io.github.justus-xu.fly
root="$work/root"
cli="$root/usr/local/bin/fly"
app="$root/Applications/Fly.app"
launcher="$app/Contents/MacOS/Fly"
mkdir -p "$root/usr/local/bin" "$app/Contents/MacOS" "$app/Contents/Resources" "$work/resources"
install -m 644 scripts/macos/Fly.icns "$app/Contents/Resources/Fly.icns"

for arch in arm64 amd64; do
    echo "编译 fly (darwin/$arch)…"
    GOOS=darwin GOARCH=$arch CGO_ENABLED=0 go build -mod=readonly -trimpath \
        -ldflags='-s -w' -o "$work/fly-$arch" .
done
lipo -create "$work/fly-arm64" "$work/fly-amd64" -output "$cli"
clang -arch arm64 -arch x86_64 -mmacosx-version-min=12.0 -Os -fobjc-arc \
    -framework AppKit scripts/macos/launcher.m -o "$launcher"
chmod 755 "$cli" "$launcher"
cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
    <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
    <key>CFBundleIconFile</key><string>Fly.icns</string>
    <key>CFBundleName</key><string>Fly</string>
    <key>CFBundleExecutable</key><string>Fly</string>
    <key>CFBundleIdentifier</key><string>$id.launcher</string>
    <key>CFBundlePackageType</key><string>APPL</string>
    <key>CFBundleShortVersionString</key><string>$version</string>
    <key>CFBundleVersion</key><string>$version</string>
    <key>LSMinimumSystemVersion</key><string>12.0</string>
    <key>LSUIElement</key><true/>
</dict></plist>
PLIST
plutil -convert xml1 "$app/Contents/Info.plist"

# Ad-hoc signatures require no certificate. Only explicitly supplied identities
# enable Developer ID signatures. Notarization is a separate release step.
if [[ $# == 4 ]]; then
    codesign --force --timestamp --options runtime --sign "$3" --identifier "$id.cli" "$cli"
    codesign --force --timestamp --options runtime --sign "$3" "$app"
else
    codesign --force --sign - --identifier "$id.cli" "$cli"
    codesign --force --sign - "$app"
fi
for binary in "$cli" "$launcher"; do
    lipo "$binary" -verify_arch x86_64 arm64
done
codesign --verify --strict --all-architectures "$cli"
codesign --verify --strict --all-architectures "$app"
"$cli" version

# Keep the app at its advertised path, even if an earlier copy was moved.
components="$work/components.plist"
pkgbuild --analyze --root "$root" "$components"
# Some toolchains report only regular files, with no relocatable component.
if /usr/libexec/PlistBuddy -c 'Print :0' "$components" >/dev/null 2>&1; then
    /usr/libexec/PlistBuddy -c 'Set :0:BundleIsRelocatable false' \
        -c 'Set :0:BundleHasStrictIdentifier true' "$components"
fi
pkgbuild --root "$root" --component-plist "$components" --install-location / \
    --scripts scripts/macos/installer --ownership recommended --identifier "$id" --version "$version" "$work/Fly.pkg"

cat > "$work/resources/welcome.html" <<'HTML'
<!doctype html><html lang="zh-CN"><meta charset="utf-8">
<body style="font: 14px -apple-system">
<h2>在这台 Mac 上安装 Fly</h2>
<p>安装器将把 Fly 放到「应用程序」，并安装命令行工具 <code>/usr/local/bin/fly</code>。</p>
<p>这两个位置若有其他同名程序或符号链接，安装将停止。升级前请先停止正在运行的 Fly。</p>
<p>安装不会启动服务、设置开机启动、修改系统代理或替换你的订阅。首次使用需自备订阅或节点文件。</p>
</body></html>
HTML
cat > "$work/resources/finish.html" <<'HTML'
<!doctype html><html lang="zh-CN"><meta charset="utf-8">
<body style="font: 14px -apple-system">
<h2>打开 Fly</h2>
<p>在访达的「应用程序」中双击 Fly，浏览器将打开本机管理页。</p>
<p>首次使用请添加自己的订阅，再按「快速上手」测试节点并连接浏览器。</p>
<p>关闭网页后 Fly 仍在后台运行。需要停止时，请先断开浏览器代理，再在终端运行 <code>/usr/local/bin/fly stop</code>。</p>
</body></html>
HTML
cat > "$work/Distribution" <<XML
<?xml version="1.0" encoding="UTF-8"?>
<installer-gui-script minSpecVersion="2">
    <title>Fly $version</title>
    <options customize="never" require-scripts="false" hostArchitectures="x86_64,arm64"/>
    <domains enable_anywhere="false" enable_currentUserHome="false" enable_localSystem="true"/>
    <volume-check><allowed-os-versions><os-version min="12.0"/></allowed-os-versions></volume-check>
    <welcome file="welcome.html"/>
    <conclusion file="finish.html"/>
    <choices-outline><line choice="fly"/></choices-outline>
    <choice id="fly" visible="false"><pkg-ref id="$id"/></choice>
    <pkg-ref id="$id" version="$version" onConclusion="none">#Fly.pkg</pkg-ref>
</installer-gui-script>
XML
if [[ $# == 4 ]]; then
    set -- --sign "$4" --timestamp
else
    set --
fi
productbuild --distribution "$work/Distribution" --resources "$work/resources" \
    --package-path "$work" "$@" "$work/$name"

# Publish only the finished file. Both paths share a volume; never replace a file.
ln "$work/$name" "$output/$name"
printf '安装包：%s\n' "$output/$name"
(cd "$output" && shasum -a 256 "$name")
