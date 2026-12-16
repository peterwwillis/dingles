# 32. `init` does not silently skip work

Status: Accepted
Category: Hooks and init

Switching storage modes warns the user to run `dingles doctor --fix` to move
tickets that are stranded in the other mode. `init` outside a git repository is
fine, and later commands must not fail merely because there is no git
repository when the mode is `current`.
