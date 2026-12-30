# Environment model: what dirvana should manage, and how

Status: **decided, and implemented in PR #47**, apart from the final removal of `sh:`.

## Question

Can dirvana offer what a Python virtualenv does, for any tool, without patching around each shell?
A virtualenv is three things:

| Part | Generic form | Dirvana today |
|---|---|---|
| Commands of the project come first | entries in front of `PATH` | by rewriting the whole variable (before `prepend`) |
| Tools know where they are | variables | yes |
| Libraries are isolated | done by the tool itself (`pyvenv.cfg`, `node_modules`, modules) | no, and it should stay so |

So the missing part is the first one. Everything fragile in the code around variables comes from it:
a list is handled as one opaque string that dirvana has to recognize later to take
its share back.

## The rule

**A `cd` computes values. It never runs a command.** Commands run when the user types an alias or a function.

Until it goes, `env: {sh: ...}` is the only exception, and it costs a second approval, code generated in three shell
syntaxes with its syntax errors contained, and values dirvana can only recognize afterwards.

## Decisions

| Idea | Verdict | Why |
|---|---|---|
| 1. Remove `sh:` | **Yes, in steps** | Every use in our documentation has a replacement that works today |
| 2. `prepend`: dirvana adds entries to a list variable and removes those same entries | **Yes** | A template already extends `PATH`, but as one opaque string |
| 3. `dirvana run -- cmd` | **No** | `eval "$(dirvana export)"` already does it where there is no hook |
| 4. Restrict which commands `sh:` accepts | **No** | `git`, `make` or `npm` run whatever their own config says: a list would only look safe |
| 5. Dirvana runs the `sh:` commands itself | **No** | Hides errors, and Ctrl-C can leave the previous project loaded |
| 6. Aliases and functions as executables on `PATH` | **No** | Changes what scripts run; breaks functions that act on the shell |
| 7. A private directory per project (`DIRVANA_ENV`) | **No** | `{{.DIRVANA_DIR}}/.bin` already does it |
| 8. A `venv:` key | **No** | Two lines do it, and dirvana stays free of any language |
| 9. Functions run as aliases do | **Yes** | No text of a config is ever code in the user's shell |
| 10. `allow` shows what a config defines | **Yes** | An authorization given without knowing is worth little |
| 11. Tell when an allowed config changed | **Yes, without blocking** | Asking again each time is tiresome for whoever edits it every day |
| 12. Trusted directories, whose projects need no `allow` | **No** | A dubious repository cloned there would be loaded |

## 1. Removing `sh:`

### What the documentation used it for

The examples held 29 in YAML, and **not one of the variables was read** by an alias or a function of its file.

| Use | Replacement | Tried |
|---|---|---|
| `pwd`, project name | `{{ .DIRVANA_DIR }}`, `{{ base .DIRVANA_DIR }}` | yes |
| Name or hash of the current directory | `{{ .USER_WORKING_DIR \| sha256sum \| trunc 8 }}` | yes |
| `whoami` | `{{ env "USER" }}` | yes |
| Extending `PATH` | `{{ .DIRVANA_DIR }}/bin:{{ env "PATH" }}` | yes, with a virtualenv too |
| Git branch or commit, date, user id | in the alias that needs it; stale after `git checkout` otherwise | yes |
| Content of a file such as `VERSION` | in the alias that needs it | yes |
| Version of a tool | ask the tool | - |
| Generating a file, such as a kubeconfig per directory | alias with `when: {file: ...}` and `else:` | yes |
| A secret | in the function that needs it, so it does not stay in the session | yes |

### What is lost

A value that comes from a command **and** that programs started by hand must find in their environment: a token
read by an editor, for instance. That program has to be started through an alias. This is the case to look for
in real configurations before the last step below.

### What it does not solve

`dirvana allow` stays. An unknown repository can still define an alias named `ls`, or put its own directory in
front of `PATH`. Only the second approval goes.

Templates hold to the rule too. They cannot run commands, and since PR #47 neither use the network
(`getHostByName` is refused) nor hold a `cd` for long.

### Steps

1. **Done in PR #47**: the documentation and examples do without it, and say why. Values computed from the
   directory follow it on every `cd`, which the first version of that PR broke.
