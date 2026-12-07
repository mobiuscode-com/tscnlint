# tscnlint: Design Doc

## Context and goals

`tscnlint` is a standalone Go CLI that checks Godot `.tscn` and `.tres` files for structural damage before the Godot editor opens them. It runs locally after a git rebase or merge, and later in CI.

**Problem.** Rebasing branches that both touched a scene produces text that git merges cleanly but that is internally inconsistent: an `ExtResource("3_abc")` whose `[ext_resource]` line was dropped, two `[ext_resource]` entries with the same `id`, a node whose `parent=` no longer exists. Godot's text loader does not stop on most of these. A missing external resource is reported as a dependency error and the property loads as null; a node under a missing parent is skipped. The next save in the editor writes that reduced state back, so content is lost silently.

**Goals**

- Detect every reference inside a scene or resource file that does not resolve, without running Godot.
- Detect references from a file to the project (`res://` paths, `uid://` values) that do not resolve.
- Report each problem with file, line, rule id and a one-line fix hint, in human and machine formats.
- Run in well under 1 s for a project with \~1,000 scene files, so it fits a git hook.
- Ship as one static binary for macOS, Linux and Windows.

**Non-goals**

- Linting GDScript (use `gdlint` from gdtoolkit).
- Validating property names or types against the Godot class database (possible later, see open questions).
- Auto-fixing files. v1 only reports; a `--fix` mode is a later milestone.
- Supporting Godot 3 (`format=2`). Files with `format=2` are skipped with a notice.

## Godot text format reference

The parser targets Godot 4.x text files (`format=3`), including the 4.6 additions (`unique_id`, `*_id_path`). Everything below was checked against the Godot docs page *TSCN file format* and `scene/resources/resource_format_text.cpp` on Godot master (2026-12-03).

**File layout.** A file is a sequence of tags `[name key=value ...]`, each followed by zero or more `key = value` property lines. Lines starting with `;` are comments. Whitespace outside strings is not significant. Sections appear in this order:

| Order | Tag | In | Key attributes |
| --- | --- | --- | --- |
| 0 | `gd_scene` / `gd_resource` | first line | `format`, `uid`, `type` (resource only), `load_steps` (deprecated since 4.6, ignore) |
| 1 | `ext_resource` | both | `type`, `uid`, `path`, `id` |
| 2 | `sub_resource` | both | `type`, `id` |
| 3 | `resource` | `.tres` only | the main resource's properties |
| 3 | `node` | `.tscn` only | `name`, `type`, `parent`, `instance`, `instance_placeholder`, `owner`, `index`, `groups`, `node_paths`, `unique_id`, `parent_id_path`, `owner_uid_path` |
| 4 | `editable` | `.tscn` only | `path` |
| 4 | `connection` | `.tscn` only | `signal`, `from`, `to`, `method`, `flags`, `binds`, `unbinds`, `from_uid_path`, `to_uid_path` |

**Resource references.** `ExtResource("id")` points at an `[ext_resource]` by its `id`; `SubResource("id")` points at a `[sub_resource]`. The two id spaces are separate, so the same id may appear in both. A sub\_resource must be declared before any SubResource() that uses it; Godot fails to parse otherwise ("sub-resources stored out of order"). Old files may use numeric ids (`ExtResource(1)`); treat them as strings.

**External paths.** `path` is normally `res://...`, but a path relative to the file is also valid. `uid` is `uid://<base34>`. Since Godot 4.4, scripts and shaders keep their uid in a sibling `<file>.uid` file; imported assets keep it in `<file>.import` (`uid="uid://..."` under `[remap]`); scenes and resources keep it in their own header.

**Node tree.** The first `[node]` is the root and has no `parent`. Every other node has `parent` as a path relative to the root: `"."` for direct children, `"Arm/Hand"` deeper. A root with `instance=` (and no parent) means the scene inherits from that scene. A node with `instance=` and no `type` is an instanced sub-scene. A node with neither `type` nor `instance` overrides a node from an inherited or instanced scene, so its parent may not be defined in this file.

