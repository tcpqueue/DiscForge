# Windows 7 SP1 和 8.x x64 兼容包

**实验性兼容包，尚未在 Windows 7 或 8.x 上实测。** 在 Windows 10/11 上请使用标准包。两个包都未签名。旧系统本身的安全维护与本程序所用的 Go 版本是两个独立问题。不要关闭系统防护，也不要自行下载 DLL 放到程序目录。

兼容包面向已更新的 Windows 7 SP1 x64 或 Windows 8.x x64。Windows 7 SP1 补丁要求请查看[补丁项目的系统要求](https://github.com/XTLS/go-win7/blob/93123bad8c7ad527cc7f95dde9f3398767d77069/README-zho-hans.md)。其兼容声明主要针对纯 Go 程序。映刻的 IUP 界面还会调用 Win32 和 C 运行库，不能据此保证在旧系统上可运行。

解压后运行 DiscForge.exe。按 Ctrl+O 直接选择镜像，在映刻中查看或导出。Windows 系统虚拟光驱挂载未通过稳定性验收。请勿双击装载或反复挂载。

## 构建方法

[Go 官方的 Windows 7 支持止于 Go 1.20](https://go.dev/doc/go1.20#ports)。本兼容包在独立的 Go 1.27.5 工具链副本中应用 [XTLS/go-win7 的补丁](https://github.com/XTLS/go-win7/blob/93123bad8c7ad527cc7f95dde9f3398767d77069/go-1-27.diff)。补丁修改了 PE 目标版本、随机数系统调用、长路径和控制台句柄处理。许可证见 NOTICE。标准包始终使用未经修改的官方工具链。

在 Linux x64 项目目录准备 Go 1.27.5、curl、patch 和 x64 MinGW-w64。运行下列命令重新构建兼容包。请从未打过补丁的工具链开始。

```bash
set -eu
export GOTOOLCHAIN=local
test "$(go env GOVERSION)" = go1.27.5
mkdir -p tools dist
sdk=$(mktemp -d "$PWD/tools/go7.XXXXXX")
cp -R "$(go env GOROOT)/." "$sdk/"
chmod -R u+w "$sdk"
patchfile="$sdk/windows7.diff"
curl -fLsS https://raw.githubusercontent.com/XTLS/go-win7/93123bad8c7ad527cc7f95dde9f3398767d77069/go-1-27.diff -o "$patchfile"
echo "98f2fce830337c07d19786c1b872cfa6d725de333e7bafd5ce3009345514a236  $patchfile" | sha256sum -c -
patch --batch -d "$sdk" -p1 < "$patchfile"
export GOROOT="$sdk" PATH="$sdk/bin:$PATH"
CGO_ENABLED=0 go install cmd/link
GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc-posix \
  CGO_CFLAGS="-ffile-prefix-map=$PWD=. -fmacro-prefix-map=$PWD=." \
  CGO_LDFLAGS=-static go build -trimpath -tags netgo,nopkgconfig,nomanifest \
  -ldflags="-s -w -H=windowsgui" -o dist/DiscForge-Legacy.exe .
```
