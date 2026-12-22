// Package state owns resources shared across a playbook run.
package state

import (
	"context"
	"sync"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
)

// RunState shares connections and event delivery across successive plays.
type RunState struct {
	ParsedFlags     *cli.Flags
	Status          *RunStatus
	Inventory       *inventory.Inventory
	ConnectionCache *connection.Cache
	Bus             *events.Bus
	// Runtime holds each host's !set and save values by original inventory
	// hostname, surviving the transition between plays for the life of one
	// run (D19). Pre-populated with every inventory host at construction so
	// a host absent from an intervening play keeps its slot, and so no
	// worker ever adds a key to this outer map while another is reading it -
	// only the per-host inner map, owned by that host's own worker, is
	// written to.
	Runtime map[string]map[string]interface{}
	done    chan struct{}
	stop    sync.Once
}

// NewRunState starts event delivery. Call Stop after all publishers finish.
func NewRunState(p *cli.Flags, cfg *cli.Config, inv *inventory.Inventory, sinks ...events.Sink) *RunState {
	runtime := make(map[string]map[string]interface{}, len(inv.Hosts))
	for name := range inv.Hosts {
		runtime[name] = make(map[string]interface{})
	}
	rs := &RunState{
		ParsedFlags:     p,
		Inventory:       inv,
		ConnectionCache: connection.NewCache(cfg),
		Bus:             events.New(),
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