**Unique ids (4.6+).** `unique_id=<int>` tracks a node across renames. `parent_id_path`, `owner_uid_path`, `from_uid_path` and `to_uid_path` are `PackedInt32Array` paths of unique ids that back up the matching name path.

**Property values** use Godot's Variant syntax: `Vector2(1, 2)`, `PackedStringArray("a")`, `NodePath("../Foo")`, `&"string_name"`, dictionaries `{ "k": v }`, arrays `[...]`, typed arrays `Array[Type]([...])`, multiline strings. The linter only needs to tokenize these well enough to find `ExtResource(`, `SubResource(`, `NodePath(` and string literals.

## Lint rules

v1 ships 26 rules in four groups. An `error` fails the run (exit 1). A `warning` fails only with `--strict`. An `info` is printed with `-v` and never fails. Each rule has a stable id (used in config and inline suppressions) and a kebab-case name.

**File structure (TL0xx)**

| Id | Name | Severity | Check | Typical rebase cause |
| --- | --- | --- | --- | --- |
| TL001 | parse-error | error | File tokenizes: balanced brackets and parentheses, closed strings, every line is a tag, a `key = value`, a comment or blank | Hand-resolved conflict cut a multiline value in half |
| TL002 | merge-markers | error | No line starts with ` <<<<<<<  `, `=======`, ` >>>>>>>  ` or ` \|\|\|\|\|\|\|  ` | Unresolved conflict |
| TL003 | header | error | First tag is `gd_scene` (`.tscn`) or `gd_resource` (`.tres`); `format=3`. `format=2` → skip file with an info | Header duplicated or lost |
| TL004 | section-order | warning | Tags follow ext\_resource → sub\_resource → node/resource → editable/connection | Hunks from both sides appended in the wrong place |

**Resources (TL1xx)**

| Id | Name | Severity | Check | Typical rebase cause |
| --- | --- | --- | --- | --- |
| TL101 | ext-id-duplicate | error | Each `[ext_resource]` `id` appears once | Both branches added a resource and Godot reused the numeric prefix |
| TL102 | ext-ref-undefined | error | Every `ExtResource("id")` has a matching `[ext_resource]` | Declaration line dropped by the merge |
| TL103 | ext-unused | warning | Every `[ext_resource]` is referenced at least once | The usage was dropped; signals lost content. Godot itself removes it on next save |
| TL104 | ext-path-missing | error | `path` resolves to an existing file (`res://` from the project root, otherwise relative to the file) | File renamed or deleted on the other branch |
| TL105 | ext-uid-mismatch | warning | `uid` equals the uid of the file at `path` (header, `.uid` or `.import`). If `path` is missing but the uid exists elsewhere, the hint names the new path | File moved on the other branch |
| TL106 | ext-target-duplicate | warning | No two `[ext_resource]` share the same `path` or `uid` | Both branches added the same texture |
| TL111 | sub-id-duplicate | error | Each `[sub_resource]` `id` appears once | Both branches added a shape |
| TL112 | sub-ref-undefined | error | Every `SubResource("id")` has a matching `[sub_resource]` | Declaration block dropped |
| TL113 | sub-ref-order | error | A `SubResource("id")` inside a `[sub_resource]` refers to one declared earlier (Godot refuses to load otherwise) | Blocks reordered by the merge |
| TL114 | sub-unused | warning | Every `[sub_resource]` is referenced | Usage dropped |
| TL121 | project-uid-duplicate | error | No two files in the project claim the same uid | A file was copied on one branch, uid kept |

**Node tree (TL2xx, `.tscn` only)**

| Id | Name | Severity | Check | Typical rebase cause |
| --- | --- | --- | --- | --- |
| TL201 | root-count | error | Exactly one `[node]` without `parent` | Root block duplicated or lost |
| TL202 | parent-missing | error | `parent` path names a node declared earlier in the file. A path that runs into an instanced or inherited node is resolved by loading that scene (M3); until then it is an info | Parent renamed or deleted on the other branch |
| TL203 | node-duplicate | error | No two nodes share the same name under the same parent | Same node added on both branches |
| TL204 | unique-id-duplicate | error | Each `unique_id` appears once (4.6+) | Block duplicated |
| TL205 | id-path-mismatch | warning | `parent_id_path`, `owner_uid_path`, `from_uid_path`, `to_uid_path` match the unique ids along the name path | Parent renamed on one side only |
| TL206 | instance-invalid | error | `instance=` is an `ExtResource(...)` whose type is `PackedScene` | Wrong id after renumbering |
| TL207 | editable-missing | warning | `[editable path=...]` names an existing node | Instanced node removed |
| TL208 | nodepath-missing | warning | `NodePath("...")` values of properties listed in `node_paths` resolve relative to their node; paths leaving the scene are skipped | Target node renamed |

