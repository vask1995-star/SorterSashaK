package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"drilling-dispatcher/internal/web"
)

func main() {
	srv, err := web.New()
	if err != nil {
		fatal(err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fatal(err)
	}
	url := "http://" + ln.Addr().String()

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatal(err)
		}
	}()

	openBrowser(url)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	select {
	case <-stop:
	case <-srv.ShutdownSignal():
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
}

// openBrowser prefers a chromeless Edge window and falls back to the default browser.
func openBrowser(url string) {
	if err := exec.Command("cmd", "/c", "start", "", "msedge", "--app="+url).Start(); err == nil {
		return
	}
	_ = exec.Command("cmd", "/c", "start", "", url).Start()
}

// fatal reports startup failures to a log file: the GUI build has no console.
func fatal(err error) {
	log.SetFlags(0)
	log.SetPrefix("Korin+ DrillingDispatcher: ")
	log.Println(err)
	if exe, exeErr := os.Executable(); exeErr == nil {
		path := filepath.Join(filepath.Dir(exe), "launcher-error.log")
		_ = os.WriteFile(path, []byte(err.Error()+"\n"), 0o644)
	}
	os.Exit(1)
}
