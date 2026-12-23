// Package playbook loads and runs plays in declaration order. Loading expands
// roles between pre and post tasks and applies tag filters across the book.
// Each play selects its hosts and builds fresh variable maps when it runs.
package playbook

import (
	"context"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/roles"
	"github.com/smahm006/gear/internal/tasks"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/yamlx"
)

type Play struct {
	sequence     tasks.Tasks
	limitedHosts map[string]*inventory.Host // nil only when --limit is omitted.
	// executionOrder is play.ExecutionOrder resolved against a CLI
	// override and defaulted to task, computed once at Load time (D32-D33).
	executionOrder engine.Strategy
	// variableFiles preserves the declaration order of loaded files.
	variableFiles []inventory.VarsFile
	extraVars     map[string]interface{}
	Name          string                 `yaml:"name"`
	Groups        []string               `yaml:"groups"`
	Variables     map[string]interface{} `yaml:"vars"`
	// Defaults is the weakest tier - a role run inside this play falls back
	// to it only for keys the role's own defaults leave unset.
	Defaults map[string]interface{} `yaml:"defaults"`
	// VarsFiles is an ordered list of explicit, untemplated paths relative
	// to the playbook, later files overriding earlier ones (D17).
	VarsFiles []string `yaml:"vars_files"`
	// Sudo is the play tier of the CLI/inventory/play/task sudo
	// precedence (D11).
	Sudo modules.SudoSetting `yaml:"sudo"`
	// A node distinguishes an omitted order from explicit null or empty input.
	ExecutionOrder yamlx.Node  `yaml:"execution_order"`
	PreTasks       tasks.Tasks `yaml:"pre"`
	PostTasks      tasks.Tasks `yaml:"post"`
	// HandlersFiles is an ordered list of explicit paths, relative to the
	// playbook, loaded before InlineHandlers (D4) - together they are
	// this play's own handlers, visible to and.notify from pre, every
	// role and post (D3).
	HandlersFiles  []string    `yaml:"handlers_files"`
	InlineHandlers tasks.Tasks `yaml:"handlers"`
	// handlers is HandlersFiles followed by InlineHandlers, validated and
	// scoped once at prepare time.
	handlers tasks.Tasks
	Roles    []struct {
		Name      string                 `yaml:"role"`
		Variables map[string]interface{} `yaml:"vars"`
		Tags      []string               `yaml:"tags"`
	} `yaml:"roles"`
}

type Playbook []Play

func NewPlaybook() *Playbook {
	return &Playbook{}
}

// Load validates the whole playbook and the CLI's expressions and extra
// variables, then resolves tag selection. It never contacts a host.
func (p *Playbook) Load(flags *cli.Flags, cfg *cli.Config, inventory *inventory.Inventory) error {
	yaml_data, err := os.ReadFile(flags.PlaybookPath)
	if err != nil {
		return err
	}
	if err := yamlx.Unmarshal(flags.PlaybookPath, yaml_data, p); err != nil {
		return err
	}
	if len(*p) == 0 {
		return &yamlx.Error{Path: flags.PlaybookPath, Line: 1, Column: 1, Msg: "playbook must contain at least one play"}
	}
	extra_vars, err := parseExtraVars(flags.ExtraVars)
	if err != nil {
		return err
	}
	search_path := roles.SearchPath(cfg.RolesPath, flags.PlaybookPath)
	var all tasks.Tasks
	for i := range *p {
		play := &(*p)[i]
		if err := play.prepare(flags, inventory, search_path); err != nil {
			return err
		}
		play.extraVars = extra_vars
		if flags.Limit != "" {
			play.limitedHosts, err = resolveLimit(flags.Limit, inventory, play)
			if err != nil {
				return err
			}
		}
		all = append(all, play.sequence...)
	}
	// Resolve names once across the whole playbook. A tag may occur only
	// in a later role or play.
	if flags.Tags != "" {
		selected, err := all.Filter(flags.Tags)
		if err != nil {
			return err
		}
		for i := range *p {
			play := &(*p)[i]
			play.sequence = slices.DeleteFunc(play.sequence, func(t *tasks.Task) bool { return !selected[t] })
		}
	}
	return nil
}

