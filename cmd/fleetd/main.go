package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"github.com/huwenjie/hwj-go-0216/internal/fleet"
	"github.com/huwenjie/hwj-go-0216/internal/httpapi"
)

func main() {
	service, err := fleet.NewService(fleet.RealClock{}, 10*time.Minute, 35)
	if err != nil {
		log.Fatal(err)
	}
	address := os.Getenv("FLEET_ADDR")
	if address == "" {
		address = ":8080"
	}
	server := &http.Server{Addr: address, Handler: httpapi.New(service), ReadHeaderTimeout: 5 * time.Second}
	log.Printf("fleet service listening on %s", address)
	log.Fatal(server.ListenAndServe())
}
