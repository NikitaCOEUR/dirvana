# Environment model: what dirvana should manage, and how

Status: **proposal, nothing here is implemented**. Written after PR #47.

## Question

Can dirvana offer what a Python virtualenv does, for any tool, without patching around each shell?
A virtualenv is three things:

| Part | Generic form | Dirvana today |
|---|---|---|
| Commands of the project come first | entries in front of `PATH` | only through `sh: echo "...:$PATH"` |
| Tools know where they are | variables | yes |
| Libraries are isolated | done by the tool itself (`pyvenv.cfg`, `node_modules`, modules) | no, and it should stay so |

So the missing part is the first one. Everything fragile in the current code around variables comes from it:
a list is handled as one opaque string, computed by the shell, that dirvana has to recognize later to take
its share back.

## Decisions

| Idea | Verdict | Why |
|---|---|---|
| 1. `prepend`: dirvana adds entries to a list variable and removes those same entries | **Do first** | Removes the cause; no command, no consent, no shell code to undo |
| 2. `dirvana run -- cmd` | **Do second** | CI, editors and scripts get the environment without a hook |
| 3. Dirvana runs the `sh:` commands itself | **Not now** | Loses more than it gives once 1 exists |
| 4. Aliases and functions as executables on `PATH` | **No** | Changes what scripts run; breaks functions that act on the shell |
| 5. A private directory per project (`DIRVANA_ENV`) | **No** | `{{.DIRVANA_DIR}}/.bin` already does it |
| 6. A `venv:` key | **No** | Two lines with 1, and dirvana stays free of any language |

