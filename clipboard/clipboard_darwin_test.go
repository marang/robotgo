//go:build darwin

package clipboard

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func installPasteboardFixtures(t *testing.T, copyScript, pasteScript string) {
	t.Helper()
	dir := t.TempDir()
	// Neither operation can fall through to a system pasteboard command.
	t.Setenv("PATH", dir)
	for name, script := range map[string]string{"pbcopy": copyScript, "pbpaste": pasteScript} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nset -eu\n"+script), 0700); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDarwinClipboardUTF8Locale(t *testing.T) {
	t.Setenv("LANG", "C")
	t.Setenv("LC_CTYPE", "C")
	t.Setenv("LC_ALL", "POSIX")
	path := filepath.Join(t.TempDir(), "synthetic-text")
	t.Setenv("ROBOTGO_TEST_PASTEBOARD", path)
	const checkLocale = `[ "$LC_ALL" = en_US.UTF-8 ] && [ "$LANG" = en_US.UTF-8 ] || exit 23
`
	installPasteboardFixtures(t,
		checkLocale+`exec /bin/cat > "$ROBOTGO_TEST_PASTEBOARD"`,
		checkLocale+`exec /bin/cat "$ROBOTGO_TEST_PASTEBOARD"`)

	const want = "日本語 e\u0301 ☃🚀\r\n\n"
	if err := WriteAllContext(t.Context(), want); err != nil {
		t.Fatalf("fake pbcopy: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != want {
		t.Fatalf("fake pbcopy received %q, error %v; want %q", data, err, want)
	}
	got, err := ReadAllContext(t.Context())
	if err != nil || got != want {
		t.Fatalf("fake pbpaste returned %q, error %v; want %q", got, err, want)
	}
	if os.Getenv("LANG") != "C" || os.Getenv("LC_CTYPE") != "C" || os.Getenv("LC_ALL") != "POSIX" {
		t.Error("clipboard commands changed the parent's locale")
	}
}

func TestDarwinClipboardCommandErrors(t *testing.T) {
	installPasteboardFixtures(t, "exit 37", "exit 37")
	for name, run := range map[string]func(context.Context) error{
		"pbcopy":  func(ctx context.Context) error { return WriteAllContext(ctx, "fixture") },
		"pbpaste": func(ctx context.Context) error { _, err := ReadAllContext(ctx); return err },
	} {
		t.Run(name, func(t *testing.T) {
			var exitErr *exec.ExitError
			if err := run(t.Context()); !errors.As(err, &exitErr) || exitErr.ExitCode() != 37 {
				t.Errorf("command failure = %v, want exit 37", err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if err := run(ctx); !errors.Is(err, context.Canceled) {
				t.Errorf("already-canceled command = %v, want context.Canceled", err)
			}
		})
	}
}
