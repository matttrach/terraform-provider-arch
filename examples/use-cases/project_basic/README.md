# Project Basic Use Case

Builds a project from an empty directory.
`arch_project` scaffolds `target_path` as a new project: `go.mod` for Go; `package.json`, `tsconfig.json` and a `node:test` harness under `test/` for TypeScript, with `npm install` run unless `install = false`.
An `arch_entity` is then generated into it, so `domain/catalog/Bird.go` (`domain/catalog/Bird.ts`) passes the new project's own test suite.

The entity `depends_on` the project, so the project is created first and destroyed last.
Destroying removes the entity, then the project files that are unchanged since they were scaffolded, and the installed dependencies.

Tested by `test/project/basic` (Go and TypeScript).
