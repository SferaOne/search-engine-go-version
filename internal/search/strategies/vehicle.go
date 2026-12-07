package strategies

import (
	"context"
	"log"

	"search-engine/internal/domain"
	"search-engine/internal/elasticsearch"
)

// VehicleStrategy — поиск полисов по VIN или госномеру.
// Рекомендуемые top-level keyword-поля: vin, license_plate
// (вместо nested data.relations.VEHICLE.*).
type VehicleStrategy struct {
	es elasticsearch.Client
}

func NewVehicleStrategy(es elasticsearch.Client) *VehicleStrategy {
	return &VehicleStrategy{es: es}
}

func (s *VehicleStrategy) Name() string      { return "vehicle" }
func (s *VehicleStrategy) BlockName() string { return "policy" }

func (s *VehicleStrategy) CanHandle(req domain.SearchRequest) bool {
	return req.SearchKeys.VIN != "" || req.SearchKeys.LicensePlate != ""
}

func (s *VehicleStrategy) Execute(ctx context.Context, sc *domain.SearchContext) (*domain.ResultBlock, error) {
	keys := sc.Request.SearchKeys

	var query map[string]any
	switch {
	case keys.VIN != "":
		log.Printf("[INFO] [%s] VehicleStrategy: vin=%s", sc.Request.QueryID, keys.VIN)
		query = map[string]any{
			"term": map[string]any{"vin.keyword": keys.VIN},
		}
	default:
		log.Printf("[INFO] [%s] VehicleStrategy: licensePlate=%s", sc.Request.QueryID, keys.LicensePlate)
		query = map[string]any{
			"term": map[string]any{"license_plate.keyword": keys.LicensePlate},
		}
	}

	block, err := s.es.Search(ctx, []string{"policy"}, query, sc.Request.Pagination, sc.Request.Sort)
	if err != nil {
		return nil, err
	}
	return &block, nil
}
