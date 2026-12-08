# tscnlint

`tscnlint` is a standalone Go CLI that checks Godot 4 `.tscn` and `.tres` files for structural damage **before the editor opens them**. It is meant for the moment after a `git rebase` or `git merge`: git merges the text cleanly, but the scene can be internally inconsistent (an `ExtResource("3_abc")` whose declaration was dropped, two `[ext_resource]` entries with the same id, a node whose `parent=` no longer exists). Godot loads such files with silent data loss and writes the reduced state back on the next save.

One static binary, no runtime dependencies, about 100 ms for a project with 1,000 scenes. The full design is in [docs/design.md](docs/design.md).

## Install

```sh
go install github.com/mobiuscode-com/tscnlint/cmd/tscnlint@latest   # or download a release binary
make build                                                       # from a checkout: bin/tscnlint
```

## Use

```sh
tscnlint                         # lint every scene/resource of the project (found via project.godot)
tscnlint scenes/ player.tscn     # only these files / directories
tscnlint --changed               # only files changed vs HEAD (staged, unstaged, untracked)
tscnlint --changed=main          # ... vs another ref
tscnlint --changed --staged-only # lint the staged version of each changed file
tscnlint --strict                # warnings fail the run too
tscnlint --format json|github|sarif|gitlab|text
tscnlint --enable TL303 --disable ext-unused
tscnlint --fix [--dry-run]       # safe fixes only, see below
tscnlint --list-rules
```

Exit codes: `0` clean, `1` errors (or warnings with `--strict`), `2` usage/config error or no project root, `3` internal error.
Info findings ("not verified": a path runs into an imported model that cannot be loaded) are printed with `-v` only. `format=2` (Godot 3) files are skipped.

### Config: `.tscnlint.yaml`

```yaml
exclude:                 # globs relative to the project root (** supported)
  - "addons/**"
rules:
  TL103: off             # off | info | warning | error
  ext-target-duplicate: error
  TL303: warning         # naming an opt-in rule enables it
strict: false
```

Suppress a finding for one tag with a comment directly above it: `; tscnlint:disable TL103,TL114` (Godot strips comments on save, so permanent suppressions belong in the config).

### `--fix`

Only mechanical, reversible-by-git fixes; everything else stays report-only:

- remove `[ext_resource]` / `[sub_resource]` blocks nothing references (TL103, TL114), repeated until nothing more becomes unused;
- duplicate ext ids (TL101): identical declarations are merged; declarations with different targets are renumbered and their references rewritten **only if** each reference can be attributed to exactly one declaration (`instance=` takes a `PackedScene`, `script` takes a `Script`). Otherwise the file is left alone and the problem is reported.

Files with syntax errors or merge markers are never modified; line endings and BOM are kept. `--dry-run` lists what would change. Review the result with `git diff`.

## Git integration

Strongest guard: lint after every replayed commit and stop at the first broken one.

```sh
git config alias.rb '!f() { git rebase --exec "tscnlint --changed=HEAD~1" "$@"; }; f'
git rb main      # stops on the first commit whose scenes fail; fix, then git rebase --continue
```

`tscnlint hooks install [--force]` writes `pre-commit` (blocks broken staged scenes), `post-rewrite` (after a rebase) and `post-merge` hooks into the hooks directory git uses (honors `core.hooksPath`) and never overwrites a foreign hook without `--force`. Projects using the pre-commit framework or lefthook can reference `.pre-commit-hooks.yaml` instead.

## CI

```yaml
# GitHub Actions: findings appear as PR annotations (--format github is automatic)
- uses: actions/setup-go@v5
  with: { go-version: "1.22" }
- run: go install github.com/mobiuscode-com/tscnlint/cmd/tscnlint@latest
- run: tscnlint
```

```yaml
# GitLab CI: findings appear in the merge request's Reports tab on every tier
tscnlint:
  stage: test
  image: golang:1.22-alpine
  script:
    - go install github.com/mobiuscode-com/tscnlint/cmd/tscnlint@latest
    # the reported paths are relative to where tscnlint runs, so call it from
    # the repo root (or pass --root) or GitLab will not match the MR diff
    - tscnlint --format gitlab > gl-code-quality-report.json
  artifacts:
    when: always
    reports:
      codequality: gl-code-quality-report.json
```

