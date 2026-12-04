package instancehost

import "golang.org/x/sys/windows"

func defaultWorkspaceRoot() (string, error) {
	root, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0)
	if err != nil {
		return "", err
	}
	return root + "\\FreeAgent 工作区", nil
}
