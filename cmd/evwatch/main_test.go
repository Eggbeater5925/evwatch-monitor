package main

import (
	"reflect"
	"testing"
)

func TestStripAccountArg(t *testing.T) {
	cliAccountKey, cliAccountPlatform = "", ""
	got := stripAccountArg("tower", []string{"status", "--account", "13900000002"})
	if !reflect.DeepEqual(got, []string{"status"}) || cliAccountKey != "13900000002" || cliAccountPlatform != "tower" {
		t.Fatalf("got=%v key=%q plat=%q", got, cliAccountKey, cliAccountPlatform)
	}
	cliAccountKey = ""
	got = stripAccountArg("pile", []string{"--account=小号", "watch", "--once"})
	if !reflect.DeepEqual(got, []string{"watch", "--once"}) || cliAccountKey != "小号" || cliAccountPlatform != "pile" {
		t.Fatalf("got=%v key=%q", got, cliAccountKey)
	}
}