GitLab shows the report in the merge request's **Reports** tab on every tier:
the Code Quality widget lists a severity badge, the rule message, and a
clickable `path:line` for each finding. Inline gutter annotations in the
**Changes** view are an Ultimate-tier GitLab feature, so budget for that tier
if you want findings next to the offending line. See
[GitLab Code Quality](https://docs.gitlab.com/ci/testing/code_quality/) for
the tier capability table.

## Rules

```text
TL001  parse-error                error    file tokenizes: balanced brackets, closed strings, every line is a tag, property or comment
TL002  merge-markers              error    no unresolved git conflict markers
TL003  header                     error    first tag is gd_scene/gd_resource with a supported format
TL004  section-order              warning  tags follow ext_resource, sub_resource, node/resource, editable/connection
TL101  ext-id-duplicate           error    each [ext_resource] id appears once
TL102  ext-ref-undefined          error    every ExtResource("id") has a matching [ext_resource]
TL103  ext-unused                 warning  every [ext_resource] is referenced at least once
TL104  ext-path-missing           error    ext_resource path resolves to an existing file
TL105  ext-uid-mismatch           warning  ext_resource uid equals the uid of the file at path
TL106  ext-target-duplicate       warning  no two [ext_resource] share the same path or uid
TL111  sub-id-duplicate           error    each [sub_resource] id appears once
TL112  sub-ref-undefined          error    every SubResource("id") has a matching [sub_resource]
TL113  sub-ref-order              error    a SubResource inside a [sub_resource] refers to one declared earlier
TL114  sub-unused                 warning  every [sub_resource] is referenced
TL121  project-uid-duplicate      error    no two files in the project claim the same uid
TL201  root-count                 error    exactly one [node] without parent
TL202  parent-missing             error    parent path names a node declared earlier in the file
TL203  node-duplicate             error    no two nodes share a name under the same parent
TL204  unique-id-duplicate        error    each unique_id appears once
TL205  id-path-mismatch           warning  *_id_path / *_uid_path arrays match the unique ids of the named nodes
TL206  instance-invalid           error    instance= is an ExtResource of type PackedScene
TL207  editable-missing           warning  [editable path=...] names an existing node
TL208  nodepath-missing           warning  NodePath values of node_paths properties resolve to a node
TL301  connection-node-missing    error    connection from/to name existing nodes
TL302  connection-duplicate       warning  no two connections share signal, from, to and method
TL303  connection-method-missing  warning  connection target script defines the handler method (opt-in)
```

## Differences from the design doc

Where the design and Godot's loader disagree, Godot wins (checked with Godot 4.4.1 via `tools/crosscheck.sh`):

- **TL004** is an *error* when an `[ext_resource]`/`[sub_resource]` follows a later section (or an ext_resource follows a sub_resource): the loader stops with `Unknown tag`. A `[node]` after a `[connection]` is only a warning, Godot loads it.
- **TL003** accepts `format=3` and `format=4` (current Godot 4.6 files use 4); `format=2` is skipped.
- **TL202** reports an info (not an error) when a parent path runs into a scene that cannot be loaded, e.g. an imported `.glb`.
- **TL204** ignores override nodes (no `type`, no `instance`): they repeat the unique id of the inner node once per instance.
- **TL205** is deliberately conservative: it only flags an id path whose nodes are all declared in the file and which matches neither the full ancestor chain nor the last element, because the exact layout is only partly documented.
- `go.mod` says Go 1.22 (the toolchain available when this was built); nothing needs 1.23.

## Development

```sh
make test      # go vet + go test (includes a 1,000-scene run that must finish within 1 s)
make bench     # BenchmarkLintProject
make fuzz      # parser fuzzing
make corpus    # lint godotengine/godot-demo-projects at a pinned commit; expects zero errors
GODOT=/path/to/godot tools/crosscheck.sh   # optional: every fixture Godot complains about must fail tscnlint
go test ./... -update                      # rewrite golden files after an intended output change
```

Each rule has a fixture under `testdata/rules/<id>_<name>/` whose findings are marked inline with `; want: TLxxx` (or `; want+1:` on the line above), plus a golden `expected.txt`.

## License

[MIT](LICENSE). Contributions are welcome via pull requests on GitHub; please run `make test` first.
