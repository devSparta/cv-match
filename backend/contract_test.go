package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func readPublicContract(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile("../contracts/public.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var contract map[string]any
	if err := json.Unmarshal(data, &contract); err != nil {
		t.Fatal(err)
	}
	return contract
}

func resolveContractRef(contract map[string]any, ref string) (map[string]any, error) {
	if !strings.HasPrefix(ref, "#/") {
		return nil, fmt.Errorf("unsupported reference: %s", ref)
	}
	var value any = contract
	for _, key := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("invalid reference: %s", ref)
		}
		value = object[strings.ReplaceAll(strings.ReplaceAll(key, "~1", "/"), "~0", "~")]
	}
	schema, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("missing reference: %s", ref)
	}
	return schema, nil
}

// Checks the schema features used by the response fixtures below, not the entire OpenAPI standard.
func checkContractValue(contract map[string]any, schema map[string]any, value any) error {
	if ref, ok := schema["$ref"].(string); ok {
		target, err := resolveContractRef(contract, ref)
		if err != nil {
			return err
		}
		return checkContractValue(contract, target, value)
	}
	if choices, ok := schema["oneOf"].([]any); ok {
		matches := 0
		for _, choice := range choices {
			if checkContractValue(contract, choice.(map[string]any), value) == nil {
				matches++
			}
		}
		if matches != 1 {
			return fmt.Errorf("oneOf matched %d schemas", matches)
		}
		return nil
	}
	if value == nil && schema["nullable"] == true {
		return nil
	}
	if choices, ok := schema["enum"].([]any); ok {
		found := false
		for _, choice := range choices {
			if choice == value {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("value %v is outside enum", value)
		}
	}
	switch schema["type"] {
	case "object":
		object, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("expected object, got %T", value)
		}
		if required, ok := schema["required"].([]any); ok {
			for _, key := range required {
				if _, exists := object[key.(string)]; !exists {
					return fmt.Errorf("missing property: %s", key)
				}
			}
		}
		properties, _ := schema["properties"].(map[string]any)
		for key, item := range object {
			property, exists := properties[key]
			if !exists {
				if schema["additionalProperties"] == false {
					return fmt.Errorf("unexpected property: %s", key)
				}
				continue
			}
			if err := checkContractValue(contract, property.(map[string]any), item); err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
		}
	case "string":
		text, ok := value.(string)
		if !ok {
			return fmt.Errorf("expected string, got %T", value)
		}
		if minimum, ok := schema["minLength"].(float64); ok && len([]rune(text)) < int(minimum) {
			return fmt.Errorf("string is too short")
		}
		if schema["format"] == "date-time" {
			if _, err := time.Parse(time.RFC3339Nano, text); err != nil {
				return err
			}
		}
	case "integer":
		number, ok := value.(float64)
		if !ok || math.Trunc(number) != number {
			return fmt.Errorf("expected integer, got %v", value)
		}
		if minimum, ok := schema["minimum"].(float64); ok && number < minimum {
			return fmt.Errorf("integer below minimum")
		}
		if maximum, ok := schema["maximum"].(float64); ok && number > maximum {
			return fmt.Errorf("integer above maximum")
		}
	}
	return nil
}

func checkPublicResponse(t *testing.T, data []byte, name string) {
	t.Helper()
	contract := readPublicContract(t)
	schema, err := resolveContractRef(contract, "#/components/schemas/"+name)
	if err != nil {
		t.Fatal(err)
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	if err := checkContractValue(contract, schema, value); err != nil {
		t.Fatalf("response violates %s: %v; body: %s", name, err, data)
	}
}

func TestPublicContractReferences(t *testing.T) {
	contract := readPublicContract(t)
	var walk func(any)
	walk = func(value any) {
		switch value := value.(type) {
		case map[string]any:
			if ref, ok := value["$ref"].(string); ok {
				if _, err := resolveContractRef(contract, ref); err != nil {
					t.Error(err)
				}
			}
			for _, item := range value {
				walk(item)
			}
		case []any:
			for _, item := range value {
				walk(item)
			}
		}
	}
	walk(contract)
}
