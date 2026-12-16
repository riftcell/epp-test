//go:build unit

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStatsCountsWithoutMutation(t *testing.T) {
	r := newReg(t, Options{})
	_, err := r.Enqueue("a", Message{Text: "x"})
	assert.NoError(t, err)
	_, err = r.Enqueue("b", Message{Text: "y"})
	assert.NoError(t, err)
	assert.Equal(t, Stats{PollDepth: 2}, r.Stats())
	m, err := r.Enqueue("a", Message{Text: "z"})
	assert.NoError(t, err)
	assert.Equal(t, 3, m.ID) // Stats consumed no IDs
}
