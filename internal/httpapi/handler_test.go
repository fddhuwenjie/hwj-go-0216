package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/huwenjie/hwj-go-0216/internal/fleet"
)

func testHandler(t *testing.T) http.Handler {
	t.Helper()
	service, err := fleet.NewService(fleet.NewManualClock(time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)), 10*time.Minute, 35)
	if err != nil {
		t.Fatal(err)
	}
	return New(service)
}

func request(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}

func TestReservationHTTPFlow(t *testing.T) {
	handler := testHandler(t)
	if response := request(t, handler, http.MethodPost, "/v1/vehicles", `{"id":"bike-01","zones":["north"]}`); response.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", response.Code, response.Body.String())
	}
	if response := request(t, handler, http.MethodPost, "/v1/reservations", `{"id":"r1","vehicle_id":"bike-01","zone":"north"}`); response.Code != http.StatusCreated {
		t.Fatalf("reserve: %d %s", response.Code, response.Body.String())
	}
	if response := request(t, handler, http.MethodPost, "/v1/reservations/r1/pickup", `{}`); response.Code != http.StatusOK {
		t.Fatalf("pickup: %d %s", response.Code, response.Body.String())
	}
	response := request(t, handler, http.MethodPost, "/v1/reservations/r1/return", `{}`)
	if response.Code != http.StatusOK {
		t.Fatalf("return: %d %s", response.Code, response.Body.String())
	}
	var receipt fleet.Receipt
	if err := json.Unmarshal(response.Body.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.ReservationID != "r1" || receipt.AmountCents != 35 {
		t.Fatalf("receipt = %#v", receipt)
	}
}

func TestHTTPRejectsUnknownFieldsAndMapsConflicts(t *testing.T) {
	handler := testHandler(t)
	response := request(t, handler, http.MethodPost, "/v1/vehicles", `{"id":"bike-01","zones":["north"],"extra":true}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d", response.Code)
	}
	if response := request(t, handler, http.MethodPost, "/v1/vehicles", `{"id":"bike-01","zones":["north"]}`); response.Code != http.StatusCreated {
		t.Fatal(response.Body.String())
	}
	response = request(t, handler, http.MethodPost, "/v1/vehicles", `{"id":"bike-01","zones":["north"]}`)
	if response.Code != http.StatusConflict {
		t.Fatalf("duplicate status = %d", response.Code)
	}
}

func TestHTTPRejectsTrailingJSONValue(t *testing.T) {
	handler := testHandler(t)
	response := request(t, handler, http.MethodPost, "/v1/vehicles", `{"id":"bike-01","zones":["north"]} {"id":"bike-02","zones":["south"]}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("trailing JSON status = %d, body = %s", response.Code, response.Body.String())
	}
	response = request(t, handler, http.MethodPost, "/v1/vehicles", `{"id":"bike-01","zones":["north"]}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("first rejected request changed state: %d %s", response.Code, response.Body.String())
	}
}
