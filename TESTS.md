# 映刻 DiscForge 验证范围

## 1.2.5 光盘兼容性回归

[1.2.5 组合测试记录](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.5/DiscForge-1.2.5-matrix.csv)列出 91 种介质与格式组合的模拟结果。

在 Windows 11 x64 上运行标准及旧系统兼容构建，并在银河麒麟 V10 x86_64、V10 SP1 x86_64 和 V10 SP1 ARM64 虚拟机中运行以下六组模拟测试。ARM64 运行选定测试。光驱命令由内存设备应答，写入数据均为测试数据。

| 测试 | 用例数 | 检查内容 |
|---|---:|---|
| TestUDFMediaMatrix | 91 | 13 种介质模式 × 7 种文件系统选择，含多次写入 |
| TestRunningDVDMatrix | 35 | 7 种格式 × 后台运行、转完成、暂停、未就绪和换盘 |
| TestThirdPartyMatrix | 20 | 5 种随机写入模式 × 4 种第三方 UDF 版号，连续两次追加 |
| TestBlankRecheckMatrix | 100 | 已记录状态、全零盘、写保护、隐藏数据、探测与读取错误 |
| TestDiscCopyMatrix | 98 | 7 种源格式 × 7 种目标格式 × 两种目标盘模式 |
| TestQuickReadback | 29 | 抽检范围、完整回读边界、临时数据变动和故障注入 |

第三方样本由 mkudffs 和 Linux UDF 驱动生成。每套麒麟虚拟机用内核只读挂载四个版号首次和第二次追加后的 8 张镜像，核对原内嵌文件、跨扇区文件及新增文件。Windows 生成的 8 张镜像另由 WSL 的 Linux 内核回读。没有在 Windows 宿主机装载镜像。没有使用实体光盘写入，也没有验证 Windows 实时文件系统创建的所有布局。

