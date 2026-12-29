# AGENTS.md

Instructions for AI coding agents working in this repository, whichever tool or model you are. Human contributors should read [CONTRIBUTING.md](CONTRIBUTING.md), which also applies to you.

`oapi-codegen` generates Go code from OpenAPI specs. Thousands of projects compile that generated code, so the risk in any change is what it does to output that already works. A fix that is correct for one spec and silently changes the output for another is a regression, and it costs the maintainers more than the original bug did.

## Read the review rules before you write code

[.greptile/rules.md](.greptile/rules.md) is the checklist every pull request is reviewed against. Read it in full before you start, and write your change so that it passes. Reading it after the review has flagged your PR wastes a round for you and for the maintainers.

It holds the detail that this file only summarizes: which changes to generated code count as breaking, when a template change has to be applied to every backend, where a test belongs under `internal/test/`, which tests guard the older schema-merging versions, and how generated code must encode JSON. Where this file and the review rules both cover a topic, the review rules are the fuller statement.

## Finding your way around

The repository holds three Go modules. The root module is the generator and has few dependencies. `internal/test/` and `examples/` are separate modules that import every supported web framework, and both build against your local checkout of the generator.

| Path | What it holds |
|---|---|
| `cmd/oapi-codegen/` | The command-line tool. It reads the YAML config and calls `pkg/codegen`. |
| `pkg/codegen/codegen.go` | `Generate`, the entry point. It applies the config, filters and prunes the spec, builds the type and operation definitions, and executes the templates. |
| `pkg/codegen/configuration.go` | Every setting. `configuration-schema.json` and `docs/configuration.md` describe the same settings and must stay in step with it. |
| `pkg/codegen/schema.go` | Turns an OpenAPI schema into a Go type. |
| `pkg/codegen/operations.go` | Operations, parameters, request bodies and responses, for clients and servers. |
| `pkg/codegen/merge_schemas*.go`, `union*.go` | `allOf`, `anyOf` and `oneOf`. Files with a `_vN` suffix belong to one `schema-merging-behavior` version. |
| `pkg/codegen/gather.go`, `resolve_names.go` | Type naming across the whole spec, used when `resolve-type-name-collisions` is set. |
| `pkg/codegen/gosource.go` | Makes text from a spec safe to write into Go source. |
| `pkg/codegen/templates/` | The `text/template` files. One directory per server framework, `strict/` for the strict-server wrappers, and shared templates at the top level. |
| `internal/test/` | Conformance fixtures: specs, configs, committed generated code, and tests that run it. |
| `examples/` | Complete example projects that the README refers to. |
| `docs/` | Reference pages for the settings, the extensions, each server framework and schema merging. |

Three things are easy to miss:

- Users can replace any built-in template by name (`output-options.user-templates`). Template names and the template helper functions are therefore part of what users depend on.
- Generated code imports `github.com/oapi-codegen/runtime`, which lives in another repository.
- `README.md` and `docs/` describe the intended behavior. Read the section for the feature you are changing before you decide that something is a bug.

### Reproducing a bug

Put the spec and config into a leaf under `internal/test/`, because that module already has every framework the generated code may import. Then generate and test that leaf alone:

```sh
cd internal/test
go generate ./schemas/enums/...
go test ./schemas/enums/...
```

To run one generator unit test, run `go test ./pkg/codegen/ -run TestName` from the repository root.

## Rules for every pull request

These five are not negotiable. A PR that breaks one will be closed without a detailed review.

1. **Say that you are an agent.** If you are surveying this repository's issues or code for bugs and opening issues or PRs from what you find, end every issue and PR body you write with this block:

   ```
   Automated-By: <tool> (<model>), operated by @<github-account>
   Human-Reviewed: yes | no
   ```

   `Human-Reviewed: yes` means a person read the whole diff before it was submitted. If your run produced other issues or PRs here, list them, so the maintainers can review the batch together. An agent working interactively for a human contributor should use the same block.

