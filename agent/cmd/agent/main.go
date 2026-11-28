// Command agent is the SCTE Monitor & Fixer media agent.
//
// Phase 1: it reads one feed from a local YAML file, receives it over SRT,
// logs every SCTE-35 cue and break as JSON, and serves the stream unchanged
// on an SRT listener.
//
//	agent -config agent.yaml
//	agent -version
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/config"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/feed"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/srtio"
	"github.com/deckOfManyStrings/SCTESELECT/agent/internal/version"
)

func main() {
	os.Exit(run())
}

func run() int {
	cfgPath := flag.String("config", "agent.yaml", "path to the YAML config file")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version.String())
		return 0
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "agent: %v\n", err)
		if os.IsNotExist(err) {
			fmt.Fprintln(os.Stderr, "agent: copy agent.example.yaml to agent.yaml, or pass -config <file>")
		}
		return 2
	}

	var level slog.Level
	_ = level.UnmarshalText([]byte(cfg.LogLevel))
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(log)
	log.Info("agent starting", "event", "agent_starting", "version", version.String(), "config", *cfgPath)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srtio.Init()
	defer srtio.Cleanup()

	feed.New(cfg.Feed, log, feed.Options{}).Run(ctx)
	log.Info("agent stopped", "event", "agent_stopped")
	return 0
}
