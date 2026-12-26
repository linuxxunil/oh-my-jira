package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/linuxxunil/oh-my-jira/internal/agile"
	"github.com/linuxxunil/oh-my-jira/internal/auth"
	"github.com/linuxxunil/oh-my-jira/internal/issue"
	"github.com/linuxxunil/oh-my-jira/internal/jql"
	"github.com/linuxxunil/oh-my-jira/internal/search"
	"github.com/linuxxunil/oh-my-jira/internal/structure"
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
	{issue.ErrNotFound, http.StatusNotFound, "not_found"},
	{issue.ErrForbidden, http.StatusForbidden, "forbidden"},
	{issue.ErrAlreadyInHQ, http.StatusConflict, "already_in_hq"},
	{issue.ErrReadOnlyIssue, http.StatusConflict, "issue_read_only"},
	{issue.ErrOwnVote, http.StatusConflict, "cannot_vote_own"},
	{issue.ErrTooLarge, http.StatusRequestEntityTooLarge, "attachment_too_large"},
	{issue.ErrEmpty, http.StatusBadRequest, "empty_content"},
	{search.ErrUnavailable, http.StatusServiceUnavailable, "search_unavailable"},
	{issue.ErrTransitionUnavailable, http.StatusConflict, "transition_unavailable"},
}

func mapDomainError(err error) *apiError {
	var board *agile.Error
	if errors.As(err, &board) {
		switch board {
		case agile.ErrNotFound:
			return errNotFound
		case agile.ErrForbidden:
			return errForbidden
		}
		status := http.StatusBadRequest
		if board.Count > 0 {
			status = http.StatusConflict
		}
		return errCode(status, board.Code, "count", strconv.Itoa(board.Count))
	}
	var tree *structure.Error
	if errors.As(err, &tree) {
		switch tree {
		case structure.ErrNotFound:
			return errNotFound
		case structure.ErrForbidden:
			return errForbidden
		}
		return errCode(http.StatusBadRequest, tree.Code)
	}
	var query *jql.Error
	if errors.As(err, &query) {
		return errCode(http.StatusBadRequest, query.Code, "detail", query.Detail)
	}
	var field *issue.FieldError
	if errors.As(err, &field) {
		return errCode(http.StatusBadRequest, field.Code, "field", field.Field)
	}
	var conflict *issue.ConflictError
	if errors.As(err, &conflict) {
		e := errCode(http.StatusConflict, "edit_conflict")
		e.Data = conflict.Current
		return e
	}
	for _, d := range domainErrors {
		if errors.Is(err, d.err) {
			return errCode(d.status, d.code)
		}
	}
	return nil
}
