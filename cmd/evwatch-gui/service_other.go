//go:build !darwin

package main

func (a *app) refreshServiceNote() {}

func (a *app) toggleSystemService(uctx interface{ Post(func()) }) {}
