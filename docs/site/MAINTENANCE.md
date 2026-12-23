# Maintaining the documentation site

This file is excluded from the built site through `srcExclude` in
`.vitepress/config.mts`.

## Local setup

Use the Node version in `.nvmrc` and the npm version in `package.json`. Run
these from `docs/site/`.

| Command | Purpose |
| --- | --- |
| `npm ci` | Install exactly what the lockfile records |
| `npm run docs:dev` | Serve with live reload |
| `npm run docs:build` | Build into `.vitepress/dist/` |
| `npm run docs:preview` | Serve the built site under `/gear/` |

Gear's own build and test targets do not depend on Node. Keep it that way.

## Tracking

The root `.gitignore` tracks `docs/site/` and nothing else under `docs/`. Stage
explicit paths and check them with `git status --untracked-files=all`.

## Content contract

The site has four sections.

| Route | Reader's question |
| --- | --- |
| `getting-started/` | How do I install Gear and run a playbook locally or over SSH? |
| `guide/` | How do the parts of a playbook work together? |
| `modules/` | What does this module accept, change and return? |
| `reference/` | What is the exact syntax, type, default or precedence? |

- Each section has an index. Guide pages explain choices with examples and link
  to the precise reference entries.
- Link only to pages that exist. Leave the dead link check enabled.
- Keep contributor material, internal milestones and migration notes off the
  site.
- Every module tag registered in `internal/tasks/tag.go` gets its own page with
  these headings in order: Overview, Parameters, Behaviour, Return values,
  Check mode, Examples, Notes. Separate module-specific fields from the common
  result envelope. Show that results are available on skipped tasks. Document
  blocks as task structure, not as a module.
- Import complete runnable YAML from the tested example tree with VitePress file
  snippets, using paths relative to the page. Write fragments as fenced inline
  YAML. Preserve literal Go template braces.

## Keeping the documentation current

- A new module ships with its page, index entry, navigation entry and module
  tests.
- A user-visible change updates the affected documentation in the same change.

Write both rules into the acceptance criteria of future tickets.

## Dependency advisories

VitePress 1.6.4 depends on Vite 5, which `npm audit` flags along with its
esbuild dependency. The critical advisory requires a development server exposed
to the network. Do not pass `--host` to `npm run docs:dev`. Recheck when a newer
stable VitePress release is available.
