package condition

import (
	"fmt"

	"github.com/NikitaCOEUR/dirvana/internal/config"
)

// Parse converts a config.When struct into a Condition interface
// Returns an error if the When struct is invalid (e.g., no conditions specified)
func Parse(when *config.When) (Condition, error) {
	if when == nil {
		return nil, fmt.Errorf("when is nil")
	}

	if err := when.Check(); err != nil {
		return nil, err
	}

	atomic := collectAtomicConditions(when)

	switch {
	case len(when.All) > 0:
		return parseComposite("all", when.All, func(c []Condition) Condition { return AllCondition{Conditions: c} })
	case len(when.Any) > 0:
		return parseComposite("any", when.Any, func(c []Condition) Condition { return AnyCondition{Conditions: c} })
	case len(atomic) == 1:
		return atomic[0], nil
	default:
		// Several atomic conditions at one level must all hold
		return AllCondition{Conditions: atomic}, nil
	}
}

// collectAtomicConditions collects all atomic conditions into a slice
func collectAtomicConditions(when *config.When) []Condition {
	var conditions []Condition

	if when.File != "" {
		conditions = append(conditions, FileCondition{Path: when.File})
	}
	if when.Var != "" {
		conditions = append(conditions, VarCondition{Name: when.Var})
	}
	if when.Dir != "" {
		conditions = append(conditions, DirCondition{Path: when.Dir})
	}
	if when.Command != "" {
		conditions = append(conditions, CommandCondition{Name: when.Command})
	}

	return conditions
}

// parseComposite parses the members of an all/any list, prefixing errors
// with their position, and wraps them with build
func parseComposite(kind string, whens []config.When, build func([]Condition) Condition) (Condition, error) {
	conditions := make([]Condition, 0, len(whens))
	for i, when := range whens {
		cond, err := Parse(&when)
		if err != nil {
			return nil, fmt.Errorf("%s[%d]: %w", kind, i, err)
		}
		conditions = append(conditions, cond)
	}
	return build(conditions), nil
}