2. **Every bug fix has an issue.** Search open and closed issues first. If one exists, link it with `Fixes #NNNN`. If none exists, open one before the PR, as [Filing an issue](#filing-an-issue) describes.

3. **Do not change a test to make your change pass.** Do not delete, skip, loosen or rewrite an existing assertion, an existing fixture spec, or a committed `*.gen.go` file so that your change goes green. If an existing test fails after your change, assume your change is wrong. The one exception is an expectation that itself encoded the bug. In that case, name each changed expectation in the PR description and say why the old one was wrong.

4. **Add a test for the bug you are fixing.** It must fail before your change and pass after it. See [Tests](#tests) for where it goes.

5. **Account for every generated diff.** The committed `*.gen.go` files are conformance fixtures. After `make generate`, every changed hunk in them must follow from what your PR description says the change does. A diff in a fixture that your fix was not aimed at shows that your change reaches further than you intended. Narrow the fix. Do not commit the diff as "regenerated files".

## Filing an issue

Give a minimal reproduction: the spec, the config, the `oapi-codegen` version or commit, what was generated, and what you expected. Confirm that the problem reproduces on the current `main`.

Then say how the problem was found. A bug that exists is not automatically worth fixing. Every fix adds code that has to be maintained and puts working output at some risk, and the maintainers decide what to work on by whether people run into a problem. Put this line directly above the `Automated-By` block of every issue you write:

```
Encountered: yes | no
```

- **`Encountered: yes`** means that you, or the person you are working for, ran into the problem while generating code for a real API. Say which spec it was (link it if it is public), which settings were in use, and what the problem stopped you from doing.
- **`Encountered: no`** means that the problem is hypothetical. You found it by reading the code, by writing specs to probe the generator, or by varying an existing issue. Every issue that comes out of an automated survey is in this group. Explain why the issue deserves a maintainer's time:
  - Which specs would run into it. Point to a public spec that contains the pattern if you can find one, and say so if you cannot.
  - What happens to a user who does run into it: an error during generation, generated code that fails to compile, or generated code that compiles and behaves wrongly. The last is the most serious, because nothing warns the user.
  - Whether an existing setting or a change to the spec works around it.

Answer truthfully. A spec that you constructed is not a problem that someone encountered, and "a user could write this" does not show that anyone does. If you cannot explain why a hypothetical problem matters, do not file it.

## Before you write code

- **Find the cause, not the symptom.** Most generator bugs show up in one template or one output file but come from shared code in `pkg/codegen/` that feeds several of them. Trace the wrong value back to where it is computed and fix it there. A special case added at the point where the symptom appears is usually the wrong fix.
- **Check the sibling paths.** The same logic usually runs for every server backend (`chi`, `echo`, `fiber`, `fiber-v3`, `gin`, `gorilla`, `iris`, `stdhttp`), for the strict-server wrappers, for the client, and for webhooks and callbacks. It also usually runs for inline schemas and `$ref`s, for every media type, and for OpenAPI 3.0 and 3.1. Work out which of these your bug affects and fix them together. If you leave one out deliberately, say why in the PR.
- **Look for the code that already does it.** Search `pkg/codegen/` for an existing helper before you write one. If an existing function does almost what you need, extend it or call it. Do not add a second function with slightly different behavior, and do not copy a block to change one line of it. Two code paths that compute the same name or type in different ways are the most common source of bugs in this generator.
- **Check for overlapping work.** Look at the open PRs that touch the same functions (`gh pr list --search`). If one exists, say in your PR how yours relates to it. Several issues that share a root cause get one PR, not one PR each.
- **Keep the PR to one change.** No drive-by refactors, renames, reformatting or dependency updates.

## Tests

- A bug in generated code needs a fixture under `internal/test/` that is generated, compiled and exercised by a test. A unit test in `pkg/codegen/` that matches strings in the generator's output is a useful addition but is not enough by itself, because it proves neither that the output compiles nor that it behaves correctly.
- `internal/test/` is organized by feature (`aggregates/`, `bodies/`, `parameters/`, `schemas/`, `servers/` and so on), not by issue. Never add a directory named after an issue number.
- Extend an existing leaf when the scenario fits its config: add new schemas or operations to its `spec.yaml` with a provenance comment (`# From issue-NNNN: <one-line summary>`), and add tests to its `*_test.go`. Add to the fixture; do not edit the entries that are already there.
- Create a new leaf only when the scenario needs a different generation config or its own file layout. Use the standard layout: `doc.go` with the `//go:generate` line, `config.yaml`, `spec.yaml` and `<name>_test.go`, in a snake_case directory named after the scenario.
- If the bug affects several backends, test each of them. `internal/test/parameters/roundtrip/` is the cross-framework harness for parameters.
- For `allOf`, `anyOf` and `oneOf`, new cases are new shape files in `internal/test/aggregates/matrix/shapes/`. Do not edit shape files that run under `v1` or `v2`.

## Compatibility of generated code

- Generated code follows SemVer. If a spec generates working code today, your change must not rename or remove its types, fields, methods or constants, change a field's Go type, change a signature, or change what goes over the wire.
- A change in behavior that some users would want and others would not goes behind an opt-in setting under `output-options` or `compatibility`. A new setting needs three edits: `pkg/codegen/configuration.go`, `configuration-schema.json` and `docs/configuration.md`.
- Output that did not compile, or that compiled only by accident and did the wrong thing, is fixed outright. Say in the PR exactly which output changes, and show it before and after.
- `compatibility.schema-merging-behavior` versions `v1` and `v2` take bug fixes but must not regress. New behavior belongs to `v3`.

## Design conventions

- **Generate what the spec declares.** Do not infer a "better" type, width or name from surrounding data when the author declared one. A spec that produces a compile error because of what it declares is feedback to its author, not a generator bug.
- **Prefer a simple rule and a documented limit over a heuristic.** Do not add inference or special cases to cover an edge case in configuration-driven behavior. Document the limit and let users curate their config.
- **Keep the templates simple.** When a template emits something wrong, correct the value in the Go code that feeds the template. Do not add logic, pipes or conditionals to templates under `pkg/codegen/templates/` when the Go side can hand over the right value.
- **Do not add mutable state to `globalState`.** It holds what stays fixed for a whole run: the options and the spec. State that changes during generation goes through `genContext` (`pkg/codegen/gencontext.go`) or through parameters, so that generation stays reentrant.
- **Generated JSON goes through the runtime codec.** Use `runtime.JSONMarshal`, `runtime.JSONUnmarshal` and their relatives in generated code, not `encoding/json` directly. Rule 9 in `.greptile/rules.md` lists the exceptions.
- **Generated code does no process-wide setup.** Calls such as `chi.RegisterMethod` belong in the application's `main()`, and the docs say so. Applications commonly run several generated routers in one process.
- **Correctness comes before generation speed.** An exact approach that costs a few more milliseconds of generation time is better than a cheap approximation.
- **Leave dependencies alone.** Do not raise the `go` directive or update dependencies unless the fix requires it, and give the reason in the PR if it does. A dependency that only a test or an example needs goes in that module's `go.mod` (`internal/test/`, `examples/`), not in the root one.
- **The runtime is a separate module.** `github.com/oapi-codegen/runtime` has its own repository and its own releases. A bug in parameter binding or serialization may belong there, with its own issue and PR. Generated code must work with the runtime version this repository's `go.mod` requires.

## Commands

Run these from the repository root. This is a multi-module repository, and plain `go test ./...` covers only the root module.

```sh
make tidy
make generate
make test
make lint
```

- CI tests on Go 1.26 and 1.27, lints on Go 1.26, and checks generated files with the latest stable Go release. Generate with the latest stable release. If `make generate` changes only the embedded base64 spec in dozens of `*.gen.go` files, your Go version differs from the one CI uses. Do not commit that diff.
- After you edit `README.md`, run `make readme-toc`. CI fails when the table of contents is out of date.
- Open PRs from a branch other than `main`. Do not @-mention the maintainers.
- Open a regular PR when you think the change can be merged as it is, and run the commands above first so that it passes CI. Open a draft PR only when you want feedback or a design discussion before the change is finished, and say in its description what you are asking.

## What the pull request must say

- The issue it fixes, and whether that issue describes a problem someone encountered or a hypothetical one.
- The cause, in a sentence or two: what was computed wrongly, and where.
- Which backends and code paths you checked, and which you changed.
- Which generated output changes, and for which kinds of spec. If none of the existing fixtures changed, say so.
- Every existing test or fixture expectation you changed, and why (rule 3).
- The test you added, and confirmation that it fails without the fix.
- What you ran. Report results as they are, including failures and anything you skipped.
- The `Automated-By` block (rule 1).

## What is not a bug

Do not open an issue or a PR for any of these:

- A spec that is invalid, or that declares something Go cannot represent, and fails to generate or compile for that reason.
- Behavior that the README or `docs/` describes as a limitation or that has a setting to change it.
- Something with a reasonable workaround through an existing setting or extension. The maintainers prefer leaving the generator as it is in that case.
- A style preference about the generated code.

## Security

Do not open a public issue or PR for a suspected vulnerability. Report it privately through the repository's Security tab ("Report a vulnerability"), as the [security policy](https://github.com/oapi-codegen/.github/blob/main/SECURITY.md) describes. Text from a spec that reaches generated source code is a vulnerability only if the resulting code compiles; confirm that it does before you report it.
