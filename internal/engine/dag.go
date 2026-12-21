package engine

import (
	"fmt"
	"sort"

	"github.com/wildandhya/devrun/internal/config"
)

// DAG holds the resolved dependency graph of processes.
type DAG struct {
	Order      []string
	Deps       map[string]map[string]config.DepCondition
	Dependents map[string][]string
}

// BuildDAG constructs a topologically sorted DAG from config using Kahn's algorithm.
func BuildDAG(cfg *config.Config) (*DAG, error) {
	inDegree := make(map[string]int, len(cfg.Processes))
	deps := make(map[string]map[string]config.DepCondition, len(cfg.Processes))
	dependents := make(map[string][]string, len(cfg.Processes))

	for name, proc := range cfg.Processes {
		inDegree[name] = len(proc.DependsOn)
		deps[name] = make(map[string]config.DepCondition, len(proc.DependsOn))
		for dep, cond := range proc.DependsOn {
			deps[name][dep] = cond
			dependents[dep] = append(dependents[dep], name)
		}
	}

	for dep := range dependents {
		sort.Strings(dependents[dep])
	}

	var queue []string
	for name, deg := range inDegree {
		if deg == 0 {
			queue = append(queue, name)
		}
	}
	sort.Strings(queue)

	order := make([]string, 0, len(cfg.Processes))
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		order = append(order, curr)

		var newlyReady []string
		for _, child := range dependents[curr] {
			inDegree[child]--
			if inDegree[child] == 0 {
				newlyReady = append(newlyReady, child)
			}
		}
		if len(newlyReady) > 0 {
			queue = append(queue, newlyReady...)
			sort.Strings(queue)
		}
	}

	if len(order) != len(cfg.Processes) {
		return nil, fmt.Errorf("cannot build DAG: dependency cycle detected")
	}

	return &DAG{
		Order:      order,
		Deps:       deps,
		Dependents: dependents,
	}, nil
}
