package modules

import (
	"context"

	"github.com/smahm006/gear/internal/commands"
	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

// debianConnFake answers the handful of discovery commands facts.go issues
// against a Debian 13 fixture, tracking every command it is asked to run
// so a test can assert exactly which ones a given gather subset triggers.
type debianConnFake struct {
	commands  []string
	captures  []connection.Capture
	osRelease string
	fail      map[string]string // command -> stderr, forces a nonzero exit
	out       map[string]string // command -> stdout, replaces the fixture's
	missing   string            // command answered without a command result
}

func (d *debianConnFake) Execute(ctx context.Context, command string, capture connection.Capture) *exchange.TaskResponse {
	d.commands = append(d.commands, command)
	d.captures = append(d.captures, capture)
	resp := exchange.NewTaskResponse()
	if stderr, ok := d.fail[command]; ok {
		resp.CommandResult = &exchange.CommandResult{RC: 1, Err: stderr}
		return resp
	}

	if command == d.missing {
		return resp
	}

	uname, _ := commands.Uname()
	hostname, _ := commands.Hostname()
	fqdn, _ := commands.FQDN()
	osRelease, _ := commands.OSRelease()

	var out string
	switch command {
	case uname:
		out = "Linux 6.1.0-9-amd64 x86_64\n"
	case hostname:
		out = "web01\n"
	case fqdn:
		out = "web01.example.com\n"
	case osRelease:
		out = d.osRelease
	}
	if override, ok := d.out[command]; ok {
		out = override
	}
	resp.CommandResult = &exchange.CommandResult{RC: 0, Out: out}
	return resp
}

type transportSpy struct {
	connection.Transport
	result   exchange.CommandResult
	commands []string
	sudos    []string
	captures []connection.Capture
}

func (c *transportSpy) Execute(ctx context.Context, command, sudo string, capture connection.Capture) *exchange.TaskResponse {
	c.captures = append(c.captures, capture)
	c.commands = append(c.commands, command)
	c.sudos = append(c.sudos, sudo)
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	resp.CommandResult = &c.result
	return resp
}
