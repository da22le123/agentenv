# agentenv

One software declaration for a long-lived agent, changed by both its developer and the agent through the same path.
Research prototype (University of Twente, Academic Research Skills, 2026).

Every change is one transaction: edit the entry, build, commit, switch, push in the background.
The declaration is a git repository with one file per tool. Software comes from a pinned Nix package index
or from a public release file pinned by hash. A new machine is built from the declaration alone, at any version.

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
