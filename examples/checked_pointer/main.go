// This example does not interact with a desktop unless -move is supplied.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"go.izoone.com/robotgo"
)

func main() {
	move := flag.Bool("move", false, "inject a small relative movement on your disposable test desktop")
	flag.Parse()
	if !*move {
		fmt.Println("No input sent. On a disposable test desktop, use -move to exercise MoveSmoothRelativeE.")
		return
	}
	if err := moveAndClose(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func moveAndClose() (err error) {
	if robotgo.GetRuntimeBackendInfo().DisplayServer == robotgo.DisplayServerWayland {
		// Only this example's devices/session are being closed. Preserve a
		// movement error even if teardown reports a second failure.
		defer func() { err = errors.Join(err, robotgo.CloseWaylandInputE()) }()
	}
	return robotgo.MoveSmoothRelativeE(4, 0, 0.0, 0.0)
}
