//go:build darwin && darwinintegration

package robotgo

import (
	"errors"
	"fmt"
	"os"
	"testing"
)

func exerciseDarwinOwnedMoveClick(t *testing.T, fixture *darwinWindowFixture, x, y int) {
	t.Helper()
	if sha := os.Getenv("GITHUB_SHA"); os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("GITHUB_REPOSITORY") != "marang/robotgo" || sha == "" || os.Getenv("GITHUB_REF") != "refs/heads/ci/entire/"+sha {
		t.Skip("checked clicks require a disposable immutable runner and the owned AppKit fixture")
	}
	defer func() {
		if _, err := fmt.Fprintln(fixture.input, "disarm-click"); err != nil || !fixture.output.Scan() || fixture.output.Text() != "ok" {
			t.Error("could not disarm the owned click fixture")
		}
	}()
	for i, targetX := range []int{x + 1, x} {
		start := x
		if i == 1 {
			start++
		}
		if gotX, gotY, err := LocationE(); err != nil || gotX != start || gotY != y {
			t.Fatal("cursor left the owned points")
		}
		fixture.checkPointerPoint(t, start, y)
		if _, err := fmt.Fprintf(fixture.input, "arm-click %d %d\n", targetX, y); err != nil {
			t.Fatal(err)
		}
		if !fixture.output.Scan() || fixture.output.Text() != "owned" {
			t.Fatal("target not exclusively owned and idle")
		}
		count := 1
		var err error
		if i == 0 {
			err = MoveClickE(targetX, y, "left")
		} else {
			count = 2
			err = MovesClickE(targetX, y, "left", true)
		}
		if err != nil {
			if errors.Is(err, ErrInputReleasePending) {
				if releaseErr := MouseUp("left"); releaseErr != nil {
					t.Errorf("release fixture's owned click: %v", releaseErr)
				}
			}
			t.Fatal(err)
		}
		fixture.waitForState(t, "checked click at owned point", func(s darwinWindowFixtureState) bool {
			if s.WrongClick || s.ClickDown > count || s.ClickUp > count {
				t.Fatal("unexpected target, order or click count at owned fixture")
			}
			return s.ClickDown == count && s.ClickUp == count
		})
	}
}
