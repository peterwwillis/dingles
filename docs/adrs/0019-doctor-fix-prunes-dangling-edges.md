# 19. `doctor --fix` prunes dangling edges

Status: Accepted
Category: Dependencies and referential integrity

Prunes dangling edges, except when the dangling-refs config option is enabled:
there the user already expects references it cannot resolve, so nothing is
pruned.