**Connections (TL3xx, `.tscn` only)**

| Id | Name | Severity | Check | Typical rebase cause |
| --- | --- | --- | --- | --- |
| TL301 | connection-node-missing | error | `from` and `to` name existing nodes | Node removed or renamed |
| TL302 | connection-duplicate | warning | No two connections share signal, from, to and method | Same connection added on both branches |
| TL303 | connection-method-missing | warning, opt-in | If `to` has `script = ExtResource(...)` pointing at a `.gd` file, that file contains `func <method>(` | Handler renamed in the script |

**Suppressing a finding.** A comment line directly above a tag disables rules for that tag: `; tscnlint:disable TL103,TL114`. Godot strips comments on save, so suppressions belong in `.tscnlint.yaml` for anything permanent.

## Architecture

A hand-written lexer and parser feed a typed scene model; rules run over that model plus a project-wide index. No regex parsing of tags, no cgo, no dependencies beyond the standard library, plus `gopkg.in/yaml.v3` for config.

&#91;embedded content: tscnlint pipeline · 7 stages\]

The index is built once per run from every file under the project root (the directory holding `project.godot`), even when only changed files are linted, because TL104, TL105 and TL121 need the whole picture.

**Package layout** (module `github.com/mobiuscode-com/tscnlint`, Go 1.23+):

```text
cmd/tscnlint/main.go        CLI entry, flag parsing, exit codes
internal/lexer/             Token stream: '[' ']' '=' '(' ')' '{' '}' ',' ':' idents, numbers, strings ("...", &"...", ^"..."), comments, newlines
internal/parser/            Tags + property assignments, Variant values as a light AST; keeps line/col on every node
internal/model/             File, ExtResource, SubResource, Node, Connection, Editable; ref lists (ExtRef, SubRef, NodePathRef)
internal/project/           Root discovery, file walk honoring .gdignore, uid map from headers / .uid / .import
internal/rules/             One file per rule group; registry; Rule and ProjectRule interfaces
internal/report/            text, json, github (workflow annotations), sarif 2.1.0, gitlab (Code Quality)
internal/config/            .tscnlint.yaml loading, severity overrides, path excludes
internal/gitfiles/          Changed-file discovery via `git diff --name-only` (exec, no libgit2)
testdata/                   Fixture projects (see Testing)
```

**Core types**

```go
type Severity int // Info, Warning, Error

type Finding struct {
    RuleID    string   // "TL102"
    Rule      string   // "ext-ref-undefined"
    Severity  Severity
    File      string   // path relative to project root
    Line, Col int
    Message   string   // ExtResource("3_abc") has no [ext_resource id="3_abc"]
    Hint      string   // optional fix hint
    Anchor    string   // enclosing tag + property text, never serialized; the gitlab reporter fingerprints it
}

type Rule interface {
    ID() string
    Name() string
    DefaultSeverity() Severity
    Check(ctx *Context, f *model.File, emit func(Finding))
}

type ProjectRule interface { // e.g. TL121
    ID() string
    Name() string
    DefaultSeverity() Severity
    CheckProject(ctx *Context, files []*model.File, emit func(Finding))
}
```

**Design decisions**

