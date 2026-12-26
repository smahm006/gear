// Package state owns resources shared across a playbook run.
package state

import (
	"context"
	"sync"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/variables"
)

// RunState shares connections and event delivery across successive plays.
type RunState struct {
	ParsedFlags     *cli.Flags
	Status          *RunStatus
	Inventory       *inventory.Inventory
	ConnectionCache *connection.Cache
	Bus             *events.Bus
	// Runtime persists assignments by original host across plays. Its keys
	// are fixed before workers start. Each worker owns one inner map.
	Runtime map[string]variables.Runtime
	// Secrets holds every value this invocation must not display.
	Secrets *secrets.Registry
	done    chan struct{}
	stop    sync.Once
}

// NewRunState registers the inventory's credentials and starts event delivery.
// Call Stop after all publishers finish.
func NewRunState(p *cli.Flags, cfg *cli.Config, inv *inventory.Inventory, registry *secrets.Registry, sinks ...events.Sink) *RunState {
	connection.RegisterCredentials(registry, inv)
	runtime := make(map[string]variables.Runtime, len(inv.Hosts))
	for name := range inv.Hosts {
		runtime[name] = make(variables.Runtime)
	}
	rs := &RunState{
		ParsedFlags:     p,
		Inventory:       inv,
		ConnectionCache: connection.NewCache(cfg),
		Bus:             events.New(registry),
		Secrets:         registry,
		Runtime:         runtime,
		done:            make(chan struct{}),
	}
	for _, sink := range sinks {
		rs.Bus.Subscribe(sink)
	}
	go func() {
		defer close(rs.done)
		rs.Bus.RunWithSummary()
	}()
	return rs
}

// Stop closes cached connections and waits for the final event to be delivered.
func (rs *RunState) Stop() {
	rs.stop.Do(func() {
		rs.ConnectionCache.Close(context.Background())
		rs.Bus.Close()
		<-rs.done
	})
}
