## Contributing

If you're interested in contributing to `oapi-codegen`, the first thing we have to say is thank you! We'd like to extend our gratitude to anyone who takes the time to improve this project.

`oapi-codegen` is being actively maintained, however the two people who do so are very busy, and can only set aside time for this project every once in a while, so our release cadence is slow and conservative.

> [!NOTE]
> We're actively considering what needs to change to make `oapi-codegen` more sustainable, and hope that we can share soon some options.

This guide is a starting point, and we'll absolutely improve it on an ongoing basis. We've managed to go ~4 years without a substantial guide like this - sometimes to the detriment of contributors - and would love to keep improving this guide, and the project, for the best of the community.

### When may we not change things?

Generating code which others depend on, which is based on something as complex as OpenAPI is fraught with many edge cases, and we prefer to leave things as they are if there is a reasonable workaround.

We'll try to avoid adding too much noise into generated code, or introduce breaking changes (as per SemVer). See also "Backwards compatibility" in the README.

### Raising a bug

If you believe you have encountered a bug, please raise an issue.

> [!TIP]
> Please follow the [minimal reproductions](#minimal-reproductions) documentation to improve our ability to support triaging

This may get converted into a feature request if we don't deem it a bug, but a missing feature.

Please also tell us how you found the problem:

- **You ran into it** while generating code for an API you work on. Tell us what you were trying to do, and what the problem stopped you from doing.
- **It is hypothetical**: you noticed it while reading the code, testing edge cases, or running an automated survey of the project. Tell us why you think it is worth fixing: which specs would run into it, what happens when they do, and whether there is a workaround.

Both kinds of report are welcome, but they are not equally urgent. Many bugs exist that nobody ever runs into, and every fix is more code for us to maintain, so the problems people have actually hit come first.

### Asking a question

We'd prefer that questions about "how do I use (this feature)?" or "what do the community think about ...?" get asked using [GitHub Discussions](https://github.com/oapi-codegen/oapi-codegen/discussions) which allow the community to answer them more easily.

### Making changes that tweak generated code

If you are making changes to the codebase that affects the code that gets generated, you will need to make sure that you have regenerated any generated test cases in the codebase using `make generate`.

These generated test cases and examples provide a means to not only validate the functionality, but as they are checked in to source code, allow us to see if there are any subtle issues or breaking changes.

> [!NOTE]
> Significant changes to generated code are unlikely to be merged, especially in cases where there would be a breaking change that all consumers would have to respond to i.e. renaming a function or changing the function signature.
>
> However, if we can make this an opt-in feature (using the `output-options` configuration object) then that would be our preference.

### Feature enhancements

It's great that you would like to improve `oapi-codegen` and add new futures.

We would prefer there be an issue raised for a feature request first, especially if it may be a duplicate of existing requests. However, sometimes that isn't possible - or takes longer than the code changes required - so it can be excused.

Features that amend the way existing codegen works should - ideally - be behind an opt-in feature flag using the `output-options` configuration object.

### Minimal reproductions

> [!TIP]
> The minimal reproductions for bugs may get taken into the codebase (licensed under `Apache-2.0`) as a test-case for future regression testing
>
> However, this can only be done if you license the code under `Apache-2.0` itself - if you are comfortable doing so, please do.

When raising a bug report, or asking a question about functionality, it's super helpful if you can share:

- The version of `oapi-codegen` you're using
  - You _may_ get asked to update to a later - or latest - version, to see if the issue persists
- The YAML configuration file you're using
- The OpenAPI spec you're using
  - However, we would prefer it only be the _absolute minimum_ specification, to limit the noise while trying to debug the issue, and to reduce information exposure from internal API development
- What problem you're seeing
- Whether you ran into the problem yourself, or it is hypothetical (see [Raising a bug](#raising-a-bug))
- What the expected behaviour is
- What version of Go you're using

> [!CAUTION]
> When sharing a minimal reproduction, please be aware of sharing any internal information about the APIs you're developing, or any sensitive Intellectual Property.

### Contributing with an AI agent

If an AI coding agent writes your issues or pull requests, it must follow [AGENTS.md](AGENTS.md). Most agents read that file without being told to, but please check that yours has. Among other things, it asks for issues and pull requests written by an agent to be marked as such, and for each issue to say whether the problem was encountered or is hypothetical.

### Before you raise a PR

> [!NOTE]
> Please raise PRs from a branch that isn't the `master` or `main` branch on your repo. This generally means that as maintainers, we can't push changes to the branch directly.

Before you send the PR, please run the following commands locally:

```sh
make tidy
make test
make generate
make lint
```

It is important to use the `make` tasks due to the way we're (ab)using the Go module system to split the project into multiple modules to reduce our dependency bloat in the main module.

These are also run in GitHub Actions, across a number of Go releases.

If you think your change can be merged as it is, please raise a regular PR. Raise a draft PR only if you are looking for feedback or a design discussion before the change is finished, and tell us in the description what you would like to know.

Once a PR is not a draft, the [Greptile](https://www.greptile.com/) code review system, in addition to the maintainers, will go over your code.
It doesn't re-review updates, to save on costs, so if you would like a second review, tag `@greptileai` in one of your responses to the comments, and ask it
to redo the review, or push back if you think it's wrong. We've got it set very conservatively, but we've configured it with guidance on what to
watch for in PR's, since over the years, we've learned the pain points.

### "Should I @-mention the maintainers on an issue"

Please try to avoid pinging the maintainers in an issue, Pull Request, or discussion.

> [!NOTE]
> We're actively considering what needs to change to make `oapi-codegen` more sustainable, and hope that we can share soon some options.

The project is run on a volunteer basis, and as such, tagging us on issues - especially if you've just raised them - is largely unhelpful. We monitor the issues and work to triage them as best we can with the time we have allocated for it.
