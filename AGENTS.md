# Project Collaboration Rules

These rules apply to every task in this repository.

## User approval is required

- Ask the user before making any important decision. Explain the available
  options, the recommended option, and the relevant tradeoffs before acting.
- Treat a decision as important when it affects architecture, supported
  platforms, dependencies, build or release behavior, security, compatibility,
  public APIs, data formats, repository history, remote services, or the scope
  of the requested work.
- Do not commit, push, create releases or tags, trigger remote workflows, open
  pull requests, or otherwise change remote state without the user's explicit
  approval for that action.
- Read-only inspection and clearly requested, reversible edits inside this
  repository are allowed. If there is doubt whether an action is important,
  stop and ask.

## Do not modify the user's system

- Never install, update, remove, enable, disable, or configure software without
  the user's explicit prior approval.
- Never change operating-system settings, services, environment variables,
  registries, scheduled tasks, startup entries, shell profiles, package-manager
  state, or files outside this repository without the user's explicit prior
  approval.
- Do not run installers or package-manager install/update/remove commands
  without explicit approval, including indirect installation through scripts.
- If a required tool is missing, report it and ask the user how to proceed.
  Do not install it automatically.

## Local builds are prohibited

- Never compile or build this project, any part of it, or any related artifact
  on the user's computer. This prohibition is absolute and is not an action for
  which approval should be requested.
- Do not run local cross-compilation, packaging, release, installer-generation,
  or artifact-generation commands.
- Do not run tests, validation tools, scripts, IDE tasks, or other commands when
  they compile code or can trigger a build as part of their operation.
- Do not download, install, configure, or select compilers, SDKs, build tools,
  runtimes, dependencies, or system components for local build purposes.
- Do not create local executables, binaries, libraries, packages, installers,
  archives, or other build outputs.
- Do not make decisions intended to enable or perform builds on this computer.
  Local building is out of scope and must remain disabled.
- Remote CI or GitHub Actions build configuration may only be designed or
  changed after the user explicitly approves the important choices. Running or
  triggering a remote workflow still requires separate explicit approval.

## Safe execution

- Before a command that can materially alter files, data, Git history, the
  machine, or a remote service, state exactly what it will change and obtain
  approval when required by the rules above.
- Prefer read-only checks and repository-local, reversible changes.
- Preserve unrelated user changes and never discard them without explicit
  approval.