- **Tolerant parser.** On a syntax error, emit TL001, skip to the next line starting with `[`, and keep going, so one broken hunk does not hide the other findings in the file.
- **Reference collection during parsing.** The parser records every `ExtResource(...)`, `SubResource(...)` and `NodePath(...)` with its position and owning tag, so rules never re-walk values.
- **Header-only index reads.** For the uid map, read only the first tag of `.tscn` / `.tres` and the `[remap]` section of `.import`; the `.uid` file is one line. Target: a 1,000-file project indexed in under 100 ms on an SSD.
- **Parallelism.** Parse files with a worker pool (`runtime.NumCPU()`); sort findings by file, line, rule id before output so results are deterministic.
- **Sub-scene resolution (M3).** For TL202, TL207, TL208 and TL301 paths that cross an instanced or inherited node, parse the referenced `.tscn` from the index (memoized, cycle-guarded) and resolve into its tree.
- **Line-independent fingerprints.** `rules.Run` attaches an `Anchor` to every finding: the enclosing tag with its attributes — minus the ones the editor rewrites by itself, such as the `load_steps` resource counter — plus the property the finding sits on, rendered without any position. The gitlab reporter hashes rule id, path, anchor, column and an occurrence counter (numbered in message then line order within a group, never in emission order), so a finding keeps its GitLab fingerprint when lines are inserted above it or when the scene gains a resource, even if its message quotes a line number. The hash inputs are part of the report contract: changing them renumbers every existing fingerprint.

## CLI, output and config

One binary, one main command, a few flags. With no arguments it lints every `.tscn` and `.tres` file under the project root found by walking up from the current directory to `project.godot`.

```text
tscnlint [flags] [paths...]

  paths              Files or directories to lint (default: project root)
  --changed[=REF]    Lint only files changed vs REF (default: HEAD), incl. staged and untracked
  --staged-only      With --changed: lint the staged (index) version of each file
  --root DIR         Project root (default: nearest dir with project.godot)
  --format FMT       text | json | github | sarif | gitlab   (default: text; github when GITHUB_ACTIONS=true)
  --strict           Warnings fail the run too
  --enable IDS       Comma-separated rule ids or names to enable (e.g. TL303)
  --disable IDS      Comma-separated rule ids or names to disable
  --config FILE      Config path (default: <root>/.tscnlint.yaml if present)
  -v, --verbose      Also print info findings and timing
  --list-rules       Print all rules with id, name, default severity, description
  --version
```

**Exit codes**

| Code | Meaning |
| --- | --- |
| 0 | No failing findings |
| 1 | At least one error (or warning with `--strict`) |
| 2 | Usage or config error, project root not found |
| 3 | Internal error (panic recovered, I/O failure) |

**Text output** (default), grouped by file, colored when stdout is a TTY, `NO_COLOR` respected:

```text
scenes/level_01.tscn
  14:1   error    TL101 ext-id-duplicate      [ext_resource] id "3_k2x8a" is also declared on line 9
  88:12  error    TL102 ext-ref-undefined     ExtResource("5_qq1lm") has no [ext_resource id="5_qq1lm"]
  131:1  error    TL202 parent-missing        node "Lamp" has parent "Props/Shelf", which is not declared before line 131
                                              hint: "Props/Shelf" was renamed? closest match: "Props/Shelves"

3 errors, 0 warnings in 1 of 214 files (38 ms)
```

**JSON** is an object `{ "version": 1, "findings": [Finding...], "summary": {...} }` with the `Finding` fields from Architecture, severities as strings. **github** prints `::error file=...,line=...,col=...,title=TL102 ext-ref-undefined::message` lines. **sarif** is SARIF 2.1.0 with one `rule` entry per rule id, for GitLab or GitHub code scanning. **gitlab** is a JSON array of Code Quality findings for `artifacts:reports:codequality`: `description` (the message), `check_name` (the rule id), `severity` (`major`/`minor`/`info`), a stable `fingerprint` and `location` (`path` relative to the project root tscnlint linted — the directory holding `project.godot`, or `--root` — so GitLab matches the MR diff only if that is the repository root or the job runs with the right working directory; `lines.begin`); a clean run prints `[]`. GitLab has no hint field, so hints appear only in the other formats.

**Hints.** TL202, TL301 and TL207 suggest the closest existing node path (Levenshtein distance ≤ 3 on the last segment). TL105 names the path that currently owns the uid. TL102 lists ext ids that exist but are unused, since a renumbered id is the usual cause.

