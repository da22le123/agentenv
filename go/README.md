# agentenv in Go

A port of the bash script `../agentenv`, which stays the reference (the paper's results come from it).
Same command line, environment variables, exit codes, declaration format, commit messages and output text.
Standard library only; it calls `nix`, `nix-env`, `git`, `tar` and `unzip` exactly as the script does.

Where it differs from the script, on purpose (each has a test in `cli_test.go`):

- `add <name>` for an unknown name whose other spellings find nothing (`rsvg-convert`, `librsvg2-bin`) prints the usual
  "No package named ..." reply. The script exits there with no message.
- `init` says so when the package index cannot be fetched, and leaves nothing behind. The script exits silently.
- `restore` also restores a version that differs only in the pinned package index (`flake.lock`, `channel`).
- The effect lines of a restore request never read two entries as one rename.
- `approve` that fails (download, build) leaves the request waiting and the declaration clean, and says so.
- Entries and requests are written with a JSON encoder; ordinary values give the same bytes as the script.
- A name given twice to `add` or `remove` counts once.
- `status` answers when the baseline file is missing.
- Commands that change things hold a lock (`~/.agentenv/lock`), so two at once run one after the other.
- Names given to `remove` and `update`, names inside a request and request ids are checked like the names given to `add`.
- A download address with a user name in it is refused; upper-case and dotted spellings of local hosts are recognised.
- An option without its value (`add yq --url`) gets a message instead of bash's "unbound variable".

## Build

```sh
cd go
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags='-s -w' -o agentenv-go .
```

## Test

```sh
go test -cover ./...     # a few seconds; needs git, no Nix, no network, no Docker
```

`fake_test.go` holds a fake Nix (the `command` variable in `main.go` is the one place where programs are started);
`cli_test.go` runs whole command lines against it with a real git in a temporary directory.

## Use it in place of the script

The tests and the plugin call `agentenv` from `/tool`. Put the binary under that name in a directory of its own and mount that:

```sh
mkdir -p dist && cp go/agentenv-go dist/agentenv
docker run --rm -v "$PWD/dist:/tool:ro" -v "$PWD/test:/t:ro" nixos/nix bash /t/hostD.sh
```

`eval/run.py` mounts the repository root at `/tool` (the script). To run the evaluation with the binary:
`AGENTENV_TOOL_DIR="$PWD/dist" python3 eval/run.py ...`
