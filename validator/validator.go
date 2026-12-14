package validator

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
)

type Validator struct {
	*validator.Validate
}

func NewValidator() (*Validator, error) {
	libraryValidator := validator.New(validator.WithRequiredStructEnabled())

	libraryValidator.RegisterTagNameFunc(func(structField reflect.StructField) string {
		for _, tagName := range []string{"json", "param", "header"} {
			wireFieldName, _, _ := strings.Cut(structField.Tag.Get(tagName), ",")
			if wireFieldName != "" && wireFieldName != "-" {
				return wireFieldName
			}
		}

		return structField.Name
	})

	return &Validator{
		Validate: libraryValidator,
	}, nil
}

// ValidateRequest validates a request DTO and turns field failures into one readable message.
func (inputValidator *Validator) ValidateRequest(request any) error {
	err := inputValidator.Struct(request)
	if err == nil {
		return nil
	}

	var fieldErrors validator.ValidationErrors
	if !errors.As(err, &fieldErrors) {
		return err
	}

	fieldMessages := make([]string, 0, len(fieldErrors))

	for _, fieldError := range fieldErrors {
		_, fieldPath, _ := strings.Cut(fieldError.Namespace(), ".")

		switch fieldError.Tag() {
		case "required", "required_if":
			fieldMessages = append(fieldMessages, fmt.Sprintf("%s is required", fieldPath))
		case "oneof":
			fieldMessages = append(
				fieldMessages,
				fmt.Sprintf("%s must be one of: %s", fieldPath, fieldError.Param()),
			)
		default:
			fieldMessages = append(
				fieldMessages,
				fmt.Sprintf("%s failed the %s rule", fieldPath, fieldError.Tag()),
			)
		}
	}

	return errors.New(strings.Join(fieldMessages, "; "))
}
