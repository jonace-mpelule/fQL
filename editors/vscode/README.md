# FQL for VS Code

Run `npm ci` in this directory. Build the matching CLI with `make build`
at the repository root and make its `fql` executable available on the extension
host's PATH. From this directory, launch the extension development host.

```sh
code --extensionDevelopmentPath="$PWD"
```

Open a trusted project with `.fql` or `.fQL` files.

The extension highlights FQL syntax and uses `fql lsp` for syntax diagnostics
while typing, diagnostics for the current file from the saved project on open
or save, and completion for language keywords and types from open schema files.
Run `fql validate` to validate the entire project and surface errors in unopened
files. The extension is available in source form.
