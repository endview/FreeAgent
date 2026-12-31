package roomcli

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type acpGeneration struct {
	home, dir, id string
	done          bool
	delegated     bool
}

func (a *acpGeneration) prepare(home, id string) {
	if home == "" || !agySessionID.MatchString(id) {
		return
	}
	dir := filepath.Join(".gemini", "antigravity-cli", "brain", id)
	root, err := os.OpenRoot(home)
	if err != nil {
		return
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), filepath.ToSlash(dir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return
	}
	for _, f := range entries {
		if imageName(f.Name()) {
			return
		}
	}
	a.home, a.dir = home, dir
}

func (a *acpGeneration) update(g *GeneratedImage, start bool, id, kind, name, title, status string, input, content json.RawMessage) error {
	if id == "" || len(id) > 512 || a.done || kind != "" && kind != "other" && kind != "edit" && kind != "image" {
		return ErrUnsafe
	}
	if start && name == "" {
		name = title
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "invoke_subagent":
		if !start && !a.delegated {
			return ErrUnsafe
		}
		a.delegated = true
	case "generate_image", "generate image", "image_generation", "image generation", "generating image":
		if a.delegated {
			return ErrUnsafe
		}
	case "":
		if start {
			return ErrUnsafe
		}
	default:
		return ErrUnsafe
	}
	if a.delegated && (start || len(input) > 0 && string(input) != "null") {
		var args struct{ TypeName string }
		if json.Unmarshal(input, &args) != nil || args.TypeName != "image-generator" {
			return ErrUnsafe
		}
	}
	if start {
		if a.id != "" {
			return ErrUnsafe
		}
		a.id = id
	}
	if id != a.id {
		return ErrUnsafe
	}
	switch status {
	case "failed":
		return ErrImageMissing
	case "completed":
		a.done = true
	case "", "pending", "in_progress":
	default:
		return ErrProtocol
	}
	return g.acpBlock(content)
}

func (a *acpGeneration) finish(g *GeneratedImage) error {
	if a.id != "" && !a.done {
		return ErrImageMissing
	}
	if len(g.Data) > 0 {
		return nil
	}
	if !a.done || a.home == "" {
		return ErrImageMissing
	}
	root, e := os.OpenRoot(a.home)
	if e != nil {
		return ErrImageMissing
	}
	defer root.Close()
	entries, e := fs.ReadDir(root.FS(), filepath.ToSlash(a.dir))
	if e != nil {
		return ErrImageMissing
	}
	var name string
	for _, entry := range entries {
		if !imageName(entry.Name()) {
			continue
		}
		if name != "" {
			return ErrImageMissing
		}
		name = entry.Name()
	}
	if name == "" {
		return ErrImageMissing
	}
	return g.file(a.home, a.dir, name)
}
