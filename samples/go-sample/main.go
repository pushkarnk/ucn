package main

import (
	"log"
	"net/http"
	"os"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("go-sample listening on port %s", port)
	log.Fatal(http.ListenAndServe(":"+port, newApp()))
}
