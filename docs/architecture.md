# Architecture and scope

## Product boundary

Konen owns the first-run experience, the location of the user's machine state,
diagnostics, project workspace sessions and a small interactive menu. Mise owns
convergence: operating-system packages, development tools, repositories,
services, tasks and dotfiles.

The initial implementation does not depend on chezmoi. Current mise releases
already provide dotfile add, status, dry-run previews, apply, templates, copy/symlink modes
and environment profiles. Backup adds a narrow reverse operation: regular copy
targets can be captured into their existing native source paths with a diff
and confirmation. Templates are never evaluated by that capture; mise still
owns applying dotfiles to the machine.

Project sessions are the narrow exception to the no-private-format rule. A
Konen project manifest expresses product behavior — project path, shell, named
task aliases, tab titles and commands — that mise does not model. It lives
under `projects/` in the central state repository, never as an arbitrary Kitty
file in the source repository. Kitty remains the execution and layout engine;
native mise project tasks remain the implementation of named actions.

## Compatibility boundary

Only the local `config.toml` and `projects/*.toml` manifests are portable Konen
formats. They carry explicit integer versions. The native `mise.toml`, task
files, personal commands and dotfiles do not receive a parallel Konen schema.
Local state/project trust records are rebuildable approval caches rather than
portable state.

Readers reject older formats with guidance to inspect `konen migrate`, and
reject newer formats with guidance to update the binary. Migration is explicit:
it renders every affected diff, confirms that inputs did not change during
review, writes private backups outside the state repository and replaces files
atomically. A failed multi-file operation rolls back files already replaced.
Project-manifest migration intentionally invalidates its content-bound local
approval.

## Trust and mutation

- State remains a normal directory and may be a normal Git repository.
- Its directory and repository name are user-selected; Konen stores the
  resolved path instead of assigning product meaning to a name.
- `status` and `state` use read-only Git queries, suppress optional index
  writes and repository fsmonitor execution, and show remote names rather than
  credential-bearing URLs. `state --fetch` explicitly refreshes remote refs.
  `state --remote` connects an existing repository after confirmation.
- `backup` previews capture of existing copy-mode declarations, refuses symbolic
  paths and known credential paths/patterns, confirms capture, then previews Git
  changes using a temporary index. It refuses pre-staged changes, checks the
  reviewed tree and HEAD before committing, and preserves the local commit if
  a normal non-forced push fails. Missing files and templates are preserved.
  Secret detection is limited; review is required. Dry-run may create
  unreferenced Git objects but never writes managed files or the real index.
- `sync` fetches an exact remote branch, refuses dirty/divergent state, previews
  the incoming diff and any untrusted local executable surface, then confirms
  a pinned fast-forward, local trust, plan and apply. It rechecks HEAD and the
  worktree before approval. It never resets, stashes or merges conflicts.
  GitHub network failures may retry over HTTPS using a command-scoped helper;
  global Git config is unchanged and Konen never reads the credential token.
- `apply` delegates confirmation and convergence to mise. For a successful real
  application, Konen compares mise's stable JSON status before and after, then
  reports changed, already-converged and remaining resources. It never infers
  success by parsing human logs. Native bootstrap tasks are reported separately
  as completed without error because idempotent tasks do not expose convergent
  state. If executable-surface approval changes during the run, Konen does not
  invoke mise again and requires a new review.
- Product updates are independent from machine-state convergence. `update`
  resolves published versions before mutation, renders the complete plan and
  requires confirmation. A Konen candidate is downloaded, checksum-verified,
  staged beside the current executable and version-checked before replacement;
  the co-installed mise uses its native `self-update` with an exact target and
  without plugin updates. Konen prepares its candidate before mutating mise and
  replaces itself last. Executables outside the user's home and mise binaries
  not co-installed with Konen remain owned by their package manager.
- `status` exposes the complete declared state and `plan` exposes pending
  mutations before `apply`; Konen must not maintain a hidden install list.
  Status filters operate on canonical state keys from mise's JSON rather than
  translated display text. Unknown future states remain explicitly filterable
  instead of being guessed as ready or pending. Filtered resource views omit
  the unrelated Git backup guidance.
