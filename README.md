# gh-ship-it-viz

A local, read-only browser visualizer for [ship-it](https://github.com/awhipp/ship-it) flows, shipped as a `gh` extension. Use it when you run ship-it across your GitHub account or organizations and want to see where each flow stands, what blocks it, and which repositories are waiting on a person.

## Install

```shell
gh extension install awhipp/gh-ship-it-viz
```

Sign in first with `gh auth login`. Organizations that enforce SAML SSO need SSO authorization for the `gh` token, or their flows may be missing.

## Run

```shell
gh ship-it-viz
```

The command prints the local URL and opens it in your browser. It runs until you press Ctrl+C.

| Flag | Default | Meaning |
| :--- | :--- | :--- |
| `--interval` | `60s` | Overview poll interval. Minimum `60s`; smaller values are rejected. |
| `--no-open` | `false` | Print the URL without opening the browser. |

## Levels

| Level | URL path | Shows |
| :--- | :--- | :--- |
| Overview | `/` | One summary per repository and totals across all repositories. |
| Repository | `/repos/{owner}/{repo}` | Every flow in the repository as cards grouped by stage, with repository totals. |
| Flow | `/repos/{owner}/{repo}/flows/{slug}` | One flow's diagram, its totals, and its issues. |

Each level has its own URL, and opening one loads it directly. A repository or flow that discovery has not found shows a not-found message with a link back to the overview.

## How it relates to ship-it

- **Flow**: the work ship-it tracks under one slug. A flow is found through a map or spec issue labelled `ship-it:map` or `ship-it:spec` whose title starts with `[slug] `, in any repository owned by you or your organizations.
- **Slug**: the lowercase name in the brackets, such as `[my-flow]`.
- **Ticket**: an issue labelled `ship-it:ticket` in a flow. A blocked ticket is open and has at least one open blocker. The frontier ticket is the lowest-numbered open ticket whose blockers are all closed.
- **Stage**: where a flow is in ship-it. The stages are `Plan`, `Spec`, `Tickets`, `Implement`, `Review`, `Awaiting merge`, and `Merged/Closed`. A flow whose stage cannot be read shows `Unknown` and its read error.

## Polling

- The overview re-reads at the `--interval` rate.
- The repository and flow views return immediately from the latest snapshot and schedule a background re-read when cached data is older than 60 seconds.
- Each flow read is cached in memory and persisted per GitHub login at `<user cache dir>/gh-ship-it-viz/<login>/cache-v1.json` (versioned JSON written atomically with mode `0600`, excluding credentials). Missing, unreadable, corrupt, or wrong-version cache files are ignored.
- A settled flow (merged or closed, with no open pull request) is re-read only when its discovery data changes. Unchanged unsettled repositories are checked with a lightweight probe and receive a full read on change or every 10 minutes.
- Open pages receive live updates over `/api/events` (server-sent events) as background reads finish, and fall back to interval polling if the event stream fails or drops.
- After 5 minutes with no API requests and no open event stream, polling pauses without calling GitHub. The next visit, API request, or event stream connection wakes it and resumes immediately when data is older than the poll interval.
- The header Refresh button triggers an immediate refresh for the current view (`overview`, `repo`, or `flow`), bypassing both the 60-second threshold and settled-flow skipping.
- A GitHub rate-limit error pauses reads for every level at once. Each page keeps its last data, shows the rate-limit banner with the next poll time, disables Refresh with a countdown, and makes no GitHub calls until that time.

## Drift banner

The extension ships with the ship-it routing table it was built against. The drift banner compares that table with the latest ship-it release.

- `current`: the latest release routes the same way as this build. No banner appears.
- `changed`: the latest release routes differently. Stages may not match ship-it until you install a newer build of this extension.
- `unavailable`: the check could not read the latest release, so drift is unknown.

The extension only reads from GitHub. It never writes to GitHub.

## Contributing

The web UI lives in `web/` (Vite, React, TypeScript). Its build writes into `internal/web/dist`, which the binary embeds.

- `npm --prefix web install` installs dependencies once.
- `npm --prefix web run build` builds the UI into the binary's embedded directory. Rebuild the binary afterwards.
- `npm --prefix web run dev` serves the UI with hot reload and proxies `/api/*` to `API_TARGET` (default `http://127.0.0.1:8080`). Start `gh ship-it-viz --no-open` first so a running instance answers.
- `npm --prefix web run typecheck` runs the strict TypeScript check.

Without a build, the binary serves a placeholder page that names the build command.
