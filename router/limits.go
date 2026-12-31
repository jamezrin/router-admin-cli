package router

import "context"

// Limiter is implemented by features that know what the router accepts. Limits
// are data for people and scripts, with a type per feature. Check remains the
// authority.
type Limiter interface {
	Limits(ctx context.Context) (any, error)
}

// ListLimits are the limits of a list.
type ListLimits struct {
	MaxItems int `json:"max_items,omitempty"`
}
