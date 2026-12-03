// Copyright (c) 2016-2025 AtomAI, All rights reserved.
//
// See the COPYRIGHT file at the top-level directory of this distribution and at
// https://github.com/go-vgo/robotgo/blob/master/LICENSE
//
// Licensed under the Apache License, Version 2.0 <LICENSE-APACHE or
// http://www.apache.org/licenses/LICENSE-2.0>
//
// This file may not be copied, modified, or distributed
// except according to those terms.

package main

import (
	"errors"
	"fmt"

	"go.izoone.com/robotgo"
	// "marang/robotgo"
)

func move() error {
	config := robotgo.GetRuntimeConfig()
	config.MouseDelay = 100
	if err := robotgo.SetRuntimeConfig(config); err != nil {
		return err
	}
	robotgo.Move(100, 200)
	robotgo.MoveRelative(10, -200)

	// move the mouse to 100, 200
	robotgo.Move(100, 200)

	// drag mouse with smooth
	if err := robotgo.DragSmoothE(10, 10); err != nil {
		if !errors.Is(err, robotgo.ErrNotSupported) {
			return err
		}
		fmt.Println("Checked drag unavailable on this backend:", err)
	} else {
		if err := robotgo.DragSmoothE(100, 200, 1.0, 100.0); err != nil {
			return err
		}
	}

	// smooth move the mouse to 100, 200
	if err := robotgo.MoveSmoothE(100, 200); err != nil {
		return err
	}
	if err := robotgo.MoveSmoothE(100, 200, 1.0, 100.0); err != nil {
		return err
	}
	if err := robotgo.MoveSmoothRelativeE(10, -100, 1.0, 30.0); err != nil {
		return err
	}

	for i := 0; i < 1080; i += 1000 {
		fmt.Println("i: ", i)
		// MoveMouse(800, i)
		robotgo.Move(800, i)
	}
	return nil
}

func click() {

	// click the left mouse button
	robotgo.Click()

	// click the right mouse button
	robotgo.Click("right", false)

	// double click the left mouse button
	robotgo.Click("left", true)
}

func get() {
	// gets the mouse coordinates
	x, y := robotgo.Location()
	fmt.Println("pos:", x, y)
	if x == 456 && y == 586 {
		fmt.Println("mouse...", "586")
	}

	robotgo.Move(x, y)
}

func toggleAndScroll() {
	// scrolls the mouse either up
	robotgo.ScrollDir(10, "up")
	robotgo.ScrollDir(10, "right")

	robotgo.Scroll(100, 10)
	robotgo.Scroll(0, -10)

	if err := robotgo.Toggle("left"); err != nil {
		fmt.Println(err)
	}
	if err := robotgo.Toggle("left", "up"); err != nil {
		fmt.Println(err)
	}

	// toggles the right mouse button
	if err := robotgo.Toggle("right"); err != nil {
		fmt.Println(err)
	}
	if err := robotgo.Toggle("right", "up"); err != nil {
		fmt.Println(err)
	}
}

func mouse() {
	////////////////////////////////////////////////////////////////////////////////
	// Control the mouse
	////////////////////////////////////////////////////////////////////////////////

	if err := move(); err != nil {
		fmt.Println("Mouse movement:", err)
		return
	}

	click()

	get()

	toggleAndScroll()
}

func main() {
	mouse()
}