**Config** (`.tscnlint.yaml`, all keys optional):

```yaml
exclude:                 # glob patterns, relative to root; addons/ is a common pick
  - "addons/**"
  - ".godot/**"           # always excluded, listed for clarity
rules:
  TL103: off             # off | info | warning | error
  ext-target-duplicate: error
  TL303: warning         # enables an opt-in rule
strict: false
```

## Git and CI integration

The strongest guard is `git rebase --exec`, which lints after every replayed commit and stops the rebase at the first broken one, before Godot ever sees it. Hooks and CI back that up.

**During a rebase** (recommended alias, documented in the README):

```sh
git config alias.rb '!f() { git rebase --exec "tscnlint --changed=HEAD~1" "$@"; }; f'
git rb main      # stops on the first commit whose scenes fail, you fix, then git rebase --continue
```

**Hooks** shipped as `tscnlint hooks install`, which writes small shell hooks into `.git/hooks/` (or `core.hooksPath` if set), never overwriting an existing hook without `--force`:

| Hook | Command | Effect |
| --- | --- | --- |
| `pre-commit` | `tscnlint --changed --staged-only` | Blocks a commit with broken staged scenes |
| `post-rewrite` (arg `rebase`) | `tscnlint --changed=ORIG_HEAD` | Cannot block; prints a loud banner after a finished rebase |
| `post-merge` | `tscnlint --changed=ORIG_HEAD` | Same, after `git merge` / `git pull` |

`--staged-only` lints the index version of each file (`git show :path`) rather than the working tree, so partially staged files are judged as committed.

A `.pre-commit-hooks.yaml` in the tscnlint repo lets projects that use the pre-commit framework or lefthook reference it without the install command.

**CI.** The same binary runs in GitLab CI and GitHub Actions; `--format` picks a reporter the platform understands.

```yaml
# .gitlab-ci.yml
tscnlint:
  stage: test
  image: golang:1.23-alpine
  script:
    - go install github.com/mobiuscode-com/tscnlint/cmd/tscnlint@latest
    # the paths GitLab matches against the MR diff are relative to where the
    # job runs, so run it from the repo root or point --root at it
    - tscnlint --format gitlab > gl-code-quality-report.json
  artifacts:
    when: always
    reports:
      codequality: gl-code-quality-report.json
```

```yaml
# .github/workflows/tscnlint.yml (job step)
- uses: actions/setup-go@v5
  with: { go-version: "1.23" }
- run: go install github.com/mobiuscode-com/tscnlint/cmd/tscnlint@latest
- run: tscnlint   # auto-selects --format github, findings appear as PR annotations
```

**Releases.** GoReleaser builds static binaries (`CGO_ENABLED=0`) for linux/amd64, linux/arm64, darwin/arm64, darwin/amd64 and windows/amd64 on every tag, so CI and teammates without Go can download a binary instead of `go install`.

## Testing

Every rule is proven by a fixture that breaks it and a clean fixture that must stay silent; a golden-file test compares the full output.

**Fixture layout**

```text
testdata/
  clean/                      A small but real Godot 4.6 project (project.godot, scenes, .tres, .gd + .uid, a PNG + .import)
  rules/
    TL102_ext_ref_undefined/
      project.godot
      scene.tscn              Broken input; expected findings marked inline: ; want: TL102
      expected.txt            Golden text output (update with go test ./... -update)
    TL202_parent_missing/ ...
  parser/                     Edge cases: multiline strings, nested dicts, typed arrays, &"name", ^"node_path", comments, CRLF, BOM
  regressions/                Real broken scenes from rebases, anonymized
```

**Test kinds**

