//go:build unit

package main

import (
	"encoding/base64"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	simseed "github.com/riftcell/epp-test/internal/eppsim/seed"
)

func TestDecodeInlineOrBase64(t *testing.T) {
	b, err := decodeInlineOrBase64("x", "a: 1\nb: 2")
	require.NoError(t, err)
	assert.Equal(t, "a: 1\nb: 2", string(b))

	b, err = decodeInlineOrBase64("x", "YTogMQ==")
	require.NoError(t, err)
	assert.Equal(t, "a: 1", string(b))

	b, err = decodeInlineOrBase64("x", "YTogMQ")
	require.NoError(t, err)
	assert.Equal(t, "a: 1", string(b))

	b, err = decodeInlineOrBase64("x", "")
	require.NoError(t, err)
	assert.Nil(t, b)

	_, err = decodeInlineOrBase64("--my-setting", "!!!")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "--my-setting")
	assert.Contains(t, err.Error(), "base64")
}

func TestInlineSeedMatchesFile(t *testing.T) {
	data, err := os.ReadFile("../../internal/eppsim/seed/testdata/full.yaml")
	require.NoError(t, err)
	fromFile, err := simseed.LoadFile("../../internal/eppsim/seed/testdata/full.yaml")
	require.NoError(t, err)
	for _, v := range []string{string(data), base64.StdEncoding.EncodeToString(data)} {
		b, derr := decodeInlineOrBase64("seed", v)
		require.NoError(t, derr)
		sd, derr := simseed.Parse("inline seed", b)
		require.NoError(t, derr)
		assert.Equal(t, fromFile.Counts(), sd.Counts())
	}
}
