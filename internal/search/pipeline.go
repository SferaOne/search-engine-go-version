package search

import (
	"context"
	"log"
	"sync"

	"golang.org/x/sync/errgroup"
	"search-engine/internal/domain"
)

// Pipeline — последовательно исполняемые стадии стратегий.
type Pipeline struct {
	stages [][]domain.Strategy
}

// PipelineBuilder собирает пайплайн по заполненным ключам и target.
//
// Stage 1 (параллельно): независимые стратегии
//   - policy_by_number, vehicle, client_profile_id, customer, document
//
// Stage 2 (после stage 1): зависимые
//   - policy_by_person — читает PersonIDs из SearchContext
//
// При target=CUSTOMER выполняется только customer-стратегия (stage 1).
// При target=DOCUMENT выполняется только document-стратегия (stage 1).
// При target=POLICY (default) — полный пайплайн с 2-этапным поиском.
type PipelineBuilder struct {
	registry []domain.Strategy
}

func NewPipelineBuilder(strategies []domain.Strategy) *PipelineBuilder {
	return &PipelineBuilder{registry: strategies}
}

var stage1Names = map[string]struct{}{
	"policy_by_number":  {},
	"vehicle":           {},
	"client_profile_id": {},
	"customer":          {},
	"document":          {},
}

var stage2Names = map[string]struct{}{
	"policy_by_person": {},
}

func (pb *PipelineBuilder) Build(req domain.SearchRequest) *Pipeline {
	var active []domain.Strategy
	for _, s := range pb.registry {
		if s.CanHandle(req) {
			log.Printf("[DEBUG] pipeline: strategy %s CAN handle request", s.Name())
			active = append(active, s)
		} else {
			log.Printf("[DEBUG] pipeline: strategy %s cannot handle request", s.Name())
		}
	}

	target := req.Target
	var stage1, stage2 []domain.Strategy
	for _, s := range active {
		if _, ok := stage1Names[s.Name()]; ok {
			allowed := allowedByTarget(s.Name(), target)
			if !allowed {
				log.Printf("[DEBUG] pipeline: strategy '%s' filtered out by target=%s", s.Name(), target)
				continue
			}
			stage1 = append(stage1, s)
		} else if _, ok := stage2Names[s.Name()]; ok {
			if target == domain.TargetPolicy || target == "" {
				stage2 = append(stage2, s)
			}
		}
	}

	var stages [][]domain.Strategy
	if len(stage1) > 0 {
		stages = append(stages, stage1)
	}
	if len(stage2) > 0 {
		stages = append(stages, stage2)
	}

	log.Printf("[DEBUG] pipeline: target=%s, stage1=%s, stage2=%s",
		target, strategyNames(stage1), strategyNames(stage2))

	return &Pipeline{stages: stages}
}

// allowedByTarget — фильтрация stage-1 стратегий по target (как в Java).
func allowedByTarget(name string, target domain.SearchTarget) bool {
	switch target {
	case domain.TargetCustomer:
		return name == "customer"
	case domain.TargetDocument:
		return name == "document"
	default:
		return true
	}
}

func strategyNames(strategies []domain.Strategy) []string {
	names := make([]string, len(strategies))
	for i, s := range strategies {
		names[i] = s.Name()
	}
	return names
}

// Execute исполняет стадии последовательно, стратегии внутри стадии — параллельно.
// Ошибка отдельной стратегии логируется и не прерывает запрос
// (блок просто не добавляется в результат) — как в Java-версии.
func (p *Pipeline) Execute(ctx context.Context, req domain.SearchRequest) (results map[string]domain.ResultBlock, failed int) {
	results = make(map[string]domain.ResultBlock)
	sc := &domain.SearchContext{Request: req}

	for stageIdx, stage := range p.stages {
		log.Printf("[DEBUG] pipeline: executing stage %d with %d strategies", stageIdx, len(stage))

		g, gctx := errgroup.WithContext(ctx)
		var mu sync.Mutex
		outcomes := make([]*domain.ResultBlock, len(stage))

		for i, strategy := range stage {
			i, strategy := i, strategy
			g.Go(func() error {
				block, err := strategy.Execute(gctx, sc)
				if err != nil {
					log.Printf("[ERROR] [%s] strategy %s failed: %v", req.QueryID, strategy.Name(), err)
					mu.Lock()
					failed++
					mu.Unlock()
					return nil
				}
				outcomes[i] = block
				return nil
			})
		}

		if err := g.Wait(); err != nil {
			// Контекст отменён (например, клиент отключился).
			log.Printf("[DEBUG] pipeline: stage %d interrupted: %v", stageIdx, err)
			return results, failed
		}

		for i, strategy := range stage {
			if outcomes[i] == nil {
				log.Printf("[DEBUG] [%s] strategy %s → no block (nil)", req.QueryID, strategy.Name())
				continue
			}
			log.Printf("[INFO] [%s] strategy %s → block '%s': total=%d",
				req.QueryID, strategy.Name(), strategy.BlockName(), outcomes[i].Total)
			results[strategy.BlockName()] = *outcomes[i]
		}

		log.Printf("[DEBUG] pipeline: stage %d completed, resultsKeys=%v", stageIdx, mapKeys(results))
	}

	return results, failed
}

func mapKeys(m map[string]domain.ResultBlock) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