// prepare binds role defaults to the corresponding tasks before any host
// starts. No worker needs to mutate shared state when it enters a role.
func (play *Play) prepare(flags *cli.Flags, inv *inventory.Inventory, search_path []string) error {
	if err := validateGroups(inv, play); err != nil {
		return fmt.Errorf("%s: %w", flags.PlaybookPath, err)
	}
	order, err := resolveExecutionOrder(flags, play)
	if err != nil {
		return fmt.Errorf("%s: %w", flags.PlaybookPath, err)
	}
	play.executionOrder = order
	files, err := loadVarsFiles(flags.PlaybookPath, play.VarsFiles)
	if err != nil {
		return play.wrap(flags, err)
	}
	play.variableFiles = files

	handlerTasks, err := loadHandlersFiles(flags.PlaybookPath, play.HandlersFiles)
	if err != nil {
		return play.wrap(flags, err)
	}
	handlerTasks = append(handlerTasks, play.InlineHandlers...)
	if err := tasks.Validate(play.InlineHandlers, true, nil, nil); err != nil {
		return play.wrap(flags, err)
	}
	play.handlers = handlerTasks.Scoped("", play.Defaults, nil, nil, nil)

	if err := tasks.Validate(play.PreTasks, false, nil, play.handlers); err != nil {
		return play.wrap(flags, err)
	}
	if err := tasks.Validate(play.PostTasks, false, nil, play.handlers); err != nil {
		return play.wrap(flags, err)
	}
	play.sequence = play.PreTasks.Scoped("", play.Defaults, nil, nil, play.handlers)
	for _, spec := range play.Roles {
		role := roles.NewRole(spec.Name, spec.Variables, spec.Tags)
		if err := role.Load(search_path, play.handlers); err != nil {
			return play.wrap(flags, fmt.Errorf("role %q: %w", spec.Name, err))
		}
		play.sequence = append(play.sequence, role.ScopedTasks(play.Defaults, play.handlers)...)
	}
	play.sequence = append(play.sequence, play.PostTasks.Scoped("", play.Defaults, nil, nil, play.handlers)...)
	return nil
}

// wrap adds the playbook and play an error was found in.
func (play *Play) wrap(flags *cli.Flags, err error) error {
	return fmt.Errorf("%s: play %q: %w", flags.PlaybookPath, play.Name, err)
}

// FailedHostsError reports the hosts that failed in at least one play of a
// playbook that otherwise ran to the end.
type FailedHostsError struct {
	Hosts []string
}

func (e *FailedHostsError) Error() string {
	return "failed hosts: " + strings.Join(e.Hosts, ", ")
}

// Run executes prepared plays in order and reuses connections across plays.
// A failed host does not stop the others, but once every play has run it
// makes Run return a FailedHostsError so the caller cannot mistake a partial
// deployment for a complete one.
func (p *Playbook) Run(ctx context.Context, run_state *state.RunState) error {
	flags := run_state.ParsedFlags
	run_state.Bus.Publish(events.PlaybookStart{Playbook: flags.PlaybookPath})

	for _, warning := range run_state.Inventory.Warnings {
		run_state.Bus.Publish(events.Warning{Message: warning.String()})
	}
	var failed []string
	for index := range *p {
		play := &(*p)[index]
		run_state.Bus.Publish(events.PlayStart{Play: play.Name})

		collected_hosts := play.collectHosts(run_state.Inventory)
		if err := validateHosts(collected_hosts, play); err != nil {
			return err
		}
		sources := inventory.PlayVars{Files: play.variableFiles, Inline: play.Variables, Extra: play.extraVars}
		run_state.Status = state.NewRunStatus(collected_hosts, sources, run_state.Runtime)
		run_state.Status.PlaySudo = play.Sudo
		run_state.Status.PlayExecutionOrder = play.executionOrder
		for _, warning := range run_state.Status.Warnings {
			run_state.Bus.Publish(events.Warning{Message: warning.String()})
		}

		if err := play.sequence.Run(ctx, run_state); err != nil {
			return err
		}
		failed = slices.AppendSeq(failed, maps.Keys(run_state.Status.FailedHosts))
	}
	if len(failed) > 0 {
		slices.Sort(failed)
		return &FailedHostsError{Hosts: slices.Compact(failed)}
	}
	return nil
}
