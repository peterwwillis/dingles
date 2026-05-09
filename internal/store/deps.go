package store

import (
	"peterw.io/dingles/internal/types"
)

func checkCircularDeps(listIssues func() ([]*types.Issue, error), id string, dependsOn []string) error {
	issues, err := listIssues()
	if err != nil {
		return err
	}
	deps := make(map[string][]string)
	for _, issue := range issues {
		deps[issue.ID] = issue.DependsOn
	}
	deps[id] = dependsOn

	var visit func(node string, path map[string]bool) bool
	visit = func(node string, path map[string]bool) bool {
		if path[node] {
			return true
		}
		path[node] = true
		for _, dep := range deps[node] {
			if visit(dep, path) {
				return true
			}
		}
		delete(path, node)
		return false
	}

	path := make(map[string]bool)
	if visit(id, path) {
		return ErrCircularDep
	}
	return nil
}
