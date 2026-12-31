# Nested Project Worktree Root Assumption

- Noodle's loop and worktree manager assume `projectDir` is also the Git checkout root.
- When a project is nested below an umbrella Git root, `worktree.NewApp` resolves the umbrella root while `Loop.worktreePath` expects `<projectDir>/.worktrees/<name>`, so create/dispatch/merge paths diverge.
- The Bentz factory avoids this by using the umbrella root as `projectDir` and keeping `noodle/` as implementation tooling.
- Proper nested-project support would require separating the Git worktree checkout root from the project subdirectory passed to dispatch.

See also [[codebase/worktree-gotchas]], [[principles/fix-root-causes]]
