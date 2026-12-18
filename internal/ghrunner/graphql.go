package ghrunner

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

// httpRateLimit matches the status gh prints for a 403 (including SSO blocks) or a 429.
var httpRateLimit = regexp.MustCompile(`HTTP (403|429)`)

// GraphQLError is one entry from a GraphQL response errors array.
type GraphQLError struct {
	Type    string `json:"type"`
	Path    []any  `json:"path"`
	Message string `json:"message"`
}

// PathAlias returns the first path segment when it is a string alias, or empty otherwise.
func (e GraphQLError) PathAlias() string {
	if len(e.Path) == 0 {
		return ""
	}
	alias, ok := e.Path[0].(string)
	if !ok {
		return ""
	}
	return alias
}

// GraphQLErrors wraps one or more GraphQL errors as a Go error.
type GraphQLErrors struct {
	Errors []GraphQLError
}

// Error joins non-empty "TYPE: message" or "message" entries.
func (e *GraphQLErrors) Error() string {
	if e == nil || len(e.Errors) == 0 {
		return ""
	}
	parts := make([]string, 0, len(e.Errors))
	for _, ge := range e.Errors {
		switch {
		case ge.Type != "" && ge.Message != "":
			parts = append(parts, ge.Type+": "+ge.Message)
		case ge.Type != "":
			parts = append(parts, ge.Type)
		case ge.Message != "":
			parts = append(parts, ge.Message)
		}
	}
	return strings.Join(parts, "; ")
}

// DecodeGraphQLErrors decodes errors[] from a JSON GraphQL response on stdout.
// It returns (nil, false) when stdout is empty, invalid JSON, or has no error entries.
func DecodeGraphQLErrors(stdout []byte) ([]GraphQLError, bool) {
	if len(bytes.TrimSpace(stdout)) == 0 {
		return nil, false
	}
	var env struct {
		Errors []GraphQLError `json:"errors"`
	}
	if err := json.Unmarshal(stdout, &env); err != nil || len(env.Errors) == 0 {
		return nil, false
	}
	return env.Errors, true
}

func isRateLimitMessage(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "rate limit") ||
		strings.Contains(lower, "rate_limited") ||
		strings.Contains(lower, "abuse") ||
		httpRateLimit.MatchString(msg)
}

// HasRateLimitGraphQLError reports whether any entry represents a primary or secondary rate limit.
func HasRateLimitGraphQLError(errs []GraphQLError) bool {
	for _, e := range errs {
		if strings.EqualFold(e.Type, "RATE_LIMITED") || isRateLimitMessage(e.Message) {
			return true
		}
	}
	return false
}

// IsRateLimitError reports whether err represents a primary or secondary GitHub rate-limit error.
func IsRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	var gqlErrs *GraphQLErrors
	if errors.As(err, &gqlErrs) && HasRateLimitGraphQLError(gqlErrs.Errors) {
		return true
	}
	return isRateLimitMessage(err.Error())
}
