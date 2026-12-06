package marketplacehub

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"az3d-backend/internal/marketplacehub/domain"
)

// Registry holds all isolated marketplace adapters behind the unified domain contract.
type Registry struct {
	providers map[domain.MarketplaceID]domain.MarketplaceProvider
}

func NewRegistry(providers ...domain.MarketplaceProvider) *Registry {
	m := make(map[domain.MarketplaceID]domain.MarketplaceProvider, len(providers))
	for _, p := range providers {
		m[p.ID()] = p
	}
	return &Registry{providers: m}
}

func (r *Registry) Get(id domain.MarketplaceID) (domain.MarketplaceProvider, error) {
	norm := domain.MarketplaceID(strings.ToLower(strings.TrimSpace(string(id))))
	p, ok := r.providers[norm]
	if !ok {
		return nil, domain.NewNotFound(
			"MARKETPLACE_NOT_FOUND",
			fmt.Sprintf("Marketplace '%s' não registrado. Disponíveis: mercadolivre, shopee, amazon.", id),
		)
	}
	return p, nil
}

func (r *Registry) ListInfo(ctx context.Context, accountKey string) ([]domain.MarketplaceInfo, error) {
	ids := make([]string, 0, len(r.providers))
	for id := range r.providers {
		ids = append(ids, string(id))
	}
	sort.Strings(ids)

	out := make([]domain.MarketplaceInfo, 0, len(ids))
	for _, id := range ids {
		info, err := r.providers[domain.MarketplaceID(id)].Info(ctx, accountKey)
		if err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, nil
}
