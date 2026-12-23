package scenario

import (
	"bytes"
	"errors"
	"fmt"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/forhad-h/haytham-platform/spec"
)

const schemaURL = "https://github.com/forhad-h/haytham-platform/spec/scenario.v1.schema.json"

var compiledSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(spec.ScenarioV1))
	if err != nil {
		return nil, fmt.Errorf("embedded scenario schema: %w", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(schemaURL, doc); err != nil {
		return nil, err
	}
	return c.Compile(schemaURL)
})

// Schema returns the JSON Schema of scenario format v1.
func Schema() []byte { return spec.ScenarioV1 }

// validateSchema checks a JSON scenario document against the format v1 schema.
func validateSchema(doc []byte) error {
	sch, err := compiledSchema()
	if err != nil {
		return err
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc))
	if err != nil {
		return err
	}
	if err := sch.Validate(v); err != nil {
		var ve *jsonschema.ValidationError
		if errors.As(err, &ve) {
			return fmt.Errorf("scenario does not match format v1:\n%s", schemaErrors(ve))
		}
		return err
	}
	return nil
}

// schemaErrors flattens a validation error tree into one "- /path: message" line per leaf.
func schemaErrors(ve *jsonschema.ValidationError) string {
	var buf bytes.Buffer
	var walk func(u jsonschema.OutputUnit)
	walk = func(u jsonschema.OutputUnit) {
		if len(u.Errors) == 0 && u.Error != nil {
			loc := u.InstanceLocation
			if loc == "" {
				loc = "/"
			}
			fmt.Fprintf(&buf, "  - %s: %s\n", loc, u.Error.String())
		}
		for _, c := range u.Errors {
			walk(c)
		}
	}
	walk(*ve.BasicOutput())
	return string(bytes.TrimRight(buf.Bytes(), "\n"))
}