2. **Done in PR #47**: `dirvana validate` and `dirvana status` point at each `sh:` and name the replacement.
3. A major version refuses it. The approval, its prompt and `--auto-approve-shell`, the containment of its syntax
   errors and the recomputing on `cd` are deleted.

No option is added to `sh:` in the meantime: `refresh: cd` was removed before being released.

## 2. `prepend`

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
- **`prepend` excludes `value` and `sh`** in the same definition.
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

The right interpreter in the project, in a child project and in
aliases; everything gone on leaving; a virtualenv activated before entering found again.

### Traps

- **Variables with an implicit default.** With `MANPATH` unset, `man` uses its own list. Setting it to one
  directory hides every system page (checked: `manpath` then returns that directory only). `XDG_DATA_DIRS` has a
  default too. Dirvana cannot know them all, and must not add a trailing `:`, which means the current directory
  in `PATH`. The documentation says so.
- **Shadowing.** An entry can hold a `git` or an `ls`, and unlike an alias it applies to every program started
  from the session. That is the point of the feature, and already possible with `PATH: "..."`.
- **Shell startup files.** A login shell may rebuild `PATH` and move our entries back. This happens to a
  virtualenv too. The startup run of the hook is a full load, which puts them in front again.
- **Fish** keeps `PATH` as a list and joins other variables with `:`. The value is exported as one string, which
  fish splits for names ending in `PATH`. Tested with another name too.

### What it will let us delete

`DIRVANA_GIVEN_*`, the self-reference detection and `withoutGiven` only serve definitions that read their own
variable. `dirvana validate` suggests `prepend` for them, and the major version that drops `sh:` can refuse
them too.

## 3. Functions run as aliases do

Of the 53 functions in our examples, 20 needed nothing an alias does not have, 29 only `$1` or `$@`, and 4 the
user's shell, always for a `cd`. Those four were the only reason to put the text of a config in that shell, where
a body that closed its own function had the rest of its text run on `cd`, without approval.

A function is now defined in the shell as a call to `dirvana exec NAME "$@"`. The process it starts defines the
function, so that `return`, `local` and recursion work, and defines beside it the other names of the config that
the body mentions, each as a call to `dirvana exec` too.

- **Lost**: functions that change the shell. They belong in the user's own rc file, and `dirvana validate` points
  at those ending with `cd`, `export` or `source`. Also what the body used of the rc file, and a few milliseconds.
- **Calling without end** starts one process more each time. `dirvana exec` stops at 50 inside one another.
- **Kept**: the `functions` key. `sh -c '...' --` inside an alias would be worse to write.

## 4. Authorization

`dirvana allow` stays, for a directory. Without any `sh:`, an allowed config can run code through an alias named
`ls`, `PATH`, `PROMPT_COMMAND`, `BASH_ENV` or `GIT_CONFIG_*`: no list of harmless settings would hold.

- **It shows** the names a config defines, and what those taking the place of a command will run.
- **It records** a hash of each definition as written, templates not expanded. When the file differs on a later
  load, or when an alias is run, the definitions added, changed or removed are told once, on the terminal.
  Without a terminal nobody saw it: it is told again next time.
- A directory allowed by an older version has nothing to compare to. What it holds on the next load is recorded.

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

Without `sh:` there is nothing left to run.

### Aliases and functions as executables

The attraction: they would work in a `Makefile`, in every shell, and leaving would remove one directory. The
prototype did that, and then:

- **Scripts change behavior.** With `ls: ls --color=always -l` and `grep: grep -n` visible to it, a harmless loop
  over `$(ls dir)` read `total`, `-rw-r--r--` and `root` as file names. An alias is an interactive shortcut, and
  shells keep it out of scripts for this reason.
- **It fails away from the project.** `cd / && hello` in a script finds no config: `exec` goes by the current
  directory.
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

## Order

1. One release with all of PR #47, where `sh:` still works.
2. A major version without `sh:`, once real configurations have moved.

## Tests that decide whether `prepend` is right

In real bash, zsh and fish sessions, with the final list compared entry by entry:

- enter, move within, enter a child, go back, leave;
- a virtualenv activated before or inside, and deactivated before or after a reload;
- an entry the user already had, once and twice;
- a variable that was unset, was empty, or is changed by hand while inside;
- a child replacing the parent's list, and extending the parent's `value` and `sh`;
- a nested shell, and an interrupted load;
- a session started by the previous version, whose state has no `lists`.
