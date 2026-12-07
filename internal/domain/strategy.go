package domain

import "context"

// SearchContext — типизированный контекст пайплайна.
// Stage-1 стратегии (customer, document) заполняют PersonIDs.
// Stage-2 (policy_by_person) читает PersonIDs.
type SearchContext struct {
	Request SearchRequest

	// PersonIDs — object_id / customer_id персон, найденных на stage 1.
	PersonIDs []string
}

// AddPersonIDs добавляет id персон в контекст.
func (sc *SearchContext) AddPersonIDs(ids ...string) {
	sc.PersonIDs = append(sc.PersonIDs, ids...)
}

// Strategy — стратегия поиска.
// CanHandle определяет, активируется ли стратегия по заполненным полям.
// Execute выполняет поиск и опционально пишет в SearchContext.
// Возвращает nil-блок, если нечего возвращать.
type Strategy interface {
	Name() string

	// BlockName — имя блока в итоговом ответе (results[blockName]).
	BlockName() string

	CanHandle(req SearchRequest) bool

	Execute(ctx context.Context, sc *SearchContext) (*ResultBlock, error)
}
