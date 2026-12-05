package selector

import "regressionselector/internal/domain"

// GraphIndex 保存正向依赖与反向影响邻接表。
type GraphIndex struct {
	graph   *domain.Graph
	reverse map[string][]string // reverse[B] = 直接依赖 B 的组件 A
	all     map[string]bool
}

// NewGraphIndex 构建依赖图索引。
func NewGraphIndex(graph *domain.Graph) *GraphIndex {
	idx := &GraphIndex{
		graph:   graph,
		reverse: map[string][]string{},
		all:     map[string]bool{},
	}
	for _, comp := range graph.Components {
		idx.all[comp.ID] = true
		for _, dep := range comp.DependsOn {
			idx.reverse[dep] = append(idx.reverse[dep], comp.ID)
		}
	}
	return idx
}

// Impact 从变更组件出发沿反向边 BFS，返回受影响组件及最短传播路径。
// 路径形如 ["model","prompt"]，表示变更沿 model<-prompt 方向传播到 prompt。
func (g *GraphIndex) Impact(changed []string) map[string][]string {
	paths := map[string][]string{}
	queue := make([]string, 0, len(changed))
	for _, comp := range changed {
		if !g.all[comp] {
			continue
		}
		if _, seen := paths[comp]; !seen {
			paths[comp] = []string{comp}
			queue = append(queue, comp)
		}
	}
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		for _, downstream := range g.reverse[cur] {
			if _, seen := paths[downstream]; seen {
				continue
			}
			path := append([]string{}, paths[cur]...)
			paths[downstream] = append(path, downstream)
			queue = append(queue, downstream)
		}
	}
	return paths
}
