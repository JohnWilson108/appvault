//go:build !windows

package app

import (
	"os"
	"os/signal"
	"syscall"
)

func hideConsole() {}

func notifyError(title, body string) {
	os.Stderr.WriteString(title + ": " + body + "\n")
}

func isFile(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

func waitForInterrupt() {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
}
