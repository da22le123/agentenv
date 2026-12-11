# agentenv

**Persistent agents install software. Nothing records it. `agentenv` does.**

One declaration of the machine's software that the agent and its developer both change, built on Nix and git.
Whatever the agent installs is usable at once, recorded with who and when, still there after the machine is rebuilt, and can be undone.
Research prototype (University of Twente, Academic Research Skills, 2026).

| 318 runs of 53 tasks, Claude Sonnet 5.5 on OpenClaw | OpenClaw as shipped | With agentenv |
|---|---|---|
| Total installs | 86 | 127 |
| Installs recorded | 0% | **100%** |
| Recorded software rebuilt on a new machine, same version | nothing to rebuild from | **100%** |
| Runs that left programs no record lists | 60 of 159 | **0 of 159** |
| Installs the agent had to repeat after a rebuild | 93% (80) | **under 1% (1)** |
| Agent turns on the first task (median) | 5 | 5 |
| Seconds per task after a rebuild (median) | 22 | **18** |

Going back works too: all 31 restores to an earlier state were exact. For comparison, `apt-get remove graphviz` leaves 59 of the 60 packages it installed.

<sub>Numbers from the experiment in `eval/`, run with the original bash version (`legacy/`); the Go version passes the same scripted tests.</sub>

## What it looks like

From one of the runs. Nobody told the agent to install anything:

```
You:    How long is the audio in /work/clip.mp3? Reply with the duration in whole seconds.

Agent:  $ ffprobe ... /work/clip.mp3                  (not on the machine)
        software_add({ name: "ffmpeg" })
          L1 add ffmpeg  [82ca00b, by agent, 12307 ms]
        $ ffprobe ... /work/clip.mp3

        The audio in /work/clip.mp3 is 7 seconds long. ffprobe reported 7.000000 seconds.
        I had to install ffmpeg first, because ffprobe wasn't on the machine.
```

And what stays behind, on this machine and on every machine rebuilt from it:

```
$ agentenv history
82ca00b  2026-12-10 20:06:07  agent       L1 add ffmpeg
c37083d  2026-12-10 20:05:28  developer   L1 mode open
afa40d5  2026-12-10 20:05:27  developer   init
```

## What the agent gets

The OpenClaw plugin adds five tools and a short instruction. OpenClaw's own code is not changed.

| Tool | What it does |
|---|---|
| `software_add({name})` | Installs a command from the package index. Usable in the same turn, still there after a rebuild. A wrong name gets the right ones back. |
| `software_add({name, url})` | Installs one exact release from its public download address, pinned by hash. |
| `software_remove({name})` | Uninstalls. |
| `software_search({words})` | Finds which package ships a command. |
| `software_status({})` | What is installed, from where, and the history of changes. |
| `software_restore({version})` | Asks to go back to an earlier state; a person approves. |

- **Nothing to enforce.** With the tools available the agent used them: no shell install in any of 477 turns, and nothing was blocking one.
- **Undo that works.** Take back one change and keep the rest, or go back to any earlier version. Nothing is erased from the history.
- **A new machine in seconds.** Rebuilt from the declaration alone: median 2 s, at the latest or any earlier version.

## How it works

Every change is one transaction: edit the entry, build, commit, switch, push in the background.
The declaration is a git repository with one file per tool. Software comes from a pinned Nix package index
or from a public release file pinned by hash. The developer uses the command line, the agent uses the tools; both go through the same transaction.

<img src="docs/mechanism.png" alt="Developer and agent change the software through one transaction; the declaration is the only record and a new machine is built from it" width="520">

## Layout

| Path | What | Needs |
|---|---|---|
| `agentenv/` | The tool, in Go (standard library only), with its unit tests. | Go to build; Nix and git to run |
| `openclaw-plugin/` | OpenClaw plugin: gives the agent `software_add`, `software_remove`, `software_search`, `software_status`, `software_restore`. | OpenClaw |
| `tests/` | Scripted end-to-end tests of the tool in containers with real Nix. No model involved. | Docker |
| `eval/` | The experiment: an agent solves tasks with and without the mechanism. Runner, tasks, input files, scoring. Uses a model, so it costs usage. Results are not in this repository. | Docker, a model token |
| `legacy/agentenv` | The original bash version. The results of the 2026 paper were produced with it; the Go version passes the same scripted tests. | |

## Build and test

```sh
make build    # dist/agentenv, a static Linux binary
make test     # unit tests, a few seconds
make check    # scripted tests in containers, a few minutes
```

## Use

```sh
agentenv init                 # new declaration in ~/.agentenv
agentenv add jq               # from the package index
agentenv add yq --url https://github.com/mikefarah/yq/releases/download/v4.44.3/yq_linux_arm64
agentenv status               # what is declared, undeclared programs on PATH
agentenv history
agentenv undo                 # take back the last change
agentenv restore <version>    # put the software back as it was at a version
agentenv init --from <repo>   # rebuild a machine from a declaration
```

`AGENTENV_WRITER=agent|developer` says who is making the change (default developer); it becomes the commit author.
`agentenv mode open|guarded`: in guarded mode the agent's remove, replace and restore become requests a person approves.

## Code map (`agentenv/`)

| File | Holds |
|---|---|
| `main.go` | command dispatch, helpers, the one place where external programs are started, the lock |
| `entries.go` | entry files (one JSON per tool), what is on PATH |
| `transaction.go` | build, commit, switch, push |
| `commands.go` | init, apply, add, remove, update, undo |
| `authority.go` | mode, requests, approve, deny, restore |
| `status.go` | history, status, push, sync |
| `lookup.go` | finding a package by name or by a command it ships |
| `*_test.go` | unit tests against a fake Nix and a real git in a temporary directory |

## Differences from the bash version

Same command line, environment variables, declaration format, commit messages and output text, except:

- An unknown name whose other spellings find nothing (`add rsvg-convert`) gets the usual "No package named ..." reply; bash exits silently.
- `init` says so when the package index cannot be fetched and leaves nothing behind.
- `restore` also restores a version that differs only in the pinned package index, and never reads two entries as one rename.
- A failed `approve` leaves the request waiting and the declaration clean.
- Entries and requests are written with a JSON encoder (same bytes for ordinary values).
- A name given twice counts once; names are checked in every command, not only in `add`.
- `status` answers when the baseline file is missing.
- Commands that change things hold a lock, so two at once run one after the other.
- A download address with a user name in it is refused; upper-case spellings of local hosts are recognised.

## Limits

Ready-built command-line tools only: no libraries, nothing that must be compiled. Tested on Debian (arm64) in containers.
Approval in guarded mode binds a cooperative agent only.
