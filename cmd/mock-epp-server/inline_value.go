package main

import (
	"encoding/base64"
	"fmt"
	"strings"
)

// decodeInlineOrBase64 returns v as inline YAML text, or base64-decoded when v looks like base64.
// A value containing ':', a newline, '{' or a space is inline. An empty value yields nil, nil.
// setting names the flag/env var in errors; the value itself is never echoed.
func decodeInlineOrBase64(setting, v string) ([]byte, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	if strings.ContainsAny(v, ":\n{ ") {
		return []byte(v), nil
	}
	b, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		var err2 error
		if b, err2 = base64.RawStdEncoding.DecodeString(v); err2 != nil {
			return nil, fmt.Errorf("%s: value is neither inline YAML (no ':' found) nor valid base64: %w", setting, err)
		}
	}
	return b, nil
}
