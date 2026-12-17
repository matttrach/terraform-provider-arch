---
page_title: "Compatibility policy"
description: |-
  What a release of the arch provider promises about configuration, state, generated code and the versions it pins.
---

# Compatibility policy

The arch provider follows [Semantic Versioning](https://semver.org/). This page says what a version number promises about four things: your configuration, your Terraform state, the code the provider generates, and the toolchain versions it pins. If a release breaks one of these promises, that's a bug; please [open an issue](https://github.com/matttrach/terraform-provider-arch/issues).

## Version numbers

From 1.0.0:

- A **patch** release (1.0.x) fixes bugs. It adds no attributes and changes no defaults.
- A **minor** release (1.x.0) adds features, such as optional attributes, resources, data sources, adapter kinds or entry kinds. Configuration written for an earlier 1.x release keeps working.
- A **major** release (2.0.0) is the only kind that may break a 1.x configuration or state. Its release notes list each breaking change and how to upgrade.

Before 1.0.0, a minor release (0.N.0) may break things, and its CHANGELOG entry says how to upgrade. A patch release (0.N.M) only fixes bugs.

Every release is a GitHub release with zipped binaries and a `SHA256SUMS` file, and the [CHANGELOG](https://github.com/matttrach/terraform-provider-arch/blob/main/CHANGELOG.md) lists its changes.

## Configuration

A 1.x release doesn't:

- remove or rename a resource, data source, attribute, adapter kind, entry kind or browser input;
- make an optional attribute required, or narrow the values an attribute accepts;
- change a default value.

A release may reject a configuration that an earlier release accepted by mistake, when that configuration couldn't produce working code. Its release notes say so.

Something that will be removed in 2.0.0 is deprecated in a 1.x minor release first. Its documentation says so, and using it produces a warning that names its replacement. It keeps working until 2.0.0.

## State

Every resource schema has a version. A release that changes a schema raises its version and adds a state upgrader, so Terraform upgrades state written by an earlier release of the same major version on the next plan, with no manual steps.

The resources that generate code (`arch_entity`, `arch_port`, `arch_use_case`, `arch_adapter`, `arch_presenter` and `arch_composition_root`) are at schema version 1, which added `fragments[*].sha256` and `drift`. State written at version 0, by provider 0.1.0, upgrades in place, and the next refresh fills in the new attributes.

An older release can't read state that a newer one has upgraded, so don't go back to an older release after an apply.

The acceptance tests check every change against state that 0.20.0 wrote: they apply examples with that release, then check that the current build upgrades the state, plans no changes and destroys what the release created.

## Generated code

Each resource owns fragments of the target repository, and leaves the code beside them alone; see [who owns the generated code](../index.md#who-owns-the-generated-code).

For the same configuration, a 1.x release keeps the outside of the generated code: the file paths, the exported names and their signatures, and the settings and environment variables an adapter kind or entry kind reads. It may change the bodies of generated functions and tests, for example to fix a bug or test more, and it may add symbols. The release notes say when a release changes generated code.

The generated code always passes its generated tests, because an apply runs the target's test suite before it writes anything; see [how an apply works](../index.md#how-an-apply-works).

Upgrading the provider doesn't rewrite code by itself. Apply regenerates a resource's code when:

- its configuration changes, or something it depends on changes, such as its spec's `spec_lock_id` or its port's methods;
- its `drift` lists a fragment, because the code was edited outside Terraform;
- a symbol the new release generates for it is missing. Refreshing then finds the resource gone, and Terraform plans to create it again.

## Pinned versions

[`arch_project`](../resources/project.md) writes exact versions from a catalog built into the provider: the Go version in `go.mod`, and `typescript`, `@types/node` and `esbuild` in `package.json`. It records them in its `versions` attribute. It never overwrites an existing file, so a later release with newer versions doesn't change a project that's already scaffolded. Update those versions like any other dependency.

The catalog also pins the `sharp` version that the `aws_s3_image_transform` adapter kind loads at run time. The adapter exports it in its `dependencies` attribute, which you pass to [`arch_composition_root`](../resources/composition_root.md) to install into a Lambda bundle, so that version follows the release you apply with.

A patch or minor release may raise a pinned version to a newer minor or patch version. Raising a pinned tool to a new major version needs a minor release, and its release notes say so.

## Supported versions

| Tool      | Supported                                                                                                           |
| --------- | ------------------------------------------------------------------------------------------------------------------- |
| Terraform | 1.16 and 1.17, both tested on every pull request                                                                    |
| Go        | 1.26 or later on `PATH` at apply time, to run a Go target's tests                                                   |
| Node.js   | 24 or later at apply time, for TypeScript targets. Lambda bundles run on `nodejs24.x`                               |
| Languages | Go and TypeScript. Adapter kinds, entry kinds and [`arch_presenter`](../resources/presenter.md) are TypeScript only |

A minor release may add support for a new version. Support for an old version is only dropped in a minor release, and its release notes say so.
