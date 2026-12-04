package harness

import (
	"errors"
	"os"
	"path/filepath"
)

// CopyProviderTo is a trusted-host credential-layer operation. It never
// returns plaintext, copies ciphertext, or adds fields to the keys format.
// A stable destination name makes a lost response recoverable.
func (source *KeyStore) CopyProviderTo(target *KeyStore, ref, name, expected string) (KeyProfileView, error) {
	if source == nil || target == nil || !filepath.IsAbs(source.path) || !filepath.IsAbs(target.path) || source.path == target.path {
		return KeyProfileView{}, ErrPermissionDenied
	}
	if err := validateCopyFile(target.path, true); err != nil {
		return KeyProfileView{}, err
	}
	source = &KeyStore{path: source.path, copyGuard: true}
	target = &KeyStore{path: target.path, copyGuard: true}
	raw, err := source.profile(ref)
	if err != nil {
		return KeyProfileView{}, err
	}
	p := raw.View()
	if p.Protocol != KeyProtocolOpenAICompatible && p.Protocol != KeyProtocolAnthropic {
		return KeyProfileView{}, ErrPermissionDenied
	}
	if ProviderCopyRevision(p) != expected {
		return KeyProfileView{}, ErrApprovalChanged
	}
	// The host has reserved this name for this source revision and target ID.
	if prior, e := target.Find(name); e == nil {
		if prior.ID == p.ID || prior.BaseURL != p.BaseURL || prior.Protocol != p.Protocol || prior.Source != p.Source || prior.EnvName != p.EnvName {
			return KeyProfileView{}, ErrApprovalChanged
		}
		if prior.Source == KeySourceSaved {
			if _, e = target.Resolve(prior.ID); e != nil {
				return KeyProfileView{}, e
			}
		}
		return prior, nil
	} else if !errors.Is(e, ErrKeyNotFound) {
		return KeyProfileView{}, e
	}
	input := KeyInput{Name: name, BaseURL: p.BaseURL, Protocol: p.Protocol, Source: p.Source, EnvName: p.EnvName}
	if p.Source == KeySourceSaved {
		resolved, e := resolveKeyProfile(raw)
		if e != nil {
			return KeyProfileView{}, e
		}
		input.Secret = []byte(resolved.secret)
		defer clear(input.Secret)
	}
	out, err := target.Add(input)
	if err != nil {
		return KeyProfileView{}, err
	}
	if err = validateCopyFile(target.path, false); err != nil {
		return KeyProfileView{}, err
	}
	if out.Source == KeySourceSaved {
		if _, err = target.Resolve(out.ID); err != nil {
			return KeyProfileView{}, err
		}
	}
	return out, nil
}

func ProviderCopyRevision(p KeyProfileView) string { return contentHash(mustJSON(p)) }

func validateCopyFile(path string, missing bool) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) && missing {
		return validateCopyParents(filepath.Dir(path))
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("credential copy: ordinary private file required")
	}
	if err = validateCopyOwner(info, false); err != nil {
		return err
	}
	return validateCopyParents(filepath.Dir(path))
}

func validateCopyParents(path string) error {
	for {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("credential copy: ordinary private parent required")
		}
		if err = validateCopyOwner(info, true); err != nil {
			return err
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		path = parent
	}
}
