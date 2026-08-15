package fleet

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

func newTestService(t *testing.T) (*Service, *ManualClock) {
	t.Helper()
	clock := NewManualClock(time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC))
	service, err := NewService(clock, 10*time.Minute, 35)
	if err != nil {
		t.Fatal(err)
	}
	return service, clock
}

func TestConcurrentReservationHasOneWinner(t *testing.T) {
	service, _ := newTestService(t)
	if _, err := service.RegisterVehicle("bike-01", []string{"north"}); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 16)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := service.Reserve(fmt.Sprintf("reservation-%02d", i), "bike-01", "north")
			results <- err
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	winners := 0
	for err := range results {
		if err == nil {
			winners++
			continue
		}
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if winners != 1 {
		t.Fatalf("winners = %d, want 1", winners)
	}
}

func TestExpiredReservationReleasesVehicle(t *testing.T) {
	service, clock := newTestService(t)
	if _, err := service.RegisterVehicle("bike-01", []string{"north"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Reserve("r1", "bike-01", "north"); err != nil {
		t.Fatal(err)
	}
	clock.Advance(10 * time.Minute)
	if _, err := service.Reserve("r2", "bike-01", "north"); err != nil {
		t.Fatalf("reserve after expiry: %v", err)
	}
	if _, err := service.Pickup("r1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired pickup error = %v", err)
	}
}

func TestReturnIsIdempotentAndRoundsUpFee(t *testing.T) {
	service, clock := newTestService(t)
	if _, err := service.RegisterVehicle("bike-01", []string{"north"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Reserve("r1", "bike-01", "north"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Pickup("r1"); err != nil {
		t.Fatal(err)
	}
	clock.Advance(61 * time.Second)
	first, err := service.Return("r1")
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Hour)
	second, err := service.Return("r1")
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("repeated receipt changed: %#v != %#v", first, second)
	}
	if first.Minutes != 2 || first.AmountCents != 70 {
		t.Fatalf("receipt = %#v", first)
	}
}

func TestAvailableVehiclesAreStableAndPaginated(t *testing.T) {
	service, _ := newTestService(t)
	for _, id := range []string{"bike-c", "bike-a", "bike-b"} {
		if _, err := service.RegisterVehicle(id, []string{"north", "north"}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := service.ListAvailable("north", "", 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{first.Vehicles[0].ID, first.Vehicles[1].ID}; got[0] != "bike-a" || got[1] != "bike-b" || first.NextCursor != "bike-b" {
		t.Fatalf("first page = %#v", first)
	}
	second, err := service.ListAvailable("north", first.NextCursor, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Vehicles) != 1 || second.Vehicles[0].ID != "bike-c" || second.NextCursor != "" {
		t.Fatalf("second page = %#v", second)
	}
}

func TestStateOrderRejectsInvalidCommands(t *testing.T) {
	service, _ := newTestService(t)
	if _, err := service.RegisterVehicle("bike-01", []string{"north"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Return("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("return error = %v", err)
	}
	if _, err := service.Reserve("r1", "bike-01", "north"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PauseVehicle("bike-01"); !errors.Is(err, ErrConflict) {
		t.Fatalf("pause error = %v", err)
	}
	if _, err := service.Return("r1"); !errors.Is(err, ErrConflict) {
		t.Fatalf("early return error = %v", err)
	}
}

func TestReturnedVehicleDoesNotShareZoneSlice(t *testing.T) {
	service, _ := newTestService(t)
	vehicle, err := service.RegisterVehicle("bike-01", []string{"north"})
	if err != nil {
		t.Fatal(err)
	}
	vehicle.Zones[0] = "south"
	page, err := service.ListAvailable("north", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Vehicles) != 1 || page.Vehicles[0].Zones[0] != "north" {
		t.Fatalf("caller mutated stored zones: %#v", page)
	}
}

// Mutating the returned reservation's PickedUpAt must not affect the service's
// internal trip state. Otherwise a caller that adjusts the timestamp for display
// could make the subsequent return fail with "clock moved backwards".
func TestReturnedReservationPickedUpAtIsIsolated(t *testing.T) {
	service, clock := newTestService(t)
	if _, err := service.RegisterVehicle("bike-01", []string{"north"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Reserve("r1", "bike-01", "north"); err != nil {
		t.Fatal(err)
	}
	pickedUp, err := service.Pickup("r1")
	if err != nil {
		t.Fatal(err)
	}
	original := *pickedUp.PickedUpAt
	// Caller rewrites the returned timestamp (e.g. to show an estimated time).
	*pickedUp.PickedUpAt = pickedUp.PickedUpAt.Add(2 * time.Hour)
	pickedUp.ReservedAt = pickedUp.ReservedAt.Add(2 * time.Hour)
	pickedUp.ExpiresAt = pickedUp.ExpiresAt.Add(2 * time.Hour)

	clock.Advance(5 * time.Minute)
	receipt, err := service.Return("r1")
	if err != nil {
		t.Fatalf("return after caller mutation failed: %v", err)
	}
	// Billing uses the original pickup time and the 5-minute advance, rounded up.
	if receipt.StartedAt != original {
		t.Fatalf("receipt StartedAt = %v, want %v", receipt.StartedAt, original)
	}
	if receipt.Minutes != 5 || receipt.AmountCents != 175 {
		t.Fatalf("receipt = %#v, want minutes=5 amount_cents=175", receipt)
	}
	// Idempotent return keeps the same isolated receipt.
	again, err := service.Return("r1")
	if err != nil {
		t.Fatalf("idempotent return failed: %v", err)
	}
	if again != receipt {
		t.Fatalf("idempotent receipt changed: %#v != %#v", again, receipt)
	}
}

// Picking up the same reservation twice returns independent snapshots whose
// mutation cannot reach the stored trip state.
func TestRepeatedPickupSnapshotsAreIsolated(t *testing.T) {
	service, _ := newTestService(t)
	if _, err := service.RegisterVehicle("bike-01", []string{"north"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Reserve("r1", "bike-01", "north"); err != nil {
		t.Fatal(err)
	}
	first, err := service.Pickup("r1")
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Pickup("r1")
	if err != nil {
		t.Fatal(err)
	}
	if first.PickedUpAt == second.PickedUpAt {
		t.Fatalf("repeated pickup shared PickedUpAt pointer")
	}
	*first.PickedUpAt = first.PickedUpAt.Add(-time.Hour)
	if !second.PickedUpAt.Equal(first.PickedUpAt.Add(time.Hour)) {
		t.Fatalf("mutating first snapshot changed second snapshot")
	}
}
