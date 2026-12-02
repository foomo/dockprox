package config

import (
	"github.com/invopop/jsonschema"
)

// Schema returns the JSON Schema of Config, as written to
// dockprox.schema.json. Besides standard keywords it carries three
// extensions for form renderers; editors ignore them:
//
//   - x-types on an Upstream property lists the upstream types it applies to.
//   - x-ref: upstreams marks a value that names an upstream.
//   - x-secret: true marks a value that may be a secret reference.
func Schema() *jsonschema.Schema {
	r := &jsonschema.Reflector{
		Anonymous:                 true,
		AllowAdditionalProperties: false,
	}

	return r.Reflect(&Config{})
}

// JSONSchemaExtend adds x-types to each type-specific property.
func (Upstream) JSONSchemaExtend(s *jsonschema.Schema) {
	for _, f := range upstreamFields {
		p, ok := s.Properties.Get(f.name)
		if !ok {
			continue
		}

		if p.Extras == nil {
			p.Extras = map[string]any{}
		}

		p.Extras["x-types"] = f.types
	}
}
