package validate

import (
	"errors"
	"fmt"
	"testing"
)

func TestErrorMessageIsSorted(t *testing.T) {
	e := Errors{"password": "required", "email": "required"}
	if got := e.Error(); got != "invalid input: email: required, password: required" {
		t.Errorf("Error() = %q", got)
	}
}

func TestErrorsAsThroughWrapping(t *testing.T) {
	var err error = fmt.Errorf("save quiz: %w", Errors{"title": "required"})
	var got Errors
	if !errors.As(err, &got) || got["title"] != "required" {
		t.Errorf("errors.As did not find the Errors value: %v", err)
	}
}
