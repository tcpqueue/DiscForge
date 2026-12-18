package main

func mount(p string, unmount bool) (string, error) {
	return "Windows 由系统自动挂载光盘，请在文件资源管理器中查看 " + p, nil
}
