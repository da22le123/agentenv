# agentenv in Go

A port of the bash script `../agentenv`, which stays the reference (the paper's results come from it).
Same command line, environment variables, exit codes, declaration format, commit messages and output text.
Standard library only; it calls `nix`, `nix-env`, `git`, `tar` and `unzip` exactly as the script does.

One intended difference: `add <name>` for an unknown name whose other spellings find nothing
(`rsvg-convert`, `librsvg2-bin`) now prints the usual "No package named ..." reply. The script exits there with no message.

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

`eval/run.py` mounts the repository root at `/tool`, where the script is found first; to run the evaluation with
the binary, mount `dist` there instead.
