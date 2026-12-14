package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"agybridge/internal/server"
)

func main() {
	key := os.Getenv("AGYBRIDGE_API_KEY")
	os.Unsetenv("AGYBRIDGE_API_KEY")
	addr := os.Getenv("AGYBRIDGE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:7779"
	}
	app, err := server.New(key)
	if err != nil {
		log.Fatal(err)
	}
	server := http.Server{Addr: addr, Handler: app, ReadTimeout: 30 * time.Second}
	log.Printf("AgyBridge listening on http://%s/v1", server.Addr)
	err = server.ListenAndServe()
	app.Close()
	log.Fatal(err)
}
