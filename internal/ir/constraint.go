// Copyright matttrach 2026

package ir

import "fmt"

// Constraint is a named CEL predicate over an entity's fields that every valid value satisfies.
type Constraint struct {
	Name    string // snake_case, as configured
	CEL     string // the source expression
	Message string // the error message when it does not hold; "" for the default
	Expr    Expr   // the compiled expression; its Type is TypeBool
}

// ErrorMessage is the message of the validation error raised when the constraint does not hold.
func (c Constraint) ErrorMessage(entity string) string {
	if c.Message != "" {
		return c.Message
	}
	return fmt.Sprintf("%s constraint %s does not hold", entity, c.Name)
}

// ValidationErrorName names the error type raised when one of the entity's constraints does not hold.
func ValidationErrorName(entity string) string {
	return entity + "ValidationError"
}

// RecordErrorName names the error type raised when a record does not decode into the entity.
func RecordErrorName(entity string) string {
	return entity + "RecordError"
}

// FromRecordName names the Go function that decodes a record into the entity.
func FromRecordName(entity string) string {
	return entity + "FromRecord"
}

// CheckMessage is the message of the failure a check step returns when its record, named label,
// does not decode into entity; reason is the decoder's message.
func CheckMessage(label, entity, reason string) string {
	return label + " is not a valid " + entity + ": " + reason
}

// CheckedEntities returns the names of the entities the check steps of a use case decode records
// into, in step order and without duplicates.
func CheckedEntities(uc *UseCase) []string {
	var names []string
	seen := map[string]bool{}
	for _, s := range uc.Steps {
		if s.Check != nil && !seen[s.Check.Entity.Name] {
			seen[s.Check.Entity.Name] = true
			names = append(names, s.Check.Entity.Name)
		}
	}
	return names
}

// ValidateConstraintNames checks that each constraint name is snake_case and unique.
func ValidateConstraintNames(names []string) error {
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if !IsSnakeCase(name) {
			return fmt.Errorf("constraint %q must be lower snake_case, such as width_positive", name)
		}
		if seen[name] {
			return fmt.Errorf("constraint %q is declared twice", name)
		}
		seen[name] = true
	}
	return nil
}

// ConstraintInputs returns the fields a constraint can use, as CEL variables: the id of an entity
// and every required string, int, double or bool field, mapped to its value type.
func ConstraintInputs(entity Entity) map[string]ValueType {
	inputs := map[string]ValueType{}
	if !entity.ValueObject {
		inputs["id"] = TypeString
	}
	for _, f := range entity.Fields {
		if f.Optional {
			continue
		}
		switch f.Type.Kind {
		case KindString:
			inputs[f.Name] = TypeString
		case KindInt:
			inputs[f.Name] = TypeInt
		case KindDouble:
			inputs[f.Name] = TypeDouble
		case KindBool:
			inputs[f.Name] = TypeBool
		}
	}
	return inputs
}