- **Lexer and parser unit tests**, table-driven, including fuzzing (`go test -fuzz=FuzzParse`) that asserts the parser never panics and always terminates.
- **Rule tests** driven by the `; want: TLxxx` markers: the test fails on a missing or an unexpected finding at that line, so fixtures document themselves.
- **Golden tests** per reporter (text, json, github, sarif, gitlab), the SARIF one validated against the 2.1.0 JSON schema and the GitLab one against the fields the Code Quality widget reads. The GitLab fingerprint is pinned further: stability across inserted lines, across the header attribute Godot rewrites by itself (`load_steps`) and among findings that share rule, file, anchor and column.
- **Round-trip corpus**: run the linter over every `.tscn` / `.tres` in the official `godotengine/godot-demo-projects` repo (pinned commit, fetched by a `make corpus` target, not committed). Expectation: zero errors, so false positives surface early.
- **Rebase simulation**: a Go test builds a temp git repo from `testdata/clean`, makes two branches that each add a resource and a node to the same scene, rebases one onto the other, and asserts tscnlint reports TL101 or TL203 when git produced a clean but broken merge.
- **Benchmark**: `BenchmarkLintProject` over a generated project of 1,000 scenes; CI fails if it exceeds 1 s on the runner.

**Cross-check with Godot (optional, M4).** A script runs `godot --headless --script tools/load_all.gd` on each fixture; it loads every scene with `ResourceLoader.load()` and prints dependency errors. For every fixture where Godot reports a problem, tscnlint must report at least one error.

## Implementation plan for Claude Code

Build in five milestones, each ending with `go vet ./... && go test ./...` green and a commit; M1 + M2 already solve the rebase problem.

1. **M1: Parser and file-local rules.** Lexer, tolerant parser, model, rule registry, text reporter, CLI with paths, `--root`, `--strict`, `--list-rules`, exit codes. Rules: TL001–TL004, TL101–TL103, TL106, TL111–TL114, TL201–TL208 (within the file), TL301, TL302. Fixtures and `; want:` test harness for each. Parser fuzz test.
2. **M2: Project index and git.** Root discovery, `.gdignore` and excludes, uid map from headers / `.uid` / `.import`. Rules TL104, TL105, TL121. `--changed`, `--staged-only`, `hooks install`, config file, `--enable` / `--disable`, inline suppressions. Rebase simulation test.
3. **M3: Cross-scene resolution.** Parse instanced and inherited scenes from the index (memoized, cycle-guarded) to resolve TL202, TL207, TL208, TL301 across scene boundaries; hints with closest-match paths. TL303 (opt-in). Demo-projects corpus run.
4. **M4: Reporters and release.** json, github, sarif reporters with golden tests; GoReleaser config; `.pre-commit-hooks.yaml`; README with the rebase alias, hook setup and CI snippets; benchmark gate; optional Godot cross-check script.
5. **M5 (later): `--fix`.** Safe automatic fixes only: remove unused ext/sub resources, renumber duplicate ext ids and rewrite their references when each usage is unambiguous. Everything else stays report-only.

**Working agreements for the implementing agent**

- Standard library only, plus `gopkg.in/yaml.v3`. No regex for tag parsing; regex is fine for merge markers.
- Every rule lives in `internal/rules/<group>.go`, registers itself in `init()`, and gets one broken fixture and a line in `--list-rules`.
- Messages name the exact id or path and the line of the related declaration; hints are optional, never guesses presented as fact.
- Never modify input files in v1. Read files as bytes; handle UTF-8 BOM and CRLF.
- When the format reference in this doc and Godot's loader disagree, Godot's `resource_format_text.cpp` wins; note the difference in a code comment.

**Open questions**

- Should TL103 / TL114 (unused resources) be errors? Godot drops them silently on save, so they are harmless, but they often point at a lost usage. Default: warning.
- Validate properties against the class database (`godot --dump-extension-api` JSON) to catch properties that belong to a node type that changed? Useful, but it ties the linter to a Godot version. Proposed for after M4.
- `.godot/uid_cache.bin` could speed up uid lookups but is a binary, version-specific cache and is gitignored. Proposed: never read it.
- Repo home: decided, public GitHub at `github.com/mobiuscode-com/tscnlint`, MIT license.

## Sources

- [TSCN file format](https://docs.godotengine.org/en/latest/engine_details/file_formats/tscn.html), Godot docs (latest), read 2026-12-03
- [resource\_format\_text.cpp](https://github.com/godotengine/godot/blob/master/scene/resources/resource_format_text.cpp), Godot master, read 2026-12-03: node, connection and editable tag fields; missing ext\_resource handling; sub\_resource ordering error
