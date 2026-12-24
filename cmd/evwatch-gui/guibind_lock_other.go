//go:build !darwin

package main

func acquireGUILock() (func(), bool) { return func() {}, true }
