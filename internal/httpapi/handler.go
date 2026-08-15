package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/huwenjie/hwj-go-0216/internal/fleet"
)

type Handler struct {
	service *fleet.Service
}

func New(service *fleet.Service) http.Handler {
	return &Handler{service: service}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	path := strings.Trim(r.URL.Path, "/")
	parts := strings.Split(path, "/")
	if r.Method == http.MethodGet && path == "healthz" {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	if len(parts) < 2 || parts[0] != "v1" {
		writeError(w, http.StatusNotFound, "route not found")
		return
	}
	switch {
	case r.Method == http.MethodPost && path == "v1/vehicles":
		h.registerVehicle(w, r)
	case r.Method == http.MethodGet && path == "v1/vehicles":
		h.listVehicles(w, r)
	case len(parts) == 4 && parts[1] == "vehicles" && r.Method == http.MethodPut && parts[3] == "zones":
		h.setZones(w, r, parts[2])
	case len(parts) == 4 && parts[1] == "vehicles" && r.Method == http.MethodPost && parts[3] == "pause":
		h.pause(w, parts[2])
	case len(parts) == 4 && parts[1] == "vehicles" && r.Method == http.MethodPost && parts[3] == "resume":
		h.resume(w, parts[2])
	case r.Method == http.MethodPost && path == "v1/reservations":
		h.reserve(w, r)
	case len(parts) == 4 && parts[1] == "reservations" && r.Method == http.MethodPost && parts[3] == "pickup":
		h.pickup(w, parts[2])
	case len(parts) == 4 && parts[1] == "reservations" && r.Method == http.MethodPost && parts[3] == "return":
		h.returnVehicle(w, parts[2])
	default:
		writeError(w, http.StatusNotFound, "route not found")
	}
}

func (h *Handler) registerVehicle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID    string   `json:"id"`
		Zones []string `json:"zones"`
	}
	if !decode(w, r, &body) {
		return
	}
	result, err := h.service.RegisterVehicle(body.ID, body.Zones)
	respond(w, http.StatusCreated, result, err)
}

func (h *Handler) setZones(w http.ResponseWriter, r *http.Request, id string) {
	var body struct {
		Zones []string `json:"zones"`
	}
	if !decode(w, r, &body) {
		return
	}
	result, err := h.service.SetVehicleZones(id, body.Zones)
	respond(w, http.StatusOK, result, err)
}

func (h *Handler) listVehicles(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		limit = parsed
	}
	result, err := h.service.ListAvailable(r.URL.Query().Get("zone"), r.URL.Query().Get("cursor"), limit)
	respond(w, http.StatusOK, result, err)
}

func (h *Handler) reserve(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID        string `json:"id"`
		VehicleID string `json:"vehicle_id"`
		Zone      string `json:"zone"`
	}
	if !decode(w, r, &body) {
		return
	}
	result, err := h.service.Reserve(body.ID, body.VehicleID, body.Zone)
	respond(w, http.StatusCreated, result, err)
}

func (h *Handler) pickup(w http.ResponseWriter, id string) {
	result, err := h.service.Pickup(id)
	respond(w, http.StatusOK, result, err)
}

func (h *Handler) returnVehicle(w http.ResponseWriter, id string) {
	result, err := h.service.Return(id)
	respond(w, http.StatusOK, result, err)
}

func (h *Handler) pause(w http.ResponseWriter, id string) {
	result, err := h.service.PauseVehicle(id)
	respond(w, http.StatusOK, result, err)
}

func (h *Handler) resume(w http.ResponseWriter, id string) {
	result, err := h.service.ResumeVehicle(id)
	respond(w, http.StatusOK, result, err)
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

func respond(w http.ResponseWriter, successStatus int, value any, err error) {
	if err == nil {
		writeJSON(w, successStatus, value)
		return
	}
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, fleet.ErrInvalid), errors.Is(err, fleet.ErrReservationTTL):
		status = http.StatusBadRequest
	case errors.Is(err, fleet.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, fleet.ErrConflict):
		status = http.StatusConflict
	}
	writeError(w, status, err.Error())
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSONStatus(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	writeJSONStatus(w, status, value)
}

func writeJSONStatus(w http.ResponseWriter, status int, value any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
