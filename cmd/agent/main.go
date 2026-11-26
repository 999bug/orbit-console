package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"orbit-console/internal/agent"
)

var version = "dev"

func main() {
	log.SetFlags(log.LstdFlags)
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	var (
		serverFlag    = flag.String("server", "", "control service URL (for example http://127.0.0.1:8080)")
		tokenFlag     = flag.String("token", "", "first-enrollment token")
		stateFlag     = flag.String("state", "agent-state.json", "agent state file")
		heartbeatFlag = flag.Duration("heartbeat-interval", 10*time.Second, "heartbeat interval")
		pollFlag      = flag.Duration("poll-interval", time.Second, "command polling interval")
		showVersion   = flag.Bool("version", false, "print agent version and exit")
	)
	flag.Parse()
	if *showVersion {
		fmt.Printf("orbit-console agent %s\n", version)
		return nil
	}
	if flag.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments: %v", flag.Args())
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return agent.RunAgent(ctx, agent.Config{
		Server:            *serverFlag,
		Token:             *tokenFlag,
		StatePath:         *stateFlag,
		HeartbeatInterval: *heartbeatFlag,
		PollInterval:      *pollFlag,
		Version:           version,
	})
}