- All Konen lists use one lightweight table renderer. `status` consumes mise's
  stable JSON output and renders unknown resource kinds generically, so newer
  fields remain visible instead of disappearing behind a stale typed parser.
- Shell completion is generated by the Konen binary and asks the configured
  state for dynamic project names; it never parses human output.
- Project registration and dotfile capture use distinct commands:
  `konen project add` and `konen dotfile add`. The ambiguous top-level `add`
  only explains those alternatives and never guesses the user's intent.
- Guided tool registration previews the exact `mise.toml` diff, delegates TOML
  editing to `mise config set`, disables tool auto-install for that operation
  and refreshes local trust only after confirmation. Installation remains a
  separate `plan`/`apply` decision.
- Guided package and repository registration writes the corresponding native
  mise tables without installing packages or cloning checkouts. It preserves
  the rest of `mise.toml`, previews the exact diff, refuses to replace an
  existing declaration and refreshes trust only after an atomic write.
- Guided personal-command registration creates a safe scaffold or copies a
  reviewed UTF-8 executable into `scripts/bin`. It previews the entire file,
  never executes it, refuses symbolic links and refreshes the content-bound
  approval after creating the regular executable atomically.
- Managed mise operations pin the selected state's `mise.toml` as the global
  config and configuration root, stop discovery at the state directory and
  accept only `mise.toml` there. This prevents a previously linked machine
  state, ancestor `.tool-versions` or an unapproved local override from leaking
  into `status`, `plan` or `apply`.
- Selective planning and application delegate to mise's native bootstrap
  `--only` phases. Konen presents checkboxes for declared high-level phases; it
  does not split resources inside a phase or maintain a parallel dependency
  graph.
- A fresh `mise.toml` generated by Konen is trusted automatically. Existing
  folders and cloned repositories require an explicit `konen trust` after
  review; remote state is never trusted silently. Mise-backed reads and writes
  first validate Konen's content-bound local approval. The approved file is
  then passed to mise as the isolated global config, so inspection cannot fall
  through to a prompt about some other discovered configuration.
- Mise trust covers its configuration file, while Konen approval additionally
  covers the content and executable mode of native file tasks and personal
  commands. Changes under recognized mise task directories or `scripts/bin`
  revoke approval before mise is invoked. Symlinks are rejected on that
  executable surface so a trusted path cannot silently point outside state.
- Secrets are not imported automatically and common plaintext secret files are
  ignored in newly created state repositories.
- Project commands are approved by exact manifest digest in the local Konen
  config directory. Manifests created or edited through the guided flow are
  approved as part of that explicit action. A clone, pull or manual edit changes
  the digest and requires `konen project trust NAME` before execution.
- Named project actions map stable personal names to native mise task names.
  `konen run` invokes mise directly with argv in the registered project
  directory, while action-backed Kitty tabs render that same task invocation.
  The manifest approval authorizes the mapping; mise's own trust still
  authorizes the project configuration that implements the task. Dry runs call
  neither layer and expose both the mapping and current manifest approval.
- The project manager presents existing tabs and actions for direct selection.
  Tab order is saved in the manifest; renaming an action updates its tab
  references. Cancellation preserves the saved manifest, and saving refuses
  an external change made while the editor was open. Existing Kitty sessions
  are not modified by editing their manifest.
- Tabs use Kitty's native `--hold` by default to return to a shell after the
  initial process exits. An explicit `hold = false` opts into automatic closure.
  Held commands keep their initial interactive shell alive until the command
  finishes (`eval` of the quoted command, followed by `exit` with its original
  status). This prevents Zsh's final-command exec optimization from abandoning
  the terminal foreground process group: otherwise Kitty's replacement shell
  can display a prompt and immediately fail to read the TTY with `EIO`.
  Both remote launches and generated session files use the same guard.
  Opening a single configured tab still validates approval of the full manifest
  and preserves the invoking terminal.
