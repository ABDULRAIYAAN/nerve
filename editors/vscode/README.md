# Nerve for VS Code

Syntax highlighting, auto-indent after `:`, bracket matching, folding and
`#` comment toggling for [Nerve](https://github.com/ABDULRAIYAAN/nerve) files (`.nrv`).

## Install from this folder

```sh
cd editors/vscode
npx @vscode/vsce package --skip-license  # makes nerve-lang-0.1.0.vsix
code --install-extension nerve-lang-0.1.0.vsix
```

Or copy this folder to `~/.vscode/extensions/nerve-lang` and restart VS Code.
