package harness

import "golang.org/x/sys/windows"

func confirmDesktopAccess(prompt string) bool {
	text, err := windows.UTF16PtrFromString("DSH 请求操作本机应用：\n\n" + prompt + "\n\n是否允许本次访问？")
	if err != nil {
		return false
	}
	title, _ := windows.UTF16PtrFromString("FreeAgent · 本机桌面授权")
	result, err := windows.MessageBox(0, text, title, windows.MB_YESNO|windows.MB_ICONWARNING|windows.MB_DEFBUTTON2)
	const idYes = 6 // Win32 IDYES
	return err == nil && result == idYes
}
