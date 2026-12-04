package main

import "github.com/endview/freeagent/internal/publicweb"

func hostAdministrator(data string) (string, string, error) {
	id, epoch, release, err := publicweb.LockAdministrator(data)
	if release != nil {
		release()
	}
	return id, epoch, err
}
