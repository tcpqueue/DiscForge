# IUP-Go 本地补丁

基线为 github.com/gen2brain/iup-go/iup v0.32.0。按文件拆分 GTK、Win32 原生控件、拖放绑定和编译入口的修改。按文件名前缀顺序在模块根目录用 patch -p1 应用。

在项目根目录运行 bash patches/iup/verify.sh，将在临时目录重放补丁，并与 third_party/iup 逐文件比较。离线可传入原始模块目录作为唯一参数。升级时先在新上游验证并解决差异，再同步补丁与内置副本。不要修改 Go 模块缓存。
