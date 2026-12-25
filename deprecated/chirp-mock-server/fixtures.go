package mockserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// reservedPrefix is the path namespace owned by the mock server itself.
const reservedPrefix = "/_mock/"

type fixture struct {
	body []byte
	// malformed is a truncated copy of body that is never valid JSON.
	malformed []byte
	// dynamic is set if the fixture has a rules file.
	dynamic *dynamicFixture
}

func truncate(body []byte) []byte { return body[:len(body)/2] }

// loadFixtures reads every .json file in fsys, keyed by the URL path that
// serves it: "nested/example.json" becomes "/nested/example".
func loadFixtures(fsys fs.FS) (map[string]fixture, error) {
	fixtures := make(map[string]fixture)
	rulesFiles := make(map[string][]byte) // keyed by the route they apply to
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Skipping non-regular files keeps symlinks from exposing files
		// outside the fixture directory.
		if !d.Type().IsRegular() || path.Ext(name) != ".json" {
			return nil
		}
		if base, ok := strings.CutSuffix(name, rulesSuffix); ok {
			body, err := fs.ReadFile(fsys, name)
			rulesFiles["/"+base] = body
			return err
		}
		route := "/" + strings.TrimSuffix(name, ".json")
		if strings.HasPrefix(route, reservedPrefix) {
			return fmt.Errorf("fixture %q uses the reserved path %s", name, reservedPrefix)
		}
		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		if !json.Valid(body) {
			return fmt.Errorf("fixture %q is not valid JSON", name)
		}
		trimmed := bytes.TrimSpace(body)
		// Half of an object or array always lacks its closing bracket. That
		// does not hold for scalars: half of 12 is 1, which is valid JSON.
		if trimmed[0] != '{' && trimmed[0] != '[' {
			return fmt.Errorf("fixture %q must contain a JSON object or array", name)
		}
		fixtures[route] = fixture{body: body, malformed: truncate(trimmed)}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("load fixtures: %w", err)
	}
	for route, rulesBody := range rulesFiles {
		fx, ok := fixtures[route]
		if !ok {
			return nil, fmt.Errorf("load fixtures: rules for %s have no matching fixture", route)
		}
		if fx.dynamic, err = newDynamicFixture(fx.body, rulesBody); err != nil {
			return nil, fmt.Errorf("load fixtures: rules for %s: %w", route, err)
		}
		fixtures[route] = fx
	}
	if len(fixtures) == 0 {
		return nil, fmt.Errorf("load fixtures: no .json files found")
	}
	return fixtures, nil
}
