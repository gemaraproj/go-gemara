// SPDX-License-Identifier: Apache-2.0

package gemaraconv

import (
	"testing"

	"github.com/gemaraproj/go-gemara"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A result from a newer Gemara schema must never export as a pass.
func TestUnrecognizedResult_FailsClosed(t *testing.T) {
	var r gemara.Result
	require.NoError(t, r.UnmarshalJSON([]byte(`"Partially Passed"`)))
	require.True(t, r.IsUnrecognized())

	t.Run("sarif", func(t *testing.T) {
		kind, level := mapResultToKindLevel(r)
		assert.Equal(t, "open", kind)
		assert.Empty(t, level)
	})
	t.Run("oscal", func(t *testing.T) {
		st := mapResultToObjectiveStatus(r)
		assert.Equal(t, "not-satisfied", st.State)
		assert.Equal(t, "unrecognized", st.Reason)
	})
	t.Run("known results unchanged", func(t *testing.T) {
		for _, known := range []gemara.Result{gemara.Passed, gemara.NotApplicable, gemara.NotRun} {
			kind, _ := mapResultToKindLevel(known)
			assert.Equal(t, "pass", kind, known.String())
		}
		kind, _ := mapResultToKindLevel(gemara.Unknown)
		assert.Equal(t, "open", kind)
		assert.Equal(t, "invalid", mapResultToObjectiveStatus(gemara.Result(42)).Reason)
	})
}
