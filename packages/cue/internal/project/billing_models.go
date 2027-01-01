package project

import (
	"database/sql"
	"errors"
	"slices"
)

type BillingModel struct {
	Provider string
	Model    string
}

func (p *Project) BillingModels() ([]BillingModel, error) {
	tx, err := p.beginCatalog(catalogRead)
	if err != nil || tx == nil {
		return nil, err
	}
	defer tx.close()
	strategy, err := tx.recordingStrategy()
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var models []BillingModel
	for _, route := range []*strategyRoute{&strategy.Performance, strategy.SFX, strategy.Ambience} {
		if route == nil {
			continue
		}
		model := BillingModel{route.Via, route.Model}
		if !slices.Contains(models, model) {
			models = append(models, model)
		}
	}
	return models, nil
}
