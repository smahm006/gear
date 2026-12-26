// Command gear validates and runs playbooks against an inventory.
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/events/render"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/secrets"
)

var (
	version = "dev"
	build   = "dev"
	date    = "dev"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// run handles one CLI invocation and leaves exit status selection to main.
func run(args []string) error {
	flags, err := cli.Parse(args)
	if err != nil {
		return err
	}
	// Keep accepting bare help and version for older scripts.
	switch {
	case len(args) == 0, args[0] == "help", flags.Help:
		return cli.ShowUsage()
	case args[0] == "version", flags.Version:
		return cli.ShowVersion(version, build, date)
	}
	if flags.InventoryPath == "" {
		return errors.New("no inventory path provided")
	}
	if flags.PlaybookPath == "" {
		return errors.New("no playbook path provided")
	}

	inv := inventory.NewInventory()
	if err := inv.Load(flags.InventoryPath); err != nil {
		return err
	}
	// Errors and messages printed here bypass the bus and need masking too.
	registry := secrets.NewRegistry()
	connection.RegisterCredentials(registry, inv)
	cfg := cli.NewConfig(flags)
	book := playbook.NewPlaybook()
	if err := book.Load(flags, cfg, inv); err != nil {
		return registry.MaskError(err)
	}
	if flags.SyntaxCheck {
		_, err := fmt.Println("syntax check passed:", registry.Mask(flags.PlaybookPath))
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sinks := []events.Sink{render.NewPlain(os.Stdout, os.Stderr, flags.Verbosity)}
	if sink, file := logSink(cfg.LogPath, flags.Verbosity, registry); sink != nil {
		defer file.Close()
		sinks = append(sinks, sink)
	}

	rs := state.NewRunState(flags, cfg, inv, registry, sinks...)
	defer rs.Stop()
	return registry.MaskError(book.Run(ctx, rs))
}

// logSink opens the JSON-lines sink for --log/GEAR_LOG, or returns nil if
// no path was set. A path that cannot be opened is reported and skipped:
// losing the log is not a reason to refuse to run the playbook.
func logSink(path string, verbosity int, registry *secrets.Registry) (events.Sink, io.Closer) {
	if path == "" {
		return nil, nil
	}
	file, err := os.Create(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning:", registry.Mask(err.Error()))
		return nil, nil
	}
	return render.NewJSONL(file, rand.Text(), time.Now(), verbosity), file
}
