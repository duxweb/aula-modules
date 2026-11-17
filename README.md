# Aula official modules

Each directory is an independently versioned Go module: `system`, `install`, `ai`, and `knowledge`. The starter preinstalls all four as source modules. Models remain private under each module's `internal/`; cross-module integration uses public contracts.

Run each module's tests from its own directory. For cross-repository development, use the Aula temporary-modfile helper. Public module files must not include local checkout paths or `go.work`. See the [development guide](https://github.com/duxweb/aula/blob/main/docs/development.md). Publish directory-prefixed tags such as `ai/v0.1.0`; publish Aula and the changed Oro/Runa dependencies first.
