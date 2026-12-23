package eppxsd

import (
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// unionFS presents the embedded bundle and an extra directory as one filesystem.
// A name present in both resolves to the extra file (an extra file with the same
// basename as a bundled one wins by name, whether or not the namespaces match).
type unionFS struct {
	bundled, extra fs.FS
}

func (u unionFS) Open(name string) (fs.File, error) {
	if f, err := u.extra.Open(name); err == nil {
		return f, nil
	}
	return u.bundled.Open(name) //nolint:wrapcheck // fs.FS contract: callers expect the unwrapped *fs.PathError
}

// NewWithExtra builds a validator from the embedded bundle plus every *.xsd found in extra (top level only).
// A file whose targetNamespace equals a bundled schema's replaces that bundled file; overridden holds those namespaces.
// An extra file that fails to load returns an error naming the file. Without a schemaLocation, imports resolve
// because every bundled root is passed to the loader too. LoadOptions.Fetch is never set.
func NewWithExtra(extra fs.FS) (v Validator, overridden []string, err error) {
	entries, err := fs.ReadDir(extra, ".")
	if err != nil {
		return nil, nil, fmt.Errorf("eppxsd: read extra schema directory: %w", err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.EqualFold(path.Ext(e.Name()), ".xsd") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)

	bundled := bundleFS()
	u := unionFS{bundled: bundled, extra: extra}

	extraNS := map[string]string{} // namespace -> extra file
	for _, n := range names {
		ns, err := targetNamespace(extra, n)
		if err != nil {
			return nil, nil, fmt.Errorf("eppxsd: %s: %w", n, err)
		}
		if ns != "" {
			extraNS[ns] = n
		}
	}
	nameSet := map[string]bool{}
	for _, n := range names {
		nameSet[n] = true
	}
	bundledNS := map[string]string{} // namespace -> bundled root
	for _, r := range bundleRoots {
		if ns, err := targetNamespace(bundled, r); err == nil && ns != "" {
			bundledNS[ns] = r
		}
	}

	drop := map[string]bool{}
	for ns := range extraNS {
		if r, ok := bundledNS[ns]; ok {
			drop[r] = true
			overridden = append(overridden, ns)
		}
	}
	sort.Strings(overridden)

	roots := make([]string, 0, len(bundleRoots)+len(names))
	for _, r := range bundleRoots {
		if !drop[r] && !nameSet[r] {
			roots = append(roots, r)
		}
	}
	roots = append(roots, names...)

	b, err := newBackendFrom(u, roots)
	if err != nil {
		// Name the culprit: load each extra file alone beside the unmodified bundle.
		for _, n := range names {
			if _, e := newBackendFrom(u, append(append([]string(nil), roots[:len(roots)-len(names)]...), n)); e != nil {
				return nil, nil, fmt.Errorf("eppxsd: extra schema %s: %w", n, e)
			}
		}
		return nil, nil, fmt.Errorf("eppxsd: extra schemas: %w", err)
	}
	return b, overridden, nil
}