ISO 格式名使用 genisoimage 制作的四种扩展组合检查，原生界面另检查映刻新建镜像重新打开后的完整名称。旧版随机卷位图偏移使用模拟样本回归，修正依据为 [Linux UDF 的分区头定义](https://github.com/torvalds/linux/blob/master/fs/udf/ecma_167.h#L425-L432)。顺序桥接追加使用内存模拟的未保护卷，带保护标记的原始样本仍只读。

## 1.2.4 专项回归

- `TestRepeatedProgressSamples` 模拟连续 95 秒的相同状态，检查未知总量、零进度和非零进度的重复上报不会刷新测速时间。
- `TestRecordedDVDBackground` 模拟已有文件的 DVD+RW，检查仅发送一次恢复命令，验证已完成、换盘、取消、只读和布局异常等情况。`TestBackgroundOffer` 和 Windows 的 `TestWindowDPI` 检查弹窗触发条件、默认按钮和待刻录项目保留。
- `TestOpticalMountSelection` 和 `TestOpticalUnmountBeforeWrite` 检查麒麟刻录前选择目标挂载点、设备占用、授权失败、取消、重新挂载及重复卸载。
- `TestWindowDPI` 在 Windows 桌面上模拟 90 秒以上无进展，检查 DVD+RW 后台格式化、等待光驱就绪和格式化进度停滞时的提示。麒麟 `--smoke` 也检查零进度告警和进度恢复后的提示清除。测试使用模拟时间，无需擦除实体光盘。
- `TestWriteSpeedReporter` 使用可控时钟核对命令行的速度、倍速、每秒输出限制、完成行、阶段切换与重新采样。
- [1.2.4 组合测试记录](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.4/DiscForge-1.2.4-matrix.csv)列出两套 Windows 测试构建和三套麒麟虚拟机的验证结果。

## 1.2.3 专项回归

- `TestWriteSpeedMedium` 在 13 种模拟盘型上检查写入及回读的进度分流，`TestTrialNeverFallsBack` 检查试写不显示实际写入倍速。`TestWriteSpeedDisplay` 使用可控时间验证 CD、DVD、蓝光的换算、停顿、切换阶段和窄窗口显示。Windows 桌面测试检查写速文本是否放得下，麒麟界面测试检查回读时清除倍速。未用实体刻录机标定速度。
- `TestControllerPoll` 检查信号中断重试和挂载前管道断开。`TestControllerEOFWhileScanning` 让控制管道在模拟扇区读取中关闭，检查延迟返回的有效 UDF 标识不会触发后续操作。
- `TestControllerInput` 和 `TestControllerBusyRetry` 覆盖探测期无效输入、提前卸载、挂载后卸载重试与断开。虚拟机使用只读测试镜像，不代表实体坏盘的响应速度。
- `TestWindowsFallbackVolumeCase` 直接测试无法取得卷标识时的路径比较和空间合计。未使用真实的第三方重定向器。
- [1.2.3 组合测试记录](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.3/DiscForge-1.2.3-matrix.csv)列出两个 Windows 测试构建与三套麒麟虚拟机的模拟和读回结果。

## 1.2.2 专项回归

- 用 `TestSessionDelayedReply`、`TestSessionBrokenPipe` 和 `TestSessionDrainOnExit` 检查卸载超时、管道断开和进程回收。`TestCancelledSessionStillOwnsDevice` 模拟授权进程延迟退出，验证取消后到退出前不能独占设备。
- 在隔离的麒麟虚拟机中，用系统 NSS 能查询且不在 `/etc/passwd` 中的非登录测试账户验证挂载用户、主组、目录权限和卸载。此测试不覆盖具体的 AD 或 LDAP 域部署。
- `TestJolietLiteralSuffixLimits` 和 `TestJolietLiteralDirectoryAndDraft` 检查文件名长度和草稿往返。`TestBridgeHistoryPrefersUDF` 核对桥接盘历史目录和 UDF 损坏后的只读回退。
- 用 `TestPairQuotas` 模拟不同配额，在 Windows 上用 `TestWindowsVolumeKey` 检查本地卷标识及共享路径解析。未在实际 SMB 服务器或克隆卷上验证。`TestReadCommandsCancelBetweenProbes` 检查只读命令之间取消，`TestAppendRefusesLinkBeforeStaging` 检查原位追加前拒绝符号链接。
- [1.2.2 组合测试记录](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.2/DiscForge-1.2.2-matrix.csv)列出两套 Windows 测试构建和三套麒麟虚拟机的结果。实盘验证另列。

## 1.2.1 专项回归

- 用 `TestResaveMastered`、`TestResidualUDFAnchor` 检查另存后从第 0 扇区重开所见的目录。用 `TestAuditHistoryRejectsStaleFallback`、`TestAuditHistoryISOLimit` 和 `TestAuditBridgeUnknownTail` 检查历史轨道边界与不完整目录。
- `TestAuditModeBeforeWrite` 模拟光驱忽略写入模式设置及写入后改变模式，检查首包传输与关闭会话的保护。此项不验证实体光驱固件。
- 用 `TestAuditReplacedSourcePath`、`TestAuditSharedPathWindows` 和 `TestAuditPartialSector` 检查镜像被替换及长度异常。用 `TestAuditMountCancel`、`TestAuditMountBusyRetry` 检查取消挂载和卸载重试。
- [组合测试记录](https://github.com/tcpqueue/DiscForge/releases/download/v1.2.1/DiscForge-1.2.1-matrix.csv)分别列出 Windows 两套测试构建的模拟结果和麒麟三个虚拟机环境的内核读回结果。实盘验证单独标注。

## 1.2.0 验收方法

运行 `make test`、`make vet`、`make race`。无图形环境也可以先运行 `go test -count=1 ./disc ./mmc ./internal/...`。默认读取仓库内压缩的参考样本，无需真实光驱。验收程序使用 `make acceptance` 独立构建。生产程序应拒绝 `--smoke` 与 `--acceptance`。

| 范围 | 检查方法与边界 |
|---|---|
| 文件系统 | `TestLongAllocationCapacity` 对六个版本计算 128 GiB 单文件布局。实际续块用 `TestAEDMultiPage` 的 540 段文件，核对字节。另测损坏、循环、备用表冲突、只读保护与多代随机卷。没有实际传输 128 GiB。 |
| 文件完整性 | 项目草稿重开、篡改和源文件替换，清单重复、缺失和内容差异，逐扇区首处差异，目标已存在时拒绝覆盖。 |
| 设备状态 | 取消与阶段切换竞态、写入块间停止与同步、试写位拒绝、诊断字段过滤、两台模拟光驱复制、整盘整理和备份回读。测试通过不能证明设备固件执行了试写。 |
| 桌面 | 在 Windows 11 上分别运行两套测试构建，发送模拟插入、拔出和 DPI 变化消息，检查恢复读盘和撤销。另用暗色与高对比度在窗口中检查布局。麒麟使用隔离快照测试安装版和免安装版。 |
| 自动化 | 本地复核测试、交叉构建、lintian 和交付文件摘要。远端结果见 [GitHub Actions](https://github.com/tcpqueue/DiscForge/actions/workflows/ci.yml)。 |

在空目录中设置 `DF_INTEROP` 的绝对路径，再运行 `go test -count=1 -run 'Test(Interop|AEDMultiPage|SparableExternalTables)' ./disc`。原有 13 份样本外增加 12 份 AED 和两份备用分区样本。可在隔离 Linux 虚拟机的只读 loop 设备上核对 `aed.bin` 的 SHA-256，预期为 `c5f44660178db81b3fa1e08f5ec22bd5d567cd46e88e27cb1bc6f92c63fa1de6`。备用分区样本把文件集描述符所在的数据包迁移到备用位置，原位置清零，预期根目录可读且为空。

实现参考 [UDF 2.60 的分配扩展与备用分区](https://13thmonkey.org/documentation/UDF/udf260.pdf)、[Linux UDF 分区映射](https://github.com/torvalds/linux/blob/master/fs/udf/partition.c)、[T10 感测附加代码](https://www.t10.org/lists/asc-num.htm) 和 [Pioneer 光驱命令手册的能力页](https://www.bitsavers.org/pdf/pioneer/dvd/BDR-203_BDC-203_Command_Reference_Manual_1.01_200902.pdf#page=35)。

### 读写安全专项回归

- 项目索引使用 `TestDraftIndexLimits` 检查输入上限，UDF 目录与续块用 `TestSharedUDFTreeReadLimit` 检查共享读取预算。
- `TestDriveRevokedOnEject` 检查弹出后的访问，`TestProgressSenseFieldOffsets` 验证维护进度字段。另测整理备份回读失败时的保护和暂存目录锁。

### 写盘保护与目录恢复

在项目根目录运行 `go test -count=1 -run TestReview ./disc ./mmc`，检查轨道状态、防刻飞参数、初始化类型、暂存文件变动、目录和恢复路径。运行 `go test ./internal/storage` 检查暂存位置与空间预检。模拟命令和镜像回读无法替代实体光驱的锁盘、格式化、断电及介质兼容性验证。Windows 自带虚拟光驱挂载不在验收范围内。

## 1.1.1 专项回归

- **地址转换**。按 [Linux v6.12 的短分配描述符处理](https://github.com/torvalds/linux/blob/v6.12/fs/udf/inode.c#L2270-L2285) 继承文件项所属分区。让测试文件的虚拟块号与物理块号不同，旧版读到了描述符数据，新版读出预期的 7 字节。另测五块虚拟地址映射到三段物理区间，含最后一个不完整扇区。
- **目录边界**。核对 [mkudffs 目录项构造](https://github.com/pali/udftools/blob/master/mkudffs/file.c#L436-L499)、[Linux 目录校验](https://github.com/torvalds/linux/blob/v6.12/fs/udf/directory.c#L19-L65) 和 [UDF 2.60 第 2.3.4.4 至 2.3.4.5 节](https://ecma-international.org/wp-content/uploads/ECMA_TR-112-2_1st_edition_december_2023.pdf#page=61)。独立会话、VAT、随机写入、元数据镜像四种布局各测末尾余 4、8、12 字节。需要填充时写完整的 32 字节 EntityID，复核标签位置、CRC、文件名和数量。另验证能读旧版的短填充。三套麒麟在隔离虚拟机中只读挂载上述 12 份镜像和一份短地址样本，核对目录与指定内容。
- **恢复和拒绝写入**。对照 [Linux 的锚点及备用描述符处理](https://github.com/torvalds/linux/blob/v6.12/fs/udf/super.c#L1848-L1981)。13 个用例覆盖主锚点损坏、备用锚点冲突、卷描述符或元数据副本损坏、标签位置错误、校验范围过短和末尾 VAT 损坏。成功恢复时核对文件内容，并确认禁止追加。五个能从副本读取的损坏样本也必须被新镜像校验拒绝。主锚点失效的物理分区卷需要两个末端锚点一致。损坏样本仅由映刻解析。
- **设备应答**。为 Windows 缓冲传输构造轨道表、功能描述符、格式容量表和写入参数页四类被截断的响应，拒绝在验证前复制数据。检查错误偏移、超长和短写。未对真实驱动程序注入故障。
- **调速**。对照 [libburn 1.5.6](https://files.libburnia-project.org/releases/libburn-1.5.6.tar.gz) 的 `mmc_set_streaming` 和 `mmc_set_speed`。验证 BD 16× 请求为 71,920 kB/s，检查固定和描述符格式感测信息，换盘、硬件故障、延迟错误和不完整感测信息均禁止回退。只检查命令和参数，未测实体光驱速度。

运行 `go test -count=1 -v ./disc ./mmc -run 'Test(Interop|PassThroughHeaders|SpeedFallback|Streaming)'` 可复现专项检查。可将 `DF_INTEROP` 设为已创建的空目录保留 13 份正常样本。

## 模拟光驱和系统读取

Windows 11 x64 上分别运行主版和旧系统兼容版的测试程序。银河麒麟 V10 2020 x86_64、V10 SP1 2503 x86_64、V10 SP1 2503 ARM64 使用独立虚拟机。测试程序通过内存光驱执行正式代码中的介质探测、目录准备、写入、同步、结束会话和回读流程。没有发命令到宿主机实盘。Windows 侧由映刻读回，未调用系统虚拟光驱。

| 检查 | 每次完整运行的覆盖范围 |
|---|---|
| 盘型 | 顺序模式 09、0A、11、14、15、1B、2B、41，随机模式 12、13、1A、2A、43，均为十六进制 MMC Profile |
| 格式 | UDF 1.02、1.50、2.00、2.01、2.50、2.60，ISO9660 + Joliet + Rock Ridge |
| 目录变化 | 91 组，每组首次写入、追加两次、每次重读。检查中文目录、隐藏、新增、同名替换、修改时间、卷标和旧文件位置 |
| 写入参数 | 首写与追加各 2,058 组，各含 UDF 1,764 组和 ISO 294 组。7 档速度、2 个回读选项。顺序盘另测封盘开关。随机写入强制回读，不封盘 |
| 蓝光版本 | 10 个偏离推荐版本的组合走相同的数据盘写入流程。窗口另测默认值、高级开关、换盘重置。数据可被软件读回并不能保证设备通用性 |
| 故障保护 | 模拟换盘、临时轨道长度或修改时间变化、分配位图或元数据副本损坏、读回偏差、写入失败、锚点更新中断、只读或空间不足。检查拒绝不支持的 Profile、BD-R LOW 和第三方随机卷原盘追加 |
| 大文件和地址 | Linux 主机另跑 5 GiB 加 41 字节的流式生成与校验。双层 DVD 和大容量 BD-R 使用稀疏模拟地址检查高位扇区，未测试物理跨层切换 |

三套麒麟各对 91 份最终盘面进行只读挂载。ISO 使用最后一个会话的 sbsector，独立 UDF 会话指定 session，VAT 和随机卷从首会话读取。核对中文名、内容、目录、隐藏结果和时间戳。手动指定会话的结果不能证明系统自动挂载总能找到最新目录。

### 复现

在仓库根目录用 Go 运行 `go test -count=1 -v ./mmc -run TestUDF`。设置环境变量 `DF_MEDIA_SAMPLES` 指向空的可写临时目录，可保留 91 个合成盘面文件。文件名 pXX-rYYY-sN.iso 记录十六进制介质类型、版本（000 为 ISO）及十进制起始扇区。可在隔离的 Linux 虚拟机内用只读 loop 方式检查自己生成的盘面。无需在 Windows 装载。

**没有新增任何实盘验证。** 本轮未测试旧版 Windows 实机、实体光驱时序、跨层切换、断电恢复或第三方刻录软件交替写入。下文保留早期版本的验证记录。

## 1.0.0 验证记录

**本轮不操作实体盘，不使用 Windows 虚拟光驱。** 以前在单张 Windows 制作的 UDF 1.02 DVD+R 上做过一次追加。该经验不能推及本版的其他版本、介质或驱动。Windows 7 SP1 / 8.x 兼容包尚未在目标系统上实测。

- Windows 11 使用标准版和兼容版构建，检查目标、名称、格式、按钮的实际窗口坐标，以及 100% 到 250% 的 DPI 消息切换、下拉菜单、项目状态及修改时间。模拟缩放不等同于多台实体显示器。
- 六个 UDF 版本各生成新建、追加和另存镜像。回读检查版本、卷标、目录、修改时间和文件内容。独立会话样本的第二轨起始扇区为 896。另存时保留源区段，避免新布局覆盖旧的读取地址。
- 另用 mkudffs 2.3 创建 1.50、2.00、2.01、2.50、2.60 的 VAT 基线，各追加两次并比较原数据前缀。镜像均为本地合成文件。udfinfo 可报告可追加 VAT 的分区与末端锚点重叠，读取独立多会话的整盘文件时也可能提示主、备锚点来自不同会话。应结合会话起点和内核回读结果判断，以上测试不构成格式认证。
- 麒麟 V10 2020 x86_64、V10 SP1 2503 x86_64 及 ARM64 虚拟机使用只读方式验证文件名、数量、内容和时间。ISO9660 分别禁用 Joliet 和 Rock Ridge 检查另一套名称。自检不使用宿主的实体光驱。

### 文件和介质保护

- 用临时文件模拟打开后被修改的 ISO，确认原位追加被拒绝且未触碰原文件。用写入回调模拟复制中的源文件变化。检查追加后旧视图能从备份继续读取。
- 使用同容量、相同卷识别序列和末端锚点的合成 UDF 介质，更换主卷描述符中的卷集标识，检查普通和只读探测均可区分。抽样信息无法识别所有不同盘片，刻录前仍需核对目标。
- 通过模拟传输检查短读写、换盘、容量不足、写入失败、回读不符和关闭会话的顺序。自动速度沿用光驱策略。

### 后台任务和目录读取

- 断开回归使用虚拟光驱和合成镜像。检查设备消失后释放旧句柄、清空未编辑目录、离线保留有修改的项目、拒绝不同盘片、恢复原盘后撤销仍能使用新句柄。
- 插盘回归从空光驱启动，保持项目为空，分别检查插盘后不操作、立即点刷新、尚未就绪时点刷新。确认就绪后自动显示目录，无需新建项目。Windows 窗口测试送入设备到达、移除、列表变化通知，检查重复通知合并、任务期间延后以及无通知时定时重试。测试不操作实体盘。

- `--smoke` 在后台连续提交 10,000 次进度更新，再等待界面线程依次接收写入与校验状态。检查任务结束后控件恢复。Windows 桌面测试在任务等待时向列表发滚轮消息，同时检查禁止重复任务和编辑。
- 模拟光驱检查写入和校验的字节计数，写入失败和回读不符时不会把失败数据计入已完成量。生成镜像、保存、导出和哈希校验另按实际字节数检查。
- `go test -v ./disc -run TestDirectory` 比较目录项目和最多 16 扇区一次的读取请求数。扫描结束就丢弃读缓存。预读越过不可读区时重新单独请求当前扇区，单独读取失败则返回错误。请求数不代表实盘耗时。

### 复现多版本测试

在 Linux 原生目录中执行。测试使用独立的临时目录和 2048 字节逻辑块。

```bash
samples=$(mktemp -d)
for rev in 1.50 2.00 2.01 2.50 2.60; do
  mkudffs --media-type=dvdr --udfrev="$rev" --new-file "$samples/ref$rev.img" 65536
done
DF_UDF_REFERENCES="$samples" DF_REV_SAMPLES="$samples" go test -count=1 -v ./disc -run Revision
```

记录格式参照 [UDF 1.50 虚拟分配表及卷标扩展](https://ecma-international.org/wp-content/uploads/ECMA_TR-112-6_1st_edition_december_2023.pdf#page=34) 和 [UDF 2.60 元数据分区与读取版本](https://ecma-international.org/wp-content/uploads/ECMA_TR-112-2_1st_edition_december_2023.pdf#page=40)。

# 映刻 DiscForge 0.4.2 测试报告

## 文件列表中的修改时间

**Windows 虚拟光驱挂载仍未通过稳定性验收。** 本轮 Windows 检查直接用映刻打开镜像，没有执行系统装载或操作实体光盘。Windows 7/8 兼容包仅在 Windows 11 上测试。

0.4.1 在合成的 UDF 1.02 样本中把修改时间读成了负年份。普通文件项的时间位于字节偏移 84，扩展文件项在偏移 92，见 [ECMA-167 第四部分 14.9.13 和 14.17.14](https://ecma-international.org/wp-content/uploads/ECMA-167_3rd_edition_june_1997.pdf#page=101)。新版区分两种文件项，同时处理 UDF 的分钟偏移和 [ISO9660 目录记录的 15 分钟偏移](https://ecma-international.org/wp-content/uploads/ECMA-119_5th_edition_december_2024.pdf#page=49)。

- 同一测试时间为 UTC 2024-02-29 16:05:06.123456，对应北京时间 2024-03-01 00:05:06.123456。Windows 11 上用标准包及兼容包的界面测试读取旧版 UDF 1.02 样本和新版 UDF 1.02、VAT、只读 UDF、ISO9660 样本，核对实际列表单元格显示 2024-03-01 00:05:06。
- 在 UTC、上海、纽约和加德满都四种时区运行时间测试，覆盖闰日跨天、正负偏移、未指定时区、无效日期、Rock Ridge 修改时间和多会话旧文件保留。43 项顶层核心测试及 224 组顺序介质参数组合通过，另通过核心竞态检查。
- 麒麟测试使用 V10 2020 x86_64、V10 SP1 2503 x86_64 和 ARM64 虚拟机。对五份固定时间镜像独立核对系统读取值 1709222706 秒，并检查三次 UDF 1.02 会话中各文件的时间。桌面自检在追加后核对新文件和保留文件的显示时间。
- 复现时可指定空目录 DF_TIME_SAMPLES 并运行 go test -count=1 ./disc -run '^TestReopenedModification$'。Windows 桌面时间测试还需在这个目录放入旧版合成样本 legacy-UDF102.iso，文件名为“时间.txt”，修改时间为上述测试值。设置 DF_DESKTOP_TEST=1 后运行 go test -tags nomanifest -count=1 -v -run TestWindowDPI . 即可验证列表。

---

# 映刻 DiscForge 0.4.1 历史测试记录

## Windows 虚拟光驱挂载未通过稳定性验收

在 Windows 11 x64 中，0.4.0 的 VAT 样本出现系统错误 1393。对同一镜像只改变 VAT 文件项副本的位置，原样和放在倒数第三扇区均失败，放在倒数第二扇区时成功识别 UDF。只读虚拟 DVD 的容量与轨道表给出的结束位置相差一个扇区。该观察支持末端地址兼容性问题，未确认 Windows 内部的具体查找算法。

新版保留最后一个扇区的 VAT 文件项，在倒数第二个扇区写入同代副本，并在末扇区之前 256 个扇区写入卷锚点。[UDF 2.01 第 6.10.1.3 节](https://ecma-international.org/wp-content/uploads/ECMA_TR-112-4_1st_edition_december_2023.pdf#page=141) 允许在该区域增加副本。读入损坏镜像时仍会拒绝自动回退到旧目录。

修复后的首轮 Windows 系统装载测试通过了 8 份样本的读取和 1,373 次文件哈希核对。随后的重复测试发生一次系统蓝屏，停止代码 0x139。无法据此认定镜像格式、映刻或某个特定驱动为根因。停止在宿主机重复挂载。**建议使用映刻的 Ctrl+O 直接打开文件，避免 Windows 系统装载。**

## 0.4.1 复测范围

- Go 1.27.5 核心测试 38 项，含 224 组顺序介质参数组合及 4 GiB 以上的流式测试。核心包通过竞态检查，Linux x64、ARM64 和两个 Windows x64 目标通过 go vet。
- 新增测试覆盖 VAT 副本、末端容量、旧版另存、导出设备名、源文件替换、卷边界、扇区越界、光驱应答截断、设备类型、介质变化和只读 DVD 的结束地址。文件校验改用 SHA-256。
- Windows 离线验收直接读取镜像。标准包和兼容包均在 Windows 11 上测试。原生窗口缩放使用系统消息模拟，不能代替双屏和旧系统实测。兼容包使用第三方运行时补丁。
- 麒麟虚拟机使用 V10 2020 x86_64、V10 SP1 2503 x86_64 和 ARM64。使用客体内核只读挂载 8 份合成 VAT 镜像，核对可见文件数量与 SHA-256。样本包括空卷、空文件、中文名、替换、隐藏、多次追加、外置 VAT、旧版另存和第三方初始卷。
- 麒麟 V10 2020 初测发现 GTK 对禁用状态样式的解析警告。按运行时 GTK 版本选择对应写法，并复用控件的背景样式，避免每次刷新时叠加样式对象。
- 本次未操作实体光盘。审查覆盖本项目的文件系统、桌面交互、打包和 MMC 传输路径。Go 漏洞扫描无法覆盖全部第三方 C 代码、兼容补丁及系统驱动。

---

# 0.4.0 历史测试记录

以下实盘与版本相关结果来自 0.4.0，仅供对照。

## 实体 DVD+R

在 Windows 11 x64 上使用本项目的 Go 引擎测试了一张有两个 UDF 1.02 会话的单层 DVD+R。通过专用本地测试入口调用光驱检测、目录解析、会话生成、BurnVerified 和回读路径。桌面窗口的确认对话框未参与这次刻录。

- 操作前，第一条轨道有一个文件，第二条轨道有两个文件。旧版优先打开第一条轨道，新版以最后一次为准。
- 模拟生成第三次会话并核对目录，随后仅追加一个 33 字节的测试文本。新会话 768 个逻辑块，每块 2048 字节。仅关闭本次会话，未封盘。
- 新会话逐扇区回读一致，Windows 文件系统能直接读取新文本，内容一致。两个旧文件的目录项、大小和存储位置保持一致，未读取或校验其文件内容。最终版只读复测识别出三个文件，光驱报告仍可追加。
- 仅验证了上述一种实盘组合。不能据此推断麒麟实机写盘、Windows “类似 U 盘”的 VAT 布局、其他光驱或介质也已通过。

## 桌面与显示

Windows 11 x64 的活动屏幕为 3200×2000、192 DPI。实际启动窗口为 1960×1320。使用系统 DPI 消息对同一原生窗口依次测试 100%、125%、150%、175%、200%、225%、250%、150%、100%、200%。检查尺寸、导航宽高、表格行高、点击命中、选中状态、卷标保留，以及排序、多选、目录导航、模式切换、格式切换、新建项目及拖放区域。该项用程序发送 WM_DPICHANGED，物理双屏拖动未实测。Windows 11 应用自检通过，ISO 和 UDF 各两个导出文件的 SHA-256 与生成的样本一致。

| 麒麟系统 | 内核 | 安装、中文窗口、100% 和 150% | 三次 UDF 1.02 会话独立挂载 | 虚拟光驱内容比对 |
|---|---|---|---|---|
| V10 2020 x86_64 | 4.4.131-20200710.kylin.x86-generic | 通过 | 1、2、68 个文件 | ISO 42、UDF 84 |
| V10 SP1 2503 x86_64 | 5.4.18-142-generic | 通过 | 1、2、68 个文件 | ISO 42、UDF 84 |
| V10 SP1 2503 ARM64 | 5.4.18-142-generic | 通过 | 1、2、68 个文件 | ISO 42、UDF 84 |

从系统镜像提取根文件系统，分别安装到独立虚拟系统盘。QEMU 直接加载对应内核。两台 x86_64 使用 KVM，ARM64 使用 TCG。离线启动 systemd 与 Xorg，用 dpkg 安装相同架构的交付包。未经过图形安装向导、GRUB 或完整 UKUI 登录。模拟的 ARM 性能不能代表实际硬件。

1. 使用普通测试用户启动应用，双击目录、多选、切换页面、Ctrl+N 新建、Ctrl+O 打开 60 文件的镜像。另用 GDK_DPI_SCALE=1.5 启动实例，核对尺寸与截图。旧 GTK 有主题警告，SP1 在精简桌面环境中有 X-Generic 和辅助功能总线提示。
2. 运行桌面应用的 --smoke 和 --acceptance，创建、编辑、撤销、隐藏及导出样本，验证 ISO 原镜像备份。客体内核独立挂载生成的 ISO、UDF VAT、只读 UDF，逐字节核对保留与新增文件并确认隐藏项消失。
3. 用客体内核分别挂载三次合成的 UDF 1.02 多会话镜像，核对各次根目录测试文件内容与末次嵌套文件总数。V10 2020 自动探测块大小时第二次会话未找到 VRS，指定 bs=2048 后通过。应用的只读挂载助手已使用该参数。
4. 两台虚拟 SCSI CD-ROM 上用只读命令完整导出样本，与内核挂载结果递归比较。普通用户直接执行挂载助手被拒绝，隔离客体中授权执行后只读可见，退出自动卸载。未测试完整桌面 pkexec 对话框。

## 自动化测试与复现

Go 1.20.14 运行 27 项顶层核心测试。顺序介质测试包含 224 个参数组合，由 8 种介质、2 种封盘设置、2 种回读设置和 7 种速度组成。对可随机写光盘另测目录切换。模拟覆盖初始化、未关闭轨道修复、设备更换、容量不足、写入失败及回读损坏。

- 两种格式均覆盖 4 GiB 加 41 字节的源文件，以及长名、重名、目录合并、撤销、历史恢复和多次追加。UDF 1.02 另测替换、隐藏、空文件、目录跨块、损坏的锚点、写保护、主备描述符不一致和容量不足。
- 混合盘模拟覆盖 ISO 后接 UDF、UDF 后接 ISO、追加后重开、历史合并只读、末轨同时有两种签名时拒绝追加。未用实体混合盘写入。
- 核心包通过 go test -race。Linux amd64、Linux arm64、Windows amd64 均通过 go vet。三套桌面程序构建成功。
- 在项目根目录运行 make test。完整覆盖另需按 README 生成 lab/base.img 并设置 LARGE=1。设置 DF_SAMPLE_DIR 为已有空目录，运行 go test -count=1 ./disc -run '^TestMasteredSessions$' 可生成三份多会话样本。只读挂载使用 bs=2048 和 session=0、2816、7040。
- 在 Windows 的交互式桌面上，准备 Go 与 MinGW 后设置 DF_DESKTOP_TEST=1，再运行 go test -tags nomanifest -v -run TestWindowDPI . 即可测试主窗口。测试不会写入光驱。

## 尚未覆盖

Windows 7 实机、不同缩放的物理双屏切换、全部系统主题与无障碍软件、跨应用拖出以及所有第三方盘片布局仍需实测。麒麟与 Windows 交替实盘刻录、真实擦除、封盘、跨层写入、断电恢复及不同 USB 桥接芯片均未验收。建议先备份，再使用可丢弃的测试盘。
