// Command hyprland_location observes the active Wayland compositor once.
// It does not acquire input devices, move the pointer, or start a portal.
package main

import (
	"fmt"
	"log"
	"runtime"

	"go.izoone.com/robotgo"
)

func main() {
	if runtime.GOOS != "linux" || robotgo.DetectDisplayServer() != robotgo.DisplayServerWayland {
		log.Fatal("this example requires a Linux Wayland session")
	}
	x, y, err := robotgo.LocationE()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%d %d\n", x, y)
}
