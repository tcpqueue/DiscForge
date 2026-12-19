这五个测试样本由 mkudffs 2.3 创建，卷标 LinuxUDF，介质类型 dvdr，逻辑块 2048 字节，容量 65536 块。样本只保留第 0 到 287 块，最后一块为 VAT 文件项。没有用户文件。用 gzip -9n 压缩。

TestReferenceRevisions 默认解压这些样本，核对原始目录并进行两次追加。可用 DF_UDF_REFERENCES 指向自行生成的同名未压缩镜像目录进行复测。