- Task discovery consumes `mise tasks ls --json` from the registered project
  directory, with automatic tool installation disabled. Mise resolves native
  local and global tasks and retains its own configuration trust boundary.
  Editing opens a private draft in Neovim, checks TOML syntax when applicable,
  displays the complete diff and replaces the original atomically after review.
  File modes are preserved and concurrent changes block replacement. Task edits
  are independent of pending manifest edits and do not execute or reapprove code.

## Project and tool configuration

Konen centralizes workspace orchestration, not every setting a development tool
may support:

- Kitty tabs belong in a Konen project manifest because they describe how the
  user opens a workspace.
- Reusable build, test, console and coverage operations remain native tasks in
  the project's `mise.toml`. A manifest may assign them personal action names
  and reference those names from tabs, but never duplicates or hides the task
  body.
- User-wide Kitty, Neovim and shell settings belong in `home/` and are managed
  by mise like other dotfiles.
- The state `mise.toml` is linked as mise's global user config. This makes
  machine-wide tools available in every directory while preserving the normal
  global-to-project override hierarchy outside Konen. Commands executed by
  Konen itself isolate this file so the selected state remains authoritative.
- Personal commands live under `scripts/bin` and are added through mise's
  native `env._.path`; custom installers are native executable file tasks under
  `mise-tasks/install`. A native `bootstrap` task selects which installers are
  part of convergence. The guided installer flow previews both files, appends a
  sequential task reference and never invents or executes installation
  commands. Its empty scaffold fails until implemented. Konen provides
  visibility and content-aware approval, not another task or installer format.
- Configuration that is genuinely part of a project's reproducible build or
  contributor experience remains in that project.
- Konen must not inject hidden project-local files merely to accommodate an
  editor or terminal. A future adapter may generate a tool's native format only
  when that format is required, previewable and has an unambiguous owner.

## Remote bootstrap

A private state repository introduces one unavoidable security boundary: the
user must authenticate before Konen can read it. It does not require an SSH key
or a browser on the new machine. The intended journey is deliberately split:

1. the public installer places Konen and mise in the user's home without sudo;
2. Konen installs or locates the minimal public prerequisites, including Git
   and GitHub CLI when the selected remote needs them;
3. if existing Git authentication does not satisfy the clone, GitHub CLI
   performs a device-code login and serves credentials directly to one HTTPS
   retry without changing global Git configuration;
4. after that assisted retry, Konen stores the helper command only in the
   clone's local `.git/config`, requires explicit review and trust, and only
   then delegates the declared machine plan to mise. A clone that succeeded
   before the fallback keeps its existing authentication unchanged.

An existing GitHub login is not accepted merely because it is valid: Konen
checks that the active account can read the requested repository. If another
account on the same host is needed, account switching is explicit; GitHub CLI's
active account is host-wide rather than repository-local.

SSH remains an optional post-bootstrap convenience. If selected, each machine
gets its own key and only the public key is uploaded; private SSH keys never
belong in the state repository. Tokens supplied for headless automation are
accepted only through standard environment or credential-store mechanisms and
are never copied into state.

The public phase is a fixed capability bootstrap, not a hidden personal package
list. Chrome, editors, Docker and other workstation choices remain visible in
the user's mise state and in `konen plan`.

Portable Git preferences belong in `~/.config/git/config`, which Git reads as a
global user file alongside `~/.gitconfig`. The latter remains machine-owned so
credential tools can write local executable paths without those paths entering
versioned state. Konen refuses direct capture of whole `.gitconfig`, GitHub CLI
auth storage, plaintext Git credentials, `.netrc` and SSH private keys.

## Extensions

### Themes

Theme persistence is currently best expressed as a personal command in the
versioned state. Such a command can coordinate Starship presets and Kitty
themes, write the selected result back into managed state and then update the
live files. This keeps personal taste outside the Konen binary while preserving
the same review and backup path as other personal automation. A core adapter is
only justified later if several independent states reveal the same reusable
contract.

### Safe paste for Zsh

The large-paste widget is independent of workstation convergence and hooks into
security-sensitive shell behavior. It therefore lives in the separate
[`roqem/zsh-safe-paste`](https://github.com/roqem/zsh-safe-paste) plugin rather
than in the Konen core. A personal state may declare that repository and source
the plugin from its Zsh configuration like any other explicit dependency.
