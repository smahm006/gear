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

## Publication

`.github/workflows/docs.yml` builds the site on pull requests and on pushes to
`main` that touch `docs/site/`, `examples/` or the workflow. Only a push to
`main` deploys, and only `.vitepress/dist/` is uploaded. Actions are pinned to
commit SHAs with the release in a trailing comment. Update both together.

The site is published at <https://smahm006.github.io/gear/>.

### Repository setting

A repository administrator does this once. It changes GitHub, not the tree, and
no local build can confirm it.

1. Open **Settings**, then **Pages**.
2. Under **Build and deployment**, set **Source** to **GitHub Actions**.
3. Open **Settings**, then **Environments**, then **github-pages** if it exists,
   and check that only `main` may deploy to it.

### First deployment

Set the source before merging to `main`. The merge then builds and deploys. If
the source was set afterwards, the `deploy` job of that first run has failed.
Open the run under **Actions**, then **Docs**, and choose **Re-run failed jobs**.
The Pages artifact is kept for one day. After that, choose **Re-run all jobs**.

### Verification

A green build is not proof of publication. After a deployment:

1. Check that the `deploy` job succeeded for the expected commit.
2. Open the site and each of the four sections.
3. Reload a nested page such as `/gear/guide/inventory.html`.
4. Check that styles load and that search returns results.
5. Follow the landing page button and the documentation links in the
   repository README.

### Recovery

Revert the bad commit on `main`, through a pull request if the branch requires
one. The revert touches the same paths, so it builds and deploys the previous
content. Do not re-run an old workflow run to roll back. It leaves `main` and
the published site disagreeing, and the next deployment brings the fault back.

A failed build never deploys, so the last good site stays up.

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
