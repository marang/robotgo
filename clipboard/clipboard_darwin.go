// Copyright 2013 @atotto. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build darwin
// +build darwin

package clipboard

import (
	"context"
	"fmt"
	"os"
	"strings"

	commandpkg "go.izoone.com/robotgo/internal/command"
)

const (
	pasteCmdArgs     = "pbpaste"
	copyCmdArgs      = "pbcopy"
	pasteboardLocale = "en_US.UTF-8"
	pasteboardLang   = "LANG=" + pasteboardLocale
	pasteboardLCAll  = "LC_ALL=" + pasteboardLocale
)

func pasteboardEnvironment() []string {
	// os/exec uses the last value for duplicate keys; LC_ALL also overrides
	// any inherited LC_CTYPE. Scope both overrides to this child only.
	return append(os.Environ(), pasteboardLang, pasteboardLCAll)
}

func readAll() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultCommandTimeout)
	defer cancel()
	return readAllContext(ctx, SelectionClipboard)
}

func readAllContext(ctx context.Context, selection Selection) (string, error) {
	if selection != SelectionClipboard {
		return "", fmt.Errorf("clipboard: primary selection is unsupported on macOS")
	}
	out, err := commandpkg.OutputWithEnv(ctx, pasteboardEnvironment(), pasteCmdArgs)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", err
	}
	return string(out), nil
}

func writeAll(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), defaultCommandTimeout)
	defer cancel()
	return writeAllContext(ctx, text, SelectionClipboard)
}

func writeAllContext(ctx context.Context, text string, selection Selection) error {
	if selection != SelectionClipboard {
		return fmt.Errorf("clipboard: primary selection is unsupported on macOS")
	}
	if err := commandpkg.RunWithCleanup(ctx, strings.NewReader(text), pasteboardEnvironment(), nil, copyCmdArgs); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return err
	}
	return nil
}
