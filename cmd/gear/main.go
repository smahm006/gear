// Command gear runs a playbook against an inventory. It validates the inputs
// before starting the run and drains the event bus before exiting. With
// --syntax-check it stops after validation.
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
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/events/render"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook"
	"github.com/smahm006/gear/internal/playbook/state"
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

// run is main's body with its arguments passed in rather than read back
// out of os.Args, so the startup sequence stays as reachable from a test
// as cli.Parse itself.
func run(args []string) error {
	flags, err := cli.Parse(args)
	if err != nil {
		return err
	}
	// "help" and "version" as bare words predate D8's no-subcommands
	// decision. They are honoured so existing invocations keep working;
	// everything else is a flag.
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
	cfg := cli.NewConfig(flags)
	book := playbook.NewPlaybook()
	if err := book.Load(flags, cfg, inv); err != nil {
		return err
	}
	if flags.SyntaxCheck {
		_, err := fmt.Println("syntax check passed:", flags.PlaybookPath)
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sinks := []events.Sink{render.NewPlain(os.Stdout, os.Stderr, flags.Verbosity)}
	if sink, file := logSink(cfg.LogPath, flags.Verbosity); sink != nil {
		defer file.Close()
		sinks = append(sinks, sink)
	}

	rs := state.NewRunState(flags, cfg, inv, sinks...)
	defer rs.Stop()
	return book.Run(ctx, rs)
}

// logSink opens the JSON-lines sink for --log/GEAR_LOG, or returns nil if
// no path was set. A path that cannot be opened is reported and skipped:
// losing the log is not a reason to refuse to run the playbook.
func logSink(path string, verbosity int) (events.Sink, io.Closer) {
	if path == "" {
		return nil, nil
	}
	file, err := os.Create(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warning:", err)
		return nil, nil
	}
	return render.NewJSONL(file, rand.Text(), time.Now(), verbosity), file
}
