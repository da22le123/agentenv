# agentenv

One software declaration for a long-lived agent, changed by both its developer and the agent through the same path.
Research prototype (University of Twente, Academic Research Skills, 2026).

Every change is one transaction: edit the entry, build, commit, switch, push in the background.
The declaration is a git repository with one file per tool; packages come from a pinned Nix package index
or from a public release file pinned by hash. A new machine is built from the declaration alone, at any version.

## Contents

| Path | What |
|---|---|
| `agentenv` | The tool (bash). Needs Nix and git. `agentenv` without arguments lists the commands. |
| `openclaw-plugin/` | OpenClaw plugin that gives the agent `software_add`, `software_remove`, `software_search`, `software_status` and `software_restore`. |
| `test/` | Scripted tests of the tool and a small end-to-end test with OpenClaw in a container. |
| `eval/` | Runner, tasks, input files and scoring scripts used for the evaluation. Results are not in this repository. |

## Quick start

```sh
agentenv init                 # new declaration in ~/.agentenv
agentenv add jq               # from the package index
agentenv add yq --url https://github.com/mikefarah/yq/releases/download/v4.44.3/yq_linux_arm64
agentenv status               # what is declared, history, undeclared programs on PATH
agentenv undo                 # take back the last change
agentenv init --from <repo>   # rebuild a machine from a declaration
```

## Limits

Ready-built command-line tools only: no libraries, nothing that must be compiled. Tested on Debian (arm64) in containers.
Modes `open` and `guarded` exist; approval in `guarded` binds a cooperative agent only.
