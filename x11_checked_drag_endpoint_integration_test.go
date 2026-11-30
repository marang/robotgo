//go:build linux && !cgo && x11integration && !wayland

package robotgo_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/jezek/xgb/xproto"
	"go.izoone.com/robotgo"
	"go.izoone.com/robotgo/internal/x11input"
)

type ownedPointerFixtureDialer struct {
	x11input.Dialer
	afterMotion func(x11input.Connection) error
}

func (d ownedPointerFixtureDialer) Dial(display string) (x11input.Connection, error) {
	c, err := d.Dialer.Dial(display)
	if err != nil {
		return nil, err
	}
	return &ownedPointerFixtureConn{c, d.afterMotion}, nil
}

type ownedPointerFixtureConn struct {
	x11input.Connection
	afterMotion func(x11input.Connection) error
}

func (c *ownedPointerFixtureConn) FakeInput(event, detail byte, root xproto.Window, x, y int16) error {
	err := c.Connection.FakeInput(event, detail, root, x, y)
	if err == nil && event == xproto.MotionNotify {
		return c.afterMotion(c.Connection)
	}
	return err
}

func TestPureGoX11CheckedReleaseAcrossScreens(t *testing.T) {
	privatePointerServer(t, func(h *x11InputHarness) {
		roots := xproto.Setup(h.conn).Roots
		if len(roots) != 2 {
			t.Fatal("requires two private Xvfb roots")
		}
		for _, closeGuardian := range []bool{false, true} {
			// A second fixture connection changes only this Xvfb's screen after
			// the real checked press/move and before its release or guardian cleanup.
			if err := xproto.WarpPointerChecked(h.conn, 0, h.root, 0, 0, 0, 0, x11WindowX+12, x11WindowY+12).Check(); err != nil {
				t.Fatal(err)
			}
			observed := false
			d := ownedPointerFixtureDialer{x11input.NewGuardianDialer(x11input.GuardianOptions{}), func(c x11input.Connection) error {
				if err := xproto.WarpPointerChecked(h.conn, 0, roots[1].Root, 0, 0, 0, 0, 5, 7).Check(); err != nil {
					return err
				}
				p, err := xproto.QueryPointer(h.conn, roots[1].Root).Reply()
				if err != nil || p == nil || !p.SameScreen || p.Mask&xproto.ButtonMask1 == 0 {
					return fmt.Errorf("did not move still-held fixture pointer to root two: %v", err)
				}
				observed = true
				if closeGuardian {
					return c.Close()
				}
				return nil
			}}
			b := x11input.New(x11input.Config{ResolveDisplay: func() (string, error) { return os.Getenv("DISPLAY"), nil }, Dialer: d})
			eventErr := b.Drag(x11WindowX+24, x11WindowY+18, x11input.ButtonLeft)
			if err := b.Close(); err != nil {
				t.Errorf("close fixture backend: %v", err)
			}
			p, err := xproto.QueryPointer(h.conn, roots[1].Root).Reply()
			stuck := err == nil && p != nil && p.Mask&xproto.ButtonMask1 != 0
			if stuck {
				h.fakeButton(1, false)
			}
			if !observed || eventErr == nil || err != nil || p == nil || stuck {
				t.Errorf("guardianClose=%t: observed cross-screen hold=%t, left depressed=%t, drag=%v query=%v", closeGuardian, observed, stuck, eventErr, err)
			}
		}
	})
}

func TestPureGoX11CheckedDragConfinement(t *testing.T) {
	privatePointerServer(t, func(h *x11InputHarness) {
		if err := robotgo.MoveE(x11WindowX+10, x11WindowY+10); err != nil {
			t.Fatal(err)
		}
		g, err := xproto.GrabPointer(h.conn, true, h.window, xproto.EventMaskButtonPress|xproto.EventMaskButtonRelease,
			xproto.GrabModeAsync, xproto.GrabModeAsync, h.window, 0, xproto.TimeCurrentTime).Reply()
		if err != nil || g == nil || g.Status != xproto.GrabStatusSuccess {
			t.Fatalf("confine fixture pointer: %v %v", g, err)
		}
		defer func() {
			if err := xproto.UngrabPointerChecked(h.conn, xproto.TimeCurrentTime).Check(); err != nil {
				t.Error(err)
			}
		}()
		x, y := x11WindowX+x11WindowWidth+30, x11WindowY+12
		for _, action := range []struct {
			name string
			run  func() error
		}{{"DragE", func() error { return robotgo.DragE(x, y, "left") }},
			{"DragSmoothE", func() error { return robotgo.DragSmoothE(x, y, 0.0, 0.0, 0) }}} {
			h.drainEvents()
			got := action.run()
			p, err := xproto.QueryPointer(h.conn, h.root).Reply()
			if got == nil || err != nil || p == nil || int(p.RootX) == x || p.Mask&xproto.ButtonMask1 != 0 {
				t.Errorf("%s falsely reported confinement success or left button held: %v (query=%v)", action.name, got, err)
			}
			assertButtonEvents(t, h.waitForButtonEvents(2), []x11ButtonEvent{{pressed: true, button: 1}, {button: 1}})
		}
	})
}