3, 4 and 5 were part of the first sketch of this design. Trying them is what ruled them out; see
[Rejected](#rejected-and-why).

## 1. `prepend`

```yaml
env:
  PATH:
    prepend: [bin, node_modules/.bin]
```

### Rules

- **Entries** are strings; templates are expanded. A relative entry starts from the directory of the config
  file that holds it. `:` in an entry is an error, and so is an empty one: an empty entry of `PATH` means the
  current directory, whatever it is.
- **`~`** is an error that suggests `{{ env "HOME" }}`: nothing else in `env` expands it.
- **`prepend` excludes `value`, `sh` and `refresh`** in the same definition.
- **Merging** is where this differs from every other key: entries add up, child first, duplicates dropped.
  A child's `value` or `sh` replaces the variable, the parent's entries included. A child's `prepend` over a
  parent's `value` or `sh` goes in front of that value; the variable then counts as replaced, and leaving
  restores it as today.
- `local_only` and `ignore_global` cut the inheritance as they do elsewhere.
- **A missing directory** is added anyway, since `npm install` may create it later without the config
  changing. `dirvana status` shows it as missing.

### Loading and leaving

The state gets a field beside `env`: `lists`, from the variable name to the entries this session was given.

1. Take the current value, and remove the first occurrence of each entry in `lists`.
2. Put the new entries in front. No separator is added when nothing follows.
3. Export the result, and record the entries.

Leaving is step 1 alone, and unsets a variable that becomes empty and was not set before. Both are computed in
Go, so the shell only receives one `export` or `unset`. Moving within a project does nothing, as for the rest
since PR #47.

One occurrence is removed, not all: when the user already had the entry, theirs stays.

### What was tried

| Case | Whole value (today) | Entries |
|---|---|---|
| virtualenv activated inside, then leaving | needs the recorded value to be recognized | kept, ours removed |
| reload, `deactivate`, leave | regression found and fixed in PR #47 | right, nothing special to do |
| nested shell whose rc file changes `PATH` | recognized only in simple cases | right |
| the user already had the entry | restored | right |
| leave, **then** `deactivate` | our entry comes back | **our entry comes back** |

The last one stays: `deactivate` restores a `PATH` it saved inside the project, and dirvana does not run at that
moment. Remembering removed entries to remove them again on the next `cd` was considered and rejected: it could
take away an entry the user added on purpose. The answer is not to need `activate`:

```yaml
env:
  VIRTUAL_ENV: "{{ .DIRVANA_DIR }}/.venv"
  PATH: {prepend: [.venv/bin]}
```

Tried with today's `sh:` form of the same thing: the right interpreter in the project, in a child project and in
aliases; everything gone on leaving; a virtualenv activated before entering found again.

### Traps

- **Variables with an implicit default.** With `MANPATH` unset, `man` uses its own list. Setting it to one
  directory hides every system page (checked: `manpath` then returns that directory only). `XDG_DATA_DIRS` has a
  default too. Dirvana cannot know them all, and must not add a trailing `:`, which means the current directory
  in `PATH`. To document, with `PATH` and `PKG_CONFIG_PATH` as the examples rather than `MANPATH`.
- **Shadowing.** An entry can hold a `git` or an `ls`, and unlike an alias it applies to every program started
  from the session. That is the point of the feature, and already possible with `PATH: "..."`. See
  [Open question](#open-question-authorization-does-not-follow-the-content).
- **Shell startup files.** A login shell may rebuild `PATH` and move our entries back. This happens to a
  virtualenv too. The startup run of the hook is a full load, which puts them in front again.
- **Fish** keeps `PATH` as a list and joins other variables with `:`. The value is exported as one string, which
  fish splits for names ending in `PATH`. Needs a test with another name.

### What it lets us delete

`DIRVANA_GIVEN_*`, the self-reference detection and `withoutGiven` only serve
`sh: echo "...:$PATH"`. They cannot go at once, since existing configs use it:

1. Ship `prepend`; `dirvana validate` suggests it for an `sh:` or template that extends its own variable.
2. A later major version refuses the old form and removes that code.

## 2. `dirvana run -- cmd [args]`

Runs a command with the environment of the current directory, without a hook: CI jobs, editors, cron.

- **Not authorized, or `sh:` not approved: fail**, with a message and a status other than 0. Never prompt and
  never run with half an environment, which a CI job would not notice.
- **Aliases are not looked up**: `dirvana exec NAME` does that. `run` finds `cmd` in the `PATH` it has just built.
- **Inside a loaded session**, start from the environment before dirvana, so that nothing is applied twice.
- Replace the process, so that signals and the exit status are the command's own.

It does not depend on idea 3. Running the code `export` generates in a shell that then replaces itself is enough;
tried, the exit status comes through:

```sh
bash -c 'eval "$1"; shift; exec "$@"' run "$(dirvana export)" cmd args
```

## Rejected, and why

### Running `sh:` commands from dirvana

The attraction: dirvana would know every value and could send plain assignments. What it costs:

- **Errors vanish.** Installed hooks discard the standard error of `dirvana export`. Today a command that fails
  is seen, because the user's shell runs it.
- **Ctrl-C leaves the wrong environment.** Interrupting a slow command would kill the export, and the hook then
  evaluates nothing: in zsh, the previous project stayed loaded in the new directory in our simulation.
- **Commands lose** the functions and the variables that are not exported, which they can use today.
- **Speed.** Three quick commands take about 6 ms in the shell and 11 ms as one process each. Running them in
  parallel takes 4 ms, but breaks commands that read a variable set by another, which works today in
  alphabetical order.

With `prepend`, the one case that needed the values is gone. Worth another look only if `run` or an editor
integration needs the values without a shell.

### Aliases and functions as executables

The attraction: they would work in a `Makefile`, in every shell, and leaving would remove one directory. The
prototype did that, and then:

- **Scripts change behavior.** With `ls: ls --color=always -l` and `grep: grep -n` visible to it, a harmless loop
  over `$(ls dir)` read `total`, `-rw-r--r--` and `root` as file names. An alias is an interactive shortcut, and
  shells keep it out of scripts for this reason.
- **It fails away from the project.** `cd / && hello` in a script finds no config: `exec` goes by the current
  directory.
- **Functions that act on the shell stop working.** Our own examples have some that `cd` or `source`.
- **It can call itself.** `git: git --no-pager` looped forever until the executable removed its directory from
  `PATH`, wherever it was: fish had moved it.
- **The user's aliases win** over `PATH`, so shell code to hide and restore them would still be needed.

What people want from it has simpler answers: put real scripts in the project and `prepend: [scripts]`, or call
`dirvana exec NAME` from the `Makefile`, which works today.

### A private directory per project

Kept outside the project, it has to be named after the path, is orphaned when the project moves, and needs a
command to clean up. Inside it, it is an ordinary directory:

```yaml
env:
  GOBIN: "{{ .DIRVANA_DIR }}/.bin"
  PATH: {prepend: [.bin]}
```

## Open question: authorization does not follow the content

`dirvana allow` authorizes a **directory**. Only `sh:` commands need a new consent when they change. After a
`git pull` that adds `ls: ...` to the aliases, the next `cd` loads it without a word (checked). `prepend` does not
create this, but gives it more reach.

Three options:

1. **Leave it**, and say so in the documentation.
2. **Tell**: record the content that was allowed, and print what changed since on the next load.
3. **Ask again** on any change, as direnv does. Safest, and tiresome for whoever edits the config every day.

Recommended: 2, as a separate change.

## Order

1. PR #47: load on change. Not released before 2, so that the two changes to `env` are announced together.
2. `prepend`, with the recipes for Python, Node and Go, and the Python example fixed: its `activate` alias runs
   in a child process and activates nothing.
3. `dirvana run`.
4. The authorization notice, once decided.

## Tests that decide whether `prepend` is right

In real bash, zsh and fish sessions, with the final `PATH` compared entry by entry:

- enter, move within, enter a child, go back, leave;
- a virtualenv activated before or inside, and deactivated before or after a reload;
- an entry the user already had, once and twice;
- a variable that was unset, was empty, or is changed by hand while inside;
- a child replacing the parent's list, and extending the parent's `value` and `sh`;
- a nested shell, and an interrupted load;
- a session started by the previous version, whose state has no `lists`.
