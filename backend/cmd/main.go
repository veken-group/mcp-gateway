package main

import (
	"log"
	"time"
)

func run() error {
	startTime := time.Now()
	server, cleanup, err := InitHttpServer()
	if err != nil {
		return err
	}
	defer cleanup()
	return server.Run(startTime)
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
