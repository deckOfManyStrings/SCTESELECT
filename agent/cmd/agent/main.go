// Command agent is the SCTE Monitor & Fixer media agent.
//
// It gets its feeds from the control plane, receives each feed over SRT,
// decodes every SCTE-35 cue, serves the stream unchanged on an SRT
// listener, and reports cues, breaks, stats and heartbeats back.
//
// Environment:
//
//	AGENT_TOKEN       agent token (from the control plane)               required
//	SCTE_API_URL      functions endpoint, e.g.
//	                  http://127.0.0.1:54321/functions/v1                 required
//	SCTE_STATE_DIR    config cache and event queue (default ./state)
//	SCTE_LOG_LEVEL    debug | info | warn | error (default info)
//
//	agent            run
//	agent -version   print the version
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/app"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/srtio"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/version"
)

func main() {
	os.Exit(run())
}

func run() int {
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(version.String())
		return 0
	}

	var level slog.Level
	if err := level.UnmarshalText([]byte(envOr("SCTE_LOG_LEVEL", "info"))); err != nil {
		fmt.Fprintf(os.Stderr, "agent: SCTE_LOG_LEVEL: %v\n", err)
		return 2
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)

	a, err := app.New(app.Options{
		APIURL:   os.Getenv("SCTE_API_URL"),
		Token:    os.Getenv("AGENT_TOKEN"),
		StateDir: envOr("SCTE_STATE_DIR", "state"),
		Version:  version.Version,
		Log:      log,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "agent: %v\n", err)
		fmt.Fprintln(os.Stderr, "agent: copy agent/.env.example to agent/.env.local, then: set -a; . ./.env.local; set +a")
		return 2
	}
	log.Info("agent starting", "event", "agent_starting", "version", version.String(),
		"api_url", os.Getenv("SCTE_API_URL"), "state_dir", envOr("SCTE_STATE_DIR", "state"))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srtio.Init()
	defer srtio.Cleanup()

	a.Run(ctx)
	return 0
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
