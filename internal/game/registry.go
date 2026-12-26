package game

import (
	"fmt"
	"regexp"
	"sort"
)

var validSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,31}$`)

type Registry struct {
	plugins map[string]Plugin
	slugs   []string
}

func NewRegistry() *Registry {
	return &Registry{
		plugins: make(map[string]Plugin),
	}
}

func (r *Registry) Register(p Plugin) error {
	if p == nil {
		return fmt.Errorf("game plugin must not be nil")
	}
	slug := p.Meta().Slug
	if !validSlugPattern.MatchString(slug) {
		return fmt.Errorf("invalid game slug %q", slug)
	}
	if _, exists := r.plugins[slug]; exists {
		return fmt.Errorf("duplicate game slug %q", slug)
	}
	r.plugins[slug] = p
	r.slugs = append(r.slugs, slug)
	sort.Strings(r.slugs)
	return nil
}

func (r *Registry) Get(slug string) (Plugin, bool) {
	p, ok := r.plugins[slug]
	return p, ok
}

func (r *Registry) Has(slug string) bool {
	_, ok := r.plugins[slug]
	return ok
}

func (r *Registry) List() []Plugin {
	out := make([]Plugin, 0, len(r.slugs))
	for _, slug := range r.slugs {
		out = append(out, r.plugins[slug])
	}
	return out
}

func (r *Registry) Slugs() []string {
	out := make([]string, len(r.slugs))
	copy(out, r.slugs)
	return out
}
