package router

import "context"

// Pages gives access to the raw pages of a router's panel, from which drivers
// are written. They hold personal data: never store them as they are.
type Pages interface {
	// Names lists the pages that are known to be safe to read. It must leave
	// out those that change something or whose effect is unknown.
	Names() []string
	// Read returns a page given by Names.
	Read(ctx context.Context, name string) (string, error)
}
