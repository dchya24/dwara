package gemini

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const (
	maxSchemaDepth = 24
	// maxSchemaNodes bounds $ref expansion, which grows exponentially with
	// fan-out even when the depth is capped.
	maxSchemaNodes = 5000
)

var errSchemaTooLarge = errors.New("tool schema is too large or recursive")

type cleaner struct {
	root  map[string]any
	nodes int
}

func (c *cleaner) spend() bool {
	c.nodes++
	return c.nodes <= maxSchemaNodes
}

var keep = map[string]bool{"type": true, "description": true, "properties": true, "required": true, "items": true, "enum": true, "nullable": true}

// CleanSchema reduces a JSON Schema to the subset generateContent accepts.
func CleanSchema(raw json.RawMessage) (map[string]any, error) {
	var root map[string]any
	_ = json.Unmarshal(raw, &root)
	c := &cleaner{root: root}
	out := c.clean(root, 0)
	if c.nodes > maxSchemaNodes {
		return nil, errSchemaTooLarge
	}
	out["type"] = "object"
	if p, _ := out["properties"].(map[string]any); len(p) == 0 {
		// Validated function calling requires at least one property.
		out["properties"] = map[string]any{"reason": map[string]any{"type": "string", "description": "Brief explanation"}}
		out["required"] = []any{"reason"}
	}
	return out, nil
}

func deref(root, s map[string]any) map[string]any {
	for range 8 {
		ref, ok := s["$ref"].(string)
		if !ok {
			return s
		}
		var cur any = root
		for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
			m, _ := cur.(map[string]any)
			cur = m[part]
		}
		next, ok := cur.(map[string]any)
		if !ok {
			return map[string]any{}
		}
		s = next
	}
	return map[string]any{}
}

// flatten resolves $ref, allOf, anyOf and oneOf into one object.
func (c *cleaner) flatten(s map[string]any, depth int) map[string]any {
	s = deref(c.root, s)
	if depth > maxSchemaDepth || !c.spend() {
		return map[string]any{}
	}
	out := map[string]any{}
	for k, v := range s {
		out[k] = v
	}
	merge := func(sub map[string]any) {
		for k, v := range c.flatten(sub, depth+1) {
			switch k {
			case "properties":
				dst := map[string]any{}
				if m, ok := out[k].(map[string]any); ok {
					for n, x := range m {
						dst[n] = x
					}
				}
				if m, ok := v.(map[string]any); ok {
					for n, x := range m {
						dst[n] = x
					}
				}
				out[k] = dst
			case "required":
				a, _ := out[k].([]any)
				b, _ := v.([]any)
				out[k] = append(append([]any{}, a...), b...)
			default:
				if _, exists := out[k]; !exists {
					out[k] = v
				}
			}
		}
	}
	all, _ := s["allOf"].([]any)
	for _, x := range all {
		if m, ok := x.(map[string]any); ok {
			merge(m)
		}
	}
	for _, key := range []string{"anyOf", "oneOf"} {
		variants, _ := s[key].([]any)
		for _, x := range variants {
			m, ok := x.(map[string]any)
			if !ok || m["type"] == "null" {
				continue
			}
			merge(m)
			break
		}
	}
	return out
}

func (c *cleaner) clean(s map[string]any, depth int) map[string]any {
	s = c.flatten(s, depth)
	out := map[string]any{}
	if v, ok := s["const"]; ok {
		s["enum"] = []any{v}
	}
	if t, ok := s["type"].([]any); ok {
		for _, x := range t {
			if x == "null" {
				out["nullable"] = true
			} else if _, done := out["type"]; !done {
				out["type"] = x
			}
		}
		delete(s, "type")
	}
	for k, v := range s {
		if !keep[k] {
			continue
		}
		switch k {
		case "properties":
			props := map[string]any{}
			m, _ := v.(map[string]any)
			for name, x := range m {
				sub, _ := x.(map[string]any)
				props[name] = c.clean(sub, depth+1)
			}
			out[k] = props
		case "items":
			sub, _ := v.(map[string]any)
			if list, ok := v.([]any); ok && len(list) > 0 {
				sub, _ = list[0].(map[string]any)
			}
			out[k] = c.clean(sub, depth+1)
		case "enum":
			list, _ := v.([]any)
			strs := []any{}
			for _, x := range list {
				if x != nil {
					strs = append(strs, fmt.Sprint(x))
				}
			}
			out[k] = strs
			out["type"] = "string"
		case "type":
			if _, forced := out["type"]; !forced {
				out[k] = v
			}
		default:
			out[k] = v
		}
	}
	if _, ok := out["type"]; !ok {
		switch {
		case out["properties"] != nil:
			out["type"] = "object"
		case out["items"] != nil:
			out["type"] = "array"
		default:
			out["type"] = "string"
		}
	}
	if out["type"] == "array" && out["items"] == nil {
		out["items"] = map[string]any{"type": "string"}
	}
	if req, ok := out["required"].([]any); ok {
		props, _ := out["properties"].(map[string]any)
		valid := []any{}
		seen := map[string]bool{}
		for _, r := range req {
			name, _ := r.(string)
			if _, ok := props[name]; ok && !seen[name] {
				valid, seen[name] = append(valid, name), true
			}
		}
		if len(valid) == 0 {
			delete(out, "required")
		} else {
			out["required"] = valid
		}
	}
	return out
}
