这五个测试样本由 mkudffs 2.3 创建，卷标 LinuxUDF，介质类型 dvdr，逻辑块 2048 字节，容量 65536 块。样本只保留第 0 到 287 块，最后一块为 VAT 文件项。没有用户文件。用 gzip -9n 压缩。

TestReferenceRevisions 默认解压这些样本，核对原始目录并进行两次追加。可用 DF_UDF_REFERENCES 指向自行生成的同名未压缩镜像目录进行复测。

sp-cdrw 与 sp-dvdrw 是 mkudffs 2.3 生成的空白 Sparable 样本。参数为 --new-file --blocksize=2048 --media-type=cdrw 或 dvdrw --udfrev=2.01 --spartable=2 --sparspace=64，容量 8192 块，gzip -9n 压缩。TestSparableExternalTables 在内存中将文件集与根目录移动到替换包，清空旧位置，同时检查备用表损坏、同代冲突与越界保护。
ISO fixtures use genisoimage -no-pad -V ISO_TEST on a directory containing hello.txt (sample), with no extension, -J, -R and -J -R respectively.
iso-bridge.iso.gz uses genisoimage -udf -J -R -V BRIDGE, with an unprotected write-once partition simulated only in test memory.
