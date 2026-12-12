// SPDX-License-Identifier: Apache-2.0

// Package source keeps loader and fetcher path handling in sync.
package source

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var schemePrefix = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.\-]*://`)

// HasScheme reports whether s starts with a scheme followed by ://.
// A Windows drive letter alone does not count as a scheme.
func HasScheme(s string) bool {
	return schemePrefix.MatchString(s)
}

// FilePath decodes a file:// source, including relative paths such as
// file://catalog.yaml where url.Parse would treat the filename as a host.
func FilePath(s string) (string, error) {
	path, err := url.PathUnescape(strings.TrimPrefix(s, "file://"))
	if err != nil {
		return "", fmt.Errorf("invalid file URI %q: %w", s, err)
	}
	return path, nil
}
