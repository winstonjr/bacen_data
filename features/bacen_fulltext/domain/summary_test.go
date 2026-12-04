package domain

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunSummary_S27(t *testing.T) {
	var s RunSummary
	for i := 0; i < 48; i++ {
		s.Count(DocRef{FeedSlug: "atosecomunicados", ItemKey: fmt.Sprint(i)}, StatusDone, "")
	}
	s.Count(DocRef{FeedSlug: "normativos", ItemKey: "39798"}, StatusPDFOnly, "")
	s.Count(DocRef{FeedSlug: "normativos", ItemKey: "40000"}, StatusNotFound, "both endpoints empty")

	assert.Equal(t, 50, s.Seen())
	assert.Equal(t, 1, s.Failed())
	assert.Equal(t, RunPartial, s.RunStatus())

	var out struct {
		Counts map[string]int `json:"counts"`
		Errors []DocError     `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(s.JSON()), &out))
	assert.Equal(t, map[string]int{"done": 48, "pdf_only": 1, "not_found": 1}, out.Counts)
	require.Len(t, out.Errors, 1)
	assert.Equal(t, "40000", out.Errors[0].ItemKey)
}

func TestRunSummary_StatusAndLimits(t *testing.T) {
	var empty RunSummary
	assert.Equal(t, RunOK, empty.RunStatus())
	assert.JSONEq(t, `{"counts":{},"errors":[],"warnings":[]}`, empty.JSON())

	var all RunSummary
	for i := 0; i < MaxSummaryErrors+5; i++ {
		all.Count(DocRef{ItemKey: fmt.Sprint(i)}, StatusError, "boom")
	}
	assert.Equal(t, RunError, all.RunStatus())
	assert.Len(t, all.Errors, MaxSummaryErrors)
	assert.Equal(t, 5, all.ErrorsTruncated)

	all.Warn(WarnChangeCheckPageLimit)
	all.Warn(WarnUnknownTypePrefix + "Resolução Nova")
	all.Warn(WarnChangeCheckPageLimit)
	assert.Len(t, all.Warnings, 2)
}
