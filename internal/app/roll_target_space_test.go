package app

import (
	"errors"
	"testing"
	"time"

	"arcticexpress/internal/domain"
	"arcticexpress/internal/store"
)

// rollFixture prepares a booking on VG-001 that is ready to be rolled to the
// next voyage, plus a second booking that already holds SP-004 on VG-002.
func rollFixture(t *testing.T) (svc *Service, rolled string, holder string, clock time.Time) {
	t.Helper()
	svc, base := setupService(t)

	first, err := svc.SubmitBooking(SubmitBookingRequest{
		ForwarderID: "FF-1", VoyageID: "VG-001",
		CargoType: "photovoltaic", Description: "PV modules",
		LoadType: "FCL", WeightKg: 20000,
		ContainerID: "CN-ROLL", SpaceID: "SP-001",
	})
	if err != nil {
		t.Fatalf("SubmitBooking (rolled cargo): %v", err)
	}
	if err := svc.ConfirmSpace(first.ID); err != nil {
		t.Fatalf("ConfirmSpace: %v", err)
	}
	if err := svc.ConfigureTemp(first.ID, "CN-ROLL", -10, 30, 15); err != nil {
		t.Fatalf("ConfigureTemp: %v", err)
	}

	second, err := svc.SubmitBooking(SubmitBookingRequest{
		ForwarderID: "FF-2", VoyageID: "VG-002",
		CargoType: "photovoltaic", Description: "PV modules next voyage",
		LoadType: "FCL", WeightKg: 21000,
		ContainerID: "CN-NEXT", SpaceID: "SP-004",
	})
	if err != nil {
		t.Fatalf("SubmitBooking (space holder): %v", err)
	}

	clock = base.Add(1 * time.Hour)
	svc.SetClock(func() time.Time { return clock })
	return svc, first.ID, second.ID, clock
}

func TestRollCargoRejectsSpaceHeldByAnotherBooking(t *testing.T) {
	svc, rolled, holder, _ := rollFixture(t)

	err := svc.HandleRollCargo(rolled, "SP-004")
	if err == nil {
		t.Fatal("rolling onto a space that another booking already holds must fail")
	}
	if !errors.Is(err, store.ErrSpaceUnavailable) {
		t.Fatalf("error = %v, want it to match store.ErrSpaceUnavailable", err)
	}

	got, err := svc.GetBooking(rolled)
	if err != nil {
		t.Fatalf("GetBooking: %v", err)
	}
	if got.SpaceID != "SP-001" {
		t.Fatalf("rolled booking space = %s, want it to stay SP-001", got.SpaceID)
	}
	if got.VoyageID != "VG-001" {
		t.Fatalf("rolled booking voyage = %s, want it to stay VG-001", got.VoyageID)
	}

	contested, err := svc.GetStore().GetSpace("SP-004")
	if err != nil {
		t.Fatalf("GetSpace SP-004: %v", err)
	}
	if contested.ReservedBy != holder {
		t.Fatalf("SP-004 reserved by %q, want it to stay with %q", contested.ReservedBy, holder)
	}

	old, err := svc.GetStore().GetSpace("SP-001")
	if err != nil {
		t.Fatalf("GetSpace SP-001: %v", err)
	}
	if old.Status == domain.SpaceStatusAvailable {
		t.Fatalf("SP-001 status = %s, want it not to be returned to the pool after a failed roll", old.Status)
	}
}

func TestRollCargoRejectsUnknownTargetSpace(t *testing.T) {
	svc, rolled, _, _ := rollFixture(t)

	err := svc.HandleRollCargo(rolled, "SP-DOES-NOT-EXIST")
	if err == nil {
		t.Fatal("rolling onto a space that does not exist must fail")
	}
	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("error = %v, want it to match store.ErrNotFound", err)
	}

	got, err := svc.GetBooking(rolled)
	if err != nil {
		t.Fatalf("GetBooking: %v", err)
	}
	if got.SpaceID != "SP-001" {
		t.Fatalf("rolled booking space = %s, want it to stay SP-001", got.SpaceID)
	}
	if got.VoyageID != "VG-001" {
		t.Fatalf("rolled booking voyage = %s, want it to stay VG-001", got.VoyageID)
	}

	old, err := svc.GetStore().GetSpace("SP-001")
	if err != nil {
		t.Fatalf("GetSpace SP-001: %v", err)
	}
	if old.Status == domain.SpaceStatusAvailable {
		t.Fatalf("SP-001 status = %s, want it not to be returned to the pool after a failed roll", old.Status)
	}
}

func TestRollCargoStillMovesCargoToAFreeSpace(t *testing.T) {
	svc, base := setupService(t)

	b, err := svc.SubmitBooking(SubmitBookingRequest{
		ForwarderID: "FF-1", VoyageID: "VG-001",
		CargoType: "photovoltaic", Description: "PV modules",
		LoadType: "FCL", WeightKg: 20000,
		ContainerID: "CN-ROLL", SpaceID: "SP-001",
	})
	if err != nil {
		t.Fatalf("SubmitBooking: %v", err)
	}
	if err := svc.ConfirmSpace(b.ID); err != nil {
		t.Fatalf("ConfirmSpace: %v", err)
	}
	if err := svc.ConfigureTemp(b.ID, "CN-ROLL", -10, 30, 15); err != nil {
		t.Fatalf("ConfigureTemp: %v", err)
	}

	clock := base.Add(1 * time.Hour)
	svc.SetClock(func() time.Time { return clock })

	if err := svc.HandleRollCargo(b.ID, "SP-004"); err != nil {
		t.Fatalf("HandleRollCargo onto a free space: %v", err)
	}

	got, _ := svc.GetBooking(b.ID)
	if got.VoyageID != "VG-002" || got.SpaceID != "SP-004" {
		t.Fatalf("booking = voyage %s / space %s, want VG-002 / SP-004", got.VoyageID, got.SpaceID)
	}
	if got.Status != domain.BookingStatusPendingLoading {
		t.Fatalf("status = %s, want pending_loading", got.Status)
	}

	newSpace, _ := svc.GetStore().GetSpace("SP-004")
	if newSpace.ReservedBy != b.ID {
		t.Fatalf("SP-004 reserved by %q, want %q", newSpace.ReservedBy, b.ID)
	}
	oldSpace, _ := svc.GetStore().GetSpace("SP-001")
	if oldSpace.Status != domain.SpaceStatusAvailable {
		t.Fatalf("SP-001 status = %s, want available after a successful roll", oldSpace.Status)
	}
}
