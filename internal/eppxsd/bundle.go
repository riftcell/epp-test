package eppxsd

import (
	"embed"
	"encoding/xml"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed schemas
var schemasFS embed.FS

// bundleRoots lists every embedded schema document. The IANA imports carry no
// schemaLocation, so all roots must be passed to the loader explicitly.
var bundleRoots = []string{
	"eppcom-1.0.xsd",
	"epp-1.0.xsd",
	"domain-1.0.xsd",
	"contact-1.0.xsd",
	"host-1.0.xsd",
	"secDNS-1.1.xsd",
	"rgp-1.0.xsd",
	"rfc8748_fee_extension.xsd",
	"ext_domainrobot.xsd",
}

// bundleFS returns the embedded schemas directory.
func bundleFS() fs.FS {
	sub, err := fs.Sub(schemasFS, "schemas")
	if err != nil {
		panic(err) // embedded directory always exists
	}
	return sub
}

// targetNamespace reads the targetNamespace attribute of a schema document.
func targetNamespace(fsys fs.FS, name string) (string, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return "", fmt.Errorf("open schema %s: %w", name, err)
	}
	defer f.Close() //nolint:errcheck // read-only schema file
	dec := xml.NewDecoder(f)
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("read schema %s: %w", name, err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			for _, a := range se.Attr {
				if a.Name.Local == "targetNamespace" && !strings.Contains(a.Name.Space, "xmlns") {
					return a.Value, nil
				}
			}
			return "", nil
		}
	}
}
