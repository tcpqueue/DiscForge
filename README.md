<p align="center">
  <img src="packaging/discforge.png" width="88" height="88" alt="">
</p>

<h1 align="center">映刻 DiscForge</h1>

<p align="center">适用于 Windows 和银河麒麟的离线光盘刻录与镜像工具</p>

<p align="center">
  <a href="https://github.com/tcpqueue/DiscForge/releases/tag/v1.2.3"><strong>下载 1.2.3</strong></a>　·　<a href="GUIDE.md">使用手册</a>　·　<a href="CHANGELOG.md">更新记录</a>　·　<a href="https://github.com/tcpqueue/DiscForge/issues">反馈问题</a>
</p>

用映刻制作 ISO 和 UDF 镜像，向已有数据盘追加文件，或把光盘中的资料导出到本机。没有光驱时，也可以直接打开镜像、整理目录、校验文件。

![映刻在银河麒麟 V10 SP1 上打开 UDF 2.50 镜像，显示目录、文件大小和修改时间](docs/desktop.png)

## 下载与安装

| 系统 | 架构 | 下载 |
| --- | --- | --- |
| Windows 10 / 11 | x64 | [Windows 便携版](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.3/DiscForge-1.2.3-Windows-x64.zip) |
| 银河麒麟桌面版 V10 | x86_64 | [DEB 安装包](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.3/discforge_1.2.3_amd64.deb) · [免安装版](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.3/DiscForge-1.2.3-Kylin-x86_64-Portable.tar.gz) |
| 银河麒麟桌面版 V10 | ARM64 | [DEB 安装包](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.3/discforge_1.2.3_arm64.deb) · [免安装版](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.3/DiscForge-1.2.3-Kylin-ARM64-Portable.tar.gz) |
| Windows 7 SP1 / 8 / 8.1 | x64 | [旧系统兼容版](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.3/DiscForge-1.2.3-Windows-7-8-x64.zip) · [使用风险](WINDOWS-LEGACY.md) |

[全部发行文件](https://github.com/tcpqueue/DiscForge/releases/tag/v1.2.3) · [SHA-256 校验清单](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.3/SHA256SUMS.txt) · [组合测试记录](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.3/DiscForge-1.2.3-matrix.csv) · [源代码](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.3/DiscForge-1.2.3-source.zip)

- **Windows** 解压后运行 `DiscForge.exe`。压缩包同时提供命令行工具 `discforge-cli.exe`。程序未签名，旧系统兼容版尚未在 Windows 7 / 8 实机验收。
- **银河麒麟** 安装 DEB 后从应用菜单启动。免安装版解压到主目录后双击“映刻”即可运行。按首个 UDF 会话挂载需要安装版。

> [!IMPORTANT]
> 在 Windows 上，请在映刻中按 **Ctrl+O** 直接打开镜像。Windows 自带虚拟光驱的挂载稳定性尚未通过验收，详见[兼容性说明](CHANGELOG.md#windows-虚拟光驱兼容性)。

## 第一次使用

### 创建镜像

1. 选择「数据刻录」，把文件或文件夹拖入窗口。
2. 将「刻录目标」设为「保存为镜像文件」，填写光盘名称，选择文件系统。
3. 点击「创建镜像」，选择新的保存路径。完成后按 **Ctrl+O** 打开镜像，核对目录和文件。

### 追加到已有光盘

选择光驱并放入光盘，等原目录显示后再添加文件。映刻会沿用识别出的文件系统。写入前请核对同名替换、剩余空间和回读校验设置。需要继续追加时，请保持光盘未封盘。

**写盘前请备份重要资料。** 在一次写入型光盘上隐藏文件不会释放空间。遇到不支持追加的布局，请先转存文件，再制作新镜像或写入空白盘。

## 功能与兼容性

| 使用场景 | 支持的操作 |
| --- | --- |
| 数据刻录 | CD、DVD 和蓝光数据盘的写入与追加，显示实时写入速度（MB/s 和倍速）、阶段进度与预计剩余时间 |
| 镜像管理 | ISO 9660（Joliet 与 Rock Ridge）、UDF 1.02、1.50、2.00、2.01、2.50、2.60 |
| 资料归档 | 保存包含文件内容的 `.dfproj` 草稿，生成和校验 SHA256SUMS，逐扇区比对镜像与光盘 |
| 光盘转存 | 导出选中文件、浏览历史轨道、恢复长文件名、在两台光驱之间复制可见数据 |
| 设备维护 | 查询光驱能力、导出本地诊断、对支持的介质试写或整理可回收的 UDF 空间 |

[使用手册](GUIDE.md)列出了各盘型的追加条件、蓝光格式选择和命令行示例。13 种介质模式与 7 种文件系统组合采用模拟写入和麒麟虚拟机只读验证。实盘追加记录仅覆盖一张 UDF 1.02 DVD+R。详见[测试范围](TESTS.md)。

## 开发与反馈

图形界面基于 IUP，使用 Windows 原生控件或 GTK 3。ISO 9660、UDF 和 MMC 刻录引擎以 Go 实现。Linux 构建需要 Go 1.26 或更高版本、GCC、pkg-config 和 GTK 3 开发包。

```sh
make test
make linux
```

[构建指南](GUIDE.md#构建和自检) · [持续集成](https://github.com/tcpqueue/DiscForge/actions/workflows/ci.yml) · [许可证 GPL-3.0](LICENSE) · [第三方声明](NOTICE)

遇到问题时，请在 [Issues](https://github.com/tcpqueue/DiscForge/issues) 中提供系统版本、映刻版本和复现步骤。光驱相关问题可附上「校验、试写与维护」中的去敏诊断报告。提交前请检查附件内容。
