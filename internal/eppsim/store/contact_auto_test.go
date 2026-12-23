//go:build unit

package store

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var autoSpec = AutoIDSpec{Len: 6, Suffix: "-NICAT", Alphabet: "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"}

func autoContact() ContactCreate {
	c := goodContact("auto")
	c.AutoID = &autoSpec
	return c
}

func TestContactAutoID(t *testing.T) {
	r := newReg(t, Options{Seed: 7})
	c, err := r.CreateContact("reg-a", autoContact())
	require.NoError(t, err)
	assert.Len(t, c.ID, 12)
	assert.True(t, strings.HasSuffix(c.ID, "-NICAT"))
	_, _, err = r.InfoContact("reg-a", c.ID, nil)
	require.NoError(t, err)
}

func TestContactAutoIDReproducible(t *testing.T) {
	var seqs [2][]string
	for i := range seqs {
		r := newReg(t, Options{Seed: 42})
		for range 5 {
			c, err := r.CreateContact("reg-a", autoContact())
			require.NoError(t, err)
			seqs[i] = append(seqs[i], c.ID)
		}
	}
	assert.Equal(t, seqs[0], seqs[1])
}

func TestContactAutoIDCollisionAndRefusal(t *testing.T) {
	// One-character alphabet: every draw collides after the first, the counter fallback still creates.
	one := AutoIDSpec{Len: 3, Suffix: "-X", Alphabet: "A"}
	r := newReg(t, Options{})
	seen := map[string]bool{}
	for range 5 {
		in := goodContact("auto")
		in.AutoID = &one
		c, err := r.CreateContact("reg-a", in)
		require.NoError(t, err)
		assert.False(t, seen[c.ID])
		seen[c.ID] = true
	}
	// A refused create consumes no draw.
	a := newReg(t, Options{Seed: 9, MaxObjects: 1})
	_, err := a.CreateContact("reg-a", autoContact())
	require.NoError(t, err)
	bad := autoContact()
	_, err = a.CreateContact("reg-a", bad)
	assert.Equal(t, KindLimit, storeErr(t, err).Kind)
	badF := autoContact()
	badF.Email = sp("nope")
	_, err = a.CreateContact("reg-a", badF)
	require.Error(t, err)
	b := newReg(t, Options{Seed: 9})
	first, err := b.CreateContact("reg-a", autoContact())
	require.NoError(t, err)
	second, err := b.CreateContact("reg-a", autoContact())
	require.NoError(t, err)
	a2 := newReg(t, Options{Seed: 9})
	_, err = a2.CreateContact("reg-a", autoContact())
	require.NoError(t, err)
	got, err := a2.CreateContact("reg-a", autoContact())
	require.NoError(t, err)
	assert.Equal(t, second.ID, got.ID)
	assert.NotEqual(t, first.ID, second.ID)
}

func TestContactEmptyAuthInfo(t *testing.T) {
	r := newReg(t, Options{ContactTransfer: true})
	in := goodContact("empt1")
	in.AuthInfo = sp("")
	_, err := r.CreateContact("reg-a", in)
	assert.Equal(t, KindMissing, storeErr(t, err).Kind)
	in.AllowEmptyAuthInfo = true
	c, err := r.CreateContact("reg-a", in)
	require.NoError(t, err)
	assert.Empty(t, c.AuthInfo)
	// A non-sponsor with an empty pw never matches.
	_, _, err = r.InfoContact("reg-b", "empt1", sp(""))
	assert.Equal(t, KindAuthInfo, storeErr(t, err).Kind)
	for _, pw := range []string{"", "x"} {
		_, err = r.ContactTransferRequest("reg-b", "empt1", pw)
		assert.Equal(t, KindAuthInfo, storeErr(t, err).Kind, pw)
	}
	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "empt1", Chg: &ContactChange{AuthInfo: sp("")}})
	assert.Equal(t, KindMissing, storeErr(t, err).Kind)
	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "empt1", Chg: &ContactChange{AuthInfo: sp(""), AllowEmptyAuthInfo: true}})
	require.NoError(t, err)
}
