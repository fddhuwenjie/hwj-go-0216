package fleet

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalid        = errors.New("invalid request")
	ErrNotFound       = errors.New("not found")
	ErrConflict       = errors.New("state conflict")
	ErrReservationTTL = errors.New("reservation ttl must be positive")
)

type VehicleState string

const (
	StateAvailable VehicleState = "available"
	StateReserved  VehicleState = "reserved"
	StateInUse     VehicleState = "in_use"
	StatePaused    VehicleState = "paused"
)

type Vehicle struct {
	ID            string       `json:"id"`
	Zones         []string     `json:"zones"`
	State         VehicleState `json:"state"`
	ReservationID string       `json:"reservation_id,omitempty"`
}

type Reservation struct {
	ID         string     `json:"id"`
	VehicleID  string     `json:"vehicle_id"`
	Zone       string     `json:"zone"`
	ReservedAt time.Time  `json:"reserved_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	PickedUpAt *time.Time `json:"picked_up_at,omitempty"`
}

type Receipt struct {
	ReservationID string    `json:"reservation_id"`
	VehicleID     string    `json:"vehicle_id"`
	StartedAt     time.Time `json:"started_at"`
	ReturnedAt    time.Time `json:"returned_at"`
	Minutes       int64     `json:"minutes"`
	AmountCents   int64     `json:"amount_cents"`
}

type VehiclePage struct {
	Vehicles   []Vehicle `json:"vehicles"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

type Service struct {
	mu             sync.Mutex
	clock          Clock
	reservationTTL time.Duration
	ratePerMinute  int64
	vehicles       map[string]*Vehicle
	reservations   map[string]*Reservation
	receipts       map[string]Receipt
}

func NewService(clock Clock, reservationTTL time.Duration, ratePerMinute int64) (*Service, error) {
	if clock == nil || reservationTTL <= 0 || ratePerMinute <= 0 {
		return nil, fmt.Errorf("%w: clock, ttl and rate are required", ErrInvalid)
	}
	return &Service{
		clock: clock, reservationTTL: reservationTTL, ratePerMinute: ratePerMinute,
		vehicles: make(map[string]*Vehicle), reservations: make(map[string]*Reservation), receipts: make(map[string]Receipt),
	}, nil
}

func (s *Service) RegisterVehicle(id string, zones []string) (Vehicle, error) {
	id = strings.TrimSpace(id)
	cleanZones, err := normalizeZones(zones)
	if id == "" || err != nil {
		return Vehicle{}, fmt.Errorf("%w: vehicle id and zones are required", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.vehicles[id]; exists {
		return Vehicle{}, fmt.Errorf("%w: vehicle %s already exists", ErrConflict, id)
	}
	v := &Vehicle{ID: id, Zones: cleanZones, State: StateAvailable}
	s.vehicles[id] = v
	return cloneVehicle(v), nil
}

func (s *Service) SetVehicleZones(id string, zones []string) (Vehicle, error) {
	cleanZones, err := normalizeZones(zones)
	if err != nil {
		return Vehicle{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(s.clock.Now())
	v, ok := s.vehicles[id]
	if !ok {
		return Vehicle{}, fmt.Errorf("%w: vehicle %s", ErrNotFound, id)
	}
	if v.State != StateAvailable && v.State != StatePaused {
		return Vehicle{}, fmt.Errorf("%w: zones cannot change while vehicle is %s", ErrConflict, v.State)
	}
	v.Zones = cleanZones
	return cloneVehicle(v), nil
}

func (s *Service) ListAvailable(zone, cursor string, limit int) (VehiclePage, error) {
	zone = strings.TrimSpace(zone)
	if zone == "" || limit < 1 || limit > 100 {
		return VehiclePage{}, fmt.Errorf("%w: zone and limit between 1 and 100 are required", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(s.clock.Now())
	ids := make([]string, 0, len(s.vehicles))
	for id, v := range s.vehicles {
		if v.State == StateAvailable && contains(v.Zones, zone) && id > cursor {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	page := VehiclePage{Vehicles: make([]Vehicle, 0, min(limit, len(ids)))}
	for _, id := range ids[:min(limit, len(ids))] {
		page.Vehicles = append(page.Vehicles, cloneVehicle(s.vehicles[id]))
	}
	if len(ids) > limit {
		page.NextCursor = ids[limit-1]
	}
	return page, nil
}

func (s *Service) Reserve(reservationID, vehicleID, zone string) (Reservation, error) {
	reservationID = strings.TrimSpace(reservationID)
	vehicleID = strings.TrimSpace(vehicleID)
	zone = strings.TrimSpace(zone)
	if reservationID == "" || vehicleID == "" || zone == "" {
		return Reservation{}, fmt.Errorf("%w: reservation id, vehicle id and zone are required", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock.Now()
	s.expireLocked(now)
	if existing, ok := s.reservations[reservationID]; ok {
		if existing.VehicleID == vehicleID && existing.Zone == zone {
			return cloneReservation(existing), nil
		}
		return Reservation{}, fmt.Errorf("%w: reservation id already used", ErrConflict)
	}
	v, ok := s.vehicles[vehicleID]
	if !ok {
		return Reservation{}, fmt.Errorf("%w: vehicle %s", ErrNotFound, vehicleID)
	}
	if v.State != StateAvailable || !contains(v.Zones, zone) {
		return Reservation{}, fmt.Errorf("%w: vehicle %s is not available in zone %s", ErrConflict, vehicleID, zone)
	}
	r := &Reservation{ID: reservationID, VehicleID: vehicleID, Zone: zone, ReservedAt: now, ExpiresAt: now.Add(s.reservationTTL)}
	s.reservations[reservationID] = r
	v.State = StateReserved
	v.ReservationID = reservationID
	return cloneReservation(r), nil
}

func (s *Service) Pickup(reservationID string) (Reservation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clock.Now()
	s.expireLocked(now)
	r, ok := s.reservations[reservationID]
	if !ok {
		return Reservation{}, fmt.Errorf("%w: reservation %s", ErrNotFound, reservationID)
	}
	v := s.vehicles[r.VehicleID]
	if r.PickedUpAt != nil {
		return cloneReservation(r), nil
	}
	if v.State != StateReserved || v.ReservationID != reservationID {
		return Reservation{}, fmt.Errorf("%w: reservation is not active", ErrConflict)
	}
	pickedUpAt := now
	r.PickedUpAt = &pickedUpAt
	v.State = StateInUse
	return cloneReservation(r), nil
}

func (s *Service) Return(reservationID string) (Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if receipt, ok := s.receipts[reservationID]; ok {
		return receipt, nil
	}
	r, ok := s.reservations[reservationID]
	if !ok {
		return Receipt{}, fmt.Errorf("%w: reservation %s", ErrNotFound, reservationID)
	}
	if r.PickedUpAt == nil {
		return Receipt{}, fmt.Errorf("%w: reservation has not been picked up", ErrConflict)
	}
	v := s.vehicles[r.VehicleID]
	if v.State != StateInUse || v.ReservationID != reservationID {
		return Receipt{}, fmt.Errorf("%w: vehicle is not in use by reservation", ErrConflict)
	}
	returnedAt := s.clock.Now()
	elapsed := returnedAt.Sub(*r.PickedUpAt)
	if elapsed < 0 {
		return Receipt{}, fmt.Errorf("%w: clock moved backwards", ErrConflict)
	}
	minutes := int64((elapsed + time.Minute - 1) / time.Minute)
	if minutes < 1 {
		minutes = 1
	}
	receipt := Receipt{ReservationID: r.ID, VehicleID: r.VehicleID, StartedAt: *r.PickedUpAt, ReturnedAt: returnedAt, Minutes: minutes, AmountCents: minutes * s.ratePerMinute}
	s.receipts[reservationID] = receipt
	v.State = StateAvailable
	v.ReservationID = ""
	return receipt, nil
}

func (s *Service) PauseVehicle(id string) (Vehicle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(s.clock.Now())
	v, ok := s.vehicles[id]
	if !ok {
		return Vehicle{}, fmt.Errorf("%w: vehicle %s", ErrNotFound, id)
	}
	if v.State == StatePaused {
		return cloneVehicle(v), nil
	}
	if v.State != StateAvailable {
		return Vehicle{}, fmt.Errorf("%w: active vehicle cannot be paused", ErrConflict)
	}
	v.State = StatePaused
	return cloneVehicle(v), nil
}

func (s *Service) ResumeVehicle(id string) (Vehicle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.vehicles[id]
	if !ok {
		return Vehicle{}, fmt.Errorf("%w: vehicle %s", ErrNotFound, id)
	}
	if v.State == StateAvailable {
		return cloneVehicle(v), nil
	}
	if v.State != StatePaused {
		return Vehicle{}, fmt.Errorf("%w: only paused vehicles can resume", ErrConflict)
	}
	v.State = StateAvailable
	return cloneVehicle(v), nil
}

func (s *Service) expireLocked(now time.Time) {
	for _, r := range s.reservations {
		if r.PickedUpAt == nil && !now.Before(r.ExpiresAt) {
			v := s.vehicles[r.VehicleID]
			if v.State == StateReserved && v.ReservationID == r.ID {
				v.State = StateAvailable
				v.ReservationID = ""
			}
			delete(s.reservations, r.ID)
		}
	}
}

func normalizeZones(zones []string) ([]string, error) {
	set := make(map[string]struct{}, len(zones))
	for _, zone := range zones {
		zone = strings.TrimSpace(zone)
		if zone != "" {
			set[zone] = struct{}{}
		}
	}
	if len(set) == 0 {
		return nil, fmt.Errorf("%w: at least one zone is required", ErrInvalid)
	}
	result := make([]string, 0, len(set))
	for zone := range set {
		result = append(result, zone)
	}
	sort.Strings(result)
	return result, nil
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func cloneVehicle(v *Vehicle) Vehicle {
	copy := *v
	copy.Zones = append([]string(nil), v.Zones...)
	return copy
}

func cloneReservation(r *Reservation) Reservation {
	copy := *r
	if r.PickedUpAt != nil {
		pickedUpAt := *r.PickedUpAt
		copy.PickedUpAt = &pickedUpAt
	}
	return copy
}
