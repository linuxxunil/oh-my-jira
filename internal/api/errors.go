package api

import (
	"errors"
	"net/http"

	"github.com/linuxxunil/oh-my-jira/internal/auth"
)

var domainErrors = []struct {
	err    error
	status int
	code   string
}{
	{auth.ErrInvalidCredentials, http.StatusUnauthorized, "invalid_credentials"},
	{auth.ErrDirectoryUnavailable, http.StatusServiceUnavailable, "directory_unavailable"},
	{auth.ErrAccountDisabled, http.StatusForbidden, "account_disabled"},
	{auth.ErrLocked, http.StatusTooManyRequests, "account_locked"},
	{auth.ErrLastLocalAdmin, http.StatusConflict, "last_local_admin"},
	{auth.ErrNameTaken, http.StatusConflict, "name_taken"},
	{auth.ErrMappingConflict, http.StatusConflict, "mapping_conflict"},
}

func mapDomainError(err error) *apiError {
	for _, d := range domainErrors {
		if errors.Is(err, d.err) {
			return errCode(d.status, d.code)
		}
	}
	return nil
}
