package roomcli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Program stays on the Owner. The browser only sees Version and a short
// executable identifier, never the login generation or account fingerprint.
type Program struct {
	Version            string
	digest, generation string
}

func (v Program) Changed(previous string) bool {
	return !strings.HasPrefix(previous, v.digest+":")
}

func (v Program) ShortID() string {
	if len(v.digest) < 12 {
		return ""
	}
	return v.digest[:12]
}

// InspectProgram does not attach a managed login to an unapproved binary.
func (d Driver) InspectProgram(ctx context.Context, kind string) (Program, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	p, clean, e := resolve(kind)
	if e != nil {
		return Program{}, e
	}
	defer clean()
	v := Program{digest: binaryID(p)}
	if v.digest == "" {
		return Program{}, ErrPath
	}
	if d.Google != nil {
		if kind != Antigravity {
			return Program{}, ErrUnsafe
		}
		v.generation, _, e = d.Google.active()
	} else if d.Account != nil {
		if d.Account.Kind != kind {
			return Program{}, ErrUnsafe
		}
		_, v.generation, e = d.Account.binding()
	}
	if e != nil {
		return Program{}, e
	}
	v.Version, e = p.version(ctx)
	return v, e
}

// Reauthorize verifies the exact previewed installation. No prompt is sent.
func (d Driver) Reauthorize(ctx context.Context, kind string, v Program, prior string, save func(Status) error) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if d.Account != nil {
		if !d.Account.use.TryLock() {
			return ErrAccountBusy
		}
		defer d.Account.use.Unlock()
	}
	current, e := d.InspectProgram(ctx, kind)
	if e != nil {
		return e
	}
	if current != v {
		return ErrChanged
	}
	p, clean, e := resolve(kind)
	if e != nil {
		return e
	}
	defer clean()
	if binaryID(p) != v.digest {
		return ErrChanged
	}
	p.google = d.Google
	var original string
	if d.Account != nil {
		bound, id, err := d.Account.binding()
		if err != nil {
			return err
		}
		if id != v.generation || (bound != v.digest && !strings.HasPrefix(prior, bound+":")) {
			return ErrChanged
		}
		original = bound
		p.useAccount(filepath.Join(d.Account.directory(), "home"), id)
	}
	_, fp, e := p.invoke(ctx, v.digest, v.Version, "", "")
	if e != nil {
		return e
	}
	if fp == "" || binaryID(p) != v.digest {
		return ErrChanged
	}
	if d.Google != nil {
		generation, _, err := d.Google.active()
		if err != nil || generation != v.generation {
			return ErrChanged
		}
	}
	s := Status{Kind: kind, Version: v.Version, Ready: true, Fingerprint: fp}
	if d.Account == nil || original == v.digest {
		return save(s)
	}
	// Update only the local binding marker. The CLI owns its credentials.
	if err := d.Account.replaceBinding(original, v.digest, v.generation); err != nil {
		return err
	}
	if err := save(s); err != nil {
		if restore := d.Account.replaceBinding(v.digest, original, v.generation); restore != nil {
			return restore
		}
		return err
	}
	return nil
}

func (a *Account) replaceBinding(from, to, generation string) error {
	old, id, e := a.binding()
	if e != nil || old != from || id != generation {
		return ErrChanged
	}
	f, e := os.CreateTemp(a.directory(), ".binding-*")
	if e != nil {
		return ErrProfile
	}
	defer os.Remove(f.Name())
	_, e = f.WriteString(to + ":" + id)
	if closeErr := f.Close(); e != nil || closeErr != nil {
		return ErrProfile
	}
	if os.Rename(f.Name(), filepath.Join(a.directory(), "binding")) != nil {
		return ErrProfile
	}
	return nil
}
