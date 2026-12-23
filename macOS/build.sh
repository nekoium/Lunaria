#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."
variant=STANDARD
if [[ ${1:-} == --demo ]]; then
    variant=ISOLATED_DEMO
    shift
fi
out="$PWD/.tmp/macOS"
if [[ $variant == ISOLATED_DEMO ]]; then out="$out/demo"; fi
app="$out/Lunaria.app"
icons="$out/Lunaria.iconset"
export TMPDIR="$out/tmp/" CLANG_MODULE_CACHE_PATH="$out/modules"
mkdir -p "$TMPDIR" "$CLANG_MODULE_CACHE_PATH" "$icons" "$app/Contents/"{MacOS,Resources}
plutil -lint macOS/Info.plist
cp macOS/Info.plist "$app/Contents/"
if [[ $variant == ISOLATED_DEMO ]]; then
    plutil -replace CFBundleIdentifier -string com.github.nekoium.Lunaria.demo "$app/Contents/Info.plist"
fi
cp LICENSE "$app/Contents/Resources/"
for size in 16 32 128 256 512; do
    for scale in 1 2; do
        suffix=''
        if [[ $scale == 2 ]]; then suffix='@2x'; fi
        sips -Z "$((size*scale))" assets/lunaria.png --out "$icons/icon_${size}x${size}${suffix}.png" >/dev/null
    done
done
iconutil -c icns "$icons" -o "$app/Contents/Resources/Lunaria.icns"
xcrun swiftc -D "$variant" -swift-version 5 -O -target "$(uname -m)-apple-macos13.0" \
    -module-cache-path "$CLANG_MODULE_CACHE_PATH" macOS/*.swift -o "$app/Contents/MacOS/Lunaria"
codesign --force --sign - "$app"
codesign --verify --strict "$app"
echo "Built $variant Lunaria.app"
if [[ ${1:-} == --test ]]; then
    "$app/Contents/MacOS/Lunaria" --smoke-test testdata/{sample.avif,sample.webp,animated.webp}
fi
