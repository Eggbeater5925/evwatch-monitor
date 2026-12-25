package core

import (
	"context"
	"testing"

	"evwatch/internal/config"
)

func TestChargerAdapterRegistryCoversAllBoundPlatforms(t *testing.T) {
	for _, p := range []string{"tower", "pile", "huiming", "chargeland", "lfcharge"} {
		a, ok := ChargerAdapterFor(p)
		if !ok || a.Platform() != p || a.Label() == "" {
			t.Fatalf("adapter missing for %s: ok=%v", p, ok)
		}
	}
	if _, ok := ChargerAdapterFor("no-such-platform"); ok {
		t.Fatal("unknown platform must not resolve")
	}
}

type fakeChargerAdapter struct{ called bool }

func (f *fakeChargerAdapter) Platform() string { return "fake" }
func (f *fakeChargerAdapter) Label() string    { return "假桩" }
func (f *fakeChargerAdapter) ActiveOrder(ctx context.Context, app *App, acc *config.Account) (*TailgOrderInfo, error) {
	f.called = true
	return &TailgOrderInfo{OrderID: "F-1"}, nil
}
func (f *fakeChargerAdapter) StopOrder(ctx context.Context, app *App, acc *config.Account, o *TailgOrderInfo) error {
	return nil
}

func TestChargerAdapterCanBeRegisteredWithoutCoreChange(t *testing.T) {
	f := &fakeChargerAdapter{}
	registerChargerAdapter(f)
	defer delete(chargerAdapters, "fake")
	a, ok := ChargerAdapterFor("fake")
	if !ok {
		t.Fatal("fake adapter not registered")
	}
	got, err := a.ActiveOrder(nil, nil, nil)
	if err != nil || got == nil || got.OrderID != "F-1" || !f.called {
		t.Fatalf("fake adapter not called: %+v %v", got, err)
	}
}
