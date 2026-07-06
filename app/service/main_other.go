//go:build !windows

// On non-Windows platforms (used only for development on Linux/macOS) the
// service has no SCM to attach to, so it simply runs in the foreground.
package main

import (
	"log"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	logf := func(f string, a ...any) { log.Printf(f, a...) }
	app, err := newApplication(logf)
	if err != nil {
		log.Fatalf("startup failed: %v", err)
	}
	if err := app.start(); err != nil {
		log.Fatalf("start failed: %v", err)
	}
	log.Printf("running in foreground; press Ctrl+C to stop")

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	log.Printf("shutting down...")
	app.stop()
}
