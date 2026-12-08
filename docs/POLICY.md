# Policy

A policy is the trusted part of a run. It says which commands judge a change
and which paths a change may touch. Everything else — the change, the task,
the output of the checks — is treated as untrusted input.

## The file

Put `nonnofactory.json` at the root of your repository:

```json
{
  "allowed_paths": ["**"],
  "protected_paths": ["tests/", ".github/", "go.sum"],
  "checks": [
    { "id": "vet",  "argv": ["go", "vet", "./..."],  "timeout_seconds": 300 },
    { "id": "test", "argv": ["go", "test", "./..."], "timeout_seconds": 900 }
  ],
  "env": { "GOFLAGS": "-mod=vendor" },
  "image": "golang:1.24-alpine@sha256:8bee1901f1e530bfb4a7850aa7a479d17ae3a18beb6e09064ed54cfd245b7191",
  "network": false
}
```

| Member | Meaning |
| --- | --- |
| `allowed_paths` | Paths a change may add, modify or delete. Required. |
| `protected_paths` | Paths a change may never touch. Wins over `allowed_paths`. |
| `checks` | Commands that must all exit 0 on the candidate. `id` is lowercase letters, digits, `-` and `_`. `argv` is executed directly, without a shell. |
| `env` | Variables set for the checks, on top of the defaults. |
| `image` | Container image for `--isolation container`. Must be pinned by digest. |
| `network` | Allow network access from the container. Default false. |

A pattern is an exact path (`go.mod`), a directory prefix ending in `/`
(`tests/`), or `**` for everything. Unknown members are an error.

## Where policy comes from, and why

`nonnofactory attest` reads the policy **from the base commit**, never from
the candidate, and automatically protects `nonnofactory.json` itself. A
change therefore cannot relax the checks that judge it, delete the tests it
is supposed to pass, or widen its own scope. Changing the policy is a normal
reviewed change of its own: once it is in the base, later changes are judged
by it.

To use a policy kept outside the repository, pass `--policy FILE`. Whoever
replays the evidence must then pass the same file.

Protect what defines "passing": test directories, CI configuration, lock
files, and anything the checks read as expected output. A change that needs
to touch a protected path is not evidence-eligible under that policy and
needs a human reviewer; that is the intended outcome.

## The environment of a check

**Process isolation (default).** The check runs in a fresh temporary copy of
the tree. It sees only an allow-list of host variables (`PATH`, the temp
directory, the home directory, `GOROOT`); tokens and cloud credentials are
dropped. Go is configured not to download anything (`GOPROXY=off`), to
ignore user configuration and workspaces, and to use a private build cache.
Override any of this with `env` — for example `"GOPROXY": "https://proxy.golang.org"`
if your checks need to fetch modules. A process can still read other files
on the machine and use the network.

**Container isolation.** With `--isolation container` each check runs in a
fresh container from `image`: only the copy of the tree is mounted, there is
no network unless `network` is true, all capabilities are dropped, and none
of the host environment is passed in. Dependencies must be in the image or
vendored. This needs Docker.

A verifier can insist on it: `nonnofactory verify BUNDLE --require-isolation container`.

## Not supported yet

Symbolic links and submodules in the repository, and per-check resource
limits.

## A command as the worker

`nonnofactory run --task TEXT -- COMMAND` runs COMMAND in a private copy of
the base commit and then applies this same policy to what it leaves behind.
The command is not part of the policy and is not trusted: it is chosen by
whoever starts the run, it runs as a host process with a minimal environment
plus the variables named in `--pass-env`, and its output is stored redacted
as `worker.log`. The checks that judge its work can still run in a
container.
