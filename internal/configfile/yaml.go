package configfile

import (
	"fmt"

	"go.yaml.in/yaml/v4"
	"go.yaml.in/yaml/v4/plugin/errorformat/v3"

	"github.com/tbxark/proxyforge/internal/jsonobj"
)

// Keep source excerpts (including passwords on adjacent lines) out of parse errors.
var lineErrors = yaml.WithPlugin(errorformatv3.New())

// DecodeYAML walks nodes instead of decoding to a map. Key order in native proxy fields
// affects generated files, and timestamps in user text must stay strings.
func DecodeYAML(data []byte) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Load(data, &doc, lineErrors); err != nil {
		return nil, err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("expected a YAML mapping")
	}
	v, err := jsonValue(doc.Content[0])
	if err != nil {
		return nil, err
	}
	return jsonobj.Compact(v)
}

func jsonValue(n *yaml.Node) (any, error) {
	switch n.Kind {
	case yaml.MappingNode:
		obj := make(jsonobj.Obj, 0, len(n.Content)/2)
		seen := make(map[string]bool, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Kind != yaml.ScalarNode || key.ShortTag() == "!!merge" {
				return nil, fmt.Errorf("line %d: expected a scalar key", key.Line)
			}
			if seen[key.Value] {
				return nil, fmt.Errorf("line %d: duplicate YAML key %q", key.Line, key.Value)
			}
			seen[key.Value] = true
			value, err := jsonValue(n.Content[i+1])
			if err != nil {
				return nil, err
			}
			obj = append(obj, jsonobj.KV{K: key.Value, V: value})
		}
		return obj, nil
	case yaml.SequenceNode:
		list := make([]any, len(n.Content))
		for i, item := range n.Content {
			value, err := jsonValue(item)
			if err != nil {
				return nil, err
			}
			list[i] = value
		}
		return list, nil
	case yaml.ScalarNode:
		switch n.ShortTag() {
		case "!!str", "!!timestamp":
			return n.Value, nil
		case "!!int", "!!float", "!!bool", "!!null":
			var v any
			err := n.Decode(&v)
			return v, err
		}
	}
	return nil, fmt.Errorf("line %d: expected a JSON-compatible YAML value", n.Line)
}

// EncodeYAML treats JSON as a YAML flow document. Keep field order and scalar types,
// but emit block collections and literal blocks for multiline templates.
func EncodeYAML(data []byte) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Load(data, &doc, lineErrors); err != nil {
		return nil, err
	}
	blockStyle(&doc)
	return yaml.Dump(&doc, yaml.WithLineWidth(-1))
}

func blockStyle(n *yaml.Node) {
	n.Style = 0
	if n.Kind == yaml.ScalarNode && n.ShortTag() == "!!str" {
		n.SetString(n.Value)
	}
	for _, child := range n.Content {
		blockStyle(child)
	}
}
